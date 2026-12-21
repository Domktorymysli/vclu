/**
 * Powiadomienia: who gets Notify's notifications and through which channels
 * (pkg/web/notify_routes.go, decision 0006).
 */
(function() {
    'use strict';

    var I18N = {};
    try { I18N = JSON.parse(document.getElementById('routesI18n').textContent) || {}; } catch (e) { I18N = {}; }
    function t(key) {
        var s = I18N['notifyroutes.' + key] || key;
        var args = arguments;
        return s.replace(/\{(\d)\}/g, function(m, n) { return args[+n + 1] !== undefined ? args[+n + 1] : m; });
    }

    var state = { people: [], channels: [], senders: [], membersKnown: false };

    function api(method, body) {
        var opts = { method: method, headers: {} };
        if (body !== undefined) {
            opts.headers['Content-Type'] = 'application/json';
            opts.body = JSON.stringify(body);
        }
        return fetch('/api/notify/routes', opts).then(function(r) { return r.json(); });
    }

    function take(data) {
        if (data.error) { VCLU.showToast(data.error, 'danger'); return false; }
        state = data;
        state.people.forEach(function(p) {
            p.normal = p.normal || [];
            p.high = p.high || [];
            p.addresses = p.addresses || {};
        });
        document.getElementById('routesNoMembers').style.display = data.membersKnown ? 'none' : '';
        render();
        return true;
    }

    function load() { api('GET').then(take); }

    function channelLabel(ch) {
        if (ch.builtin) return t('push');
        var s = ch.label || ch.id;
        if (ch.missing) s += ' (' + t('channel_missing') + ')';
        return s;
    }

    function personName(p) {
        return p.name || p.id;
    }

    function roleBadge(p) {
        if (!p.member) return '<span class="badge bg-secondary-subtle text-secondary-emphasis ms-2">' + VCLU.esc(t('contact')) + '</span>';
        var html = '<span class="badge bg-primary-subtle text-primary-emphasis ms-2">' + VCLU.esc(t('role_' + (p.role || 'member'))) + '</span>';
        if (p.left) html += '<span class="badge bg-warning text-dark ms-1">' + VCLU.esc(t('left')) + '</span>';
        return html;
    }

    function render() {
        renderPeople();
        renderSenders();
    }

    function renderPeople() {
        var box = document.getElementById('routesPeople');
        if (state.people.length === 0) {
            box.innerHTML = '<p class="text-muted small mb-0">' + VCLU.esc(t('none')) + '</p>';
            return;
        }
        var html = '';
        state.people.forEach(function(p, i) {
            html += '<div class="border rounded p-2 mb-3" data-person="' + i + '">' +
                '<div class="d-flex justify-content-between align-items-center mb-2">' +
                '<div><strong>' + VCLU.esc(personName(p)) + '</strong>' + roleBadge(p) + '</div>' +
                (p.member && !p.left ? '' : '<button class="btn btn-sm btn-outline-danger" data-remove="' + i + '" title="' + VCLU.esc(t('remove')) + '"><i class="bi bi-trash"></i></button>') +
                '</div>' +
                '<div class="table-responsive"><table class="table table-sm align-middle mb-0"><thead><tr>' +
                '<th>' + VCLU.esc(t('channel')) + '</th><th class="text-center">' + VCLU.esc(t('normal')) + '</th>' +
                '<th class="text-center">' + VCLU.esc(t('high')) + '</th><th>' + VCLU.esc(t('address')) + '</th></tr></thead><tbody>';
            state.channels.forEach(function(ch) {
                if (ch.builtin && !p.member) return; // push is for the app's people
                var addr = p.addresses[ch.id] || '';
                html += '<tr><td>' + VCLU.esc(channelLabel(ch)) + '</td>' +
                    '<td class="text-center"><input class="form-check-input" type="checkbox" data-p="' + i + '" data-prio="normal" data-ch="' + VCLU.esc(ch.id) + '"' + (p.normal.indexOf(ch.id) >= 0 ? ' checked' : '') + '></td>' +
                    '<td class="text-center"><input class="form-check-input" type="checkbox" data-p="' + i + '" data-prio="high" data-ch="' + VCLU.esc(ch.id) + '"' + (p.high.indexOf(ch.id) >= 0 ? ' checked' : '') + '></td>' +
                    '<td>' + (ch.builtin ? '<span class="text-muted small">' + VCLU.esc(t('push_address')) + '</span>' :
                        '<input type="text" class="form-control form-control-sm" maxlength="128" data-p="' + i + '" data-addr="' + VCLU.esc(ch.id) + '" value="' + VCLU.esc(addr) + '" placeholder="' + VCLU.esc(ch.addressLabel || '') + '">') +
                    '</td></tr>';
            });
            html += '</tbody></table></div></div>';
        });
        if (state.channels.length === 1) html += '<p class="text-muted small mb-0">' + VCLU.esc(t('no_channels')) + '</p>';
        box.innerHTML = html;

        box.querySelectorAll('input[data-prio]').forEach(function(cb) {
            cb.addEventListener('change', function() {
                var p = state.people[+cb.getAttribute('data-p')];
                var list = p[cb.getAttribute('data-prio')];
                var ch = cb.getAttribute('data-ch');
                var at = list.indexOf(ch);
                if (cb.checked && at < 0) list.push(ch);
                if (!cb.checked && at >= 0) list.splice(at, 1);
                p.routed = true;
            });
        });
        box.querySelectorAll('input[data-addr]').forEach(function(inp) {
            inp.addEventListener('input', function() {
                var p = state.people[+inp.getAttribute('data-p')];
                var v = inp.value.trim();
                if (v) p.addresses[inp.getAttribute('data-addr')] = v; else delete p.addresses[inp.getAttribute('data-addr')];
                p.routed = true;
            });
        });
        box.querySelectorAll('button[data-remove]').forEach(function(b) {
            b.addEventListener('click', function() {
                var p = state.people[+b.getAttribute('data-remove')];
                if (!confirm(t('remove_confirm', personName(p)))) return;
                state.people.splice(+b.getAttribute('data-remove'), 1);
                state.senders.forEach(function(s) {
                    var at = s.people.indexOf(p.id);
                    if (at >= 0) s.people.splice(at, 1);
                });
                render();
            });
        });
    }

    function renderSenders() {
        var box = document.getElementById('routesSenders');
        if (state.senders.length === 0) {
            box.innerHTML = '<p class="text-muted small mb-0">' + VCLU.esc(t('no_senders')) + '</p>';
            return;
        }
        var html = '';
        state.senders.forEach(function(s, i) {
            html += '<div class="mb-3"><div class="fw-semibold">' + VCLU.esc(s.plugin) +
                (s.running ? '' : ' <span class="badge bg-secondary ms-1">' + VCLU.esc(t('not_running')) + '</span>') + '</div>';
            if (s['default']) html += '<div class="small text-muted mb-1">' + VCLU.esc(t('sender_default')) + '</div>';
            state.people.forEach(function(p) {
                var on = s['default'] ? p.role === 'owner' : s.people.indexOf(p.id) >= 0;
                html += '<div class="form-check form-check-inline"><input class="form-check-input" type="checkbox" data-s="' + i + '" data-id="' + VCLU.esc(p.id) + '"' + (on ? ' checked' : '') + '>' +
                    '<label class="form-check-label small">' + VCLU.esc(personName(p)) + '</label></div>';
            });
            html += '</div>';
        });
        box.innerHTML = html;
        box.querySelectorAll('input[data-s]').forEach(function(cb) {
            cb.addEventListener('change', function() {
                var s = state.senders[+cb.getAttribute('data-s')];
                if (s['default']) {
                    // the first change writes down who it reaches now
                    s.people = state.people.filter(function(p) { return p.role === 'owner'; }).map(function(p) { return p.id; });
                    s['default'] = false;
                }
                var id = cb.getAttribute('data-id');
                var at = s.people.indexOf(id);
                if (cb.checked && at < 0) s.people.push(id);
                if (!cb.checked && at >= 0) s.people.splice(at, 1);
            });
        });
    }

    function slug(name) {
        var base = name.toLowerCase().normalize('NFD').replace(/[̀-ͯ]/g, '').replace(/ł/g, 'l')
            .replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 24) || 'kontakt';
        var id = 'contact:' + base, n = 2;
        var taken = function(x) { return state.people.some(function(p) { return p.id === x; }); };
        while (taken(id)) id = 'contact:' + base + '-' + (n++);
        return id;
    }

    function addContact() {
        var name = (prompt(t('contact_name')) || '').trim();
        if (!name) return;
        state.people.push({ id: slug(name), name: name, member: false, routed: true, normal: [], high: [], addresses: {} });
        render();
    }

    function same(a, b) {
        return a.length === b.length && a.every(function(x) { return b.indexOf(x) >= 0; });
    }

    function save() {
        var push = ['push'];
        var people = state.people.filter(function(p) {
            // a member left at the default (push for both, no address) needs no entry
            return !(p.member && same(p.normal, push) && same(p.high, push) && Object.keys(p.addresses).length === 0);
        }).map(function(p) {
            var out = { id: p.id, normal: p.normal, high: p.high, addresses: p.addresses };
            if (!p.member) out.name = p.name;
            return out;
        });
        var senders = {};
        state.senders.forEach(function(s) { if (!s['default']) senders[s.plugin] = s.people; });
        api('PUT', { people: people, senders: senders }).then(function(data) {
            if (take(data)) VCLU.showToast(t('saved'), 'success');
        });
    }

    document.getElementById('btnAddContact').addEventListener('click', addContact);
    document.getElementById('btnSaveRoutes').addEventListener('click', save);
    load();
})();
