/**
 * Powiadomienia: Notify's channels, its senders and the routes between them
 * (pkg/web/notify_routes.go, decision 0006).
 */
(function() {
    'use strict';

    var I18N = {};
    try { I18N = JSON.parse(document.getElementById('nrI18n').textContent) || {}; } catch (e) { I18N = {}; }
    function t(key) {
        var s = I18N['notifyroutes.' + key] || key;
        var args = arguments;
        return s.replace(/\{(\d)\}/g, function(m, n) { return args[+n + 1] !== undefined ? args[+n + 1] : m; });
    }
    var esc = VCLU.esc;

    var view = { channels: [], senders: [] };
    var draft = {};   // sender id -> the page's route being edited, null: as in code
    var dirty = false;

    function api(method, path, body) {
        var opts = { method: method, headers: {} };
        if (body !== undefined) {
            opts.headers['Content-Type'] = 'application/json';
            opts.body = JSON.stringify(body);
        }
        return fetch(path, opts).then(function(r) { return r.json(); });
    }

    function take(data, keepDraft) {
        if (data.error) { VCLU.showToast(data.error, 'danger'); return false; }
        view = data;
        if (!keepDraft || !dirty) {
            draft = {};
            view.senders.forEach(function(s) { draft[s.id] = s.page ? s.page.slice() : null; });
            setDirty(false);
        }
        render();
        return true;
    }

    function load(keepDraft) { api('GET', '/api/notify/routes').then(function(d) { take(d, keepDraft); }); }

    function setDirty(v) {
        dirty = v;
        document.getElementById('nrUnsaved').style.display = v ? '' : 'none';
    }

    function localName(n) {
        if (n && typeof n === 'object') return n[document.documentElement.lang] || n.en || n.pl;
        return n;
    }

    // ---- channels ----

    function channelLabel(ch) {
        if (ch.id === 'push') return t('push');
        if (ch.id === 'push:admins') return t('push_admins');
        return ch.label || ch.id;
    }

    function channelIcon(ch) {
        var s = (ch.id + ' ' + (ch.label || '')).toLowerCase();
        if (ch.owner === 'builtin') return 'bi-phone';
        if (s.indexOf('telegram') >= 0) return 'bi-telegram';
        if (s.indexOf('mail') >= 0) return 'bi-envelope';
        if (s.indexOf('sms') >= 0) return 'bi-chat-dots';
        return 'bi-broadcast';
    }

    function sourceBadge(ch) {
        if (ch.owner === 'builtin') return '<span class="badge text-bg-secondary nr-src">' + esc(t('src_builtin')) + '</span>';
        if (ch.owner === 'plugin') return '<span class="badge text-bg-primary nr-src">' + esc(t('src_plugin', localName(ch.pluginName) || ch.plugin)) + '</span>';
        return '<span class="badge text-bg-info nr-src">' + esc(t('src_module', ch.module || '')).trim() + '</span>';
    }

    function when(iso) {
        var d = new Date(iso), lang = document.documentElement.lang || undefined;
        var today = new Date().toDateString() === d.toDateString();
        return today ? d.toLocaleTimeString(lang, { hour: '2-digit', minute: '2-digit' }) : d.toLocaleString(lang, { dateStyle: 'short', timeStyle: 'short' });
    }

    function channelState(ch) {
        var c = ch.counts || {};
        if (!ch.running) {
            return '<span class="nr-dot bg-secondary"></span><span class="text-muted">' + esc(t(ch.owner === 'plugin' ? 'state_stopped' : 'state_missing')) + '</span>';
        }
        if (c.lastError && (!c.lastSent || Date.parse(c.lastErrorAt) > Date.parse(c.lastSent))) {
            return '<span class="nr-dot bg-warning"></span>' + esc(t('state_error', when(c.lastErrorAt))) +
                ' <span class="text-warning">' + esc(c.lastError) + '</span>';
        }
        return '<span class="nr-dot bg-success"></span>' + esc(t('state_ok'));
    }

    function channelDay(ch) {
        var c = ch.counts;
        if (!c || (!c.sent.day && !c.failed.day)) return '<span class="text-muted">—</span>';
        var out = [];
        if (c.sent.day) out.push(esc(t('count_sent', c.sent.day)));
        if (c.failed.day) out.push(esc(t('count_failed', c.failed.day)));
        return out.join(', ');
    }

    function renderChannels() {
        var html = '';
        view.channels.forEach(function(ch) {
            // the id too: a plugin picks its label, the id says whose channel it is
            var id = ch.owner === 'builtin' || ch.label === ch.id ? '' : ' <code class="text-muted">' + esc(ch.id) + '</code>';
            html += '<tr><td><i class="bi ' + channelIcon(ch) + '"></i> ' + esc(channelLabel(ch)) + id + '</td>' +
                '<td>' + sourceBadge(ch) + '</td><td>' + channelState(ch) + '</td><td>' + channelDay(ch) + '</td>' +
                '<td class="text-end"><button class="btn btn-sm btn-outline-secondary" data-test="' + esc(ch.id) + '"' + (ch.running ? '' : ' disabled') + '>' +
                '<i class="bi bi-send"></i> ' + esc(t('test')) + '</button></td></tr>';
        });
        var box = document.getElementById('nrChannels');
        box.innerHTML = html;
        box.querySelectorAll('[data-test]').forEach(function(b) {
            b.addEventListener('click', function() { test(b.getAttribute('data-test'), b); });
        });
    }

    function test(id, btn) {
        btn.disabled = true;
        var ch = view.channels.filter(function(c) { return c.id === id; })[0];
        api('POST', '/api/notify/test', { channel: id, title: t('test_title') }).then(function(r) {
            if (r.ok) VCLU.showToast(t('test_ok', channelLabel(ch)), 'success');
            else VCLU.showToast(t('test_failed', r.error || '?'), 'danger');
            load(true);
        }).catch(function() { btn.disabled = false; });
    }

    // ---- senders and routes ----

    function senderLabel(s) {
        if (s.kind === 'general') return t('sender_general');
        if (s.id === 'system:maxOn') return t('sender_maxOn');
        if (s.kind === 'calendar') return t('sender_calendar', s.label || s.id.slice(9));
        if (s.kind === 'plugin') return localName(s.pluginName) || s.plugin;
        return s.id;
    }

    function kindBadge(s) {
        if (s.kind === 'plugin') return '<span class="badge text-bg-primary nr-src">' + esc(t('kind_plugin')) + '</span>';
        if (s.kind === 'calendar' || s.kind === 'system') return '<span class="badge text-bg-secondary nr-src">' + esc(t('kind_vclu')) + '</span>';
        return '<span class="badge text-bg-info nr-src">' + esc(t('kind_module')) + '</span>';
    }

    function defaultRoute(s) { return [{ channel: s.kind === 'plugin' ? 'push:admins' : 'push' }]; }

    // the route shown: the page's draft, the code's, or the default; and which
    function shown(s) {
        if (draft[s.id]) return { list: draft[s.id], from: 'page' };
        if (s.code) return { list: s.code, from: 'code' };
        return { list: defaultRoute(s), from: 'default' };
    }

    function cellOf(list, id) {
        for (var i = 0; i < list.length; i++) {
            if (list[i].channel === id) return list[i].high ? 'high' : 'all';
        }
        return 'off';
    }

    function cellHTML(state, dflt, si, ci) {
        var cls = 'nr-route' + (state === 'all' ? ' on' : state === 'high' ? ' high' : '') + (dflt && state !== 'off' ? ' dflt' : '');
        var inner = state === 'all' ? '<i class="bi bi-check-lg"></i>' + (dflt ? ' ' + esc(t('default')) : '') :
            state === 'high' ? '<i class="bi bi-exclamation-lg"></i> ' + esc(t('high_short')) : '—';
        var title = state === 'all' ? t('legend_all') : state === 'high' ? t('legend_high') : '—';
        return '<button type="button" class="' + cls + '" data-s="' + si + '" data-c="' + ci + '" title="' + esc(title) + '">' + inner + '</button>';
    }

    function channelHead(ch) {
        var label = channelLabel(ch);
        var at = label.indexOf(': ');
        var top = label, sub = '';
        if (at > 0) { top = label.slice(0, at); sub = label.slice(at + 2); }
        else if (label.indexOf(' ') > 0) { top = label.slice(0, label.indexOf(' ')); sub = label.slice(label.indexOf(' ') + 1); }
        return '<th class="nr-ch">' + esc(top) + (sub ? '<small>' + esc(sub) + '</small>' : '') + '</th>';
    }

    function muteUntil(s) {
        if (!s.mutedUntil) return '';
        if (s.mutedUntil === 'forever') return t('muted_forever');
        if (Date.parse(s.mutedUntil) <= Date.now()) return '';
        return t('muted_until', when(s.mutedUntil));
    }

    function senderNote(s, si) {
        var sh = shown(s);
        var out;
        if (sh.from === 'page') {
            out = '<span class="small text-warning">' + esc(t('changed')) + '</span> <a href="#" class="small" data-reset="' + si + '">' + esc(t('as_code')) + '</a>';
        } else if (sh.from === 'code') {
            out = '<span class="small text-muted" title="Notify.route(' + esc(JSON.stringify(s.id)) + ', …)">' + esc(t('from_code')) + '</span>';
        } else {
            out = '';
        }
        var m = muteUntil(s);
        if (m) out += (out ? '<br>' : '') + '<span class="small text-muted"><i class="bi bi-bell-slash"></i> ' + esc(m) + '</span>';
        if (s.kind === 'plugin' && !s.running) out += (out ? '<br>' : '') + '<span class="small text-muted">' + esc(t('sender_stopped')) + '</span>';
        return out;
    }

    function muteHTML(s) {
        if (muteUntil(s)) {
            return '<button class="btn btn-sm btn-warning" data-unmute="' + esc(s.id) + '" title="' + esc(t('unmute')) + '"><i class="bi bi-bell"></i></button>';
        }
        return '<div class="dropdown d-inline-block"><button class="btn btn-sm btn-outline-secondary" type="button" data-bs-toggle="dropdown" title="' + esc(t('mute')) + '">' +
            '<i class="bi bi-bell-slash"></i></button><ul class="dropdown-menu dropdown-menu-end">' +
            ['1h', '8h', '24h', 'forever'].map(function(f) {
                return '<li><a class="dropdown-item" href="#" data-mute="' + esc(s.id) + '" data-for="' + f + '">' + esc(t('mute_' + f)) + '</a></li>';
            }).join('') + '</ul></div>';
    }

    // sent in 24 h, and how many the route had no channel for
    function senderDay(s) {
        var c = s.counts || {};
        var out = String((c.sent && c.sent.day) || 0);
        var dropped = c.dropped && c.dropped.day;
        if (dropped) out += ' <span class="small text-muted" title="' + esc(t('dropped_title')) + '">' + esc(t('count_dropped', dropped)) + '</span>';
        return out;
    }

    function renderRoutes() {
        var html = '<thead><tr><th>' + esc(t('col_sender')) + '</th>';
        view.channels.forEach(function(ch) { html += channelHead(ch); });
        var since = view.countersSince ? ' title="' + esc(t('counters_note', when(view.countersSince))) + '"' : '';
        html += '<th class="text-end"' + since + '>24 h</th><th></th></tr></thead><tbody>';
        view.senders.forEach(function(s, si) {
            var sh = shown(s);
            html += '<tr' + (muteUntil(s) ? ' class="nr-muted"' : '') + '><td><strong>' + esc(senderLabel(s)) + '</strong> ' + kindBadge(s) + (function(n) { return n ? '<br>' + n : ''; })(senderNote(s, si)) + '</td>';
            view.channels.forEach(function(ch, ci) {
                html += '<td class="nr-cell">' + cellHTML(cellOf(sh.list, ch.id), sh.from === 'default', si, ci) + '</td>';
            });
            html += '<td class="text-end">' + senderDay(s) + '</td><td class="text-end">' + muteHTML(s) + '</td></tr>';
        });
        var table = document.getElementById('nrRoutes');
        table.innerHTML = html + '</tbody>';
        table.querySelectorAll('button[data-s]').forEach(function(b) {
            b.addEventListener('click', function() { cycle(+b.getAttribute('data-s'), +b.getAttribute('data-c')); });
        });
        table.querySelectorAll('[data-reset]').forEach(function(a) {
            a.addEventListener('click', function(ev) {
                ev.preventDefault();
                draft[view.senders[+a.getAttribute('data-reset')].id] = null;
                setDirty(true);
                renderRoutes();
            });
        });
        table.querySelectorAll('[data-mute]').forEach(function(a) {
            a.addEventListener('click', function(ev) {
                ev.preventDefault();
                mute('POST', { sender: a.getAttribute('data-mute'), 'for': a.getAttribute('data-for') });
            });
        });
        table.querySelectorAll('[data-unmute]').forEach(function(b) {
            b.addEventListener('click', function() { mute('DELETE', { sender: b.getAttribute('data-unmute') }); });
        });
    }

    function sameRoute(a, b) {
        return a.length === b.length && a.every(function(r) { return cellOf(b, r.channel) === (r.high ? 'high' : 'all'); });
    }

    // off -> all -> high only -> off; the first change copies the route shown into the page's
    function cycle(si, ci) {
        var s = view.senders[si], id = view.channels[ci].id;
        var list = shown(s).list.map(function(r) { return { channel: r.channel, high: !!r.high }; });
        var state = cellOf(list, id);
        list = list.filter(function(r) { return r.channel !== id; });
        if (state === 'off') list.push({ channel: id });
        else if (state === 'all') list.push({ channel: id, high: true });
        list = list.map(function(r) { return r.high ? r : { channel: r.channel }; });
        // the same as the code's or the default: no route of the page's
        draft[s.id] = sameRoute(list, s.code || defaultRoute(s)) ? null : list;
        setDirty(true);
        renderRoutes();
    }

    // a mute applies at once; unsaved routes stay on the page
    function mute(method, body) {
        api(method, '/api/notify/mute', body).then(function(d) { take(d, true); });
    }

    function render() {
        renderChannels();
        renderRoutes();
    }

    function save() {
        var senders = {};
        Object.keys(draft).forEach(function(id) { if (draft[id]) senders[id] = draft[id]; });
        api('PUT', '/api/notify/routes', { senders: senders }).then(function(d) {
            dirty = false;
            if (take(d, false)) VCLU.showToast(t('saved'), 'success');
        });
    }

    document.getElementById('nrSave').addEventListener('click', save);
    load(false);
    setInterval(function() { // counters and mutes, not while a menu is open
        if (!document.querySelector('#nrRoutes .dropdown-menu.show')) load(true);
    }, 60000);
})();
