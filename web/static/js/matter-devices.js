// The Matter page's devices tab: pair a device, list, rename and remove the devices vclu controls.
// Every text from a device or a person goes in as textContent, never as markup.
(function () {
    var script = document.currentScript;
    var session = !!(script && script.dataset.session);
    var t = {};
    try { t = JSON.parse(document.getElementById('mtdI18n').textContent) || {}; } catch (e) { /* defaults */ }
    function tr(k) { return t['matter_devices.' + k] || k; }

    var API = '/api/matter/controller';
    var codes = ['timeout', 'attestation_failed', 'already_commissioned', 'fabric_full', 'unreachable',
        'invalid_payload', 'busy', 'rate_limited', 'failed', 'not_admin'];

    function $(id) { return document.getElementById(id); }
    function show(el, on) { if (el) el.classList.toggle('d-none', !on); }
    function el(tag, cls, text) {
        var e = document.createElement(tag);
        if (cls) e.className = cls;
        if (text !== undefined && text !== null) e.textContent = String(text);
        return e;
    }
    function icon(name) { return el('i', 'bi ' + name); }
    function send(method, url, body) {
        return VCLU.fetchJSON(url, {
            method: method,
            headers: { 'Content-Type': 'application/json' },
            body: body ? JSON.stringify(body) : undefined
        });
    }
    function codeOf(err) { return (err && err.body && err.body.code) || 'failed'; }
    function errText(code) { return tr('err_' + (codes.indexOf(code) >= 0 ? code : 'failed')); }
    function adviceText(code) { return tr('advice_' + (codes.indexOf(code) >= 0 ? code : 'failed')); }

    // ---- values ----

    var units = { power: ' W', energy: ' kWh', temperature: ' °C', humidity: ' %', illuminance: ' lx' };
    var digits = { power: 1, energy: 3, temperature: 1, humidity: 0, illuminance: 0 };

    function fmtValue(f, v) {
        if (v === null || v === undefined) return null;
        switch (f.kind) {
            case 'switch': case 'light': return v ? tr('on') : tr('off');
            case 'dimmer': return v ? Math.round(v * 100) + ' %' : tr('off');
            case 'contact': return v ? tr('open') : tr('closed');
            case 'motion': return v ? tr('motion') : tr('no_motion');
        }
        var n = Number(v);
        if (!isFinite(n)) return null;
        var d = digits[f.kind];
        return (d === undefined ? String(n) : n.toFixed(d)) + (units[f.kind] || '');
    }

    function valueText(d) {
        var parts = [];
        (d.functions || []).forEach(function (f) {
            var s = fmtValue(f, d.values ? d.values[f.key] : null);
            if (s !== null) parts.push(s);
        });
        return parts.length ? parts.join(' · ') : '—';
    }

    // ---- the list ----

    var devices = [];
    try { devices = JSON.parse($('mtdData').textContent) || []; } catch (e) { devices = []; }

    function badge(online) {
        return el('span', 'badge ' + (online ? 'bg-success' : 'bg-secondary'), tr(online ? 'online' : 'offline'));
    }

    function row(d) {
        var tr0 = document.createElement('tr');
        tr0.dataset.id = d.id;
        var name = el('td', 'mtd-name');
        name.appendChild(el('strong', '', d.name));
        if (/^http:\/\/[0-9a-f.:\[\]]+\/$/i.test(d.webUrl || '')) {
            var a = el('a', 'text-muted ms-1');
            a.href = d.webUrl;
            a.target = '_blank';
            a.rel = 'noopener noreferrer';
            a.title = tr('web_page');
            a.appendChild(icon('bi-box-arrow-up-right'));
            name.appendChild(a);
        }
        name.appendChild(document.createElement('br'));
        name.appendChild(el('small', 'text-muted font-monospace', 'matter.' + d.id));
        tr0.appendChild(name);
        tr0.appendChild(el('td', '', d.area || ''));
        tr0.appendChild(el('td', '', d.vendorName || ''));
        tr0.appendChild(el('td', '', d.productName || ''));
        var st = el('td');
        st.appendChild(badge(d.online));
        tr0.appendChild(st);
        tr0.appendChild(el('td', '', d.fabrics ? d.fabrics : '—'));
        tr0.appendChild(el('td', 'mtd-value', valueText(d)));
        var act = el('td', 'text-end text-nowrap');
        var code = el('button', 'btn btn-sm btn-outline-secondary me-1');
        code.type = 'button';
        code.title = tr('lua_code');
        code.appendChild(icon('bi-code-slash'));
        code.addEventListener('click', function () { showCode(d); });
        act.appendChild(code);
        if (session) {
            var edit = el('button', 'btn btn-sm btn-outline-secondary me-1');
            edit.type = 'button';
            edit.title = tr('edit');
            edit.appendChild(icon('bi-pencil'));
            edit.addEventListener('click', function () { openEdit(d.id); });
            var rm = el('button', 'btn btn-sm btn-outline-danger');
            rm.type = 'button';
            rm.title = tr('remove');
            rm.appendChild(icon('bi-trash'));
            rm.addEventListener('click', function () { remove(d.id, rm); });
            act.appendChild(edit);
            act.appendChild(rm);
        }
        tr0.appendChild(act);
        return tr0;
    }

    function render() {
        var body = $('mtdBody');
        if (!body) return;
        body.replaceChildren.apply(body, devices.map(row));
        show($('mtdEmpty'), devices.length === 0);
        show($('mtdTable'), devices.length > 0);
        var online = devices.filter(function (d) { return d.online; }).length;
        if ($('mtdStatDevices')) $('mtdStatDevices').textContent = String(devices.length);
        if ($('mtdStatOnline')) $('mtdStatOnline').textContent = String(online);
    }

    // ---- Lua code ----

    var codeModal = null;
    function showCode(d) {
        fetch('/matter/devices/' + encodeURIComponent(d.id) + '/lua').then(function (r) {
            if (!r.ok) throw new Error(r.statusText);
            return r.text();
        }).then(function (text) {
            $('mtdCodeTitle').textContent = d.name;
            $('mtdCode').textContent = text;
            codeModal = codeModal || new bootstrap.Modal($('mtdCodeModal'));
            codeModal.show();
        }).catch(function (err) { VCLU.showToast(err.message, 'danger'); });
    }
    if ($('mtdCodeCopy')) $('mtdCodeCopy').addEventListener('click', function () {
        var text = $('mtdCode').textContent;
        var done = function () { VCLU.showToast(tr('copied'), 'success'); };
        if (navigator.clipboard && window.isSecureContext) {
            navigator.clipboard.writeText(text).then(done);
            return;
        }
        // the panel over plain http on the LAN has no clipboard API
        var ta = document.createElement('textarea');
        ta.value = text;
        document.body.appendChild(ta);
        ta.select();
        try { document.execCommand('copy'); done(); } catch (e) { /* the code stays selectable */ }
        ta.remove();
    });

    function byId(id) {
        for (var i = 0; i < devices.length; i++) if (devices[i].id === id) return devices[i];
        return null;
    }

    function refresh() {
        return VCLU.fetchJSON(API + '/devices').then(function (list) {
            devices = Array.isArray(list) ? list : [];
            render();
        }).catch(function () { /* keep the last list */ });
    }

    function shown() {
        var pane = $('pane-devices');
        return document.visibilityState === 'visible' && (!pane || pane.classList.contains('active'));
    }

    render();
    if ($('mtdRefresh')) $('mtdRefresh').addEventListener('click', refresh);
    setInterval(function () { if (shown()) refresh(); }, 10000);
    document.addEventListener('visibilitychange', function () { if (shown()) refresh(); });
    if ($('tab-devices')) $('tab-devices').addEventListener('shown.bs.tab', refresh);

    if (!session) return;

    // ---- areas ----

    VCLU.fetchJSON(API + '/areas').then(function (areas) {
        var list = $('mtdAreas');
        if (!list || !Array.isArray(areas)) return;
        list.replaceChildren.apply(list, areas.map(function (a) {
            var o = document.createElement('option');
            o.value = String(a);
            return o;
        }));
    }).catch(function () { /* free text only */ });

    // ---- pairing ----

    var form = $('mtdAddForm'), payload = $('mtdPayload'), pairBtn = $('mtdPair');
    var progress = $('mtdProgress'), success = $('mtdSuccess'), failure = $('mtdFailure');
    var poll = null;

    function finish() {
        if (poll) clearInterval(poll);
        poll = null;
        show(progress, false);
        if (pairBtn) pairBtn.disabled = false;
    }
    function failed(code) {
        finish();
        failure.querySelector('[data-mtd="error"]').textContent = errText(code);
        failure.querySelector('[data-mtd="advice"]').textContent = adviceText(code);
        show(failure, true);
    }
    function paired(job) {
        finish();
        success.querySelector('[data-mtd="device"]').textContent = (job.device && job.device.name) || '';
        show(success, true);
        refresh();
    }

    function follow(id) {
        var started = Date.now();
        poll = setInterval(function () {
            if (Date.now() - started > 5 * 60 * 1000) { failed('timeout'); return; }
            VCLU.fetchJSON(API + '/commission/' + encodeURIComponent(id)).then(function (job) {
                if (!poll) return;
                if (job.status === 'commissioned') paired(job);
                else if (job.status === 'failed') failed(job.error || 'failed');
            }).catch(function (err) {
                if (poll && err.status && err.status !== 503) failed(codeOf(err));
            });
        }, 1500);
    }

    if (form) form.addEventListener('submit', function (ev) {
        ev.preventDefault();
        if (poll) return;
        var code = payload.value.trim();
        payload.value = ''; // the code never stays on the page
        show(success, false);
        show(failure, false);
        if (!code) { failed('invalid_payload'); return; }
        pairBtn.disabled = true;
        show(progress, true);
        send('POST', API + '/commission', {
            payload: code, name: $('mtdName').value.trim(), area: $('mtdArea').value.trim()
        }).then(function (job) {
            code = '';
            $('mtdName').value = '';
            follow(job.id);
        }).catch(function (err) {
            code = '';
            failed(codeOf(err));
        });
    });

    // ---- rename ----

    var modalEl = $('mtdEditModal'), modal = null, editing = null;
    function openEdit(id) {
        var d = byId(id);
        if (!d || !modalEl) return;
        editing = id;
        $('mtdEditPath').textContent = 'matter.' + d.id;
        $('mtdEditName').value = d.name || '';
        $('mtdEditArea').value = d.area || '';
        modal = modal || new bootstrap.Modal(modalEl);
        modal.show();
    }
    if ($('mtdEditForm')) $('mtdEditForm').addEventListener('submit', function (ev) {
        ev.preventDefault();
        var name = $('mtdEditName').value.trim();
        if (!editing || !name) return;
        var btn = $('mtdEditSave');
        btn.disabled = true;
        send('PATCH', API + '/devices/' + encodeURIComponent(editing), { name: name, area: $('mtdEditArea').value.trim() })
            .then(function () { modal.hide(); VCLU.showToast(tr('saved'), 'success'); return refresh(); })
            .catch(function (err) { VCLU.showToast(errText(codeOf(err)), 'danger'); })
            .finally(function () { btn.disabled = false; });
    });

    // ---- remove ----

    function remove(id, btn) {
        var d = byId(id);
        if (!d || !confirm(tr('remove_confirm').split('%s').join(d.name))) return;
        btn.disabled = true;
        var url = API + '/devices/' + encodeURIComponent(id);
        send('DELETE', url).catch(function (err) {
            if (codeOf(err) !== 'unreachable') throw err;
            if (!confirm(tr('remove_force_confirm').split('%s').join(d.name))) return null;
            return send('DELETE', url + '?force=1');
        }).then(function (res) {
            if (res) VCLU.showToast(tr('removed'), 'success');
            return refresh();
        }).catch(function (err) {
            VCLU.showToast(errText(codeOf(err)), 'danger');
        }).finally(function () { btn.disabled = false; });
    }
})();
