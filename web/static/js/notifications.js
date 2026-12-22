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

    var state = { people: [], channels: [], senders: [], topics: [], membersKnown: false };

    function api(method, body, path) {
        var opts = { method: method, headers: {} };
        if (body !== undefined) {
            opts.headers['Content-Type'] = 'application/json';
            opts.body = JSON.stringify(body);
        }
        return fetch(path || '/api/notify/routes', opts).then(function(r) { return r.json(); });
    }

    function take(data) {
        if (data.error) { VCLU.showToast(data.error, 'danger'); return false; }
        state = data;
        state.people.forEach(function(p) {
            p.normal = p.normal || [];
            p.high = p.high || [];
            p.addresses = p.addresses || {};
            p.topicsOff = p.topicsOff || [];
        });
        state.topics = state.topics || [];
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
        renderTopics();
        renderSenders();
    }

    function topicLabel(tp) {
        if (tp.kind === 'general') return t('topic_general');
        if (tp.id === 'system:maxOn') return t('topic_maxOn');
        if (tp.kind === 'calendar') return t('topic_calendar', tp.label || tp.id.slice(9));
        if (tp.kind === 'plugin') {
            var n = tp.pluginName;
            if (n && typeof n === 'object') n = n[document.documentElement.lang] || n.en || n.pl;
            return n || tp.plugin;
        }
        return tp.label || tp.id;
    }

    function topicsOfPerson(p, i) {
        if (state.topics.length === 0) return '';
        var html = '<div class="small mt-2"><span class="text-muted me-2">' + VCLU.esc(t('person_topics')) + '</span>';
        state.topics.forEach(function(tp) {
            html += '<div class="form-check form-check-inline"><input class="form-check-input" type="checkbox" data-tp="' + i + '" data-topic="' + VCLU.esc(tp.id) + '"' +
                (p.topicsOff.indexOf(tp.id) < 0 ? ' checked' : '') + '><label class="form-check-label">' + VCLU.esc(topicLabel(tp)) + '</label></div>';
        });
        return html + '<div class="text-muted">' + VCLU.esc(t('person_topics_high')) + '</div></div>';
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
            html += '</tbody></table></div>' + topicsOfPerson(p, i) + '</div>';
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
        box.querySelectorAll('input[data-topic]').forEach(function(cb) {
            cb.addEventListener('change', function() {
                var p = state.people[+cb.getAttribute('data-tp')];
                var id = cb.getAttribute('data-topic');
                var at = p.topicsOff.indexOf(id);
                if (!cb.checked && at < 0) p.topicsOff.push(id);
                if (cb.checked && at >= 0) p.topicsOff.splice(at, 1);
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

    function dayWeek(c) {
        return c && (c.day || c.week) ? c.day + ' / ' + c.week : '<span class="text-muted">0</span>';
    }

    function channelName(id) {
        if (id === 'push') return t('push');
        var ch = state.channels.filter(function(c) { return c.id === id; })[0];
        return ch ? channelLabel(ch) : id;
    }

    function timeLeft(until) {
        if (until === 'forever') return t('muted_forever');
        var min = Math.max(1, Math.ceil((Date.parse(until) - Date.now()) / 60000));
        if (min < 60) return t('muted_left_min', min);
        return t('muted_left_h', Math.floor(min / 60), min % 60);
    }

    function renderTopics() {
        var box = document.getElementById('routesTopics');
        var html = '<div class="table-responsive"><table class="table table-sm align-middle mb-0"><thead><tr>' +
            '<th>' + VCLU.esc(t('topic')) + '</th><th class="text-end">' + VCLU.esc(t('sent')) + '</th>' +
            '<th>' + VCLU.esc(t('last')) + '</th><th>' + VCLU.esc(t('failed')) + '</th>' +
            '<th class="text-end">' + VCLU.esc(t('limited')) + '</th><th class="text-end">' + VCLU.esc(t('muted')) + '</th><th></th></tr></thead><tbody>';
        state.topics.forEach(function(tp) {
            var c = tp.counts || {};
            var failed = Object.keys(c.failed || {}).sort().map(function(ch) {
                return VCLU.esc(channelName(ch)) + ' ' + dayWeek(c.failed[ch]);
            }).join('<br>');
            var mute;
            // a mute that ended since the page loaded shows as none
            if (tp.mutedUntil && (tp.mutedUntil === 'forever' || Date.parse(tp.mutedUntil) > Date.now())) {
                mute = '<span class="badge bg-warning text-dark me-1"><i class="bi bi-bell-slash"></i> ' + VCLU.esc(timeLeft(tp.mutedUntil)) + '</span>' +
                    '<button class="btn btn-sm btn-outline-secondary" data-unmute="' + VCLU.esc(tp.id) + '">' + VCLU.esc(t('unmute')) + '</button>';
            } else {
                mute = '<div class="dropdown d-inline-block"><button class="btn btn-sm btn-outline-secondary dropdown-toggle" type="button" data-bs-toggle="dropdown">' +
                    '<i class="bi bi-bell-slash"></i> ' + VCLU.esc(t('mute')) + '</button><ul class="dropdown-menu dropdown-menu-end">' +
                    ['1h', '8h', '24h', 'forever'].map(function(f) {
                        return '<li><a class="dropdown-item" href="#" data-mute="' + VCLU.esc(tp.id) + '" data-for="' + f + '">' + VCLU.esc(t('mute_' + f)) + '</a></li>';
                    }).join('') + '</ul></div>';
            }
            html += '<tr><td>' + VCLU.esc(topicLabel(tp)) + (tp.kind === 'plugin' ? ' <span class="text-muted small">' + VCLU.esc(t('kind_plugin')) + '</span>' : '') + '</td>' +
                '<td class="text-end text-nowrap">' + dayWeek(c.sent) + '</td>' +
                '<td class="small text-nowrap">' + (c.last ? VCLU.esc(new Date(c.last).toLocaleString()) : '<span class="text-muted">—</span>') + '</td>' +
                '<td class="small">' + (failed || '<span class="text-muted">0</span>') + '</td>' +
                '<td class="text-end text-nowrap">' + dayWeek(c.limited) + '</td><td class="text-end text-nowrap">' + dayWeek(c.muted) + '</td>' +
                '<td class="text-end text-nowrap">' + mute + '</td></tr>';
        });
        box.innerHTML = html + '</tbody></table></div>';
        document.getElementById('routesCountersNote').textContent = t('counters_note',
            state.countersSince ? new Date(state.countersSince).toLocaleString() : '—');
        box.querySelectorAll('[data-mute]').forEach(function(a) {
            a.addEventListener('click', function(ev) {
                ev.preventDefault();
                topicMute('POST', { topic: a.getAttribute('data-mute'), 'for': a.getAttribute('data-for') });
            });
        });
        box.querySelectorAll('[data-unmute]').forEach(function(b) {
            b.addEventListener('click', function() { topicMute('DELETE', { topic: b.getAttribute('data-unmute') }); });
        });
    }

    // a mute applies at once; the people's unsaved changes stay on the page
    function topicMute(method, body) {
        api(method, body, '/api/notify/mute').then(function(data) {
            if (data.error) { VCLU.showToast(data.error, 'danger'); return; }
            state.topics = data.topics || [];
            state.countersSince = data.countersSince;
            renderTopics();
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
            return !(p.member && same(p.normal, push) && same(p.high, push) && Object.keys(p.addresses).length === 0 &&
                p.topicsOff.length === 0);
        }).map(function(p) {
            var out = { id: p.id, normal: p.normal, high: p.high, addresses: p.addresses };
            if (p.topicsOff.length) out.topicsOff = p.topicsOff;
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
    setInterval(function() { // the time left of mutes, not while a menu is open
        if (state.topics.length && !document.querySelector('#routesTopics .dropdown-menu.show')) renderTopics();
    }, 60000);
})();
