// The Matter page's bridge tab: save the bridge, open the pairing window, remove an ecosystem. The
// page is rendered by the server; after a change it reloads. The objects' table is access.js.
(function () {
    // the open tab stays in the address (?tab=), so a reload and the language links keep it
    document.querySelectorAll('.nav-segmented [data-bs-toggle="tab"]').forEach(function (tab) {
        tab.addEventListener('shown.bs.tab', function () {
            var id = tab.id.replace('tab-', '');
            var url = new URL(window.location);
            url.searchParams.set('tab', id);
            history.replaceState(null, '', url);
            document.querySelectorAll('.dropdown-item[href^="?tab="]').forEach(function (a) {
                a.setAttribute('href', a.getAttribute('href').replace(/tab=[a-z]+/, 'tab=' + id));
            });
        });
    });

    var t = {};
    try { t = JSON.parse(document.getElementById('matterI18n').textContent) || {}; } catch (e) { /* defaults */ }
    function tr(k) { return t['matter.' + k] || k; }

    function post(url, body) {
        return fetch(url, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: body ? JSON.stringify(body) : undefined
        }).then(function (r) {
            return r.json().catch(function () { return {}; }).then(function (j) {
                if (!r.ok) throw new Error(j.error || r.statusText);
                return j;
            });
        });
    }
    function fail(e) { VCLU.showToast(tr('error') + ': ' + e.message, 'danger'); }
    function busy(btn, on) { if (btn) btn.disabled = on; }

    var save = document.getElementById('matterSave');
    if (save) save.addEventListener('click', function () {
        busy(save, true);
        post('/api/matter/save', {
            enabled: document.getElementById('matterEnabled').checked,
            name: document.getElementById('matterName').value,
            port: parseInt(document.getElementById('matterPort').value, 10) || 0
        }).then(function () { VCLU.showToast(tr('saved'), 'success'); location.reload(); })
            .catch(fail).finally(function () { busy(save, false); });
    });

    var win = document.getElementById('matterWindow');
    if (win) win.addEventListener('click', function () {
        busy(win, true);
        post('/api/matter/window').then(function () { location.reload(); })
            .catch(fail).finally(function () { busy(win, false); });
    });

    document.querySelectorAll('.matter-remove').forEach(function (btn) {
        btn.addEventListener('click', function () {
            if (!confirm(tr('remove_confirm'))) return;
            busy(btn, true);
            post('/api/matter/fabrics/' + encodeURIComponent(btn.dataset.index) + '/remove')
                .then(function () { location.reload(); })
                .catch(fail).finally(function () { busy(btn, false); });
        });
    });

    // the window's countdown
    var badge = document.getElementById('windowBadge'), left = document.getElementById('windowLeft');
    var ends = badge ? parseInt(badge.dataset.ends, 10) : 0;
    if (left && ends > 0) {
        var tick = function () {
            var s = Math.max(0, Math.round((ends - Date.now()) / 1000));
            left.textContent = ', ' + tr('window_left') + ' ' + Math.floor(s / 60) + ':' + ('0' + (s % 60)).slice(-2);
            if (s === 0) { clearInterval(timer); location.reload(); }
        };
        var timer = setInterval(tick, 1000);
        tick();
    }
})();
