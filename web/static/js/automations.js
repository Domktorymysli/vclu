/**
 * Automations: sandboxed automations (pkg/automation), on and off, the trash, who made them.
 * The code itself is edited in the editor, under automations/.
 */
(function() {
    'use strict';

    var data = { automations: [], trash: [], paused_all: false, settings: { enabled: false, app: false } };
    var tab = 'active';
    var open = {}; // id -> details shown

    function t(key) {
        return (window.AUTOMATIONS_I18N && AUTOMATIONS_I18N[key]) || key;
    }

    function api(method, url, body) {
        var opts = { method: method, headers: {} };
        if (body !== undefined) {
            opts.headers['Content-Type'] = 'application/json';
            opts.body = JSON.stringify(body);
        }
        return fetch(url, opts).then(function(r) { return r.json(); });
    }

    function who(actor) {
        if (!actor) return '';
        if (actor === 'user:local') return t('you_local');
        if (actor.indexOf('user:') === 0) return actor.slice(5);
        if (actor.indexOf('agent:') === 0) return t('agent') + ' ' + actor.slice(6);
        return actor;
    }

    // Labels from the engine (English) in the page's language
    function label(s) {
        var m;
        if ((m = /^change(?: of|:) (.*)$/.exec(s))) return t('l_change') + ' ' + m[1];
        if ((m = /^at (.*)$/.exec(s))) return t('l_at') + ' ' + m[1];
        if ((m = /^every (.*)$/.exec(s))) return t('l_every') + ' ' + m[1];
        if ((m = /^phrase (.*)$/.exec(s))) return t('l_phrase') + ' "' + m[1] + '"';
        if (s === 'after') return t('l_after');
        return s;
    }

    function when(iso) {
        if (!iso || iso.indexOf('0001-') === 0) return '';
        return new Date(iso).toLocaleString();
    }

    var STATUS_CLASS = {
        on: 'bg-success', off: 'bg-secondary', error: 'bg-danger', no_access: 'bg-warning text-dark',
        paused: 'bg-warning text-dark', done: 'bg-info text-dark', changed: 'bg-warning text-dark'
    };

    function isActive(a) { return a.status === 'on'; }

    function load() {
        api('GET', '/api/automations').then(function(d) {
            if (d.error) { VCLU.showToast(d.error, 'danger'); return; }
            data = d;
            data.automations = d.automations || [];
            data.trash = d.trash || [];
            renderSettings();
            if (data.settings.enabled) render();
        });
    }

    // The home's switch: off, only the switch is shown
    function renderSettings() {
        var st = data.settings || {};
        document.getElementById('swEnabled').checked = !!st.enabled;
        document.getElementById('swApp').checked = !!st.app;
        document.getElementById('offHint').style.display = st.enabled ? 'none' : '';
        document.getElementById('sources').style.display = st.enabled ? '' : 'none';
        document.getElementById('automationsCard').style.display = st.enabled ? '' : 'none';
    }

    function saveSettings(body) {
        api('POST', '/api/automations/settings', body).then(function(d) {
            if (d.error) VCLU.showToast(d.error, 'danger');
            load();
        });
    }

    function render() {
        var active = data.automations.filter(isActive);
        var inactive = data.automations.filter(function(a) { return !isActive(a); });
        document.getElementById('countActive').textContent = active.length;
        document.getElementById('countInactive').textContent = inactive.length;
        document.getElementById('countTrash').textContent = data.trash.length;
        document.getElementById('pausedAll').style.display = data.paused_all ? '' : 'none';
        var p = data.paused;
        document.getElementById('pausedBy').textContent = p
            ? (p.reason ? p.reason + ' ' : '') + t('by') + ' ' + who(p.by) + ', ' + when(p.at)
            : '';
        var pause = document.getElementById('btnPauseAll');
        pause.innerHTML = data.paused_all
            ? '<i class="bi bi-play-circle"></i> ' + VCLU.esc(t('resume_all'))
            : '<i class="bi bi-pause-circle"></i> ' + VCLU.esc(t('pause_all'));

        var list = document.getElementById('automationsList');
        if (tab === 'trash') {
            list.innerHTML = data.trash.length ? data.trash.map(trashRow).join('') : empty('empty_trash');
            return;
        }
        var rows = tab === 'active' ? active : inactive;
        list.innerHTML = rows.length ? rows.map(row).join('') : empty(tab === 'active' ? 'empty_active' : 'empty_inactive');
        rows.forEach(function(a) { if (open[a.id]) loadDetails(a.id); });
    }

    function empty(key) {
        return '<p class="text-muted small mb-0">' + VCLU.esc(t(key)) + '</p>';
    }

    function row(a) {
        var title = a.text || a.id;
        var status = '<span class="badge ' + (STATUS_CLASS[a.status] || 'bg-secondary') + '">' +
            VCLU.esc(t('status_' + a.status)) + '</span>';
        var meta = [t('by') + ' ' + who(a.author) + ', ' + when(a.created)];
        if (a.updated_by && a.updated_by !== a.author) meta.push(t('updated_by') + ' ' + who(a.updated_by) + ', ' + when(a.updated));
        var runs = [];
        if (a.last_run) {
            runs.push(t('last_run') + ': ' + when(a.last_run.at) + ' (' + label(a.last_run.cause) + ')' +
                (a.last_run.error ? ' — ' + t('error') + ': ' + a.last_run.error : ''));
        } else if (a.status === 'on') {
            runs.push(t('never'));
        }
        if (a.next) runs.push(t('next_run') + ': ' + when(a.next));
        if (a.triggers && a.triggers.length) runs.push(t('waits_for') + ': ' + a.triggers.map(label).join(', '));
        if (a.ends && a.ends.runs) runs.push(t('ends_runs') + ' ' + a.ends.runs);
        if (a.ends && a.ends.at) runs.push(t('ends_at') + ' ' + new Date(a.ends.at * 1000).toLocaleString());

        var file = 'automations/' + a.id + '.lua';
        return '<div class="border rounded p-2 mb-2" data-id="' + VCLU.esc(a.id) + '">' +
            '<div class="d-flex align-items-start gap-2">' +
                '<div class="form-check form-switch mt-1">' +
                    '<input class="form-check-input" type="checkbox" data-action="toggle" ' + (a.enabled ? 'checked' : '') +
                    ' title="' + VCLU.esc(a.enabled ? t('enabled') : t('disabled')) + '">' +
                '</div>' +
                '<div class="flex-grow-1">' +
                    '<div><strong>' + VCLU.esc(title) + '</strong> ' + status +
                        (a.text ? ' <code class="small text-muted">' + VCLU.esc(a.id) + '</code>' : '') + '</div>' +
                    (a.reason ? '<div class="small text-danger">' + (a.status === 'off' ? VCLU.esc(t('not_enabled')) + ': ' : '') + VCLU.esc(a.reason) + '</div>' : '') +
                    '<div class="small text-muted">' + VCLU.esc(meta.join(' · ')) + '</div>' +
                    (runs.length ? '<div class="small text-muted">' + VCLU.esc(runs.join(' · ')) + '</div>' : '') +
                    '<div class="details mt-2" id="details-' + VCLU.esc(a.id) + '" style="' + (open[a.id] ? '' : 'display:none') + '"></div>' +
                '</div>' +
                '<div class="btn-group btn-group-sm">' +
                    '<button class="btn btn-outline-secondary" data-action="details" title="' + VCLU.esc(t('details')) + '"><i class="bi bi-list-ul"></i></button>' +
                    '<a class="btn btn-outline-secondary" href="/editor?file=' + encodeURIComponent(file) + '" title="' + VCLU.esc(t('edit')) + '"><i class="bi bi-code-slash"></i></a>' +
                    '<a class="btn btn-outline-secondary" href="/history?path=' + encodeURIComponent('automations/' + a.id) + '" title="' + VCLU.esc(t('history')) + '"><i class="bi bi-clock-history"></i></a>' +
                    '<button class="btn btn-outline-danger" data-action="delete" title="' + VCLU.esc(t('delete')) + '"><i class="bi bi-trash"></i></button>' +
                '</div>' +
            '</div>' +
        '</div>';
    }

    function trashRow(x) {
        return '<div class="border rounded p-2 mb-2 d-flex align-items-start gap-2" data-name="' + VCLU.esc(x.name) + '">' +
            '<div class="flex-grow-1">' +
                '<div><strong>' + VCLU.esc(x.text || x.id) + '</strong>' +
                    (x.text ? ' <code class="small text-muted">' + VCLU.esc(x.id) + '</code>' : '') + '</div>' +
                '<div class="small text-muted">' + VCLU.esc(t('by') + ' ' + who(x.author) + ', ' + when(x.created) +
                    ' · ' + t('deleted') + ': ' + who(x.deleted_by) + ', ' + when(x.deleted)) + '</div>' +
            '</div>' +
            '<button class="btn btn-sm btn-outline-primary" data-action="restore"><i class="bi bi-arrow-counterclockwise"></i> ' +
                VCLU.esc(t('restore')) + '</button>' +
        '</div>';
    }

    function loadDetails(id) {
        api('GET', '/api/automations/' + encodeURIComponent(id)).then(function(d) {
            var el = document.getElementById('details-' + id);
            if (!el || d.error) return;
            var runs = (d.runs || []).slice().reverse().map(function(r) {
                var effects = (r.effects || []).map(function(e) {
                    var what = e.kind === 'notify' ? '"' + e.text + '"'
                        : (e.path || '') + (e.method ? ' ' + e.method : '') + (e.value !== undefined ? ' = ' + JSON.stringify(e.value) : '');
                    return e.kind + ' ' + what + ' (' + e.result + ')';
                }).join(', ');
                return '<li>' + VCLU.esc(when(r.at) + ' · ' + label(r.cause) + ': ' + (r.error ? t('error') + ': ' + r.error : (effects || '—'))) + '</li>';
            }).join('');
            el.innerHTML = '<div class="small fw-semibold">' + VCLU.esc(t('runs')) + '</div>' +
                (runs ? '<ul class="small mb-2">' + runs + '</ul>' : '<p class="small text-muted">' + VCLU.esc(t('no_runs')) + '</p>') +
                '<div class="small fw-semibold">' + VCLU.esc(t('code')) + '</div>' +
                '<pre class="small border rounded p-2 mb-0" style="max-height:300px;overflow:auto">' + VCLU.esc(d.code) + '</pre>';
        });
    }

    document.addEventListener('DOMContentLoaded', function() {
        document.getElementById('automationTabs').addEventListener('click', function(ev) {
            var a = ev.target.closest('[data-tab]');
            if (!a) return;
            ev.preventDefault();
            tab = a.dataset.tab;
            document.querySelectorAll('#automationTabs .nav-link').forEach(function(l) {
                l.classList.toggle('active', l === a);
            });
            render();
        });

        document.getElementById('swEnabled').addEventListener('change', function(ev) {
            saveSettings({ enabled: ev.target.checked });
        });
        document.getElementById('swApp').addEventListener('change', function(ev) {
            saveSettings({ app: ev.target.checked });
        });

        document.getElementById('btnNew').addEventListener('click', function(ev) {
            ev.preventDefault();
            location.href = '/editor?folder=automations';
        });

        document.getElementById('btnPauseAll').addEventListener('click', function() {
            api('POST', '/api/automations/pause', { paused: !data.paused_all }).then(function(d) {
                if (d.error) VCLU.showToast(d.error, 'danger');
                load();
            });
        });

        document.getElementById('automationsList').addEventListener('click', function(ev) {
            var btn = ev.target.closest('[data-action]');
            if (!btn) return;
            var item = btn.closest('[data-id]');
            var id = item && item.dataset.id;
            switch (btn.dataset.action) {
            case 'toggle':
                api('POST', '/api/automations/' + encodeURIComponent(id) + '/toggle', { enabled: btn.checked }).then(function(d) {
                    if (d.error) VCLU.showToast(d.error, 'danger');
                    load();
                });
                break;
            case 'details':
                open[id] = !open[id];
                var el = document.getElementById('details-' + id);
                el.style.display = open[id] ? '' : 'none';
                if (open[id]) loadDetails(id);
                break;
            case 'delete':
                if (!confirm(t('confirm_delete'))) return;
                api('DELETE', '/api/automations/' + encodeURIComponent(id)).then(function(d) {
                    if (d.error) VCLU.showToast(d.error, 'danger');
                    load();
                });
                break;
            case 'restore':
                var name = btn.closest('[data-name]').dataset.name;
                api('POST', '/api/automations/trash/' + encodeURIComponent(name) + '/restore').then(function(d) {
                    if (d.error) VCLU.showToast(d.error, 'danger');
                    load();
                });
                break;
            }
        });

        load();
        setInterval(load, 15000);
    });
})();
