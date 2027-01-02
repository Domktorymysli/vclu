/**
 * Dashboard renderer - fetches definition, renders widgets, takes values pushed over a WebSocket
 * (polling them while it is not open), handles actions.
 * Vanilla JS, no dependencies beyond Bootstrap CSS.
 */
(function() {
    'use strict';

    var appEl = document.getElementById('dashboardApp');
    var contentEl = document.getElementById('dashboardContent');
    var overlayEl = document.getElementById('dashboardOverlay');
    var dashId = appEl.dataset.id;
    var pollInterval = 2000;
    var definition = null;
    var widgetEls = {}; // widgetId -> DOM element
    var roomLayers = {}; // room tile id -> its overlay
    var openRoomState = null; // {id, layer, tile, pushed} while a room is open
    var roomBackPending = false; // history.back() sent, its popstate not seen yet
    var roomRoot = document.createElement('div');
    roomRoot.id = 'dashboardRooms';
    document.body.appendChild(roomRoot);
    var sectionCoverEls = {}; // section index -> its header's cover counts
    var layoutEls = {}; // "_section_N" and "_section_N/_group_M" -> section and group label elements
    var hiddenNow = {}; // keys visible() hides: widget ids, sections, group labels
    var actionGrace = {}; // widgetId -> timestamp (ignore polls until this time)
    var actionSeq = {};   // widgetId -> the latest action's number: only its answer counts
    var chartInstances = {}; // widgetId -> Chart.js instance
    var chartTimers = {};   // widgetId -> per-chart refresh timer
    // ?v= of this script, for the scripts it loads later (scene.js)
    var assetVersion = (/\?v=[^&#]*/.exec((document.currentScript || {}).src || '') || [''])[0];

    // Texts in the viewer's language: the "dashboard" section of web/locales, put in by the server
    var T = (function() {
        try { return JSON.parse(document.getElementById('dashTexts').textContent) || {}; } catch (e) { return {}; }
    })();
    var lang = document.documentElement.lang;
    var locale = T.locale || lang || undefined; // dates, times and numbers (Intl); '' would throw
    var decimalSep = (1.5).toLocaleString(locale).charAt(1);

    // A tile without its own icon gets one by type
    var typeIcons = {
        button: 'play-fill', toggle: 'power', slider: 'sliders', status: 'info-circle', link: 'link-45deg',
        chart: 'graph-up', select: 'list-ul', image: 'image', cover: 'arrows-expand', covers: 'window', dimmer: 'lightbulb',
        color: 'palette', calendar: 'calendar3', schedule: 'calendar-week', player: 'music-note-beamed', forecast: 'cloud-sun',
        room: 'door-open', thermostat: 'thermometer-half', table: 'table', gauge: 'speedometer2', gate: 'door-closed', bars: 'bar-chart', colorTemp: 'lightbulb', energy: 'lightning-charge',
        latency: 'speedometer2', input: 'input-cursor-text', list: 'list-check', scene: 'easel', frame: 'window',
        event_scheduler: 'clock'
    };

    // 23.9 -> "23,9" in Polish; with decimals rounded to them (21 -> "21,0"); text as it is
    function fmtNum(v, decimals) {
        if (typeof v !== 'number') return String(v);
        var s = decimals != null ? v.toFixed(decimals) : String(v);
        if (Number(s) === 0) s = s.replace('-', ''); // -0.04 -> "0,0", not "-0,0"
        return s.replace('.', decimalSep);
    }
    function withUnit(v, unit, decimals) {
        return fmtNum(v, decimals) + (unit ? ' ' + unit : '');
    }
    // unit "B" or "B/h": bytes in KB, MB, GB or TB by the largest value (1024s, as the panel counts)
    function byteUnit(unit, maxAbs) {
        var m = /^B(\/.+)?$/.exec(unit || '');
        if (!m) return { div: 1, unit: unit };
        var names = ['B', 'KB', 'MB', 'GB', 'TB'], i = 0;
        while (i < names.length - 1 && maxAbs >= Math.pow(1024, i + 1)) i++;
        return { div: Math.pow(1024, i), unit: names[i] + (m[1] || '') };
    }

    // ---- Time-of-day period tracking ----
    var currentPeriod = null;
    var periodCheckTimer = null;

    function calcPeriod() {
        var h = new Date().getHours();
        if (h >= 6 && h < 12) return 'morning';
        if (h >= 12 && h < 17) return 'afternoon';
        if (h >= 17 && h < 22) return 'evening';
        return 'night';
    }

    function applyPeriod(period) {
        if (period === currentPeriod) return;
        currentPeriod = period;
        document.body.setAttribute('data-period', period);
    }

    function startPeriodCheck() {
        if (periodCheckTimer) return;
        periodCheckTimer = setInterval(function() {
            var p = calcPeriod();
            if (p !== currentPeriod) {
                // Period changed — reload definition from server (widgets may differ)
                applyPeriod(p);
                reloadDefinition();
            }
        }, 60000); // check every minute
    }

    var defaultRefreshByRange = {
        '30m': 30000, '2h': 60000, '24h': 300000, '7d': 900000
    };
    function chartRefreshMs(w) {
        if (w.refresh) return w.refresh * 1000;
        var r = chartRange(w);
        return defaultRefreshByRange[r] || (rangeSecs(r) >= 30 * 86400 ? 900000 : 60000);
    }

    // The range a chart draws: the viewer's pick of w.ranges (kept per device), else w.range
    function chartRange(w) { return w._range || w.range || '2h'; }

    // "7d", "24h", "1h30m" -> seconds, as Dashboard.lua reads them
    function rangeSecs(r) {
        var d = /^(\d+)d$/.exec(r || '');
        if (d) return Number(d[1]) * 86400;
        var t = 0, re = /(\d+)([hms])/g, m;
        while ((m = re.exec(r || ''))) t += Number(m[1]) * ({ h: 3600, m: 60, s: 1 })[m[2]];
        return t || 7200;
    }

    // "rok" for 365d, "kwartał" for 90d...; other ranges as written
    function rangeName(r) {
        var d = rangeSecs(r) / 86400;
        if (d === 1) return T.rangeDay;
        if (d === 7) return T.rangeWeek;
        if (d >= 28 && d <= 31) return T.rangeMonth;
        if (d >= 89 && d <= 92) return T.rangeQuarter;
        if (d >= 365 && d <= 366) return T.rangeYear;
        return r;
    }

    // Color mapping for named colors
    var colorMap = {
        accent:  'var(--dash-accent)',
        success: '#198754',
        warning: '#ffc107',
        danger:  '#dc3545',
        info:    '#0dcaf0',
        primary: '#0d6efd',
    };

    function resolveColor(c) {
        if (!c) return null;
        return colorMap[c] || c;
    }

    // Apply a polled colour; a falsy one drops it
    function applyColor(el, c) {
        var color = resolveColor(c);
        if (color) {
            el.style.setProperty('--widget-color', color);
        } else {
            el.style.removeProperty('--widget-color');
        }
    }

    // danger and warning make a status an alarm
    function isAlarm(c) {
        return c === 'danger' || c === 'warning';
    }

    // 1 otwarta, 2-4 otwarte, 5 otwartych (12-14 too); English has one form
    function plural(n, forms) {
        var f = n === 1 ? 0 : (n % 10 >= 2 && n % 10 <= 4 && (n % 100 < 12 || n % 100 > 14)) ? 1 : 2;
        return n + ' ' + forms[f];
    }

    // "3 otwarte · 1 w ruchu", "wszystkie zamknięte": counts of a cover group or a section
    // (null without covers; "brak odczytu" when none has a reading)
    function coverCountsText(c) {
        var open = c.open || 0, moving = c.moving || 0, closed = c.closed || 0, unknown = c.unknown || 0;
        var n = open + moving + closed + unknown;
        if (n === 0) return null;
        if (unknown === n) return T.unknown;
        if (n === open) return n > 1 ? T.allOpen : T.open;
        if (n === closed) return n > 1 ? T.allClosed : T.closed;
        var parts = [];
        if (open) parts.push(plural(open, T.openN));
        if (moving) parts.push(moving + ' ' + T.moving);
        if (closed) parts.push(plural(closed, T.closedN));
        if (unknown) parts.push(unknown + ' ' + T.unknown);
        return parts.join(' · ');
    }

    // The circle and the second line: state is on, off, moving, alarm, unknown or value
    function tileState(type, w, d) {
        var on;
        // a device whose CLU does not answer: its last value is not its state now
        if (d.available === false) return ['unknown', T.offline];
        switch (type) {
        case 'toggle':
            if (d.value == null) return ['unknown', T.unknown];
            return d.value ? ['on', T.on] : ['off', T.off];
        case 'slider':
            return d.value == null ? ['unknown', T.unknown] : ['value', fmtNum(d.value)];
        case 'status':
            if (d.value == null) return ['unknown', T.unknown];
            return [isAlarm(d.color) ? 'alarm' : 'value', withUnit(d.value, w.unit, w.decimals)];
        case 'latency':
            // measured by the page (dashboard-live.js): undefined before the first, null offline
            if (d.value === undefined) return ['unknown', T.measuring];
            if (d.value === null) return ['alarm', T.offline];
            return [d.value > 300 ? 'alarm' : 'value', Math.round(d.value) + ' ms' + (d.via === 'poll' ? ' (HTTP)' : '')];
        case 'select':
            if (d.value == null) return ['unknown', T.unknown];
            var label = String(d.value);
            (w.options || []).forEach(function(o) { if (String(o.value) === String(d.value)) label = o.label; });
            return ['value', label];
        case 'dimmer':
        case 'color':
            var level = type === 'dimmer' ? d.value : d.brightness;
            if (level == null && d.on == null) return ['unknown', T.unknown];
            on = d.on != null ? d.on : level > 0;
            if (!on) return ['off', T.off];
            return ['on', level > 0 ? withUnit(level, '%') : T.on];
        case 'colorTemp':
            if (d.error) return ['unknown', T.unknown];
            if (d.kelvin == null && d.on == null) return ['unknown', T.unknown];
            if (d.on === false) return ['off', T.off];
            return [d.on ? 'on' : 'value', d.kelvin != null ? kelvinText(d.kelvin) : T.on];
        case 'cover':
            if (d.state === 1) return ['moving', T.opening];
            if (d.state === 2) return ['moving', T.closing];
            if (d.position == null) return ['unknown', T.unknown];
            if (d.position <= 0) return ['off', T.closed];
            return ['on', d.position >= 100 ? T.open : T.open + ' ' + withUnit(d.position, '%')];
        case 'covers':
            var text = coverCountsText(d);
            if (text == null) return ['unknown', T.noCovers];
            if (d.moving > 0) return ['moving', text];
            if (d.open > 0) return ['on', text];
            return [d.closed > 0 ? 'off' : 'unknown', text];
        case 'player':
            if (d.error) return ['unknown', T.unknown];
            if (d.online === false) return ['unknown', T.offline];
            if (d.power === false) return ['off', T.playerOff];
            return d.playing ? ['on', T.playing] : ['value', T.paused];
        case 'forecast':
            if (d.error) return ['unknown', T.unknown];
            if (d.none) return ['unknown', T.noForecast];
            return ['value', d.updated ? T.updated + ' ' + hhmm(d.updated, w.zone) : ''];
        case 'table':
            // "10 z 34" when limit or the cap cut the rows
            if (d.error) return ['unknown', T.unknown];
            var shown = Array.isArray(d.rows) ? d.rows.length : 0;
            return ['value', d.total > shown ? shown + ' ' + T.of + ' ' + d.total : ''];
        case 'list':
            // "2 / 5" done of all with checkboxes, else how many
            if (d.error || !Array.isArray(d.items)) return ['unknown', d.error ? T.unknown : ''];
            var total = d.total != null ? d.total : d.items.length;
            if (!(w.capabilities || {}).toggle) return ['value', String(total)];
            var done = d.items.filter(function(it) { return it.done; }).length;
            return ['value', done + ' / ' + total];
        case 'energy':
            var sum = energySummary(d);
            return sum == null ? ['unknown', T.unknown] : ['value', sum];
        case 'thermostat':
            // "włączony · harmonogram"; the temperatures are in the tile's body
            if (d.current == null && d.target == null) return ['unknown', T.unknown];
            var tp = [];
            if (d.state != null) tp.push(d.state ? T.thermoOn : T.thermoOff);
            var mt = thermoModeText(w, d.mode);
            if (mt) tp.push(mt);
            if (d.locked) tp.push(T.locked);
            return [d.state === 0 ? 'off' : (d.state ? 'on' : 'value'), tp.join(' · ')];
        case 'gauge':
            // the value is in the tile's body; the line says where the marker stands
            if (d.value == null) return ['unknown', T.unknown];
            return [isAlarm(gaugeBand(w, d.value)) ? 'alarm' : 'value',
                d.target != null ? T.target + ' ' + withUnit(d.target, w.unit, w.decimals) : ''];
        case 'room':
            var lit = d.on || 0, opened = d.open || 0, parts = [];
            if (lit) parts.push(plural(lit, T.onN));
            if (opened) parts.push(plural(opened, T.openN));
            // nothing known to be on, some not known: not "all off"
            if (!parts.length && d.unknown > 0) return [d.moving > 0 ? 'moving' : 'unknown', T.unknown];
            return [d.moving > 0 ? 'moving' : (lit || opened ? 'on' : 'off'), parts.length ? parts.join(' · ') : T.allOff];
        case 'gate':
            // open is filled, closed tinted, moving pulses; colours in dashboard.css by data-gate
            if (d.error) return ['unknown', T.unknown];
            if (d.state === 'open') return ['on', T.open];
            if (d.state === 'closed') return ['value', T.closed];
            if (d.state === 'opening' || d.state === 'closing' || d.state === 'moving') return ['moving', T[d.state]];
            return ['unknown', T.unknown];
        case 'event_scheduler':
            // the line is drawn by updateEventScheduler (the next rule's time in bold)
            return [d.running === false ? 'off' : 'value', null];
        case 'button':
            return ['value', T.run];
        case 'link':
            var m = /^[a-z]+:\/\/([^\/?#:]+)/i.exec(w.url || '');
            return ['value', m ? m[1] : String(w.url || '')];
        }
        return ['value', ''];
    }

    function setState(el, state, text) {
        el.dataset.state = state;
        var s = el.querySelector('.dash-tile-state');
        if (s && text != null) s.textContent = text;
    }

    // Tile state from what is known of the widget (definition, then polls and replies)
    function refreshTile(el, w, data) {
        var d = el._data || (el._data = {});
        for (var k in data) if (data.hasOwnProperty(k)) d[k] = data[k];
        var type = el.dataset.type;
        if (type === 'chart' || type === 'bars' || type === 'image' || type === 'frame' || type === 'calendar' || type === 'scene') return;
        var st = tileState(type, w, d);
        setState(el, st[0], st[1]);
        if (type === 'player') updatePlayer(el, d);
        if (type === 'forecast') updateForecast(el, w, d);
        if (type === 'table') updateTable(el, w, d);
        if (type === 'list') updateList(el, w, d);
        if (type === 'event_scheduler') updateEventScheduler(el, w, d);
        if (type === 'energy') updateEnergy(el, w, d);
        if (type === 'room') updateRoom(el, w, d, st[1]);
        if (type === 'thermostat') updateThermostat(el, w, d);
        if (type === 'gauge') updateGauge(el, w, d);
        if (type === 'gate') el.dataset.gate = (!d.error && d.state) || '';
        if (el.classList.contains('dash-header-item')) el.title = (w.label || '') + ': ' + st[1];
        if (el.getAttribute('role') === 'switch') el.setAttribute('aria-checked', d.value ? 'true' : 'false');
    }

    // Icon in a circle, the name, the state line
    function tileHead(w) {
        var head = calEl('div', 'dash-tile-head');
        var icon = calEl('div', 'dash-widget-icon');
        icon.innerHTML = '<i class="bi bi-' + esc(w.icon || typeIcons[w.type] || 'circle') + '"></i>';
        var text = calEl('div', 'dash-tile-text');
        text.appendChild(calEl('div', 'dash-widget-label', w.label || ''));
        text.appendChild(calEl('div', 'dash-tile-state', ' '));
        head.appendChild(icon);
        head.appendChild(text);
        return head;
    }

    // ---- Fetch helpers ----

    // A response's JSON, or a rejection for an error status: a 429 or 503 is text, not JSON
    function okJSON(r) {
        if (!r.ok) throw new Error('HTTP ' + r.status);
        return r.json();
    }

    // Swallows what okJSON throws for an error status; any other error is the code's: logged
    function httpOnly(e) {
        if (!/^HTTP \d+$/.test(e && e.message)) console.error(e);
    }

    // vclu's clock minus this device's, from a response's Date, so issuedAt is in vclu's time
    var clockSkew = null;
    function learnClock(r) {
        var d = Date.parse(r.headers.get('Date') || '');
        if (!isNaN(d)) clockSkew = d - Date.now();
        return r;
    }
    // when an action is sent (action_replay.go); none before vclu's clock is known
    function issuedAt() {
        return clockSkew === null ? undefined : Date.now() + clockSkew;
    }

    function fetchJSON(url, opts) {
        return fetch(url, opts).then(learnClock).then(function(r) {
            if (r.status === 404) return { _notFound: true };
            if (r.ok) return r.json();
            // a refusal keeps its status and JSON body; a 429 or 503 is text: body null
            return r.json().catch(function() { return null; }).then(function(d) {
                var e = new Error('HTTP ' + r.status);
                e.status = r.status;
                e.body = d;
                e.expired = r.status === 409 && !!d && d.reason === 'expired';
                throw e;
            });
        });
    }

    // ---- Render ----

    function renderGroupTabs(def) {
        // Remove existing elements
        var old = document.querySelectorAll('.dash-group-tabs, .dash-nav-burger, .dash-nav-menu');
        old.forEach(function(el) { el.remove(); });

        if (!def.groupTabs || !def.groupTabs.length) return;

        var header = document.querySelector('.dash-header');
        if (!header) return;

        // Collect all tabs across groups
        var allTabs = [];
        for (var g = 0; g < def.groupTabs.length; g++) {
            var group = def.groupTabs[g];
            for (var t = 0; t < group.tabs.length; t++) {
                allTabs.push(group.tabs[t]);
            }
        }

        // Desktop/tablet: horizontal tab bar (unchanged)
        for (var g = def.groupTabs.length - 1; g >= 0; g--) {
            var group = def.groupTabs[g];
            var bar = document.createElement('div');
            bar.className = 'dash-group-tabs';

            for (var t = 0; t < group.tabs.length; t++) {
                var tab = group.tabs[t];
                var a = document.createElement('a');
                a.className = 'dash-tab' + (tab.active ? ' active' : '');
                a.href = '/d/' + tab.id;
                a.innerHTML = '<i class="bi bi-' + esc(tab.icon) + '"></i> ' + esc(tab.name);
                bar.appendChild(a);
            }

            header.after(bar);
        }

        // Mobile: burger button in header + dropdown menu
        var burger = document.createElement('button');
        burger.className = 'dash-nav-burger';
        burger.innerHTML = '<i class="bi bi-list"></i>';
        header.appendChild(burger);
        header.classList.add('dash-header-btns');

        var menu = document.createElement('div');
        menu.className = 'dash-nav-menu';
        for (var i = 0; i < allTabs.length; i++) {
            var tab = allTabs[i];
            var a = document.createElement('a');
            a.className = 'dash-nav-item' + (tab.active ? ' active' : '');
            a.href = '/d/' + tab.id;
            a.innerHTML = '<i class="bi bi-' + esc(tab.icon) + '"></i> ' + esc(tab.name);
            menu.appendChild(a);
        }
        header.after(menu);

        burger.addEventListener('click', function(e) {
            e.stopPropagation();
            menu.classList.toggle('open');
        });
        document.addEventListener('click', function() {
            menu.classList.remove('open');
        });
    }

    // A full-screen button where the Fullscreen API works and the page is not already an app
    // from the home screen; iPhone and iPad get the home screen instead (Add to Home Screen).
    function setupFullscreen() {
        var header = document.querySelector('.dash-header');
        var standalone = navigator.standalone === true ||
            (window.matchMedia && (matchMedia('(display-mode: standalone)').matches || matchMedia('(display-mode: fullscreen)').matches));
        var ios = /iPad|iPhone|iPod/.test(navigator.userAgent) ||
            (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);
        if (!header || !document.fullscreenEnabled || standalone || ios) return;
        var btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'dash-fullscreen-btn';
        btn.appendChild(calEl('i', 'bi'));
        function sync() {
            var on = !!document.fullscreenElement;
            btn.firstChild.className = 'bi bi-' + (on ? 'fullscreen-exit' : 'arrows-fullscreen');
            btn.title = on ? T.exitFullscreen : T.fullscreen;
            btn.setAttribute('aria-label', btn.title);
        }
        btn.addEventListener('click', function() {
            var p = document.fullscreenElement ? document.exitFullscreen() : document.documentElement.requestFullscreen();
            if (p && p.catch) p.catch(function() {});
        });
        document.addEventListener('fullscreenchange', sync);
        sync();
        header.appendChild(btn);
        header.classList.add('dash-header-btns');
    }

    function renderDashboard(def) {
        definition = def;
        document.body.classList.toggle('dash-full', def.width === 'full');
        pollInterval = (def.poll || 2) * 1000;
        stopAllChartTimers();
        destroyAllCharts();
        contentEl.className = '';
        contentEl.innerHTML = '';
        contentEl.style.cssText = '--dash-columns:' + (def.columns || 3);
        cancelHold();
        widgetEls = {};
        sectionCoverEls = {};
        layoutEls = {};
        hiddenNow = {};
        closeRoom(false);
        roomRoot.innerHTML = '';
        roomLayers = {};
        energyPrune();
        scenePrune();

        // Apply time-of-day period (from server or local fallback)
        applyPeriod(def.period || calcPeriod());
        startPeriodCheck();

        // Render group navigation tabs
        renderGroupTabs(def);

        // Apply theme CSS variables from definition (allows Lua to drive themes)
        if (def.theme) {
            var themeMap = {accent:'--dash-accent', background:'--dash-bg', cardBg:'--dash-card-bg', text:'--dash-text'};
            for (var key in themeMap) {
                if (themeColorOk(def.theme[key])) document.documentElement.style.setProperty(themeMap[key], def.theme[key]);
            }
            if (wallpaperOk(def.theme.wallpaper)) {
                document.documentElement.style.setProperty('--dash-wallpaper', cssUrl(def.theme.wallpaper));
            } else {
                document.documentElement.style.removeProperty('--dash-wallpaper');
            }
        }

        // Group widgets by section index
        var sectionWidgets = {};
        for (var i = 0; i < def.widgets.length; i++) {
            var w = def.widgets[i];
            var si = w.section || 0;
            if (!sectionWidgets[si]) sectionWidgets[si] = [];
            sectionWidgets[si].push(w);
        }

        // section:part and header:side: the sections go in a grid of their own, the header beside it
        var layout = def.sections.some(function(s) { return s.room == null && (s.part || (s.isHeader && s.side)); });
        var sectionsEl = contentEl;
        if (layout) {
            contentEl.classList.add('dash-layout');
            sectionsEl = calEl('div', 'dash-sections');
        }

        for (var si = 0; si < def.sections.length; si++) {
            var sec = def.sections[si];
            var widgets = sectionWidgets[si] || [];

            // a room tile's widgets: drawn now, shown when it is tapped
            if (sec.room != null) {
                roomLayers[sec.room] = renderRoomLayer(sec, widgets, def.columns || 3);
                continue;
            }

            if (sec.isHeader) {
                // Header bar — compact flex row
                var bar = document.createElement('div');
                bar.className = 'dash-header-bar';
                if (layout && sec.side) {
                    bar.classList.add('dash-header-side');
                    contentEl.classList.add('dash-layout-side');
                    if (sec.side === 'right') contentEl.classList.add('dash-layout-side-right');
                }
                for (var wi = 0; wi < widgets.length; wi++) {
                    bar.appendChild(renderHeaderWidget(widgets[wi]));
                }
                contentEl.appendChild(bar);
                syncHeaderBars();
                continue;
            }

            var secEl = document.createElement('div');
            secEl.className = 'dash-section';
            if (layout && sec.part) secEl.setAttribute('data-part', sec.part);

            // Section header
            var hdr = document.createElement('div');
            hdr.className = 'dash-section-header';
            if (sec.icon) hdr.innerHTML = '<i class="bi bi-' + esc(sec.icon) + '"></i>';
            hdr.innerHTML += esc(sec.name);
            if (sec.covers) {
                sectionCoverEls[si] = hdr.appendChild(calEl('span', 'dash-section-covers'));
                updateSectionCovers(si, sec.covers);
            }
            secEl.appendChild(hdr);

            // Grid
            var grid = document.createElement('div');
            grid.className = 'dash-grid';
            var cols = sec.columns || def.columns || 3;
            // a third or a quarter has room for 2 tiles across unless the section says otherwise
            if (layout && !sec.columns && (sec.part === 'third' || sec.part === 'quarter')) cols = Math.min(cols, 2);
            // --dash-columns-mid: a full-width page on a portrait tablet keeps up to 3 columns (a part is half of it: 2)
            grid.style.cssText = '--dash-columns:' + cols + ';--dash-columns-mid:' + Math.min(cols, layout && sec.part ? 2 : 3);

            for (var wi = 0; wi < widgets.length; wi++) {
                var wEl = renderWidget(widgets[wi], cols, layout && sec.part);
                if (widgets[wi].type === 'group') layoutEls['_section_' + si + '/' + widgets[wi].id] = wEl;
                grid.appendChild(wEl);
            }

            secEl.appendChild(grid);
            layoutEls['_section_' + si] = secEl;
            sectionsEl.appendChild(secEl);
        }
        if (layout) contentEl.appendChild(sectionsEl);
        applyHidden(def.hidden, false);
    }

    // What visible() hides: a short fade, then it takes no room; a poll without _hidden shows all
    function applyHidden(keys, animate) {
        keys = keys || {};
        var k, all = {};
        for (k in hiddenNow) all[k] = true;
        for (k in keys) all[k] = true;
        for (k in all) {
            var hide = !!keys[k];
            if (hide === !!hiddenNow[k]) continue;
            var el = layoutEls[k] || widgetEls[k];
            if (el) setShown(el, !hide, animate);
            if (hide && openRoomState && openRoomState.id === k) closeRoom(false);
            if (!hide && animate) refreshShown(k);
        }
        hiddenNow = {};
        for (k in keys) if (keys[k]) hiddenNow[k] = true;
        syncHeaderBars();
    }

    // A calendar, chart or bars get no data while hidden: fetch it again once shown
    function refreshShown(id) {
        if (calendars[id]) calendars[id].refresh();
        if (bars[id]) bars[id].refresh();
        var canvas = document.getElementById('chart-' + id);
        if (!canvas || !definition) return;
        for (var i = 0; i < definition.widgets.length; i++) {
            if (definition.widgets[i].id === id) fetchChartData(definition.widgets[i], canvas);
        }
    }

    function setShown(el, show, animate) {
        clearTimeout(el._visTimer);
        el.classList.remove('dash-vis-in', 'dash-vis-out');
        if (show) {
            el.hidden = false;
            if (animate) {
                el.classList.add('dash-vis-in');
                el._visTimer = setTimeout(function() { el.classList.remove('dash-vis-in'); }, 250);
            }
        } else if (animate) {
            el.classList.add('dash-vis-out');
            el._visTimer = setTimeout(function() {
                el.classList.remove('dash-vis-out');
                el.hidden = true;
                syncHeaderBars();
            }, 180);
        } else {
            el.hidden = true;
        }
    }

    function renderWidget(w, cols, narrow) {
        if (w.type === 'group') return renderGroup(w);
        var el = document.createElement('div');
        el.className = 'dash-widget dash-widget-' + w.type;
        el.dataset.widgetId = w.id;
        el.dataset.type = w.type;

        // Span (stored as data-attr; CSS responsive rules can override); a player, a forecast, a table, an energy flow, a scene
        // and an event scheduler are two wide
        var wide = w.type === 'player' || w.type === 'forecast' || w.type === 'table' || w.type === 'energy' || w.type === 'scene' ||
            w.type === 'event_scheduler';
        var span = w.span || (wide && cols > 1 ? 2 : 0);
        if (narrow) span = Math.min(span, cols); // a part's track has no room for more
        if (span > 1) {
            el.style.gridColumn = 'span ' + span;
            el.dataset.span = span;
        }

        // Size
        if (w.size === 'large') el.classList.add('size-large');

        // Color
        var color = resolveColor(w.color);
        if (color) {
            el.style.setProperty('--widget-color', color);
            el.dataset.ownColor = '1';
        }

        // Disabled
        if (w.disabled) el.classList.add('disabled');

        // Icon, name and state; an image has its caption under the picture, a player its own layout
        var head = tileHead(w);
        if (w.type !== 'image' && w.type !== 'frame' && w.type !== 'player') el.appendChild(head);

        // Error indicator: a badge on the icon
        if (w.error) {
            el.classList.add('has-error');
            var errIcon = document.createElement('span');
            errIcon.className = 'dash-widget-error';
            errIcon.title = w.error;
            errIcon.innerHTML = '<i class="bi bi-exclamation-triangle-fill"></i>';
            head.querySelector('.dash-widget-icon').appendChild(errIcon);
        }

        // Type-specific rendering
        if (w.type === 'button') {
            renderButton(el, w);
        } else if (w.type === 'toggle') {
            renderToggle(el, w);
        } else if (w.type === 'slider') {
            renderSlider(el, w);
        } else if (w.type === 'status') {
            renderStatus(el, w);
        } else if (w.type === 'link') {
            renderLink(el, w);
        } else if (w.type === 'chart') {
            renderChart(el, w);
        } else if (w.type === 'bars') {
            renderBars(el, w);
        } else if (w.type === 'select') {
            renderSelect(el, w);
        } else if (w.type === 'cover') {
            renderCover(el, w);
        } else if (w.type === 'covers') {
            renderCovers(el, w);
        } else if (w.type === 'dimmer') {
            renderDimmer(el, w);
        } else if (w.type === 'color') {
            renderColor(el, w);
        } else if (w.type === 'colorTemp') {
            renderColorTemp(el, w);
        } else if (w.type === 'image') {
            renderImage(el, w, head);
        } else if (w.type === 'frame') {
            renderFrame(el, w, head);
        } else if (w.type === 'calendar') {
            renderCalendar(el, w, head);
        } else if (w.type === 'schedule') {
            renderSchedule(el, w, head);
        } else if (w.type === 'player') {
            renderPlayer(el, w, head);
        } else if (w.type === 'forecast') {
            renderForecast(el, w);
        } else if (w.type === 'table') {
            renderTable(el, w);
        } else if (w.type === 'input') {
            renderInput(el, w);
        } else if (w.type === 'list') {
            renderList(el, w);
        } else if (w.type === 'event_scheduler') {
            renderEventScheduler(el, w);
        } else if (w.type === 'energy') {
            renderEnergy(el, w);
        } else if (w.type === 'room') {
            renderRoom(el, w);
        } else if (w.type === 'thermostat') {
            renderThermostat(el, w);
        } else if (w.type === 'gauge') {
            renderGauge(el, w);
        } else if (w.type === 'gate') {
            renderGate(el, w);
        } else if (w.type === 'scene') {
            renderScene(el, w);
        }

        refreshTile(el, w, w);
        widgetEls[w.id] = el;
        return el;
    }

    // Brief text on the state line, then the state again
    function flashState(el, text) {
        var s = el.querySelector('.dash-tile-state');
        if (!s) return;
        var prev = s.textContent;
        s.textContent = text;
        setTimeout(function() { if (s.textContent === text) s.textContent = prev; }, 1500);
    }

    // ---- Press and hold (opts.hold) ----

    var HOLD_R = 22, HOLD_C = 2 * Math.PI * HOLD_R;
    var activeHold = null; // cancel() of the press in progress

    // leaving the page or the window, or drawing it again, drops the press
    function cancelHold() { if (activeHold) activeHold(false); }
    document.addEventListener('visibilitychange', function() { if (document.hidden) cancelHold(); });
    window.addEventListener('blur', cancelHold);

    // The ring around the tile's icon, made on the first hold
    function holdRing(el) {
        var host = el.querySelector('.dash-widget-icon, .dash-header-icon');
        if (!host) return null;
        var circle = host.querySelector('.dash-hold-ring circle');
        if (!circle) {
            host.insertAdjacentHTML('beforeend', '<svg class="dash-hold-ring" viewBox="0 0 48 48" aria-hidden="true">' +
                '<circle cx="24" cy="24" r="' + HOLD_R + '"></circle></svg>');
            circle = host.querySelector('.dash-hold-ring circle');
            circle.style.strokeDasharray = HOLD_C;
            circle.style.strokeDashoffset = HOLD_C;
        }
        return circle;
    }

    // A tap says to hold; a tile without a state line says it in a toast
    function holdHint(el) {
        if (el.querySelector('.dash-tile-state')) flashState(el, T.hold);
        else VCLU.showToast(T.hold, 'info');
    }

    // A press held on target for ms, then run(); the ring fills on el's icon. Gives cancel(hint)
    // (hint: say to hold), null when el is disabled; ended() runs when the press is over.
    function holdPress(el, target, ms, run, ended) {
        if (el.classList.contains('disabled')) return null;
        var timer, ring;
        cancelHold();
        activeHold = cancel;
        ring = holdRing(el);
        el.classList.add('holding');
        target.classList.add('holding');
        if (ring) {
            ring.style.transition = 'none';
            ring.style.strokeDashoffset = HOLD_C;
            ring.getBoundingClientRect(); // start the transition from empty
            ring.style.transition = 'stroke-dashoffset ' + ms + 'ms linear';
            ring.style.strokeDashoffset = 0;
        }
        timer = setTimeout(function() {
            timer = null;
            var current = activeHold === cancel;
            end();
            if (!current || !el.isConnected || !target.isConnected) return;
            if (navigator.vibrate) navigator.vibrate(30);
            run();
        }, ms);
        function end() {
            if (activeHold === cancel) activeHold = null;
            el.classList.remove('holding');
            target.classList.remove('holding');
            if (ring) {
                ring.style.transition = 'stroke-dashoffset 0.2s ease-out';
                ring.style.strokeDashoffset = HOLD_C;
            }
            if (ended) ended();
        }
        function cancel(hint) {
            if (!timer) return;
            clearTimeout(timer);
            timer = null;
            end();
            if (hint) holdHint(el);
        }
        return cancel;
    }

    // run() after the press on target lasts ms (mouse, touch, or Enter/Space held); releasing
    // early, leaving target or a scroll cancels. The ring fills on el's icon. Gives cancel(hint).
    function bindHold(target, el, ms, run) {
        var press = null, pointer = null;
        target.classList.add('dash-hold');
        if (target.tagName !== 'BUTTON') {
            target.tabIndex = 0;
            if (!target.getAttribute('role')) target.setAttribute('role', 'button');
        }
        target.title = T.hold;
        function start() {
            if (press) return false;
            press = holdPress(el, target, ms, run, function() { press = null; pointer = null; });
            return !!press;
        }
        function cancel(hint) {
            if (press) press(hint);
        }
        if (window.PointerEvent) {
            target.addEventListener('pointerdown', function(e) {
                if (e.pointerType === 'mouse' && e.button !== 0) return;
                e.stopPropagation();
                // a second finger or the mouse during a press is ignored
                if (press) return;
                if (start()) pointer = e.pointerId;
            });
            target.addEventListener('pointerup', function(e) { if (e.pointerId === pointer) cancel(true); });
            target.addEventListener('pointercancel', function() { cancel(false); });
            target.addEventListener('pointerleave', function() { cancel(false); });
            // a touch stays on its element until it is lifted: leaving is checked by position
            target.addEventListener('pointermove', function(e) {
                if (!press || e.pointerId !== pointer) return;
                var r = target.getBoundingClientRect();
                if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) cancel(false);
            });
        } else {
            bindHoldTouchMouse(target, start, cancel, function() { return !!press; });
        }
        target.addEventListener('contextmenu', function(e) { e.preventDefault(); });
        target.addEventListener('click', function(e) { e.preventDefault(); e.stopPropagation(); });
        target.addEventListener('keydown', function(e) {
            if (e.key !== 'Enter' && e.key !== ' ') return;
            e.preventDefault();
            e.stopPropagation();
            if (!e.repeat) start();
        });
        target.addEventListener('keyup', function(e) {
            if (e.key === 'Enter' || e.key === ' ') cancel(true);
        });
        target.addEventListener('blur', function() { cancel(false); });
        return cancel;
    }

    // Without Pointer Events (iOS 12, old WebViews): touch and mouse; the mouse events a browser
    // makes up after a touch are skipped. A move past 10 px (a scroll) cancels.
    function bindHoldTouchMouse(target, start, cancel, pressing) {
        var touchAt = 0, x0 = 0, y0 = 0;
        target.addEventListener('touchstart', function(e) {
            touchAt = Date.now();
            e.stopPropagation();
            if (pressing() || e.touches.length !== 1) return;
            x0 = e.touches[0].clientX;
            y0 = e.touches[0].clientY;
            start();
        });
        target.addEventListener('touchend', function(e) {
            touchAt = Date.now();
            if (!e.touches.length) cancel(true);
        });
        target.addEventListener('touchcancel', function() { cancel(false); });
        target.addEventListener('touchmove', function(e) {
            var t = e.touches[0];
            if (t && Math.abs(t.clientX - x0) + Math.abs(t.clientY - y0) > 10) cancel(false);
        });
        var fromTouch = function() { return Date.now() - touchAt < 1000; };
        target.addEventListener('mousedown', function(e) {
            if (e.button !== 0 || fromTouch()) return;
            e.stopPropagation();
            if (!pressing()) start();
        });
        target.addEventListener('mouseup', function() { if (!fromTouch()) cancel(true); });
        target.addEventListener('mouseleave', function() { cancel(false); });
    }

    function renderButton(el, w) {
        var run = function() {
            el.classList.add('flash');
            setTimeout(function() { el.classList.remove('flash'); }, 300);
            flashState(el, T.sent);
            executeAction(w.id, 'tap', undefined, null, !!w.hold, !!w.confirm);
        };
        if (w.hold) return bindHold(el, el, w.hold, run);
        el.addEventListener('click', function() {
            if (w.confirm && !confirm(w.confirm)) return;
            run();
        });
    }

    // An on/off switch at the end of the head; a tap on the head (or the whole tile) flips it
    function headSwitch(el, cls, checked, onChange, target) {
        var sw = document.createElement('div');
        sw.className = cls + ' form-check form-switch';
        var input = document.createElement('input');
        input.type = 'checkbox';
        input.className = 'form-check-input';
        input.setAttribute('role', 'switch');
        input.setAttribute('aria-label', el.querySelector('.dash-widget-label').textContent);
        input.checked = checked;
        sw.appendChild(input);
        // no onChange: the switch only shows the state (a held toggle)
        if (!onChange) {
            input.tabIndex = -1;
            sw.classList.add('dash-hold-switch');
            el.querySelector('.dash-tile-head').appendChild(sw);
            return input;
        }
        input.addEventListener('change', function(e) {
            e.stopPropagation();
            if (el.classList.contains('disabled')) { input.checked = !input.checked; return; }
            onChange(input.checked);
        });
        el.querySelector('.dash-tile-head').appendChild(sw);
        (target || el).addEventListener('click', function(e) {
            if (sw.contains(e.target) || el.classList.contains('disabled')) return;
            input.checked = !input.checked;
            onChange(input.checked);
        });
        return input;
    }

    function renderToggle(el, w) {
        if (w.value) el.classList.add('active');
        var flip = function(on) {
            el.classList.toggle('active', on);
            refreshTile(el, w, { value: on });
            executeAction(w.id, 'toggle', on, null, !!w.hold);
        };
        var input = headSwitch(el, 'dash-toggle-switch', !!w.value, w.hold ? null : flip);
        input.dataset.widgetId = w.id;
        if (w.hold) {
            input.setAttribute('aria-hidden', 'true'); // the tile is the switch

            el.setAttribute('role', 'switch');
            el.setAttribute('aria-label', w.label || '');
            bindHold(el, el, w.hold, function() {
                input.checked = !el._data.value;
                flip(input.checked);
            });
        }
    }

    // ---- Gate: its state; Open and Close held (opts.hold), Stop a tap ----

    function renderGate(el, w) {
        var caps = w.capabilities || {};
        var controls = calEl('div', 'dash-cover-controls dash-gate-controls');
        [['open', 'door-open', T.openGate, true], ['stop', 'stop-fill', T.stop, caps.stop],
            ['close', 'door-closed', T.closeGate, caps.close]].forEach(function(b) {
            if (!b[3]) return;
            var btn = calEl('button', 'dash-cover-btn dash-gate-btn');
            btn.type = 'button';
            btn.dataset.action = b[0];
            btn.setAttribute('aria-label', b[2]);
            btn.appendChild(calEl('i', 'bi bi-' + b[1]));
            btn.appendChild(calEl('span', '', b[2]));
            var held = b[0] !== 'stop' && !!w.hold;
            var run = function() { executeAction(w.id, b[0], undefined, null, held); };
            if (held) {
                bindHold(btn, el, w.hold, run);
                btn.title = b[2] + ' · ' + T.hold;
                btn.setAttribute('aria-label', btn.title);
            } else {
                btn.addEventListener('click', function(e) {
                    e.stopPropagation();
                    if (el.classList.contains('disabled')) return;
                    btn.classList.add('active');
                    setTimeout(function() { btn.classList.remove('active'); }, 300);
                    run();
                });
            }
            controls.appendChild(btn);
        });
        controls.style.gridTemplateColumns = 'repeat(' + controls.children.length + ', minmax(0, 1fr))';
        el.appendChild(controls);
    }

    function renderSlider(el, w) {
        var row = document.createElement('div');
        row.className = 'dash-slider-row';

        var input = document.createElement('input');
        input.type = 'range';
        input.className = 'dash-slider-input';
        input.min = w.min != null ? w.min : 0;
        input.max = w.max != null ? w.max : 100;
        input.value = w.value != null ? w.value : 0;
        input.dataset.widgetId = w.id;

        bindSlider(input, function(v) { setState(el, 'value', fmtNum(v)); },
            function(v) { executeAction(w.id, 'set', v); }, 250);

        row.appendChild(input);
        el.appendChild(row);
    }

    function renderStatus(el, w) {
        if (w.spark) {
            var sparkWrap = document.createElement('div');
            sparkWrap.className = 'dash-sparkline';
            var sparkCanvas = document.createElement('canvas');
            sparkCanvas.id = 'spark-' + w.id;
            sparkWrap.appendChild(sparkCanvas);
            el.appendChild(sparkWrap);
            fetchSparkline(w, sparkCanvas);
            startChartTimer('spark-' + w.id, function() {
                var c = document.getElementById('spark-' + w.id);
                if (c) fetchSparkline(w, c);
            }, chartRefreshMs({range: w.sparkRange || '2h'}));
        }
    }

    // A link opens only http(s), tel:, mailto: or a path of the panel (here: a path in this tab),
    // in a new tab without opener; anything else (javascript:, data:, ...) never
    function openLink(url, here) {
        var s = url == null ? '' : String(url), u = null;
        if (s === '') return;
        try { u = new URL(s, location.href); } catch (e) { return; }
        if (!/^(https?|tel|mailto):$/.test(u.protocol)) return;
        if (here && u.origin === location.origin) location.href = u.href;
        else window.open(u.href, '_blank', 'noopener');
    }

    function renderLink(el, w) {
        var ext = document.createElement('span');
        ext.className = 'dash-link-ext';
        ext.innerHTML = '<i class="bi bi-box-arrow-up-right"></i>';
        el.querySelector('.dash-tile-head').appendChild(ext);
        el.addEventListener('click', function() {
            openLink(w.url);
        });
    }

    // The native list lies over the whole tile: a tap anywhere opens it
    function renderSelect(el, w) {
        var chev = calEl('span', 'dash-select-chevron');
        chev.innerHTML = '<i class="bi bi-chevron-expand"></i>';
        el.querySelector('.dash-tile-head').appendChild(chev);
        var wrap = document.createElement('div');
        wrap.className = 'dash-select-wrap';

        var sel = document.createElement('select');
        sel.className = 'dash-select-input';
        sel.dataset.widgetId = w.id;
        for (var i = 0; i < (w.options || []).length; i++) {
            var opt = w.options[i];
            var option = document.createElement('option');
            option.value = opt.value;
            option.textContent = opt.label;
            if (w.value != null && String(w.value) === String(opt.value)) {
                option.selected = true;
            }
            sel.appendChild(option);
        }
        sel.setAttribute('aria-label', w.label || '');
        sel.addEventListener('change', function() {
            refreshTile(el, w, { value: sel.value });
            executeAction(w.id, 'select', sel.value);
        });
        wrap.appendChild(sel);
        el.appendChild(wrap);
    }

    // A framed page (#374): loaded by the viewer's browser, sandboxed; a page from vclu's own origin
    // runs without allow-same-origin, so it never gets the panel's rights. The label and "Open" stay
    // under it, so a page that refuses to be framed still has its link.
    function renderFrame(el, w, head) {
        el.classList.add('dash-widget-frame');
        el.style.cursor = 'default';
        var url = null;
        try { url = new URL(w.url); } catch (e) { /* no frame */ }
        if (url && url.protocol !== 'http:' && url.protocol !== 'https:') url = null;
        // an http:// page in a panel served over https is blocked by the browser: only the link
        var framed = url && !(location.protocol === 'https:' && url.protocol === 'http:');
        if (framed) {
            var box = calEl('div', 'dash-frame-box');
            if (w.aspect) box.style.aspectRatio = w.aspect.replace(':', ' / ');
            else box.style.height = (w.height || 300) + 'px';
            var f = document.createElement('iframe');
            f.className = 'dash-frame';
            f.setAttribute('sandbox', 'allow-scripts allow-forms' + (url.origin !== location.origin ? ' allow-same-origin' : ''));
            f.setAttribute('referrerpolicy', 'no-referrer');
            f.setAttribute('loading', 'lazy');
            f.title = w.label || '';
            f.src = url.href;
            box.appendChild(f);
            el.appendChild(box);
        }

        head.classList.add('dash-image-label');
        var actions = calEl('div', 'dash-frame-actions');
        if (framed && w.fullscreen) {
            var full = calEl('button', 'dash-frame-btn');
            full.type = 'button';
            full.title = T.frameFull;
            full.setAttribute('aria-label', full.title);
            full.innerHTML = '<i class="bi bi-arrows-fullscreen"></i>';
            var onKey = function(e) { if (e.key === 'Escape') setFull(false); };
            var setFull = function(on) {
                el.classList.toggle('dash-frame-full', on);
                full.innerHTML = '<i class="bi bi-' + (on ? 'fullscreen-exit' : 'arrows-fullscreen') + '"></i>';
                full.title = on ? T.camClose : T.frameFull;
                full.setAttribute('aria-label', full.title);
                if (on) document.addEventListener('keydown', onKey);
                else document.removeEventListener('keydown', onKey);
            };
            full.addEventListener('click', function() { setFull(!el.classList.contains('dash-frame-full')); });
            actions.appendChild(full);
        }
        if (url) {
            var open = document.createElement('a');
            open.className = 'dash-frame-open';
            open.href = url.href;
            open.target = '_blank';
            open.rel = 'noopener noreferrer';
            open.innerHTML = '<i class="bi bi-box-arrow-up-right"></i> ';
            open.appendChild(document.createTextNode(T.frameOpen || ''));
            actions.appendChild(open);
        }
        head.appendChild(actions);
        el.appendChild(head);
        setState(el, 'unknown', ' ');
    }

    function renderImage(el, w, head) {
        el.classList.add('dash-widget-image');
        el.style.cursor = 'default';

        // Image first
        var img = document.createElement('img');
        img.className = 'dash-image-img';
        img.src = w.url || '';
        img.alt = w.label || '';
        if (w.height) img.style.height = w.height + 'px';
        // the state line: when the picture came, or that it did not
        img.onload = function() {
            img.style.opacity = '';
            setState(el, 'value', T.updated + ' ' + new Date().toLocaleTimeString(locale, {hour: '2-digit', minute: '2-digit'}));
        };
        img.onerror = function() { img.style.opacity = '0.2'; setState(el, 'unknown', T.unknown); };
        el.appendChild(img);

        // Caption below image
        head.classList.add('dash-image-label');
        if (w.align) head.classList.add('align-' + w.align);
        el.appendChild(head);
        setState(el, 'unknown', ' ');

        // Auto-refresh image
        if (w.refresh) {
            startChartTimer('img-' + w.id, function() {
                var sep = w.url.indexOf('?') >= 0 ? '&' : '?';
                img.src = w.url + sep + '_t=' + Date.now();
            }, w.refresh * 1000);
        }

        // A camera: a double click (double tap) opens its quick view
        if (w.camera) {
            el.title = T.camOpen;
            // the keyboard opens it with Enter or Space, as a screen reader's activation does
            el.tabIndex = 0;
            el.setAttribute('role', 'button');
            el.setAttribute('aria-label', (w.label ? w.label + ': ' : '') + T.camOpen);
            el.addEventListener('dblclick', function() { openCameraView(w, el); });
            el.addEventListener('keydown', function(e) {
                if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); openCameraView(w, el); }
            });
            var lastTap = 0;
            el.addEventListener('touchend', function(e) {
                var now = Date.now();
                if (now - lastTap < 350) {
                    e.preventDefault();
                    lastTap = 0;
                    openCameraView(w, el);
                } else {
                    lastTap = now;
                }
            });
        }
        return el;
    }

    // ---- Camera quick view: fresh snapshots full screen ----
    // The next snapshot is asked for only once the last one came, at most every 0.5 s at home and
    // 1 s through the cloud, where it stops after 2 minutes until resumed (vCLU gives fresh ones
    // again only after 30 s without asking, so Resume waits a little longer). Nothing is asked while the
    // tab is hidden.
    var CAM_WAKE = 35000; // camera.FreshIdle (pkg/camera/fresh.go) + 5 s
    function openCameraView(w, opener) {
        var cloud = appEl.dataset.cloud === '1';
        var gap = cloud ? 1000 : 500, limit = cloud ? 120000 : 0;
        var url = '/api/camera/' + encodeURIComponent(w.camera) + '/snapshot?fresh=1&_t=';
        var layer = document.createElement('div');
        layer.className = 'dash-cam-view';
        layer.setAttribute('role', 'dialog');
        layer.setAttribute('aria-modal', 'true');
        layer.setAttribute('aria-label', w.label || w.camera);
        var bar = document.createElement('div');
        bar.className = 'dash-cam-bar';
        var title = document.createElement('span');
        title.className = 'dash-cam-title';
        title.textContent = w.label || '';
        var time = document.createElement('span');
        time.className = 'dash-cam-time';
        var close = document.createElement('button');
        close.type = 'button';
        close.className = 'dash-cam-close';
        close.setAttribute('aria-label', T.camClose);
        close.innerHTML = '<i class="bi bi-x-lg"></i>';
        bar.appendChild(title);
        bar.appendChild(time);
        bar.appendChild(close);
        var img = document.createElement('img');
        img.className = 'dash-cam-img';
        img.alt = w.label || '';
        var paused = document.createElement('div');
        paused.className = 'dash-cam-paused';
        paused.style.display = 'none';
        var pausedText = document.createElement('p');
        pausedText.textContent = T.camPaused;
        var resume = document.createElement('button');
        resume.type = 'button';
        resume.className = 'btn btn-light';
        resume.textContent = T.camResume;
        paused.appendChild(pausedText);
        paused.appendChild(resume);
        layer.appendChild(bar);
        layer.appendChild(img);
        layer.appendChild(paused);
        document.body.appendChild(layer);

        var started = Date.now(), asked = 0, timer = null, closed = false, stopped = false, waking = null;
        function next() {
            timer = null;
            if (closed || stopped || document.hidden) return;
            if (limit && Date.now() - started >= limit) {
                stopped = true;
                paused.style.display = '';
                resume.disabled = true;
                waking = setTimeout(function() { waking = null; resume.disabled = false; resume.focus(); }, CAM_WAKE);
                return;
            }
            asked = Date.now();
            img.src = url + asked;
        }
        function later(ms) { if (!closed && !document.hidden) timer = setTimeout(next, Math.max(0, ms)); }
        function onVisible() { if (!document.hidden && !timer && !closed && !stopped) next(); }
        img.onload = function() {
            img.style.opacity = '';
            time.textContent = new Date().toLocaleTimeString(locale, {hour: '2-digit', minute: '2-digit', second: '2-digit'});
            later(gap - (Date.now() - asked));
        };
        img.onerror = function() { img.style.opacity = '0.3'; later(Math.max(gap, 2000)); };
        function shut() {
            closed = true;
            if (timer) clearTimeout(timer);
            if (waking) clearTimeout(waking);
            img.onload = img.onerror = null;
            img.removeAttribute('src'); // stops a request in flight
            document.removeEventListener('keydown', onKey);
            document.removeEventListener('visibilitychange', onVisible);
            layer.remove();
            if (opener && opener.focus) opener.focus();
        }
        function onKey(e) { if (e.key === 'Escape') shut(); }
        resume.addEventListener('click', function(e) {
            e.stopPropagation();
            paused.style.display = 'none';
            stopped = false;
            started = Date.now();
            next();
        });
        layer.addEventListener('click', shut);
        document.addEventListener('keydown', onKey);
        document.addEventListener('visibilitychange', onVisible);
        close.focus();
        next();
    }

    // ---- Schedule widget: the week of an editable calendar schedule ----
    var schedules = {}; // widgetId -> {refresh, values(data)}
    var WEEK_DAYS = ['mo', 'tu', 'we', 'th', 'fr', 'sa', 'su'];

    function hmMin(s) { var p = s.split(':'); return +p[0] * 60 + +p[1]; }
    // "by" of a saved week or an added event: the name vCLU knows, else what kind of caller it was
    function actorLabel(by, byName) {
        if (byName) return byName;
        var s = String(by || '');
        if (s.indexOf('user:') === 0) return s.slice(5);
        if (s.indexOf('dashboard:') === 0) return T.byDashboard;
        if (s.indexOf('automation:') === 0) return T.byModule;
        if (s.indexOf('mcp') === 0 || s.indexOf('agent:') === 0) return T.byAgent;
        return s;
    }
    // a function, so a "$&" in a name stays as typed
    function fill(text, who) { return text.replace('{who}', function () { return who; }); }
    // "Ania, 24.11" (with the time when asked)
    function whoWhen(by, byName, at, withTime) {
        var out = actorLabel(by, byName);
        if (at) {
            var d = new Date(at * 1000);
            out += ', ' + d.toLocaleDateString(locale, { day: 'numeric', month: 'numeric' });
            if (withTime) out += ' ' + d.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' });
        }
        return out;
    }
    function minHm(m) { return pad2(Math.floor(m / 60)) + ':' + pad2(m % 60); }
    // Monday..Sunday in the viewer's language (2026-11-23 is a Monday)
    function weekdayName(i) {
        try { return new Date(2026, 10, 23 + i).toLocaleDateString(locale, { weekday: 'short' }); }
        catch (e) { return WEEK_DAYS[i]; }
    }

    function renderSchedule(el, w, head) {
        el.style.cursor = 'default';
        if (!w.span) el.style.gridColumn = '1 / -1';
        var st = { data: null, edit: null, sel: null, seq: 0, busy: false };
        var SCHED_STEP = w.step || 15; // minutes a handle or -/+ moves an end

        var bar = calEl('div', 'dash-cal-bar dash-sched-bar');
        bar.appendChild(head);
        var tools = calEl('div', 'dash-cal-tools');
        bar.appendChild(tools);
        // a CLU's scheduler says whether it runs: "Stopped" when off, a switch for who may edit
        var stopped = calEl('span', 'dash-sched-stopped', T.schedStopped);
        stopped.hidden = true;
        var run = eschSwitch('dash-esch-sw', T.schedRunning, false, function(on) {
            el.classList.toggle('dash-sched-off', !on);
            stopped.hidden = on;
            executeAction(w.id, on ? 'start' : 'stop', undefined, null, false, false, function(res, stale) {
                if (!stale && res.error) VCLU.showToast(res.status === 403 ? T.eschReadOnlyRefused : res.error, 'danger');
            });
        });
        run.hidden = true;
        head.appendChild(stopped);
        head.appendChild(run);
        function drawRun(v) {
            if (!v || v.running == null) return;
            var ro = !!v.readonly || !!v.disabled || !(st.data && st.data.editable);
            run.hidden = ro;
            run.setAttribute('aria-checked', v.running ? 'true' : 'false');
            stopped.hidden = v.running !== false;
            el.classList.toggle('dash-sched-off', v.running === false);
        }
        var selBox = calEl('div', 'dash-sched-selbox');
        var palette = calEl('div', 'dash-sched-palette');
        var grid = calEl('div', 'dash-sched-grid');
        var foot = calEl('div', 'dash-sched-foot');
        el.appendChild(bar);
        el.appendChild(selBox);
        el.appendChild(grid);
        el.appendChild(foot);

        function colorOf(v) {
            var d = st.data;
            if (!d || v == null || v === d.default) return null;
            var c = d.colors && resolveColor(d.colors[v]);
            return c || 'hsl(' + calHue(String(v)) + ', 55%, 50%)';
        }

        // a day's minutes -> value (null: the default) and back to intervals
        function toMinutes(list) {
            var m = new Array(1440);
            (list || []).forEach(function(iv) {
                for (var i = hmMin(iv.from), end = hmMin(iv.to); i < end; i++) m[i] = iv.value;
            });
            return m;
        }
        function toIntervals(m) {
            var out = [], i = 0;
            while (i < 1440) {
                var v = m[i], a = i;
                while (i < 1440 && m[i] === v) i++;
                if (v != null) out.push({ from: minHm(a), to: i === 1440 ? '24:00' : minHm(i), value: v });
            }
            return out;
        }

        function button(cls, text, onClick) {
            var b = calEl('button', cls, text);
            b.type = 'button';
            b.addEventListener('click', function(ev) { ev.stopPropagation(); onClick(); });
            return b;
        }

        function drawTools() {
            tools.innerHTML = '';
            var d = st.data;
            if (!d || !d.editable || st.saving) return;
            if (!st.edit) {
                tools.appendChild(button('dash-cal-today', T.schedEdit, startEdit));
                return;
            }
            if (d.edited) tools.appendChild(button('dash-cal-today', T.schedReset, function() { save('reset'); }));
            tools.appendChild(button('dash-cal-today', T.schedCancel, function() { st.edit = null; st.sel = null; draw(); }));
            tools.appendChild(button('dash-cal-today dash-sched-save', T.schedSave, function() { save('set'); }));
        }

        function drawGrid() {
            grid.innerHTML = '';
            var d = st.data;
            if (!d) return;
            var week = d.week || {};
            WEEK_DAYS.forEach(function(day, di) {
                var row = calEl('div', 'dash-sched-row');
                row.appendChild(calEl('div', 'dash-sched-day', weekdayName(di)));
                var line = calEl('div', 'dash-sched-line');
                line.dataset.day = day;
                var list = st.edit ? toIntervals(st.edit[day]) : (week[day] || []);
                list.forEach(function(iv) {
                    var a = hmMin(iv.from), b = hmMin(iv.to);
                    // the label hides on a bar too narrow for it (CSS container query)
                    var seg = calEl('div', 'dash-cal-seg-v');
                    seg.appendChild(calEl('span', 'dash-sched-seg-t', String(iv.value)));
                    seg.style.left = (a / 1440 * 100) + '%';
                    seg.style.width = ((b - a) / 1440 * 100) + '%';
                    seg.style.setProperty('--seg', colorOf(iv.value));
                    seg.title = iv.value + '  ' + iv.from + '\u2013' + iv.to;
                    line.appendChild(seg);
                });
                if (st.edit) line.classList.add('editing');
                drawSelOn(line);
                row.appendChild(line);
                grid.appendChild(row);
            });
            var ticks = calEl('div', 'dash-sched-row dash-sched-ticks');
            ticks.appendChild(calEl('div'));
            var axis = calEl('div', 'dash-cal-sched-axis');
            [0, 6, 12, 18, 24].forEach(function(h) {
                var t = calEl('span', null, pad2(h));
                t.style.left = (h / 24 * 100) + '%';
                axis.appendChild(t);
            });
            ticks.appendChild(axis);
            grid.appendChild(ticks);
        }

        // ---- the selected stretch: tap a stretch to see its hours; while editing, move its ends
        // with the handles, the -/+ buttons or the time fields, as one selects text ----
        function dayMinutes(day) {
            return st.edit ? st.edit[day] : toMinutes((st.data.week || {})[day]);
        }
        // the stretch of one value around minute m
        function runAt(arr, m) {
            var v = arr[m], a = m, b = m + 1;
            while (a > 0 && arr[a - 1] === v) a--;
            while (b < 1440 && arr[b] === v) b++;
            return { from: a, to: b };
        }
        function valueOf(v) { return v === undefined ? st.data.default : v; }
        function hmEnd(m) { return m === 1440 ? '24:00' : minHm(m); }
        // moves one end of sel over base: the stretch grows into its neighbour, or gives the
        // neighbour back what it leaves; the new day and selection
        function moveEdge(base, sel, edge, m) {
            var arr = base.slice(), i, v, other;
            if (edge === 'from') {
                m = Math.max(0, Math.min(m, sel.to - 1));
                v = base[sel.from];
                other = sel.from > 0 ? base[sel.from - 1] : undefined;
                for (i = Math.min(m, sel.from); i < Math.max(m, sel.from); i++) arr[i] = m < sel.from ? v : other;
                return { arr: arr, sel: { day: sel.day, from: m, to: sel.to } };
            }
            m = Math.min(1440, Math.max(m, sel.from + 1));
            v = base[sel.to - 1];
            other = sel.to < 1440 ? base[sel.to] : undefined;
            for (i = Math.min(m, sel.to); i < Math.max(m, sel.to); i++) arr[i] = m > sel.to ? v : other;
            return { arr: arr, sel: { day: sel.day, from: sel.from, to: m } };
        }
        // moves the whole of sel by delta minutes over base: what it leaves goes to the
        // neighbour on that side, what it covers takes its value; the new day and selection
        function moveStretch(base, sel, delta) {
            var arr = base.slice(), len = sel.to - sel.from, v = base[sel.from], i;
            var from = Math.max(0, Math.min(sel.from + delta, 1440 - len)), to = from + len;
            var left = sel.from > 0 ? base[sel.from - 1] : undefined, right = sel.to < 1440 ? base[sel.to] : undefined;
            for (i = sel.from; i < from; i++) arr[i] = left;
            for (i = to; i < sel.to; i++) arr[i] = right;
            for (i = from; i < to; i++) arr[i] = v;
            return { arr: arr, sel: { day: sel.day, from: from, to: to } };
        }
        function applyEdge(edge, m) {
            var r = moveEdge(st.edit[st.sel.day], st.sel, edge, m);
            st.edit[st.sel.day] = r.arr;
            st.sel = r.sel;
            drawGrid();
            drawSel();
        }
        function setValue(v) {
            var arr = st.edit[st.sel.day], stored = v === st.data.default ? undefined : v;
            for (var i = st.sel.from; i < st.sel.to; i++) arr[i] = stored;
            drawGrid();
            drawSel();
        }
        // a new stretch in the middle of the selected one, of the next value
        function addStretch() {
            var sel = st.sel, len = sel.to - sel.from, step = SCHED_STEP;
            if (len < 2 * step) return;
            var size = Math.max(step, Math.min(60, Math.floor(len / 3 / step) * step));
            var a = Math.round((sel.from + len / 2 - size / 2) / step) * step;
            a = Math.max(sel.from, Math.min(a, sel.to - size));
            var cur = valueOf(st.edit[sel.day][sel.from]), values = st.data.values || [];
            var next = values[(values.indexOf(cur) + 1) % values.length];
            st.sel = { day: sel.day, from: a, to: a + size };
            setValue(next === cur ? values[0] : next);
        }

        // without a selection the fields are there but off, so a tap does not move the grid
        function timeField(edge) {
            var off = !st.sel;
            var wrap = calEl('div', 'dash-sched-time');
            wrap.appendChild(calEl('span', 'dash-sched-edge', edge === 'from' ? T.schedFrom : T.schedTo));
            var less = button('dash-sched-nudge', '−', function() {
                applyEdge(edge, Math.ceil(st.sel[edge] / SCHED_STEP) * SCHED_STEP - SCHED_STEP);
            });
            less.setAttribute('aria-label', T.schedEarlier);
            var input = calEl('input', 'dash-sched-clock');
            input.type = 'time';
            input.step = 60;
            if (!off) input.value = st.sel[edge] === 1440 ? '00:00' : minHm(st.sel[edge]); // an end at 00:00 is midnight
            input.setAttribute('aria-label', edge === 'from' ? T.schedFrom : T.schedTo);
            input.addEventListener('change', function() {
                if (!input.value) return;
                var v = hmMin(input.value);
                applyEdge(edge, edge === 'to' && v === 0 ? 1440 : v);
            });
            var more = button('dash-sched-nudge', '+', function() {
                applyEdge(edge, Math.floor(st.sel[edge] / SCHED_STEP) * SCHED_STEP + SCHED_STEP);
            });
            more.setAttribute('aria-label', T.schedLater);
            less.disabled = input.disabled = more.disabled = off;
            wrap.appendChild(less);
            wrap.appendChild(input);
            wrap.appendChild(more);
            return wrap;
        }

        function drawSel() {
            selBox.innerHTML = '';
            palette.innerHTML = '';
            var d = st.data;
            if (!d) return;
            var sel = st.sel;
            var v = sel ? valueOf(dayMinutes(sel.day)[sel.from]) : null;
            // the line of the selection keeps its height when empty: a tap does not move the grid
            var head = calEl('div', 'dash-sched-selhead');
            if (sel) {
                head.appendChild(calEl('span', 'dash-sched-selday', weekdayName(WEEK_DAYS.indexOf(sel.day))));
                if (!st.edit) head.appendChild(calEl('span', 'dash-sched-range', minHm(sel.from) + ' – ' + hmEnd(sel.to)));
                var tag = calEl('span', 'dash-sched-value', String(v));
                var c = colorOf(v);
                if (c) tag.style.setProperty('--seg', c); else tag.classList.add('neutral');
                head.appendChild(tag);
            } else if (st.edit) {
                head.appendChild(calEl('span', 'dash-sched-hint', T.schedPick));
            }
            selBox.appendChild(head);
            if (!st.edit) return;

            var times = calEl('div', 'dash-sched-times');
            times.appendChild(timeField('from'));
            times.appendChild(timeField('to'));
            selBox.appendChild(times);

            // the value of the selected stretch
            var values = (d.values || []).filter(function(x) { return x !== d.default; });
            values.push(d.default);
            values.forEach(function(x) {
                var b = button('dash-sched-swatch', String(x), function() { setValue(x); });
                var cx = colorOf(x);
                if (cx) b.style.setProperty('--seg', cx);
                else b.classList.add('neutral');
                if (sel && x === v) b.classList.add('active');
                b.setAttribute('aria-pressed', sel && x === v ? 'true' : 'false');
                b.disabled = !sel;
                palette.appendChild(b);
            });
            var add = button('dash-sched-swatch dash-sched-add', T.schedAdd, addStretch);
            add.disabled = !sel || sel.to - sel.from < 2 * SCHED_STEP;
            palette.appendChild(add);
            selBox.appendChild(palette);
        }

        // the selection on its line: the outline, and while editing its two handles
        function drawSelOn(line) {
            if (!st.sel || line.dataset.day !== st.sel.day) return;
            var box = calEl('div', 'dash-sched-sel');
            box.style.left = (st.sel.from / 1440 * 100) + '%';
            box.style.width = ((st.sel.to - st.sel.from) / 1440 * 100) + '%';
            line.appendChild(box);
            if (!st.edit) return;
            ['from', 'to'].forEach(function(edge) {
                var h = calEl('div', 'dash-sched-handle ' + edge);
                h.style.left = (st.sel[edge] / 1440 * 100) + '%';
                h.setAttribute('role', 'slider');
                h.setAttribute('aria-label', edge === 'from' ? T.schedFrom : T.schedTo);
                h.setAttribute('aria-valuetext', hmEnd(st.sel[edge]));
                h.dataset.edge = edge;
                line.appendChild(h);
            });
        }

        // dragging a handle moves an end, dragging the selection moves the whole stretch: the
        // hours show over the finger, in steps; the day is redrawn from where the drag began,
        // so going back undoes
        var drag = null, dragged = false, dragEnd = 0; // dragEnd: a click right after a drag is its end, not a tap
        function minuteAt(line, x) {
            var r = line.getBoundingClientRect();
            return Math.min(Math.max(x - r.left, 0), r.width) / r.width * 1440;
        }
        grid.addEventListener('pointerdown', function(ev) {
            if (!st.edit || !st.sel || !ev.target.closest) return;
            var h = ev.target.closest('.dash-sched-handle');
            var body = !h && ev.target.closest('.dash-sched-sel');
            if (!h && !body) return;
            ev.preventDefault();
            dragged = false;
            drag = { edge: h ? h.dataset.edge : null, base: st.edit[st.sel.day].slice(), sel: st.sel, id: ev.pointerId,
                start: body ? minuteAt(body.parentNode, ev.clientX) : 0 };
            try { grid.setPointerCapture(ev.pointerId); } catch (e) { /* an older browser: the drag ends at the edge */ }
            el.classList.add('dragging');
        });
        grid.addEventListener('pointermove', function(ev) {
            if (!drag || ev.pointerId !== drag.id) return;
            var line = grid.querySelector('.dash-sched-line[data-day="' + drag.sel.day + '"]');
            if (!line) return;
            var m = minuteAt(line, ev.clientX), moved;
            if (drag.edge) {
                moved = moveEdge(drag.base, drag.sel, drag.edge, Math.round(m / SCHED_STEP) * SCHED_STEP);
            } else {
                moved = moveStretch(drag.base, drag.sel, Math.round((m - drag.start) / SCHED_STEP) * SCHED_STEP);
            }
            if (moved.sel.from !== drag.sel.from || moved.sel.to !== drag.sel.to) dragged = true;
            st.edit[drag.sel.day] = moved.arr;
            st.sel = moved.sel;
            drawGrid();
            drawSel();
            line = grid.querySelector('.dash-sched-line[data-day="' + st.sel.day + '"]');
            var at = drag.edge ? st.sel[drag.edge] : (st.sel.from + st.sel.to) / 2;
            var tip = calEl('div', 'dash-sched-tip', drag.edge ? hmEnd(at) : minHm(st.sel.from) + '\u2013' + hmEnd(st.sel.to));
            tip.style.left = (at / 1440 * 100) + '%';
            line.appendChild(tip);
        });
        function endDrag(ev) {
            if (!drag || ev.pointerId !== drag.id) return;
            if (dragged) dragEnd = Date.now();
            drag = null;
            dragged = false;
            el.classList.remove('dragging');
            drawGrid();
        }
        grid.addEventListener('pointerup', endDrag);
        grid.addEventListener('pointercancel', endDrag);

        // a tap on a line selects the stretch under it (a click: scrolling the page selects nothing)
        grid.addEventListener('click', function(ev) {
            if (Date.now() - dragEnd < 400) return;
            if (!st.data || drag || (ev.target.closest && ev.target.closest('.dash-sched-handle'))) return;
            var line = ev.target.closest && ev.target.closest('.dash-sched-line');
            if (!line || !grid.contains(line)) return;
            var r = line.getBoundingClientRect();
            var m = Math.min(1439, Math.max(0, Math.floor((ev.clientX - r.left) / r.width * 1440)));
            var run = runAt(dayMinutes(line.dataset.day), m);
            var same = st.sel && st.sel.day === line.dataset.day && st.sel.from === run.from && st.sel.to === run.to;
            st.sel = same && !st.edit ? null : { day: line.dataset.day, from: run.from, to: run.to };
            drawGrid();
            drawSel();
        });

        // when a window of the module applies besides the week: holidays, dates
        function fixedWhen(f) {
            var list = [].concat(f.every || f.date || f.dates || []);
            return list.map(function(e) {
                if (e === 'holiday') return T.schedHoliday;
                var m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(String(e));
                return m ? +m[3] + '.' + m[2] + '.' + m[1] : String(e);
            }).join(', ');
        }

        function drawFoot() {
            foot.innerHTML = '';
            var d = st.data;
            if (!d) return;
            if (d.fixed && d.fixed.length) {
                var fx = calEl('div', 'dash-sched-fixed');
                fx.appendChild(calEl('span', 'dash-sched-fixed-title', T.schedFixed));
                d.fixed.forEach(function(f) {
                    var hours = Array.isArray(f.hours) ? f.hours.join(', ') : (f.hours || f.time || '');
                    var item = calEl('span', 'dash-sched-fixed-item', fixedWhen(f) + (hours ? ' ' + String(hours).replace('-', '\u2013') : '') + ': ');
                    var tag = calEl('span', 'dash-sched-value dash-sched-fixed-value', String(f.value));
                    var c = colorOf(f.value);
                    if (c) tag.style.setProperty('--seg', c); else tag.classList.add('neutral');
                    item.appendChild(tag);
                    fx.appendChild(item);
                });
                foot.appendChild(fx);
            }
            if (d.omitted && d.omitted.length) foot.appendChild(calEl('div', 'dash-sched-note', T.schedOmitted.replace('{values}', function() { return d.omitted.join(', '); })));
            if (st.saving) foot.appendChild(calEl('div', 'dash-sched-note', T.schedSaving));
            if (d.edited && d.by) foot.appendChild(calEl('div', 'dash-sched-note', fill(T.schedSavedBy, whoWhen(d.by, d.byName, d.at, true))));
            if (!d.editable) foot.appendChild(calEl('div', 'dash-sched-note', T.schedViewOnly));
        }

        function draw() {
            el.classList.toggle('editing', !!st.edit);
            drawTools();
            drawSel();
            drawGrid();
            drawFoot();
        }

        function startEdit() {
            var d = st.data;
            st.edit = {};
            WEEK_DAYS.forEach(function(day) { st.edit[day] = toMinutes((d.week || {})[day]); });
            st.base = d.version;
            draw();
        }

        function save(action) {
            if (st.busy) return;
            var value = { version: st.base };
            if (action === 'set') {
                value.week = {};
                WEEK_DAYS.forEach(function(day) { value.week[day] = toIntervals(st.edit[day]); });
            }
            st.busy = true;
            fetch('/api/dashboard/' + dashId + '/action', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ widgetId: w.id, action: action, value: value, actionId: newActionId(), issuedAt: issuedAt() })
            }).then(learnClock).then(function(resp) {
                return resp.json().catch(function() { return {}; }).then(function(data) { return { status: resp.status, data: data }; });
            }).then(function(r) {
                st.busy = false;
                if (r.status === 200 && r.data.success && r.data.value && r.data.value.write != null) {
                    // a CLU's scheduler writes in the background: show the edit until the outcome comes
                    st.data.week = value.week;
                    st.edit = null;
                    st.sel = null;
                    st.saving = { id: r.data.value.write, timer: setTimeout(function() { savedAs({ ok: false, why: 'timeout' }); }, 60000) };
                    draw();
                } else if (r.status === 200 && r.data.success) {
                    VCLU.showToast(T.schedSaved, 'success');
                    st.edit = null;
                    st.sel = null;
                    load();
                } else if (r.data.reason === 'expired') {
                    VCLU.showToast(T.expired, 'warning');
                } else if (r.status === 409) {
                    VCLU.showToast(T.schedConflict, 'warning');
                    st.edit = null;
                    if (r.data.week) { r.data.week.editable = st.data.editable; st.data = r.data.week; }
                    load();
                } else {
                    VCLU.showToast((r.data && r.data.error) || ('HTTP ' + r.status), 'danger');
                }
            }).catch(function() {
                st.busy = false;
                VCLU.showToast(T.schedSaveFailed, 'danger');
            });
        }

        // the outcome of a CLU scheduler's write: saved, or why it was not
        function savedAs(out) {
            if (!st.saving) return;
            clearTimeout(st.saving.timer);
            st.saving = null;
            if (out.ok) VCLU.showToast(T.schedSaved, 'success');
            else VCLU.showToast(out.why === 'changed' ? T.schedChangedOnClu : out.why === 'not written' ? T.schedNotWritten : T.schedNoAnswer, 'warning');
            load();
        }

        function load() {
            var my = ++st.seq;
            fetch('/api/dashboard/' + dashId + '/schedule?widget=' + encodeURIComponent(w.id)).then(function(resp) {
                return resp.json().catch(function() { return {}; }).then(function(data) {
                    if (!resp.ok) return { error: (data && data.error) || ('HTTP ' + resp.status) };
                    return data;
                });
            }).then(function(data) {
                if (my !== st.seq) return;
                if (data.error) {
                    el.classList.add('has-error');
                    foot.textContent = data.error;
                    return;
                }
                el.classList.remove('has-error');
                st.data = data;
                drawRun(st.last || data);
                if (!st.edit) draw();
            }).catch(function() {
                if (my === st.seq) el.classList.add('has-error');
            });
        }

        // a click outside the bars and the editor's controls, or Esc, clears the selection
        function unselect() {
            if (!st.sel || drag) return;
            st.sel = null;
            drawGrid();
            drawSel();
        }
        function onDocClick(ev) {
            if (!el.isConnected) { document.removeEventListener('click', onDocClick, true); return; }
            var t = ev.target;
            if (!t || !t.closest || Date.now() - dragEnd < 400) return;
            if (t.closest('.dash-sched-line') && grid.contains(t)) return;
            if (selBox.contains(t) || tools.contains(t)) return;
            unselect();
        }
        function onKey(ev) {
            if (!el.isConnected) { document.removeEventListener('keydown', onKey); return; }
            if (ev.key === 'Escape') unselect();
        }
        document.addEventListener('click', onDocClick, true);
        document.addEventListener('keydown', onKey);

        schedules[w.id] = {
            refresh: load,
            // another save (a second tab, the app) shows here, unless this one is being edited
            values: function(v) {
                if (v) { st.last = v; drawRun(v); }
                if (st.saving) {
                    if (v && v.write && v.write.id === st.saving.id && v.write.ok != null) savedAs(v.write);
                    return;
                }
                // also before a first week (a CLU's plan still being read): once per version
                if (!v || v.version == null || st.edit || v.version === st.seen) return;
                st.seen = v.version;
                if (!st.data || v.version !== st.data.version) load();
            }
        };
        load();
    }

    // An id for an action a client may send again (action_replay.go)
    function newActionId() {
        if (window.crypto && crypto.randomUUID) return crypto.randomUUID();
        var b = new Uint8Array(16);
        (window.crypto || window.msCrypto).getRandomValues(b);
        b[6] = (b[6] & 0x0f) | 0x40;
        b[8] = (b[8] & 0x3f) | 0x80;
        var h = Array.prototype.map.call(b, function(x) { return (x + 0x100).toString(16).slice(1); }).join('');
        return h.slice(0, 8) + '-' + h.slice(8, 12) + '-' + h.slice(12, 16) + '-' + h.slice(16, 20) + '-' + h.slice(20);
    }

    // ---- Calendar widget: a month grid and the day of a tapped date ----
    var calendars = {}; // widgetId -> {refresh}

    function pad2(n) { return (n < 10 ? '0' : '') + n; }
    function ymd(d) { return d.getFullYear() + '-' + pad2(d.getMonth() + 1) + '-' + pad2(d.getDate()); }
    function parseYmd(s) { var p = s.split('-'); return new Date(+p[0], +p[1] - 1, +p[2]); }
    function addDays(d, n) { return new Date(d.getFullYear(), d.getMonth(), d.getDate() + n); }
    // times in the house's zone (sent by the server), so a viewer abroad sees the house's clock
    function hhmm(ts, zone) {
        var o = {hour: '2-digit', minute: '2-digit'};
        if (zone) o.timeZone = zone;
        try { return new Date(ts * 1000).toLocaleTimeString(locale, o); }
        catch (e) { return new Date(ts * 1000).toLocaleTimeString(locale, {hour: '2-digit', minute: '2-digit'}); }
    }
    function zoneHour(ts, zone) {
        try { return +new Date(ts * 1000).toLocaleString('en-GB', {hour: '2-digit', hour12: false, timeZone: zone || undefined}) % 24; }
        catch (e) { return new Date(ts * 1000).getHours(); }
    }

    var calHues = [168, 215, 32, 280, 340, 95];
    function calHue(id) {
        var h = 0;
        for (var i = 0; i < id.length; i++) h = (h * 31 + id.charCodeAt(i)) % 9973;
        return calHues[h % calHues.length];
    }

    function calEl(tag, cls, text) {
        var e = document.createElement(tag);
        if (cls) e.className = cls;
        if (text != null) e.textContent = text;
        return e;
    }

    function calIconBtn(icon, title, onClick) {
        var b = calEl('button', 'dash-cal-btn');
        b.type = 'button';
        b.title = title;
        b.setAttribute('aria-label', title);
        b.innerHTML = '<i class="bi bi-' + icon + '"></i>';
        b.addEventListener('click', function(ev) { ev.stopPropagation(); onClick(); });
        return b;
    }

    // One listener for all calendars: closes an open options menu on a click outside it
    // (a listener per render would keep every replaced widget alive).
    var calMenusListening = false;
    function closeCalMenus(ev) {
        document.querySelectorAll('.dash-cal-menu-wrap').forEach(function(wrap) {
            var menu = wrap.querySelector('.dash-cal-menu');
            if (menu && !menu.hidden && !wrap.contains(ev.target)) {
                menu.hidden = true;
                wrap.querySelector('.dash-cal-btn').setAttribute('aria-expanded', 'false');
            }
        });
    }

    function renderCalendar(el, w, head) {
        el.classList.add('dash-widget-calendar');
        el.style.cursor = 'default';
        if (!w.span) el.style.gridColumn = '1 / -1';

        // the browser's date until the first answer brings the house's (another zone, a wrong clock)
        var today = ymd(new Date());
        var st = { view: w.view === 'day' ? 'day' : 'month', day: today, month: today.slice(0, 7) + '-01', data: null, today: today, seq: 0 };
        function tm(ts) { return hhmm(ts, st.data && st.data.zone); }
        // What to show besides events: what Lua allows (the server sends nothing else),
        // the viewer's choice kept per device
        var showKey = 'vclu.cal.' + dashId + '.' + w.id;
        var allowed = { holidays: w.holidays !== false, namedays: !!w.namedays, sun: w.sun !== false };
        st.show = { holidays: allowed.holidays, namedays: allowed.namedays, sun: allowed.sun };
        try {
            var saved = JSON.parse(localStorage.getItem(showKey) || 'null');
            if (saved) {
                ['holidays', 'namedays', 'sun'].forEach(function(k) {
                    if (allowed[k] && typeof saved[k] === 'boolean') st.show[k] = saved[k];
                });
            }
        } catch (e) { /* no storage: defaults */ }
        var rel = (window.Intl && Intl.RelativeTimeFormat) ? new Intl.RelativeTimeFormat(locale, {numeric: 'auto'}) : null;
        var cap = function(t) { return t.charAt(0).toUpperCase() + t.slice(1); };

        var bar = calEl('div', 'dash-cal-bar');
        var nav = calEl('div', 'dash-cal-nav');
        var title = calEl('div', 'dash-cal-title');
        nav.appendChild(calIconBtn('chevron-left', T.earlier, function() { step(-1); }));
        nav.appendChild(title);
        nav.appendChild(calIconBtn('chevron-right', T.later, function() { step(1); }));
        var tools = calEl('div', 'dash-cal-tools');
        var todayBtn = calEl('button', 'dash-cal-today', T.goToday);
        todayBtn.type = 'button';
        todayBtn.addEventListener('click', function() { st.day = st.today; st.month = st.day.slice(0, 7) + '-01'; load(); });
        var seg = calEl('div', 'dash-cal-seg');
        var segMonth = calIconBtn('calendar3', T.month, function() { st.view = 'month'; st.month = st.day.slice(0, 7) + '-01'; load(); });
        var segDay = calIconBtn('calendar-day', T.day, function() { st.view = 'day'; load(); });
        seg.appendChild(segMonth);
        seg.appendChild(segDay);
        var menuWrap = calEl('div', 'dash-cal-menu-wrap');
        var menu = calEl('div', 'dash-cal-menu');
        menu.hidden = true;
        function optionRow(key) {
            var b = calEl('button', 'dash-cal-opt');
            b.type = 'button';
            b.setAttribute('role', 'switch');
            b.appendChild(calEl('span', 'dash-cal-opt-label', T[key]));
            b.appendChild(calEl('span', 'dash-cal-opt-switch'));
            function sync() { b.setAttribute('aria-checked', st.show[key] ? 'true' : 'false'); }
            sync();
            b.addEventListener('click', function(ev) {
                ev.stopPropagation();
                st.show[key] = !st.show[key];
                sync();
                try { localStorage.setItem(showKey, JSON.stringify(st.show)); } catch (e) { /* per session only */ }
                if (st.data) draw();
            });
            return b;
        }
        ['holidays', 'namedays', 'sun'].forEach(function(k) { if (allowed[k]) menu.appendChild(optionRow(k)); });
        var menuBtn = calIconBtn('sliders', T.show, function() {
            menu.hidden = !menu.hidden;
            menuBtn.setAttribute('aria-expanded', menu.hidden ? 'false' : 'true');
        });
        menuBtn.setAttribute('aria-haspopup', 'true');
        menuBtn.setAttribute('aria-expanded', 'false');
        if (!calMenusListening) {
            document.addEventListener('click', closeCalMenus);
            calMenusListening = true;
        }
        menuWrap.appendChild(menuBtn);
        menuWrap.appendChild(menu);
        if (menu.childNodes.length) tools.appendChild(menuWrap);
        tools.appendChild(todayBtn);
        tools.appendChild(seg);
        bar.appendChild(head);
        bar.appendChild(nav);
        bar.appendChild(tools);
        var body = calEl('div', 'dash-cal-body');
        el.appendChild(bar);
        el.appendChild(body);

        function step(n) {
            if (st.view === 'day') {
                st.day = ymd(addDays(parseYmd(st.day), n));
            } else {
                var m = parseYmd(st.month);
                st.month = ymd(new Date(m.getFullYear(), m.getMonth() + n, 1));
            }
            load();
        }

        function range() {
            if (st.view === 'day') return [st.day, st.day];
            var first = parseYmd(st.month);
            var start = addDays(first, -((first.getDay() + 6) % 7)); // Monday
            return [ymd(start), ymd(addDays(start, 41))];
        }

        function load() {
            var r = range();
            var my = ++st.seq;
            segMonth.classList.toggle('active', st.view === 'month');
            segDay.classList.toggle('active', st.view === 'day');
            var url = '/api/dashboard/' + dashId + '/calendar?widget=' + encodeURIComponent(w.id) + '&from=' + r[0] + '&to=' + r[1] + '&skipped=1';
            // a refused request (400, 403, 404) carries {error}: shown in the widget
            fetch(url).then(function(resp) {
                return resp.json().catch(function() { return {}; }).then(function(data) {
                    if (!resp.ok) return { error: (data && data.error) || ('HTTP ' + resp.status) };
                    return data;
                });
            }).then(function(data) {
                if (my !== st.seq) return; // a later request (navigation, refresh) supersedes it
                // the house's today: the first answer, or midnight on a wall tablet; a view left
                // on today follows it
                if (data.today && data.today !== st.today) {
                    var prev = st.today;
                    st.today = data.today;
                    var moved = false;
                    if (st.day === prev) { st.day = data.today; moved = st.view === 'day'; }
                    if (st.month === prev.slice(0, 7) + '-01') {
                        st.month = data.today.slice(0, 7) + '-01';
                        moved = moved || (st.view === 'month' && st.month !== prev.slice(0, 7) + '-01');
                    }
                    if (moved) { load(); return; }
                }
                st.data = data;
                draw();
            }).catch(function() {
                if (my !== st.seq) return;
                el.classList.add('has-error');
                body.textContent = '';
                var e = calEl('div', 'dash-cal-empty', '!');
                e.title = T.noConnection;
                body.appendChild(e);
            });
        }

        function itemsOn(date) {
            var out = [];
            var items = (st.data && st.data.items) || [];
            for (var i = 0; i < items.length; i++) {
                var it = items[i];
                if (it.date <= date && (it.last || it.date) >= date) out.push(it);
            }
            return out;
        }

        function dayInfo(date) {
            var days = (st.data && st.data.days) || [];
            for (var i = 0; i < days.length; i++) if (days[i].date === date) return days[i];
            return null;
        }

        function draw() {
            body.textContent = '';
            el.classList.toggle('has-error', !!(st.data && st.data.error));
            if (st.data && st.data.error) {
                body.appendChild(calEl('div', 'dash-cal-empty', st.data.error));
                setState(el, 'unknown', T.unknown);
                return;
            }
            if (st.view === 'day') drawDay(); else drawMonth();
            drawState();
        }

        // The state line: today's next event, when the shown range has today
        function drawState() {
            var r = range();
            if (st.today < r[0] || st.today > r[1]) return;
            var now = Date.now() / 1000, next = null, allDay = null;
            itemsOn(st.today).forEach(function(it) {
                if (it.allDay) { allDay = allDay || it; return; }
                if ((it.ends || it.at) >= now && (!next || it.at < next.at)) next = it;
            });
            if (next) setState(el, 'value', tm(next.at) + ' ' + next.title);
            else if (allDay) setState(el, 'value', allDay.title);
            else setState(el, 'off', T.nothingToday);
        }

        function drawMonth() {
            var m = parseYmd(st.month);
            title.textContent = cap(m.toLocaleDateString(locale, {month: 'long', year: 'numeric'}));
            var now = st.today;
            var grid = calEl('div', 'dash-cal-month');
            var start = parseYmd(range()[0]);
            for (var i = 0; i < 7; i++) {
                grid.appendChild(calEl('div', 'dash-cal-wd', addDays(start, i).toLocaleDateString(locale, {weekday: 'short'})));
            }
            for (var c = 0; c < 42; c++) {
                var d = addDays(start, c);
                var date = ymd(d);
                var info = dayInfo(date) || {};
                var cell = calEl('button', 'dash-cal-cell');
                cell.type = 'button';
                if (d.getMonth() !== m.getMonth()) cell.classList.add('other');
                if (date === now) cell.classList.add('today');
                if (info.holiday && st.show.holidays) cell.classList.add('holiday');
                else if (d.getDay() === 0 || d.getDay() === 6) cell.classList.add('weekend');
                cell.appendChild(calEl('span', 'dash-cal-num', String(d.getDate())));
                if (info.holidayName && st.show.holidays) cell.appendChild(calEl('span', 'dash-cal-holname', info.holidayName));
                var its = itemsOn(date).filter(function(x) { return !x.skipped; });
                var list = calEl('div', 'dash-cal-chips');
                for (var k = 0; k < its.length && k < 3; k++) {
                    var chip = calEl('div', 'dash-cal-chip' + (its[k].paused ? ' paused' : ''), its[k].title);
                    chip.style.setProperty('--hue', calHue(its[k].id));
                    if (!its[k].allDay) chip.title = tm(its[k].at) + ' ' + its[k].title;
                    list.appendChild(chip);
                }
                // the server sends three events a day and the day's count
                var total = info.count != null ? Math.max(info.count, its.length) : its.length;
                var shown = Math.min(its.length, 3);
                if (total > shown) list.appendChild(calEl('div', 'dash-cal-more', '+' + (total - shown)));
                cell.appendChild(list);
                if (its.length) cell.setAttribute('aria-label', d.toLocaleDateString(locale) + ': ' + its.map(function(x) { return x.title; }).join(', '));
                cell.addEventListener('click', (function(dt) {
                    return function() { st.day = dt; st.view = 'day'; load(); };
                })(date));
                grid.appendChild(cell);
            }
            body.appendChild(grid);
        }

        function drawDay() {
            var d = parseYmd(st.day);
            var info = dayInfo(st.day) || {};
            title.textContent = cap(d.toLocaleDateString(locale, {weekday: 'long', day: 'numeric', month: 'long'}));
            if (rel && st.data.today) {
                var diff = Math.round((d - parseYmd(st.data.today)) / 86400000);
                if (Math.abs(diff) <= 1) title.textContent = cap(rel.format(diff, 'day')) + ', ' + d.toLocaleDateString(locale, {day: 'numeric', month: 'long'});
            }
            var wrap = calEl('div', 'dash-cal-day');
            var notes = calEl('div', 'dash-cal-notes');
            if (info.holidayName && st.show.holidays) {
                var hol = calEl('div', 'dash-cal-note holiday');
                hol.appendChild(calEl('i', 'bi bi-flag-fill'));
                hol.appendChild(document.createTextNode(info.holidayName));
                notes.appendChild(hol);
            }
            if ((info.sunrise || info.polar) && st.show.sun) {
                var sn = calEl('div', 'dash-cal-note sun');
                if (info.polar) {
                    sn.appendChild(calEl('i', 'bi bi-sun'));
                    sn.appendChild(document.createTextNode(info.polar === 'day' ? T.polarDay : T.polarNight));
                } else {
                    sn.appendChild(calEl('i', 'bi bi-sunrise'));
                    sn.appendChild(document.createTextNode(tm(info.sunrise)));
                    sn.appendChild(calEl('i', 'bi bi-sunset dash-cal-note-gap'));
                    sn.appendChild(document.createTextNode(tm(info.sunset)));
                }
                notes.appendChild(sn);
            }
            if (info.namedays && info.namedays.length && st.show.namedays) {
                var nd = calEl('div', 'dash-cal-note');
                nd.appendChild(calEl('i', 'bi bi-balloon'));
                nd.appendChild(calEl('span', 'dash-cal-note-label', T.namedays + ':'));
                nd.appendChild(document.createTextNode(' ' + info.namedays.join(', ')));
                notes.appendChild(nd);
            }
            if (notes.childNodes.length) wrap.appendChild(notes);
            if (st.data.schedules && st.data.schedules.length) wrap.appendChild(drawSchedules(st.data.schedules, st.day === st.data.today));
            var editable = !!st.data.editable;
            var its = itemsOn(st.day);
            if (!editable) its = its.filter(function(x) { return !x.skipped; });
            // who may edit gets every event as a row, with its buttons
            var allDay = editable ? [] : its.filter(function(x) { return x.allDay; });
            var timed = editable ? its : its.filter(function(x) { return !x.allDay; });
            if (editable) wrap.appendChild(st.form ? eventForm(st.form) : calEl('div', 'dash-cal-addrow'));
            if (editable && !st.form) wrap.lastChild.appendChild(button('dash-cal-today', '+ ' + T.calAdd, function() { st.form = { date: st.day }; draw(); }));
            if (allDay.length) {
                var row = calEl('div', 'dash-cal-allday');
                allDay.forEach(function(it) {
                    var chip = calEl('div', 'dash-cal-chip' + (it.paused ? ' paused' : ''), it.title);
                    chip.style.setProperty('--hue', calHue(it.id));
                    row.appendChild(chip);
                });
                wrap.appendChild(row);
            }
            var nowTs = Date.now() / 1000;
            var isToday = st.day === st.data.today;
            var lineDrawn = false;
            var listEl = calEl('div', 'dash-cal-list');
            function nowLine() {
                var l = calEl('div', 'dash-cal-now');
                l.appendChild(calEl('span', null, tm(nowTs)));
                listEl.appendChild(l);
                lineDrawn = true;
            }
            timed.forEach(function(it) {
                if (isToday && !lineDrawn && it.at > nowTs) nowLine();
                var row = calEl('div', 'dash-cal-item');
                row.style.setProperty('--hue', calHue(it.id));
                if (it.ends ? it.ends <= nowTs : it.at < nowTs) row.classList.add('past');
                if (it.at <= nowTs && it.ends && it.ends > nowTs) row.classList.add('now');
                if (it.paused) row.classList.add('paused');
                if (it.skipped) row.classList.add('skipped');
                var time = it.allDay ? T.calAllDay : tm(it.at) + (it.ends ? '–' + tm(it.ends) : '');
                row.appendChild(calEl('div', 'dash-cal-time', time));
                var name = calEl('div', 'dash-cal-name');
                if (it.icon) {
                    var ic = calEl('i', 'bi bi-' + String(it.icon).replace(/[^a-z0-9-]/gi, ''));
                    name.appendChild(ic);
                }
                name.appendChild(document.createTextNode(it.title));
                if (it.added && it.added.by) {
                    name.appendChild(calEl('span', 'dash-cal-added', fill(T.calAddedBy, whoWhen(it.added.by, it.added.byName, it.added.at))));
                }
                row.appendChild(name);
                if (editable) { row.classList.add('editable'); row.appendChild(itemActions(it)); }
                listEl.appendChild(row);
            });
            if (isToday && !lineDrawn && timed.length) nowLine();
            if (!its.length && !(st.data.schedules && st.data.schedules.length)) {
                var empty = calEl('div', 'dash-cal-empty');
                empty.innerHTML = '<i class="bi bi-calendar-check"></i>';
                wrap.appendChild(empty);
            }
            wrap.appendChild(listEl);
            body.appendChild(wrap);
        }

        function button(cls, text, onClick) {
            var b = calEl('button', cls, text);
            b.type = 'button';
            b.addEventListener('click', function(ev) { ev.stopPropagation(); onClick(); });
            return b;
        }

        // An action on the calendar (add, update, remove, skip, unskip); the range again after it
        function calAction(action, value, done) {
            fetch('/api/dashboard/' + dashId + '/action', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ widgetId: w.id, action: action, value: value, actionId: newActionId(), issuedAt: issuedAt() })
            }).then(learnClock).then(function(resp) {
                return resp.json().catch(function() { return {}; }).then(function(data) { return { ok: resp.ok, data: data, status: resp.status }; });
            }).then(function(r) {
                if (r.ok && r.data.success) {
                    if (done) done();
                    load();
                } else if (r.data.reason === 'expired') {
                    VCLU.showToast(T.expired, 'warning');
                } else {
                    VCLU.showToast((r.data && r.data.error) || ('HTTP ' + r.status), 'danger');
                }
            }).catch(function() { VCLU.showToast(T.calFailed, 'danger'); });
        }

        // Skip or bring back a day of any event; change or remove a person's own one
        function itemActions(it) {
            var box = calEl('div', 'dash-cal-actions');
            if (it.skipped) {
                box.appendChild(calIconBtn('arrow-counterclockwise', T.calUnskip, function() { calAction('unskip', { id: it.id, date: st.day }); }));
            } else {
                box.appendChild(calIconBtn('slash-circle', T.calSkip, function() { calAction('skip', { id: it.id, date: st.day }); }));
            }
            if (it.source === 'user' && it.edit) {
                box.appendChild(calIconBtn('pencil', T.calEditEvent, function() {
                    var f = { id: it.id, title: it.edit.title, date: it.edit.date || st.day, time: it.edit.time,
                        duration: it.edit.duration, every: it.edit.every, from: it.edit.from, to: it.edit.to };
                    st.form = f;
                    draw();
                }));
                var del = calIconBtn('trash', T.calRemove, function() {
                    // the second tap removes: no dialog in a wall tablet's page
                    if (!del.classList.contains('armed')) {
                        del.classList.add('armed');
                        setTimeout(function() { del.classList.remove('armed'); }, 3000);
                        return;
                    }
                    calAction('remove', { id: it.id });
                });
                box.appendChild(del);
            }
            return box;
        }

        function minutesOf(t) { var p = (t || '').split(':'); return p.length === 2 ? +p[0] * 60 + +p[1] : null; }
        function durationText(min) { return (min >= 60 ? Math.floor(min / 60) + 'h' : '') + (min % 60 ? (min % 60) + 'm' : ''); }
        function durationMin(d) {
            var m = /^(?:(\d+)h)?(?:(\d+)m)?$/.exec(d || '');
            return m && (m[1] || m[2]) ? (+(m[1] || 0)) * 60 + (+(m[2] || 0)) : null;
        }
        var DAY_CODES = ['su', 'mo', 'tu', 'we', 'th', 'fr', 'sa'];

        // Adding or changing a person's own event: title, all day or from-to, repeat
        function eventForm(f) {
            var box = calEl('form', 'dash-cal-form');
            var title = calEl('input', 'dash-cal-input');
            title.type = 'text';
            title.maxLength = 80;
            title.placeholder = T.calTitle;
            title.value = f.title || '';
            var allDay = calEl('input');
            allDay.type = 'checkbox';
            allDay.checked = !!f.id && !f.time; // a new event starts timed
            var fromT = calEl('input', 'dash-cal-input');
            fromT.type = 'time';
            fromT.value = f.time || '10:00';
            var toT = calEl('input', 'dash-cal-input');
            toT.type = 'time';
            var dm = durationMin(f.duration);
            toT.value = minHm((minutesOf(fromT.value) + (dm == null ? 60 : dm)) % 1440);
            var repeat = calEl('select', 'dash-cal-input');
            [['none', T.calOnce], ['day', T.calDaily], ['week', T.calWeekly]].forEach(function(o) {
                var opt = calEl('option', null, o[1]);
                opt.value = o[0];
                repeat.appendChild(opt);
            });
            repeat.value = f.every === 'day' ? 'day' : (f.every ? 'week' : 'none');
            function sync() { fromT.disabled = toT.disabled = allDay.checked; }
            allDay.addEventListener('change', sync);
            sync();
            var allLabel = calEl('label', 'dash-cal-check');
            allLabel.appendChild(allDay);
            allLabel.appendChild(document.createTextNode(' ' + T.calAllDay));
            var times = calEl('div', 'dash-cal-form-row');
            times.appendChild(allLabel);
            times.appendChild(fromT);
            times.appendChild(calEl('span', null, '–'));
            times.appendChild(toT);
            times.appendChild(repeat);
            var buttons = calEl('div', 'dash-cal-form-row');
            buttons.appendChild(button('dash-cal-today', T.schedCancel, function() { st.form = null; draw(); }));
            var save = button('dash-cal-today dash-sched-save', T.schedSave, function() { submit(); });
            buttons.appendChild(save);
            box.appendChild(title);
            box.appendChild(times);
            box.appendChild(buttons);
            box.addEventListener('submit', function(ev) { ev.preventDefault(); submit(); });
            function submit() {
                var day = f.date || st.day;
                var v = { title: title.value.trim() };
                if (!v.title) { title.focus(); return; }
                if (!allDay.checked) {
                    var a = minutesOf(fromT.value), b = minutesOf(toT.value);
                    if (a == null || b == null) return;
                    var len = (b - a + 1440) % 1440;
                    v.time = fromT.value;
                    if (len > 0) v.duration = durationText(len);
                }
                if (repeat.value === 'none') v.date = day;
                else {
                    v.every = repeat.value === 'day' ? 'day' : DAY_CODES[parseYmd(day).getDay()];
                    v.from = f.from || day;
                    if (f.to) v.to = f.to;
                }
                if (f.id) v.id = f.id;
                calAction(f.id ? 'update' : 'add', v, function() { st.form = null; });
            }
            setTimeout(function() { title.focus(); }, 0);
            return box;
        }

        // A schedule as a 24 h bar: one segment per value, the current time marked
        function drawSchedules(list, isToday) {
            var box = calEl('div', 'dash-cal-sched');
            var nowTs = Date.now() / 1000;
            list.forEach(function(sc) {
                var segs = sc.segments || [];
                if (!segs.length) return;
                var start = segs[0].from, span = segs[segs.length - 1].to - start;
                var row = calEl('div', 'dash-cal-sched-row');
                row.appendChild(calEl('div', 'dash-cal-sched-title', sc.title || sc.id));
                var bar = calEl('div', 'dash-cal-sched-bar');
                // with colours set, a value without one is neutral (e.g. "closed")
                var anyColor = segs.some(function(x) { return !!x.color; });
                segs.forEach(function(sg) {
                    var seg = calEl('div', 'dash-cal-seg-v', sg.value);
                    seg.style.left = ((sg.from - start) / span * 100) + '%';
                    seg.style.width = ((sg.to - sg.from) / span * 100) + '%';
                    var c = resolveColor(sg.color);
                    if (c) seg.style.setProperty('--seg', c);
                    else if (anyColor) seg.classList.add('neutral');
                    else seg.style.setProperty('--seg', 'hsl(' + calHue(sg.value) + ', 55%, 50%)');
                    seg.title = sg.value + '  ' + tm(sg.from) + '\u2013' + tm(sg.to);
                    if (isToday && sg.from <= nowTs && sg.to > nowTs) seg.classList.add('now');
                    bar.appendChild(seg);
                });
                if (isToday && nowTs >= start && nowTs < start + span) {
                    var mark = calEl('div', 'dash-cal-sched-now');
                    mark.style.left = ((nowTs - start) / span * 100) + '%';
                    bar.appendChild(mark);
                }
                row.appendChild(bar);
                box.appendChild(row);
            });
            var ticks = calEl('div', 'dash-cal-sched-ticks');
            ticks.appendChild(calEl('div'));
            var axis = calEl('div', 'dash-cal-sched-axis');
            // ticks at 0, 6, 12, 18 and 24 on the house's clock: a DST day has 23 or 25 hours
            var first = list.filter(function(sc) { return sc.segments && sc.segments.length; })[0];
            if (first) {
                var segs0 = first.segments, d0 = segs0[0].from, span0 = segs0[segs0.length - 1].to - d0;
                var zone = st.data && st.data.zone;
                var addTick = function(label, at) {
                    var t = calEl('span', null, label);
                    t.style.left = ((at - d0) / span0 * 100) + '%';
                    axis.appendChild(t);
                };
                for (var at = d0; at < d0 + span0; at += 3600) {
                    var h = zoneHour(at, zone);
                    if (h % 6 === 0) addTick(pad2(h), at);
                }
                addTick('24', d0 + span0);
            }
            ticks.appendChild(axis);
            box.appendChild(ticks);
            return box;
        }

        // the minute's refresh leaves an open form alone; navigation and saving load anyway
        calendars[w.id] = { refresh: function() { if (!st.form) load(); } };
        load();
        startChartTimer('cal-' + w.id, load, 60000);
    }

    function renderGroup(w) {
        var el = document.createElement('div');
        el.className = 'dash-group-label';
        if (w.icon) {
            el.innerHTML = '<span class="dash-group-icon"><i class="bi bi-' + esc(w.icon) + '"></i></span>';
        }
        el.innerHTML += esc(w.label);
        return el;
    }

    // ---- Cover widget ----

    function renderCover(el, w) {

        var controls = document.createElement('div');
        controls.className = 'dash-cover-controls';

        var btnOpen = document.createElement('button');
        btnOpen.className = 'dash-cover-btn' + (w.state === 1 ? ' active' : '');
        btnOpen.innerHTML = '<i class="bi bi-chevron-up"></i>';
        btnOpen.addEventListener('click', function(e) {
            e.stopPropagation();
            executeAction(w.id, 'open');
        });

        var btnStop = document.createElement('button');
        btnStop.className = 'dash-cover-btn' + (w.state === 0 || w.state == null ? ' active' : '');
        btnStop.innerHTML = '<i class="bi bi-stop-fill"></i>';
        btnStop.addEventListener('click', function(e) {
            e.stopPropagation();
            executeAction(w.id, 'stop');
        });

        var btnClose = document.createElement('button');
        btnClose.className = 'dash-cover-btn' + (w.state === 2 ? ' active' : '');
        btnClose.innerHTML = '<i class="bi bi-chevron-down"></i>';
        btnClose.addEventListener('click', function(e) {
            e.stopPropagation();
            executeAction(w.id, 'close');
        });

        controls.appendChild(btnOpen);
        controls.appendChild(btnStop);
        controls.appendChild(btnClose);
        el.appendChild(controls);

        if (w.capabilities && w.capabilities.set) {
            var row = document.createElement('div');
            row.className = 'dash-slider-row';

            var input = document.createElement('input');
            input.type = 'range';
            input.className = 'dash-slider-input';
            input.min = 0;
            input.max = 100;
            input.value = w.position != null ? w.position : 0;
            input.dataset.widgetId = w.id;

            bindSlider(input, function(v) { refreshTile(el, w, { position: v, state: 0 }); },
                function(v) { executeAction(w.id, 'set', v); }, 500);

            row.appendChild(input);
            el.appendChild(row);
        }

        // slats: hidden until the cover reports an angle
        coversSlider(el, w, 'tilt', 'justify', T.tilt, 90, '°', 'tilt').hidden = true;
        updateCoverTilt(el, w);
    }

    // The slat slider of a cover tile from a definition or a poll (a set's reply has no tilt)
    function updateCoverTilt(el, d) {
        if (!('tilt' in d)) return;
        var row = el.querySelector('.dash-slider-row[data-role="tilt"]');
        row.hidden = d.tilt == null;
        var sl = row.querySelector('.dash-slider-input');
        if (d.tilt == null || userHolds(sl)) return;
        sl.value = d.tilt;
        row.querySelector('.dash-slider-value').textContent = d.tilt + '°';
    }

    // ---- Cover group ----

    // Up, stop, down for every cover; a slider with the average position when a cover can be
    // set, a slat slider while one reports a tilt
    function renderCovers(el, w) {
        var controls = calEl('div', 'dash-cover-controls');
        [['open', 'chevron-up', T.up], ['stop', 'stop-fill', T.stop], ['close', 'chevron-down', T.down]].forEach(function(b) {
            var btn = calEl('button', 'dash-cover-btn');
            btn.type = 'button';
            btn.title = b[2];
            btn.setAttribute('aria-label', b[2]);
            btn.appendChild(calEl('i', 'bi bi-' + b[1]));
            btn.addEventListener('click', function(e) {
                e.stopPropagation();
                if (el.classList.contains('disabled')) return;
                btn.classList.add('active');
                setTimeout(function() { btn.classList.remove('active'); }, 300);
                executeAction(w.id, b[0]);
            });
            controls.appendChild(btn);
        });
        el.appendChild(controls);

        coversSlider(el, w, 'position', 'arrows-vertical', T.position, 100, ' %', 'set');
        coversSlider(el, w, 'tilt', 'justify', T.tilt, 90, '°', 'tilt');
        updateCovers(el, w);
    }

    function coversSlider(el, w, role, icon, title, max, unit, action) {
        var row = calEl('div', 'dash-slider-row dash-color-row');
        row.title = title;
        row.dataset.role = role;
        row.appendChild(calEl('i', 'bi bi-' + icon + ' dash-color-row-icon'));
        var slider = document.createElement('input');
        slider.type = 'range';
        slider.className = 'dash-slider-input';
        slider.min = 0;
        slider.max = max;
        slider.dataset.role = role;
        slider.setAttribute('aria-label', title);
        var valEl = calEl('span', 'dash-slider-value');
        valEl.dataset.role = role;
        bindSlider(slider, function(v) { valEl.textContent = v + unit; },
            function(v) { executeAction(w.id, action, v); }, 500);
        row.appendChild(slider);
        row.appendChild(valEl);
        el.appendChild(row);
        return row;
    }

    // Sliders and the average from a definition, a poll or a reply
    // (a whole entry has the counts; a set's reply only its position)
    function updateCovers(el, d) {
        var whole = d.open !== undefined;
        [['position', ' %'], ['tilt', '°']].forEach(function(r) {
            var row = el.querySelector('.dash-slider-row[data-role="' + r[0] + '"]');
            if (whole) row.hidden = r[0] === 'position' ? !d.set : d.tilt == null;
            var sl = row.querySelector('.dash-slider-input');
            var v = d[r[0]];
            if (v == null || userHolds(sl)) return;
            sl.value = v;
            row.querySelector('.dash-slider-value').textContent = v + r[1];
        });
    }

    // A section header's "2 otwarte · 1 w ruchu"; nothing while it has no covers with a reading
    function updateSectionCovers(si, c) {
        var el = sectionCoverEls[si];
        if (!el) return;
        var text = c ? coverCountsText(c) : null;
        el.textContent = text || '';
        el.hidden = !text;
    }

    // ---- Thermostat ----

    // The target is sent once, this long after the last tap; the chosen value then shows until
    // the thermostat reports another target, at most THERMO_HOLD_MS (lib/panel's Panel.HOLD_S)
    var THERMO_SEND_MS = 1000;
    var THERMO_HOLD_MS = 90000;

    // 21.5 -> "21,5" in Polish, one decimal (two for a finer step); null -> "--"
    function thermoText(v, step) {
        if (v == null) return '--';
        var t = (+v).toFixed(step && step < 0.1 ? 2 : 1);
        return t.replace('.', decimalSep);
    }

    // What the target shows: a value being chosen, one sent and not reported yet, else the report
    function thermoShown(el, d) {
        var st = el._thermo;
        if (st.pending != null) return st.pending;
        var h = st.held;
        if (h) {
            var same = d.target != null && h.before != null && Math.abs(d.target - h.before) < 1e-6;
            if ((same || (d.target == null && h.before == null)) && Date.now() < h.until) return h.value;
            st.held = null;
        }
        return d.target;
    }

    // A mode's name on its button: the module's label, else ours for the object's own modes
    function thermoModeLabel(m) {
        if (m.label) return m.label;
        if (m.name && T.modeNames[m.name]) return T.modeNames[m.name];
        return String(m.value);
    }

    // The mode on the state line; "off" is already there as the state
    function thermoModeText(w, mode) {
        if (mode == null) return '';
        if (!w.modes) return typeof mode === 'number' && T.modes[mode] ? T.modes[mode] : '';
        var m = w.modes.filter(function(x) { return x.value === mode; })[0];
        if (!m || m.name === 'off') return '';
        // "Harmonogram" -> "harmonogram" as the rest of the line; "CO" stays
        if (m.label) {
            var c0 = m.label.charAt(0), c1 = m.label.charAt(1);
            var lower = c1 !== '' && c1.toLocaleLowerCase(lang) === c1 && c1.toLocaleUpperCase(lang) !== c1;
            return lower ? c0.toLocaleLowerCase(lang) + m.label.slice(1) : m.label;
        }
        return typeof m.value === 'number' && T.modes[m.value] ? T.modes[m.value] : thermoModeLabel(m);
    }

    // The mode switch under the target: one button per mode, the current one lit
    function thermoModes(el, w) {
        var bar = calEl('div', 'dash-thermo-modes' + (w.modes.length > 3 ? ' dash-thermo-modes-many' : ''));
        bar.setAttribute('role', 'group');
        bar.setAttribute('aria-label', T.mode);
        w.modes.forEach(function(m) {
            var b = calEl('button', 'dash-thermo-mode');
            b.type = 'button';
            b._mode = m.value;
            if (m.icon) b.appendChild(calEl('i', 'bi bi-' + m.icon));
            b.appendChild(calEl('span', 'dash-thermo-mode-label', thermoModeLabel(m)));
            b.addEventListener('click', function(e) {
                e.stopPropagation();
                var d = el._data || {};
                if (el.classList.contains('disabled') || d.locked || d.mode === m.value) return;
                var st = el._thermo;
                st.mode = m.value;
                updateThermostat(el, w, d);
                executeAction(w.id, 'mode', m.value, function() {
                    st.mode = null;
                    updateThermostat(el, w, el._data || {});
                });
            });
            bar.appendChild(b);
        });
        return bar;
    }

    // The current temperature large; under it - target + (no buttons when read-only), then the modes
    function renderThermostat(el, w) {
        el._thermo = { pending: null, timer: null, held: null, mode: null };
        var box = calEl('div', 'dash-thermo');
        var cur = calEl('div', 'dash-thermo-current');
        cur.appendChild(calEl('span', 'dash-thermo-current-value', '--'));
        cur.appendChild(calEl('span', 'dash-thermo-unit', w.unit || ''));
        box.appendChild(cur);

        var row = calEl('div', 'dash-thermo-row');
        var target = calEl('div', 'dash-thermo-target');
        target.setAttribute('aria-live', 'polite');
        target.appendChild(calEl('span', 'dash-thermo-target-label', T.target));
        target.appendChild(calEl('span', 'dash-thermo-target-value', '--'));
        var settable = w.capabilities && w.capabilities.set;
        function btn(dir, icon, title) {
            var b = calEl('button', 'dash-thermo-btn');
            b.type = 'button';
            b.title = title;
            b.setAttribute('aria-label', title);
            b.dataset.dir = dir;
            b.appendChild(calEl('i', 'bi bi-' + icon));
            b.addEventListener('click', function(e) {
                e.stopPropagation();
                thermoStep(el, w, dir);
            });
            return b;
        }
        if (settable) row.appendChild(btn(-1, 'dash-lg', T.lower));
        row.appendChild(target);
        if (settable) row.appendChild(btn(1, 'plus-lg', T.raise));
        box.appendChild(row);
        if (w.modes && w.capabilities && w.capabilities.mode) box.appendChild(thermoModes(el, w));
        el.appendChild(box);
    }

    // A tap: the next step from what shows, within min..max; sent after the last tap of a series
    function thermoStep(el, w, dir) {
        var d = el._data || {};
        var st = el._thermo;
        if (el.classList.contains('disabled') || d.set === false) return;
        var base = thermoShown(el, d);
        if (base == null) return; // no reported target yet: no basis for a step
        var step = w.step || 0.5;
        var v = Math.round((base + dir * step) / step) * step;
        v = Math.min(w.max, Math.max(w.min, +v.toFixed(4)));
        st.pending = v;
        updateThermostat(el, w, d);
        clearTimeout(st.timer);
        st.timer = setTimeout(function() {
            st.timer = null;
            var value = st.pending;
            st.pending = null;
            if (value == null) return;
            st.held = { value: value, before: (el._data || {}).target, until: Date.now() + THERMO_HOLD_MS };
            executeAction(w.id, 'set', value, function() {
                st.held = null;
                updateThermostat(el, w, el._data || {});
            });
        }, THERMO_SEND_MS);
    }

    function updateThermostat(el, w, d) {
        var st = el._thermo;
        if (!st) return;
        el.querySelector('.dash-thermo-current-value').textContent = thermoText(d.current, 0.1);
        el.querySelector('.dash-thermo-unit').hidden = d.current == null;
        var shown = thermoShown(el, d);
        var t = el.querySelector('.dash-thermo-target-value');
        t.textContent = thermoText(shown, w.step) + (shown != null && w.unit ? ' ' + w.unit : '');
        el.classList.toggle('dash-thermo-pending', st.pending != null || !!st.held);
        // outside manual mode (or before a target) the buttons go; the target still shows
        var can = d.set !== false && d.target != null;
        el.querySelectorAll('.dash-thermo-btn').forEach(function(b) {
            b.classList.toggle('dash-thermo-btn-off', d.set === false);
            b.disabled = !can || (shown != null && (b.dataset.dir > 0 ? shown >= w.max : shown <= w.min));
        });
        // a mode chosen shows until the reply; the reported one then
        if (st.mode != null && d.mode === st.mode) st.mode = null;
        var mode = st.mode != null ? st.mode : d.mode;
        var off = el.classList.contains('disabled') || !!d.locked;
        el.querySelectorAll('.dash-thermo-mode').forEach(function(b) {
            var on = b._mode === mode;
            b.classList.toggle('active', on);
            b.setAttribute('aria-pressed', on ? 'true' : 'false');
            b.disabled = off;
        });
    }

    // ---- Gauge: a value on a 240° arc or a bar, coloured by thresholds ----

    var SVG_NS = 'http://www.w3.org/2000/svg';
    var GAUGE_CX = 100, GAUGE_CY = 96, GAUGE_R = 80, GAUGE_SWEEP = 240;
    var gaugeSeq = 0;

    function svgEl(tag, attrs, cls) {
        var e = document.createElementNS(SVG_NS, tag);
        for (var k in attrs) if (attrs.hasOwnProperty(k)) e.setAttribute(k, attrs[k]);
        if (cls) e.setAttribute('class', cls);
        return e;
    }

    // Where v sits in min..max, 0..1 (clamped: the number shows the true value); null without one
    function gaugeFrac(w, v) {
        if (typeof v !== 'number' || !isFinite(v)) return null;
        return Math.min(1, Math.max(0, (v - w.min) / (w.max - w.min)));
    }

    // A point on the arc, f 0 its left end and 1 its right end
    function gaugePoint(f, r) {
        var a = (f - 0.5) * GAUGE_SWEEP * Math.PI / 180;
        return (GAUGE_CX + r * Math.sin(a)).toFixed(2) + ' ' + (GAUGE_CY - r * Math.cos(a)).toFixed(2);
    }

    function gaugeArc(f0, f1, r) {
        var large = (f1 - f0) * GAUGE_SWEEP > 180 ? 1 : 0;
        return 'M' + gaugePoint(f0, r) + ' A' + r + ' ' + r + ' 0 ' + large + ' 1 ' + gaugePoint(f1, r);
    }

    // The colour of the last threshold at or below v, else none (the tile's own)
    function gaugeBand(w, v) {
        var c = null;
        if (typeof v !== 'number') return c;
        (w.thresholds || []).forEach(function(t) { if (v >= t.value) c = t.color; });
        return c;
    }

    // Threshold bands: from each value to the next one (or max); below the first in the tile's colour
    function gaugeBands(w) {
        var th = w.thresholds || [], out = [];
        if (!th.length) return out;
        var edges = [{ value: w.min, color: w.color || 'accent' }].concat(th);
        edges.forEach(function(t, i) {
            var f0 = gaugeFrac(w, t.value), f1 = i + 1 < edges.length ? gaugeFrac(w, edges[i + 1].value) : 1;
            if (f1 > f0) out.push({ f0: f0, f1: f1, color: resolveColor(t.color) });
        });
        return out;
    }

    function renderGauge(el, w) {
        var bar = w.style === 'bar';
        var box = calEl('div', 'dash-gauge ' + (bar ? 'dash-gauge-bar' : 'dash-gauge-arc'));
        box.setAttribute('role', 'meter');
        box.setAttribute('aria-label', w.label || '');
        box.setAttribute('aria-valuemin', w.min);
        box.setAttribute('aria-valuemax', w.max);
        var readout = calEl('div', 'dash-gauge-readout');
        readout.appendChild(calEl('span', 'dash-gauge-value', '—'));
        readout.appendChild(calEl('span', 'dash-gauge-unit', w.unit || ''));
        var bands = gaugeBands(w), svg, fill, target;

        if (bar) {
            var clip = 'dash-gauge-clip-' + (++gaugeSeq);
            svg = svgEl('svg', { width: '100%', height: '30', 'aria-hidden': 'true' }, 'dash-gauge-svg');
            var defs = svgEl('defs', {});
            var cp = svgEl('clipPath', { id: clip });
            cp.appendChild(svgEl('rect', { x: 0, y: 4, width: '100%', height: 18, rx: 9 }));
            defs.appendChild(cp);
            svg.appendChild(defs);
            svg.appendChild(svgEl('rect', { x: 0, y: 4, width: '100%', height: 18, rx: 9 }, 'dash-gauge-track'));
            var g = svgEl('g', { 'clip-path': 'url(#' + clip + ')' });
            fill = svgEl('rect', { x: 0, y: 4, width: '100%', height: 18 }, 'dash-gauge-fill');
            g.appendChild(fill);
            svg.appendChild(g);
            bands.forEach(function(b) {
                var r = svgEl('rect', { x: (b.f0 * 100) + '%', y: 26, width: ((b.f1 - b.f0) * 100) + '%', height: 4 }, 'dash-gauge-band');
                r.style.fill = b.color;
                svg.appendChild(r);
            });
            target = svgEl('line', { y1: 0, y2: 30 }, 'dash-gauge-target');
            svg.appendChild(target);
            var col = calEl('div', 'dash-gauge-col');
            col.appendChild(svg);
            var scale = calEl('div', 'dash-gauge-scale');
            scale.appendChild(calEl('span', '', fmtNum(w.min)));
            scale.appendChild(calEl('span', '', fmtNum(w.max)));
            col.appendChild(scale);
            var row = calEl('div', 'dash-gauge-row');
            row.appendChild(col);
            row.appendChild(readout);
            box.appendChild(row);
        } else {
            svg = svgEl('svg', { viewBox: '0 0 200 160', 'aria-hidden': 'true' }, 'dash-gauge-svg');
            var whole = gaugeArc(0, 1, GAUGE_R);
            svg.appendChild(svgEl('path', { d: whole }, 'dash-gauge-track'));
            bands.forEach(function(b) {
                var p = svgEl('path', { d: gaugeArc(b.f0, b.f1, GAUGE_R + 14) }, 'dash-gauge-band');
                p.style.stroke = b.color;
                svg.appendChild(p);
            });
            // the whole arc with pathLength 100: the dash offset draws the value's part
            fill = svgEl('path', { d: whole, pathLength: 100 }, 'dash-gauge-fill');
            svg.appendChild(fill);
            target = svgEl('line', { x1: GAUGE_CX, x2: GAUGE_CX, y1: GAUGE_CY - GAUGE_R - 13, y2: GAUGE_CY - GAUGE_R + 13 }, 'dash-gauge-target');
            svg.appendChild(target);
            [[0, w.min, 'start'], [1, w.max, 'end']].forEach(function(e) {
                var p = gaugePoint(e[0], GAUGE_R).split(' ');
                var t = svgEl('text', { x: p[0], y: 156, 'text-anchor': 'middle' }, 'dash-gauge-scale-text');
                t.textContent = fmtNum(e[1]);
                svg.appendChild(t);
            });
            var dial = calEl('div', 'dash-gauge-dial');
            dial.appendChild(svg);
            dial.appendChild(readout);
            box.appendChild(dial);
        }
        el._gauge = { fill: fill, target: target, bar: bar };
        el.appendChild(box);
    }

    function updateGauge(el, w, d) {
        var st = el._gauge;
        if (!st) return;
        var has = typeof d.value === 'number';
        el.querySelector('.dash-gauge-value').textContent = has ? fmtNum(d.value, w.decimals) : '—';
        el.querySelector('.dash-gauge-unit').hidden = !has || !w.unit;
        var box = el.querySelector('.dash-gauge');
        // aria-valuenow within min..max; the true value is in the text
        box.setAttribute('aria-valuenow', has ? Math.min(w.max, Math.max(w.min, d.value)) : w.min);
        box.setAttribute('aria-valuetext', has ? withUnit(d.value, w.unit, w.decimals) : T.unknown);
        var f = gaugeFrac(w, d.value) || 0;
        if (st.bar) st.fill.style.transform = 'scaleX(' + f + ')';
        else st.fill.style.strokeDashoffset = String(100 - f * 100);
        // a round cap would draw a dot at 0
        st.fill.classList.toggle('dash-gauge-none', !has || f === 0);
        // the band's colour is the tile's while the value is in it (warning and danger also make it an alarm)
        applyColor(el, gaugeBand(w, d.value) || w.color);

        var tf = gaugeFrac(w, d.target);
        st.target.classList.toggle('dash-gauge-none', tf == null);
        if (tf != null) {
            if (st.bar) {
                // 1.5 px in from the ends so the 3 px line is not cut off
                st.target.setAttribute('x1', (tf * 100) + '%');
                st.target.setAttribute('x2', (tf * 100) + '%');
                st.target.style.transform = 'translateX(' + (1.5 - 3 * tf) + 'px)';
            } else {
                st.target.style.transform = 'rotate(' + ((tf - 0.5) * GAUGE_SWEEP) + 'deg)';
            }
        }
    }

    // ---- Media player ----

    var playerKeys = ['playing', 'title', 'artist', 'album', 'artwork', 'volume', 'muted', 'power', 'online', 'error'];

    function playerBtn(el, cls, icon, title, onClick) {
        var b = calEl('button', 'dash-player-btn ' + cls);
        b.type = 'button';
        b.appendChild(calEl('i', 'bi bi-' + icon));
        b.title = title;
        b.setAttribute('aria-label', title);
        b.addEventListener('click', function(e) {
            e.stopPropagation();
            if (el.classList.contains('disabled')) return;
            onClick();
        });
        return b;
    }

    // Pause while playing (when it can), play otherwise
    function playerPauses(el, d) {
        var caps = el._caps;
        return !!d.playing && caps.pause || !caps.play;
    }

    // Artwork on the left (a note while there is none or it does not load), title and artist,
    // the buttons the definition has, the volume
    function renderPlayer(el, w, head) {
        var caps = el._caps = w.capabilities || {};
        el.style.cursor = 'default';
        var box = calEl('div', 'dash-player');
        var art = head.querySelector('.dash-widget-icon');
        art.classList.add('dash-player-art');
        var img = document.createElement('img');
        img.alt = '';
        img.hidden = true;
        img.referrerPolicy = 'no-referrer';
        // a URL that failed is not asked for again on every poll; a new track brings a new one
        img.addEventListener('load', function() {
            if (!img.dataset.src) return;
            img.hidden = false;
            art.classList.add('has-art');
        });
        img.addEventListener('error', function() {
            if (!img.dataset.src) return;
            el._artFailed = img.dataset.src;
            img.hidden = true;
            art.classList.remove('has-art');
        });
        art.insertBefore(img, art.firstChild);
        box.appendChild(art);

        var info = calEl('div', 'dash-player-info');
        info.appendChild(head.querySelector('.dash-tile-text'));
        info.appendChild(calEl('div', 'dash-player-title'));
        info.appendChild(calEl('div', 'dash-player-artist'));
        box.appendChild(info);

        var ctl = calEl('div', 'dash-player-controls');
        if (caps.previous) ctl.appendChild(playerBtn(el, 'dash-player-prev', 'skip-start-fill', T.previous, function() {
            executeAction(w.id, 'previous');
        }));
        if (caps.play || caps.pause) ctl.appendChild(playerBtn(el, 'dash-player-play', 'play-fill', T.play, function() {
            var pause = playerPauses(el, el._data);
            refreshTile(el, w, { playing: !pause });
            executeAction(w.id, pause ? 'pause' : 'play');
        }));
        if (caps.next) ctl.appendChild(playerBtn(el, 'dash-player-next', 'skip-end-fill', T.next, function() {
            executeAction(w.id, 'next');
        }));
        var side = calEl('div', 'dash-player-side');
        if (caps.mute) side.appendChild(playerBtn(el, 'dash-player-mute', 'volume-up-fill', T.mute, function() {
            var m = !el._data.muted;
            refreshTile(el, w, { muted: m });
            executeAction(w.id, 'mute', m);
        }));
        if (caps.power) side.appendChild(playerBtn(el, 'dash-player-power', 'power', T.power, function() {
            var on = el._data.power === false;
            refreshTile(el, w, { power: on });
            executeAction(w.id, 'power', on);
        }));
        if (side.firstChild) ctl.appendChild(side);
        if (ctl.firstChild) box.appendChild(ctl);

        if (caps.volume) {
            var row = calEl('div', 'dash-slider-row dash-color-row dash-player-volume');
            row.title = T.volume;
            row.appendChild(calEl('i', 'bi bi-volume-down dash-color-row-icon'));
            var slider = document.createElement('input');
            slider.type = 'range';
            slider.className = 'dash-slider-input';
            slider.min = 0;
            slider.max = 100;
            slider.setAttribute('aria-label', T.volume);
            var valEl = calEl('span', 'dash-slider-value', '--');
            bindSlider(slider, function(v) { valEl.textContent = v + ' %'; },
                function(v) { executeAction(w.id, 'volume', v); }, 500);
            row.appendChild(slider);
            row.appendChild(valEl);
            box.appendChild(row);
        }
        el.appendChild(box);
    }

    // Texts, artwork, buttons and volume from what is known (definition, polls, replies)
    function updatePlayer(el, d) {
        var title = el.querySelector('.dash-player-title');
        var artist = el.querySelector('.dash-player-artist');
        title.textContent = d.title || '';
        title.hidden = !d.title;
        artist.textContent = [d.artist, d.album].filter(function(s) { return !!s; }).join(' · ');
        artist.hidden = !artist.textContent;

        var art = el.querySelector('.dash-player-art');
        var img = art.querySelector('img');
        var url = typeof d.artwork === 'string' && /^https?:\/\//i.test(d.artwork) ? d.artwork : '';
        if (!url || url === el._artFailed) {
            img.hidden = true;
            art.classList.remove('has-art');
            if (!url && img.dataset.src) { delete img.dataset.src; img.removeAttribute('src'); }
        } else if (img.dataset.src !== url) {
            img.hidden = true;
            art.classList.remove('has-art');
            img.dataset.src = url;
            img.src = url;
        }

        var play = el.querySelector('.dash-player-play');
        if (play) {
            var pause = playerPauses(el, d);
            play.firstChild.className = 'bi bi-' + (pause ? 'pause-fill' : 'play-fill');
            play.title = pause ? T.pause : T.play;
            play.setAttribute('aria-label', play.title);
        }
        var mute = el.querySelector('.dash-player-mute');
        if (mute) {
            mute.firstChild.className = 'bi bi-' + (d.muted ? 'volume-mute-fill' : 'volume-up-fill');
            mute.classList.toggle('active', !!d.muted);
            mute.title = d.muted ? T.unmute : T.mute;
            mute.setAttribute('aria-label', mute.title);
            mute.setAttribute('aria-pressed', d.muted ? 'true' : 'false');
        }
        var power = el.querySelector('.dash-player-power');
        if (power) power.setAttribute('aria-pressed', d.power !== false ? 'true' : 'false');
        // switched off or unreachable: the transport and the volume dim, power stays
        el.classList.toggle('dash-player-idle', d.power === false || d.online === false);

        var vol = el.querySelector('.dash-player-volume');
        if (vol) {
            var sl = vol.querySelector('.dash-slider-input');
            if (!userHolds(sl)) {
                if (d.volume != null) sl.value = d.volume;
                vol.querySelector('.dash-slider-value').textContent = d.volume != null ? d.volume + ' %' : '--';
            }
        }
    }

    // ---- Energy flow ----

    var energyIdle = 10; // W: a line below it has no dots
    // a positive power flows from the first node to the second
    var energyLines = [['pv', 'home'], ['pv', 'grid'], ['pv', 'battery'], ['grid', 'home'], ['grid', 'battery'], ['battery', 'home']];
    var energyIcons = { pv: 'sun', grid: 'plug', battery: 'battery-half', home: 'house' };
    var energyTiles = []; // tiles whose dots move
    var energyFrame = null;
    var reducedMotion = window.matchMedia ? matchMedia('(prefers-reduced-motion: reduce)') : null;

    // Where each node sits: a cross with all four, else the first source on top
    function energyLayout(nodes) {
        var has = {}, out = {};
        nodes.forEach(function(n) { has[n] = true; });
        if (nodes.length === 4) {
            return { pv: [1, 2, 'top'], grid: [2, 1, 'left'], battery: [2, 3, 'right'], home: [3, 2, 'bottom'] };
        }
        var others = ['pv', 'battery', 'grid'].filter(function(n) { return has[n]; });
        if (others.length === 1) {
            out[others[0]] = [1, 1, 'left'];
            out.home = [1, 3, 'right'];
        } else {
            out[others[0]] = [1, 2, 'top'];
            out[others[1]] = [2, 1, 'left'];
            out.home = [2, 3, 'right'];
        }
        return out;
    }

    // 850 W, 2,4 kW; "—" without a reading
    function energyPower(v) {
        if (v == null) return '—';
        v = Math.abs(v);
        return v < 1000 ? fmtNum(Math.round(v)) + ' W' : fmtNum(v / 1000, 1) + ' kW';
    }

    function renderEnergy(el, w) {
        el.style.cursor = 'default';
        var box = calEl('div', 'dash-energy');
        var nodes = Array.isArray(w.nodeList) ? w.nodeList : [];
        var layout = energyLayout(nodes);
        box.dataset.count = nodes.length;
        var svg = svgEl('svg', null, 'dash-energy-lines');
        svg.setAttribute('aria-hidden', 'true');
        box.appendChild(svg);
        var st = { box: box, svg: svg, nodes: {}, lines: {}, el: el };

        nodes.forEach(function(name) {
            var p = layout[name];
            if (!p) return;
            var node = calEl('div', 'dash-energy-node');
            node.dataset.node = name;
            node.dataset.pos = p[2];
            node.style.gridRow = p[0];
            node.style.gridColumn = p[1];
            var label = calEl('div', 'dash-energy-label', T.energyNames[name]);
            var circle = calEl('div', 'dash-energy-circle');
            if (name === 'battery') {
                // the state of charge as a ring around the node
                var ring = svgEl('svg', null, 'dash-energy-ring');
                ring.setAttribute('viewBox', '0 0 100 100');
                ring.setAttribute('aria-hidden', 'true');
                var track = svgEl('circle', null, 'dash-energy-ring-track');
                var arc = svgEl('circle', null, 'dash-energy-ring-arc');
                [track, arc].forEach(function(c) {
                    c.setAttribute('cx', 50); c.setAttribute('cy', 50); c.setAttribute('r', 46);
                    c.setAttribute('pathLength', 100);
                    ring.appendChild(c);
                });
                arc.setAttribute('transform', 'rotate(-90 50 50)');
                circle.appendChild(ring);
                circle.classList.add('has-ring');
            }
            var icon = calEl('i', 'bi bi-' + energyIcons[name] + ' dash-energy-icon');
            icon.setAttribute('aria-hidden', 'true');
            circle.appendChild(icon);
            circle.appendChild(calEl('div', 'dash-energy-value', '—'));
            circle.appendChild(calEl('div', 'dash-energy-dir', ''));
            node.appendChild(label);
            node.appendChild(circle);
            node.appendChild(calEl('div', 'dash-energy-today'));
            box.appendChild(node);
            st.nodes[name] = { node: node, label: label, circle: circle, icon: icon };
        });

        energyLines.forEach(function(pair) {
            if (!st.nodes[pair[0]] || !st.nodes[pair[1]]) return;
            var key = pair[0] + '_' + pair[1];
            var g = svgEl('g', null, 'dash-energy-flow idle');
            var path = svgEl('path', null, 'dash-energy-path');
            var arrow = svgEl('polygon', null, 'dash-energy-arrow');
            arrow.setAttribute('points', '-4,-4.5 5,0 -4,4.5');
            g.appendChild(path);
            g.appendChild(arrow);
            var dots = [];
            for (var i = 0; i < 3; i++) {
                var dot = svgEl('circle', null, 'dash-energy-dot');
                dot.setAttribute('r', 3);
                g.appendChild(dot);
                dots.push(dot);
            }
            svg.appendChild(g);
            st.lines[key] = { g: g, path: path, arrow: arrow, dots: dots, a: pair[0], b: pair[1],
                power: null, len: 0, phase: Math.random() };
        });

        el._energy = st;
        el.appendChild(box);
        var relayout = function() { energyGeometry(st); };
        if (window.ResizeObserver) {
            st.observer = new ResizeObserver(relayout);
            st.observer.observe(box);
        } else {
            window.addEventListener('resize', relayout);
            st.dispose = function() { window.removeEventListener('resize', relayout); };
            setTimeout(relayout, 0);
        }
        energyTiles.push(st);
    }

    // Lines between the node circles, bent towards the middle of the layout
    function energyGeometry(st) {
        var box = st.box.getBoundingClientRect();
        if (!box.width) return;
        st.svg.setAttribute('viewBox', '0 0 ' + box.width + ' ' + box.height);
        var c = {}, cx = 0, cy = 0, n = 0;
        for (var name in st.nodes) {
            var r = st.nodes[name].circle.getBoundingClientRect();
            c[name] = { x: r.left - box.left + r.width / 2, y: r.top - box.top + r.height / 2, r: r.width / 2 + 4 };
            cx += c[name].x; cy += c[name].y; n++;
        }
        cx /= n; cy /= n;
        function toward(p, q, d) {
            var dx = q.x - p.x, dy = q.y - p.y, l = Math.sqrt(dx * dx + dy * dy) || 1;
            return { x: p.x + dx / l * d, y: p.y + dy / l * d };
        }
        for (var key in st.lines) {
            var ln = st.lines[key], a = c[ln.a], b = c[ln.b];
            var mx = (a.x + b.x) / 2, my = (a.y + b.y) / 2;
            var ctrl = { x: mx + (cx - mx) * 0.45, y: my + (cy - my) * 0.45 };
            var s = toward(a, ctrl, a.r), e = toward(b, ctrl, b.r);
            ln.path.setAttribute('d', 'M' + s.x.toFixed(1) + ' ' + s.y.toFixed(1) + ' Q' + ctrl.x.toFixed(1) + ' ' +
                ctrl.y.toFixed(1) + ' ' + e.x.toFixed(1) + ' ' + e.y.toFixed(1));
            ln.len = ln.path.getTotalLength();
            energyArrow(ln);
        }
        energyDots(st, 0);
        energyAnimate();
    }

    // The arrow in the middle of a line, pointing the way the power flows
    function energyArrow(ln) {
        if (!ln.len || ln.power == null) return;
        var m = ln.len / 2, p = ln.path.getPointAtLength(m);
        var q = ln.path.getPointAtLength(Math.min(ln.len, m + 1));
        var angle = Math.atan2(q.y - p.y, q.x - p.x) * 180 / Math.PI + (ln.power < 0 ? 180 : 0);
        ln.arrow.setAttribute('transform', 'translate(' + p.x.toFixed(1) + ' ' + p.y.toFixed(1) + ') rotate(' + angle.toFixed(0) + ')');
    }

    // Log-ish: 10 W slow and thin, 10 kW fast and thick
    function energyScale(p) {
        return Math.min(3, Math.max(0, Math.log(Math.abs(p) / energyIdle) / Math.LN10));
    }

    function energyDots(st, dt) {
        for (var key in st.lines) {
            var ln = st.lines[key];
            if (ln.power == null || Math.abs(ln.power) < energyIdle || !ln.len) continue;
            ln.phase = (ln.phase + dt * (25 + 30 * energyScale(ln.power)) / ln.len) % 1;
            for (var i = 0; i < ln.dots.length; i++) {
                var t = (ln.phase + i / ln.dots.length) % 1;
                if (ln.power < 0) t = 1 - t;
                var pt = ln.path.getPointAtLength(t * ln.len);
                ln.dots[i].setAttribute('cx', pt.x.toFixed(1));
                ln.dots[i].setAttribute('cy', pt.y.toFixed(1));
            }
        }
    }

    // Tiles no longer on the page stop being watched
    function energyPrune() {
        energyTiles = energyTiles.filter(function(st) {
            if (st.el.isConnected) return true;
            if (st.observer) st.observer.disconnect();
            if (st.dispose) st.dispose();
            return false;
        });
    }

    // A tile on screen with a line that has dots
    function energyMoving() {
        return energyTiles.some(function(st) {
            if (!st.box.offsetParent) return false;
            for (var key in st.lines) if (st.lines[key].power != null && st.lines[key].len) return true;
            return false;
        });
    }

    // One animation loop for all tiles; none with reduced motion (arrows instead) or nothing to move;
    // updateEnergy starts it again
    function energyAnimate() {
        if (energyFrame || (reducedMotion && reducedMotion.matches)) return;
        var last = null;
        function step(ts) {
            energyPrune();
            if (!energyMoving() || (reducedMotion && reducedMotion.matches)) { energyFrame = null; return; }
            var dt = last == null ? 0 : Math.min(0.1, (ts - last) / 1000);
            last = ts;
            energyTiles.forEach(function(st) { energyDots(st, dt); });
            energyFrame = requestAnimationFrame(step);
        }
        energyFrame = requestAnimationFrame(step);
    }
    // the dots start again when reduced motion is switched off
    if (reducedMotion && reducedMotion.addEventListener) reducedMotion.addEventListener('change', energyAnimate);

    function energyKwh(v) {
        return v == null ? '—' : fmtNum(v, 1) + ' kWh';
    }

    function updateEnergy(el, w, d) {
        var st = el._energy;
        if (!st) return;
        var nodes = d.nodes && typeof d.nodes === 'object' ? d.nodes : {};
        var today = d.today && typeof d.today === 'object' ? d.today : {};
        var todayList = Array.isArray(w.todayList) ? w.todayList : [];
        for (var name in st.nodes) {
            var ui = st.nodes[name], n = nodes[name] || {};
            var p = typeof n.power === 'number' ? n.power : null;
            ui.circle.querySelector('.dash-energy-value').textContent = energyPower(p);
            var dir = '';
            if (p != null && Math.abs(p) >= energyIdle) {
                if (name === 'grid') dir = p > 0 ? T.energyImport : T.energyExport;
                if (name === 'battery') dir = p > 0 ? T.energyCharge : T.energyDischarge;
            }
            ui.circle.querySelector('.dash-energy-dir').textContent = dir;
            ui.node.classList.toggle('has-error', !!n.error);
            ui.circle.title = n.error || n.socError || '';
            ui.node.classList.toggle('active', p != null && Math.abs(p) >= energyIdle);
            if (name === 'battery') {
                var soc = typeof n.soc === 'number' ? n.soc : null;
                ui.label.textContent = T.energyNames.battery + (soc != null ? ' · ' + soc + ' %' : '');
                ui.circle.querySelector('.dash-energy-ring-arc').style.strokeDasharray = (soc || 0) + ' 100';
                var level = soc == null ? 'half' : soc >= 75 ? 'full' : soc >= 25 ? 'half' : '';
                var icon = p != null && p >= energyIdle ? 'battery-charging' : 'battery' + (level ? '-' + level : '');
                ui.icon.className = 'bi bi-' + icon + ' dash-energy-icon';
            }
            // today's kWh under the node
            var tEl = ui.node.querySelector('.dash-energy-today');
            tEl.textContent = '';
            todayList.forEach(function(k) {
                var node = k === 'grid_import' || k === 'grid_export' ? 'grid' : k;
                if (node !== name) return;
                var text = energyKwh(today[k]);
                if (k === 'grid_import') text = T.energyImport + ' ' + text;
                else if (k === 'grid_export') text = T.energyExport + ' ' + text;
                else text = T.energyToday + ' ' + text;
                tEl.appendChild(calEl('div', null, text));
            });
        }
        var flows = d.flows && typeof d.flows === 'object' ? d.flows : {};
        for (var key in st.lines) {
            var ln = st.lines[key];
            var f = typeof flows[key] === 'number' ? flows[key] : null;
            var on = f != null && Math.abs(f) >= energyIdle;
            ln.power = on ? f : null;
            ln.g.classList.toggle('idle', !on);
            // colour of where the power comes from
            ln.g.setAttribute('data-src', f != null && f < 0 ? ln.b : ln.a);
            ln.path.style.strokeWidth = on ? (1.5 + energyScale(f)).toFixed(1) : '';
            ln.dots.forEach(function(dot) { dot.setAttribute('r', on ? (2.5 + energyScale(f) * 0.6).toFixed(1) : 0); });
            energyArrow(ln);
        }
        energyAnimate();
    }

    // "oddawanie 1,2 kW" from the grid, else what the home takes, else what the PV gives
    function energySummary(d) {
        var nodes = d.nodes && typeof d.nodes === 'object' ? d.nodes : {};
        var g = nodes.grid && nodes.grid.power, h = nodes.home && nodes.home.power, pv = nodes.pv && nodes.pv.power;
        if (typeof g === 'number' && Math.abs(g) >= energyIdle) return (g > 0 ? T.energyImport : T.energyExport) + ' ' + energyPower(g);
        if (typeof h === 'number') return T.energyNames.home + ' ' + energyPower(h);
        if (typeof pv === 'number') return T.energyNames.pv + ' ' + energyPower(pv);
        return null;
    }

    // ---- Weather forecast ----

    var forecastRain = '#3d8bfd';
    var forecastTemp = '#fd7e14';

    // A row of days, under it the next hours as a temperature line over rain bars
    function renderForecast(el, w) {
        el.style.cursor = 'default';
        var box = calEl('div', 'dash-forecast');
        box.appendChild(calEl('div', 'dash-forecast-days'));
        var empty = calEl('div', 'dash-forecast-empty', T.noForecast);
        empty.hidden = true;
        box.appendChild(empty);
        if (w.chartHours > 0) {
            var wrap = calEl('div', 'dash-forecast-chart');
            wrap.appendChild(document.createElement('canvas'));
            wrap.hidden = true;
            box.appendChild(wrap);
        }
        el.appendChild(box);
    }

    // 12° for °C and °F, "280 K" otherwise; "–" without a value
    function forecastTempText(v, unit) {
        if (v == null) return '–';
        var n = fmtNum(Math.round(v));
        return /^°/.test(unit || '°') ? n + '°' : n + ' ' + unit;
    }

    function forecastWeekday(date) {
        try { return parseYmd(date).toLocaleDateString(locale, {weekday: 'short'}); }
        catch (e) { return date.slice(5); }
    }

    function forecastDay(day, unit) {
        var cell = calEl('div', 'dash-forecast-day');
        cell.title = day.date;
        cell.appendChild(calEl('div', 'dash-forecast-wd', forecastWeekday(day.date)));
        var icon = /^[\w-]+$/.test(day.icon || '') ? day.icon : 'cloud';
        cell.appendChild(calEl('i', 'bi bi-' + icon + ' dash-forecast-icon'));
        var temps = calEl('div', 'dash-forecast-temps');
        temps.appendChild(calEl('span', 'dash-forecast-max', forecastTempText(day.max, unit)));
        temps.appendChild(calEl('span', 'dash-forecast-min', forecastTempText(day.min, unit)));
        cell.appendChild(temps);
        // rain and its chance only when there are some (a narrow cell puts them in two lines)
        var rain = calEl('div', 'dash-forecast-rain');
        if (day.rain > 0) rain.appendChild(calEl('span', null, fmtNum(day.rain) + ' mm'));
        if (day.pop > 0) rain.appendChild(calEl('span', null, day.pop + ' %'));
        if (rain.firstChild) rain.insertBefore(calEl('i', 'bi bi-droplet-fill'), rain.firstChild);
        else rain.textContent = ' ';
        cell.appendChild(rain);
        return cell;
    }

    // Redrawn only when the forecast changed, not on every poll
    function updateForecast(el, w, d) {
        var days = Array.isArray(d.days) ? d.days : [];
        var hours = Array.isArray(d.hours) ? d.hours : [];
        // "no forecast" in the tile only when the state line does not say it already
        el.querySelector('.dash-forecast-empty').hidden = days.length > 0 || hours.length > 0 || !!d.none || !!d.error;
        var key = JSON.stringify([days, hours]);
        if (el._forecastKey === key) return;
        el._forecastKey = key;

        var row = el.querySelector('.dash-forecast-days');
        row.textContent = '';
        days.forEach(function(day) { row.appendChild(forecastDay(day, w.unit)); });
        row.hidden = !days.length;

        var wrap = el.querySelector('.dash-forecast-chart');
        if (!wrap) return;
        wrap.hidden = hours.length < 2;
        if (wrap.hidden) return;
        var labels = hours.map(function(h) { return hhmm(h.at, w.zone); });
        var temps = hours.map(function(h) { return h.temp; });
        var rains = hours.map(function(h) { return h.rain || 0; });
        var maxRain = Math.max.apply(null, rains);
        var chartKey = 'forecast-' + w.id;
        var chart = chartInstances[chartKey];
        if (chart) {
            chart.data.labels = labels;
            chart.data.datasets[0].data = temps;
            chart.data.datasets[1].data = rains;
            chart.options.scales.y1.display = maxRain > 0;
            chart.update('none');
            return;
        }
        var tempColor = resolveColor(w.color) || forecastTemp;
        var unit = w.unit || '°C';
        chartInstances[chartKey] = new Chart(wrap.querySelector('canvas'), {
            type: 'bar',
            data: {
                labels: labels,
                datasets: [{
                    type: 'line',
                    label: T.temperature,
                    data: temps,
                    yAxisID: 'y',
                    borderColor: tempColor,
                    backgroundColor: tempColor,
                    borderWidth: 2,
                    pointRadius: 0,
                    tension: 0.35,
                    order: 0,
                }, {
                    type: 'bar',
                    label: T.rain,
                    data: rains,
                    yAxisID: 'y1',
                    backgroundColor: colorToRGBA(forecastRain, 0.45),
                    borderRadius: 2,
                    barPercentage: 0.8,
                    categoryPercentage: 0.9,
                    order: 1,
                }]
            },
            options: {
                responsive: true,
                maintainAspectRatio: false,
                scales: {
                    x: {
                        ticks: { color: 'rgba(128,128,128,0.9)', maxTicksLimit: 8, maxRotation: 0, font: {size: 10} },
                        grid: { display: false },
                    },
                    y: {
                        grace: '10%',
                        ticks: { color: 'rgba(128,128,128,0.9)', maxTicksLimit: 5, font: {size: 10},
                            callback: function(v) { return forecastTempText(v, unit); } },
                        grid: { color: 'rgba(128,128,128,0.12)' },
                    },
                    y1: {
                        display: maxRain > 0,
                        position: 'right',
                        min: 0,
                        suggestedMax: 2,
                        ticks: { color: colorToRGBA(forecastRain, 0.9), maxTicksLimit: 4, font: {size: 10},
                            callback: function(v) { return fmtNum(v) + ' mm'; } },
                        grid: { display: false },
                    }
                },
                interaction: { intersect: false, mode: 'index' },
                plugins: {
                    legend: { display: false },
                    tooltip: {
                        callbacks: {
                            label: function(item) {
                                var v = item.raw;
                                if (v == null) return '';
                                return item.dataset.yAxisID === 'y1' ? T.rain + ': ' + fmtNum(v) + ' mm'
                                    : T.temperature + ': ' + withUnit(v, unit);
                            }
                        }
                    }
                },
                animation: { duration: 0 },
            }
        });
    }

    // ---- Table ----

    function own(o, k) { return o && typeof o === 'object' && Object.prototype.hasOwnProperty.call(o, k) ? o[k] : null; }

    // ✓ and — for booleans, a number rounded with its unit, text as it is, nothing for nil
    function tableCellText(v, col) {
        if (v == null) return '';
        if (typeof v === 'boolean') return v ? '✓' : '—';
        if (typeof v === 'number') return withUnit(v, col.unit, col.decimals);
        return String(v);
    }

    // numbers, text, booleans, empty last (as the server sorts); text in the viewer's language
    function tableRank(v) {
        return typeof v === 'number' ? 1 : typeof v === 'string' ? 2 : typeof v === 'boolean' ? 3 : 4;
    }
    function tableCompare(a, b) {
        var ra = tableRank(a), rb = tableRank(b);
        if (ra !== rb) return ra - rb;
        if (ra === 1) return a - b;
        if (ra === 2) return a.localeCompare(b, lang, {numeric: true, sensitivity: 'base'});
        if (ra === 3) return (a ? 1 : 0) - (b ? 1 : 0);
        return 0;
    }

    // Column headers sort the rows: a tap ascending, another descending
    function renderTable(el, w) {
        el.style.cursor = 'default';
        var box = calEl('div', 'dash-table-wrap');
        var table = calEl('table', 'dash-table');
        var tr = document.createElement('tr');
        (w.columns || []).forEach(function(col) {
            var th = calEl('th', col.align === 'right' ? 'right' : null);
            th.scope = 'col';
            th.dataset.key = col.key;
            var btn = calEl('button', 'dash-table-sort', col.label || col.key);
            btn.type = 'button';
            btn.appendChild(calEl('i', 'bi dash-table-arrow'));
            btn.addEventListener('click', function(ev) {
                ev.stopPropagation();
                var s = el._tableSort;
                el._tableSort = { key: col.key, dir: s && s.key === col.key ? -s.dir : 1 };
                drawTable(el, w);
            });
            th.appendChild(btn);
            tr.appendChild(th);
        });
        table.appendChild(document.createElement('thead')).appendChild(tr);
        table.appendChild(document.createElement('tbody'));
        table.hidden = true; // until rows come: a failing table shows no empty headers
        box.appendChild(table);
        var empty = calEl('div', 'dash-table-empty', T.noData);
        empty.hidden = true;
        box.appendChild(empty);
        el.appendChild(box);
        el._tableSort = w.sort ? { key: w.sort, dir: w.desc ? -1 : 1 } : null;
    }

    // Redrawn only when the rows changed; after an error the last rows stay
    function updateTable(el, w, d) {
        if (!Array.isArray(d.rows)) return;
        var key = JSON.stringify(d.rows);
        if (el._tableKey === key) return;
        el._tableKey = key;
        el._tableRows = d.rows;
        drawTable(el, w);
    }

    // Cells with textContent only: row data never becomes markup
    function drawTable(el, w) {
        var cols = w.columns || [];
        var rows = (el._tableRows || []).map(function(r, i) {
            return { v: own(r, 'v'), c: own(r, 'c'), i: i };
        });
        var s = el._tableSort;
        if (s) {
            // empty cells stay last both ways
            rows.sort(function(a, b) {
                var x = own(a.v, s.key), y = own(b.v, s.key);
                if ((x == null) !== (y == null)) return x == null ? 1 : -1;
                return s.dir * tableCompare(x, y) || a.i - b.i;
            });
        }
        el.querySelectorAll('.dash-table th').forEach(function(th) {
            var on = !!s && th.dataset.key === s.key;
            if (on) th.setAttribute('aria-sort', s.dir > 0 ? 'ascending' : 'descending');
            else th.removeAttribute('aria-sort');
            th.querySelector('.dash-table-arrow').className = 'bi dash-table-arrow' +
                (on ? (s.dir > 0 ? ' bi-caret-up-fill' : ' bi-caret-down-fill') : '');
        });
        var tbody = el.querySelector('.dash-table tbody');
        tbody.textContent = '';
        rows.forEach(function(row) {
            var tr = document.createElement('tr');
            cols.forEach(function(col) {
                var td = calEl('td', col.align === 'right' ? 'right' : null, tableCellText(own(row.v, col.key), col));
                td.dataset.label = col.label || col.key;
                var c = own(row.c, col.key);
                c = typeof c === 'string' ? resolveColor(c) : null;
                if (typeof c === 'string') {
                    td.classList.add('dash-table-colored');
                    td.style.setProperty('--cell-c', c);
                }
                tr.appendChild(td);
            });
            tbody.appendChild(tr);
        });
        el.querySelector('.dash-table').hidden = !rows.length;
        el.querySelector('.dash-table-empty').hidden = rows.length > 0;
    }

    // ---- Text input and list: text sent on Enter or the button ----

    // A field with its button and the error line; send(text, done) posts it, done(error) answers
    function textForm(w, cls, placeholder, icon, buttonText, label, send) {
        var form = calEl('form', 'dash-text-form ' + cls);
        form.noValidate = true;
        var row = calEl('div', 'dash-text-row');
        var input = calEl('input', 'dash-text-input');
        input.type = 'text';
        input.maxLength = w.maxLength || 200;
        input.autocomplete = 'off';
        input.enterKeyHint = 'send';
        if (placeholder) input.placeholder = placeholder;
        input.setAttribute('aria-label', placeholder || w.label || '');
        var btn = calEl('button', 'dash-text-btn');
        btn.type = 'submit';
        btn.setAttribute('aria-label', buttonText || label);
        if (buttonText) btn.textContent = buttonText;
        else btn.appendChild(calEl('i', 'bi bi-' + icon));
        var err = calEl('div', 'dash-text-error');
        err.setAttribute('role', 'alert');
        err.hidden = true;
        row.appendChild(input);
        row.appendChild(btn);
        form.appendChild(row);
        form.appendChild(err);
        input.addEventListener('input', function() { err.hidden = true; });
        form.addEventListener('submit', function(e) {
            e.preventDefault();
            var text = input.value.trim();
            if (!text || form.classList.contains('sending')) return;
            form.classList.add('sending');
            send(text, function(error) {
                form.classList.remove('sending');
                if (error) {
                    err.textContent = error;
                    err.hidden = false;
                    return;
                }
                input.value = '';
                err.hidden = true;
            });
        });
        return form;
    }

    function renderInput(el, w) {
        el.style.cursor = 'default';
        el.appendChild(textForm(w, 'dash-input-form', w.placeholder, 'send', w.button, T.send, function(text, done) {
            executeAction(w.id, 'submit', text, null, false, false, function(res) {
                done(res.error || null);
            });
        }));
    }

    function renderList(el, w) {
        el.style.cursor = 'default';
        var caps = w.capabilities || {};
        el.appendChild(calEl('ul', 'dash-list'));
        el.appendChild(calEl('div', 'dash-list-empty', w.empty || '—'));
        if (caps.add) {
            el.appendChild(textForm(w, 'dash-list-add', w.placeholder, 'plus-lg', null, T.addItem, function(text, done) {
                listAction(el, w, 'add', text, done);
            }));
        }
    }

    // An item's change or a new one; the answer carries the list as it is now. The add field
    // hears every answer (a toggle sent meanwhile must not leave it sending); items only the latest
    function listAction(el, w, action, value, done) {
        executeAction(w.id, action, value, null, false, false, function(res, stale) {
            if (res.error) {
                el._listKey = null; // a poll draws the items again, without the change shown early
                if (done) done(res.error);
                else if (!res.expired) VCLU.showToast(res.error, 'danger'); // expired: toasted already
                return;
            }
            if (done) done(null);
            if (!stale && Array.isArray(res.items)) updateWidget(w.id, { items: res.items, total: res.total }, true);
        });
    }

    // Redrawn only when the items changed; after an error the last items stay. Not while an item
    // is edited: the newest items wait for the edit to end
    function updateList(el, w, d) {
        if (!Array.isArray(d.items)) return;
        el._listLast = d;
        if (el._listEditing) return;
        var key = JSON.stringify(d.items);
        if (el._listKey === key) return;
        el._listKey = key;
        var caps = w.capabilities || {};
        var ul = el.querySelector('.dash-list');
        ul.textContent = '';
        d.items.forEach(function(it) {
            var id = String(it.id);
            var li = calEl('li', 'dash-list-item' + (it.done ? ' done' : ''));
            var body = calEl(caps.toggle ? 'label' : 'div', 'dash-list-body');
            if (caps.toggle) {
                var box = calEl('input', 'dash-list-check');
                box.type = 'checkbox';
                box.checked = !!it.done;
                box.addEventListener('change', function() {
                    li.classList.toggle('done', box.checked);
                    listAction(el, w, 'toggle', { id: id, done: box.checked });
                });
                body.appendChild(box);
            }
            var text = calEl('span', 'dash-list-text');
            var label = calEl('span', 'dash-list-label', it.label);
            text.appendChild(label);
            if (it.note) text.appendChild(calEl('span', 'dash-list-note', it.note));
            if (caps.edit) {
                label.classList.add('editable');
                label.addEventListener('click', function(e) {
                    e.preventDefault(); // inside the checkbox's label: not a toggle
                    editListItem(el, w, id, text, it.label);
                });
            }
            body.appendChild(text);
            li.appendChild(body);
            if (caps['delete']) {
                var del = calEl('button', 'dash-list-del');
                del.type = 'button';
                del.setAttribute('aria-label', T.deleteItem + ': ' + it.label);
                del.appendChild(calEl('i', 'bi bi-x-lg'));
                // the field keeps focus on the press, so its blur does not redraw the button away
                del.addEventListener('pointerdown', function(e) { if (el._listEditing) e.preventDefault(); });
                del.addEventListener('click', function() {
                    if (el._listEndEdit) el._listEndEdit();
                    li.classList.add('removing');
                    listAction(el, w, 'delete', { id: id });
                });
                li.appendChild(del);
            }
            ul.appendChild(li);
        });
        el.querySelector('.dash-list-empty').hidden = d.items.length > 0;
    }

    // The item's text as a field: Enter saves {id, text}, Esc or leaving it cancels; a refusal
    // shows under the field and the field stays
    function editListItem(el, w, id, text, current) {
        if (el._listEditing) return;
        el._listEditing = true;
        var input = calEl('input', 'dash-text-input dash-list-edit');
        input.type = 'text';
        input.value = current;
        input.maxLength = w.maxLength || 200;
        input.autocomplete = 'off';
        input.enterKeyHint = 'done';
        input.setAttribute('aria-label', T.editItem + ': ' + current);
        var err = calEl('div', 'dash-text-error');
        err.setAttribute('role', 'alert');
        err.hidden = true;
        var saved = Array.prototype.slice.call(text.childNodes);
        text.textContent = '';
        text.classList.add('editing');
        text.appendChild(input);
        text.appendChild(err);
        var sending = false;
        el._listEndEdit = function() { end(); };
        function end() {
            if (!el._listEditing) return;
            el._listEditing = false;
            el._listEndEdit = null;
            el._listKey = null;
            if (el._listLast) updateList(el, w, el._listLast);
            if (input.isConnected) { // nothing new to draw: the item as it was
                text.classList.remove('editing');
                text.textContent = '';
                saved.forEach(function(n) { text.appendChild(n); });
            }
        }
        input.addEventListener('click', function(e) { e.preventDefault(); e.stopPropagation(); });
        input.addEventListener('input', function() { err.hidden = true; });
        input.addEventListener('blur', function() { if (!sending) end(); });
        input.addEventListener('keydown', function(e) {
            if (e.key === 'Escape') { e.preventDefault(); end(); return; }
            if (e.key !== 'Enter' || e.isComposing) return;
            e.preventDefault();
            var v = input.value.trim();
            if (sending) return;
            if (!v || v === current) { end(); return; }
            sending = true;
            listAction(el, w, 'edit', { id: id, text: v }, function(error) {
                sending = false;
                if (error) {
                    err.textContent = error;
                    err.hidden = false;
                    input.focus();
                    return;
                }
                end();
            });
        });
        input.focus();
        input.select();
    }

    // ---- Event scheduler: a CLU's rules (minute, hour, days 0 Mon .. 6 Sun) ----

    var ESCH_WORKDAYS = [0, 1, 2, 3, 4], ESCH_WEEKEND = [5, 6], ESCH_ALL = [0, 1, 2, 3, 4, 5, 6];

    // T.weekdays starts on Sunday
    function eschDay(i) { return T.weekdays[(i + 1) % 7]; }
    function eschTime(r) { return r.hour == null ? r.rule : pad2(r.hour) + ':' + pad2(r.minute); }

    // "dziś 05:30", "jutro 06:45", "sb 07:00": nextIn is counted by vclu from the house's today
    function eschWhen(r, nextIn, zone) {
        if (r.hour == null) return r.rule;
        if (nextIn == null) return eschTime(r);
        if (nextIn === 0) return T.today + ' ' + eschTime(r);
        if (nextIn === 1) return T.eschTomorrow + ' ' + eschTime(r);
        return eschDay((eschHouseDay(zone) + nextIn) % 7) + ' ' + eschTime(r);
    }

    // Today's weekday in the house's zone, 0 Monday; the device's own without a zone
    function eschHouseDay(zone) {
        try {
            // en-CA writes the date as YYYY-MM-DD
            var p = new Date().toLocaleDateString('en-CA', { timeZone: zone || undefined }).split('-');
            var day = new Date(Date.UTC(+p[0], +p[1] - 1, +p[2])).getUTCDay();
            if (day >= 0) return (day + 6) % 7;
        } catch (e) { /* an unknown zone: the device's */ }
        return (new Date().getDay() + 6) % 7;
    }

    function eschSwitch(cls, label, on, onChange) {
        var b = calEl('button', cls);
        b.type = 'button';
        b.setAttribute('role', 'switch');
        b.setAttribute('aria-label', label);
        b.setAttribute('aria-checked', on ? 'true' : 'false');
        b.addEventListener('click', function(e) {
            e.stopPropagation();
            var next = b.getAttribute('aria-checked') !== 'true';
            b.setAttribute('aria-checked', next ? 'true' : 'false');
            onChange(next);
        });
        return b;
    }

    function renderEventScheduler(el, w) {
        el.style.cursor = 'default';
        var head = el.querySelector('.dash-tile-head');
        var run = eschSwitch('dash-esch-sw', T.eschRunning, false, function(on) {
            el.classList.toggle('dash-esch-off', !on);
            eschAction(el, w, on ? 'start' : 'stop');
        });
        run.hidden = true;
        head.appendChild(run);
        el.appendChild(calEl('div', 'dash-esch-rules'));
        el.appendChild(calEl('div', 'dash-esch-foot'));
        // the add form is this viewer's: a poll redraws the rules, never the form
        var ed = calEl('div', 'dash-esch-editor');
        ed.hidden = true;
        el.appendChild(ed);
        el._esch = { run: run, editor: ed, open: false, sel: ESCH_WORKDAYS.slice(), time: '06:30' };
    }

    // A refusal in the viewer's language: 403 readonly, a 400's known reason, else generic
    function eschRefusal(res) {
        var why = res.body && typeof res.body.error === 'string' ? res.body.error : '';
        if (res.status === 403 && why === 'readonly') return T.eschReadOnlyRefused;
        if (res.status !== 400) return res.error;
        if (/^the scheduler is full/.test(why)) return T.eschFullRefused;
        if (why === 'choose at least one day') return T.eschPickDay;
        if (/^(hour|minute) is /.test(why)) return T.eschPickTime;
        return T.eschRejected;
    }

    // Any action's answer: a refusal is one toast; the add form shows its own (a 400) inline
    function eschAction(el, w, action, value, done) {
        executeAction(w.id, action, value, null, false, false, function(res) {
            var raw = res.body && res.body.error;
            if (res.status === 400 && raw) console.warn('event scheduler ' + w.id + ' refused ' + action + ': ' + raw);
            if (done && (!res.error || res.status === 400)) return done(res.error ? eschRefusal(res) : null, false, raw);
            if (done) done(null, true);
            if (res.error) {
                if (!res.expired) VCLU.showToast(eschRefusal(res), 'danger'); // expired: toasted already
                el._eschKey = null;
                live.poll();
            }
        });
    }

    function eschEditor(el, w) {
        var st = el._esch, ed = st.editor;
        ed.textContent = '';
        var rowT = calEl('div', 'dash-esch-row');
        var lt = calEl('label', 'dash-esch-lbl', T.eschTime);
        var input = calEl('input', 'dash-esch-time');
        input.type = 'time';
        input.value = st.time;
        input.id = 'esch-t-' + w.id;
        lt.htmlFor = input.id;
        input.addEventListener('change', function() { st.time = input.value; });
        rowT.appendChild(lt);
        rowT.appendChild(input);
        ed.appendChild(rowT);

        var rowD = calEl('div', 'dash-esch-row');
        rowD.appendChild(calEl('span', 'dash-esch-lbl', T.eschDays));
        var pick = calEl('div', 'dash-esch-pick');
        ESCH_ALL.forEach(function(i) {
            var b = calEl('button', null, eschDay(i));
            b.type = 'button';
            b.setAttribute('aria-pressed', st.sel.indexOf(i) >= 0 ? 'true' : 'false');
            b.addEventListener('click', function() {
                st.sel = st.sel.indexOf(i) >= 0 ? st.sel.filter(function(x) { return x !== i; }) : st.sel.concat([i]).sort();
                eschEditor(el, w);
            });
            pick.appendChild(b);
        });
        rowD.appendChild(pick);
        ed.appendChild(rowD);

        var rowQ = calEl('div', 'dash-esch-row');
        rowQ.appendChild(calEl('span', 'dash-esch-lbl'));
        var quick = calEl('div', 'dash-esch-quick');
        [[T.eschWorkdays, ESCH_WORKDAYS], [T.eschWeekend, ESCH_WEEKEND], [T.eschEveryDay, ESCH_ALL]].forEach(function(q) {
            var b = calEl('button', null, q[0]);
            b.type = 'button';
            b.addEventListener('click', function() { st.sel = q[1].slice(); eschEditor(el, w); });
            quick.appendChild(b);
        });
        rowQ.appendChild(quick);
        ed.appendChild(rowQ);

        if (st.err) {
            var err = calEl('div', 'dash-esch-err', st.err);
            if (st.errRaw) err.title = st.errRaw;
            err.setAttribute('role', 'alert');
            ed.appendChild(err);
        }
        var acts = calEl('div', 'dash-esch-acts');
        var cancel = calEl('button', 'dash-esch-btn', T.schedCancel);
        cancel.type = 'button';
        cancel.addEventListener('click', function() { st.open = false; st.err = st.errRaw = ''; eschDraw(el, w); });
        var save = calEl('button', 'dash-esch-btn pri', T.eschSave);
        save.type = 'button';
        save.addEventListener('click', function() {
            var m = /^(\d{1,2}):(\d{2})/.exec(st.time || '');
            if (!m) { st.err = T.eschPickTime; st.errRaw = ''; return eschEditor(el, w); }
            if (!st.sel.length) { st.err = T.eschPickDay; st.errRaw = ''; return eschEditor(el, w); }
            save.disabled = true;
            var value = { hour: +m[1], minute: +m[2] };
            if (st.sel.length < 7) value.days = st.sel.slice();
            eschAction(el, w, 'add', value, function(error, toasted, raw) {
                save.disabled = false;
                if (toasted) return;
                if (error) { st.err = error; st.errRaw = raw || ''; return eschEditor(el, w); }
                st.open = false;
                st.err = st.errRaw = '';
                eschDraw(el, w);
            });
        });
        acts.appendChild(cancel);
        acts.appendChild(save);
        ed.appendChild(acts);
    }

    // The rules, the footer and the form as the last values and this viewer's form say
    function eschDraw(el, w) {
        var d = el._data || {}, st = el._esch;
        var ro = !!d.readonly, rules = Array.isArray(d.rules) ? d.rules.slice() : null;
        var list = el.querySelector('.dash-esch-rules'), foot = el.querySelector('.dash-esch-foot');
        list.textContent = '';
        foot.textContent = '';
        if (ro) st.open = false;
        st.run.hidden = ro || d.running == null;
        st.run.setAttribute('aria-checked', d.running ? 'true' : 'false');
        el.classList.toggle('dash-esch-off', d.running === false);
        if (!rules) {
            list.appendChild(calEl('div', 'dash-esch-empty', d.error ? T.unknown : T.loading));
            foot.hidden = st.editor.hidden = true;
            return;
        }
        // by time, as a day goes; a rule vclu cannot read last
        rules.sort(function(a, b) {
            var x = a.hour == null ? 1e4 + a.id : a.hour * 60 + a.minute, y = b.hour == null ? 1e4 + b.id : b.hour * 60 + b.minute;
            return x - y;
        });
        rules.forEach(function(r) {
            var t = eschTime(r);
            var row = calEl('div', 'dash-esch-rule' + (r.enabled ? '' : ' dis') + (d.current === r.id ? ' now' : ''));
            row.appendChild(calEl('div', 'dash-esch-t', t));
            if (!r.days) {
                var every = calEl('div', 'dash-esch-days');
                every.appendChild(calEl('span', 'dash-esch-every', T.eschEveryDay));
                row.appendChild(every);
            } else {
                var days = calEl('div', 'dash-esch-days');
                ESCH_ALL.forEach(function(i) {
                    days.appendChild(calEl('span', 'dash-esch-d' + (r.days.indexOf(i) >= 0 ? ' on' : ''), eschDay(i)));
                });
                row.appendChild(days);
            }
            if (!ro) {
                row.appendChild(eschSwitch('dash-esch-sw sm', T.eschRule.replace('{time}', t), r.enabled, function(on) {
                    row.classList.toggle('dis', !on);
                    eschAction(el, w, on ? 'enable' : 'disable', { id: r.id });
                }));
                var del = calEl('button', 'dash-esch-del');
                del.type = 'button';
                del.setAttribute('aria-label', T.deleteItem + ': ' + t);
                del.appendChild(calEl('i', 'bi bi-trash'));
                del.addEventListener('click', function() {
                    row.classList.add('removing');
                    eschAction(el, w, 'delete', { id: r.id });
                });
                row.appendChild(del);
            }
            list.appendChild(row);
        });
        var full = rules.length >= (d.max || 16);
        var count = T.eschCount.replace('{n}', rules.length).replace('{max}', d.max || 16);
        if (ro) {
            foot.className = 'dash-esch-foot ro';
            foot.hidden = false; // hidden while the rules were loading
            foot.appendChild(calEl('span', 'dash-esch-pill', T.eschReadOnly));
            if (full) foot.appendChild(calEl('span', 'dash-esch-pill', count));
        } else {
            foot.className = 'dash-esch-foot';
            foot.hidden = st.open;
            foot.appendChild(calEl('span', 'dash-esch-count', count));
            if (full) {
                foot.appendChild(calEl('span', 'dash-esch-pill', T.eschFull));
            } else {
                var add = calEl('button', 'dash-esch-btn', T.eschAdd);
                add.type = 'button';
                add.addEventListener('click', function() { st.open = true; st.err = st.errRaw = ''; eschDraw(el, w); });
                foot.appendChild(add);
            }
        }
        var wasOpen = !st.editor.hidden;
        st.editor.hidden = !st.open || ro;
        if (st.open && !ro && !wasOpen) eschEditor(el, w);
    }

    // Redrawn only when what it shows changed; the state line names the next rule
    function updateEventScheduler(el, w, d) {
        var line = el.querySelector('.dash-tile-state');
        line.textContent = '';
        var rules = Array.isArray(d.rules) ? d.rules : [];
        var next = null;
        rules.forEach(function(r) { if (r.id === d.next) next = r; });
        if (d.running === false) {
            line.appendChild(calEl('span', 'dash-esch-pill warn', T.eschStopped));
        } else if (next) {
            line.appendChild(document.createTextNode(T.eschNext + ' '));
            line.appendChild(calEl('b', null, eschWhen(next, d.nextIn, w.zone)));
        } else if (rules.length && !rules.some(function(r) { return r.enabled; })) {
            line.textContent = T.eschNone;
        }
        var key = JSON.stringify([d.rules, d.current, d.running, d.readonly, d.max, d.error]);
        if (el._eschKey === key) return;
        el._eschKey = key;
        eschDraw(el, w);
    }

    // ---- Dimmer widget ----

    // A slider sends the value it was moved to: after a pause, or at once when let go, so
    // a page reload right after does not lose it. Until then a poll leaves it alone
    // (on a phone a dragged slider has no focus). Arrow keys send after the pause too, not per step.
    function bindSlider(input, show, send, delay) {
        var timer = null, pending = null, keyed = false;
        input.addEventListener('keydown', function() { keyed = true; });
        input.addEventListener('pointerdown', function() { keyed = false; });
        input.addEventListener('blur', function() { flush(); });
        function flush() {
            clearTimeout(timer);
            timer = null;
            if (pending === null) return;
            var v = pending;
            pending = null;
            delete input.dataset.pending;
            send(v);
        }
        input.addEventListener('input', function() {
            pending = parseFloat(input.value);
            input.dataset.pending = '1';
            show(pending);
            clearTimeout(timer);
            timer = setTimeout(flush, delay);
        });
        input.addEventListener('change', function() { if (!keyed) flush(); });
    }

    // The user is moving it, or it has a value not sent yet: a poll must not overwrite it
    function userHolds(input) {
        return document.activeElement === input || input.dataset.pending === '1';
    }

    function renderDimmer(el, w) {
        el.style.cursor = 'default';

        var caps = w.capabilities || {};
        var isOn = w.on !== false;

        if (caps.toggle) {
            var head = el.querySelector('.dash-tile-head');
            head.classList.add('dash-tile-tap');
            headSwitch(el, 'dash-dimmer-toggle', isOn, function(on) {
                refreshTile(el, w, { on: on });
                el.querySelector('.dash-slider-input').classList.toggle('dimmed', !on);
                executeAction(w.id, on ? 'switchOn' : 'switchOff');
            }, head);
        }

        var row = document.createElement('div');
        row.className = 'dash-slider-row';

        var slider = document.createElement('input');
        slider.type = 'range';
        slider.className = 'dash-slider-input';
        slider.min = 0;
        slider.max = 100;
        slider.value = w.value != null ? w.value : 0;
        slider.dataset.widgetId = w.id;
        if (!isOn) slider.classList.add('dimmed');

        bindSlider(slider, function(v) { refreshTile(el, w, { value: v, on: v > 0 }); },
            function(v) { executeAction(w.id, 'set', v); }, 500);

        row.appendChild(slider);
        el.appendChild(row);
    }

    // ---- Color picker widget ----

    // The light's own colour tints the tile (icon, switch, slider thumbs) while it is on,
    // unless the dashboard gave the widget a colour.
    function applyLightColor(el, rgb, isOn) {
        if (el.dataset.ownColor) return;
        if (rgb && isOn) {
            el.style.setProperty('--widget-color', 'rgb(' + rgb.r + ',' + rgb.g + ',' + rgb.b + ')');
        } else {
            el.style.removeProperty('--widget-color');
        }
    }

    function markPreset(el, rgb) {
        var dots = el.querySelectorAll('.dash-color-preset:not(.dash-color-custom)');
        for (var i = 0; i < dots.length; i++) {
            var c = dots[i].style.backgroundColor.match(/(\d+)/g);
            var near = false;
            if (rgb && c) {
                var dr = (rgb.r || 0) - parseInt(c[0]);
                var dg = (rgb.g || 0) - parseInt(c[1]);
                var db = (rgb.b || 0) - parseInt(c[2]);
                near = Math.sqrt(dr*dr + dg*dg + db*db) < 30;
            }
            dots[i].classList.toggle('selected', near);
        }
    }

    function toHex(rgb) {
        function h(v) { v = Math.max(0, Math.min(255, Math.round(v || 0))); return (v < 16 ? '0' : '') + v.toString(16); }
        return '#' + h(rgb.r) + h(rgb.g) + h(rgb.b);
    }

    // A compact slider row: small icon, range 0..100, value in %.
    function colorSlider(el, w, role, icon, title, value, action) {
        var row = document.createElement('div');
        row.className = 'dash-slider-row dash-color-row';
        row.title = title;

        var ic = document.createElement('i');
        ic.className = 'bi bi-' + icon + ' dash-color-row-icon';
        row.appendChild(ic);

        var slider = document.createElement('input');
        slider.type = 'range';
        slider.className = 'dash-slider-input';
        slider.min = 0;
        slider.max = 100;
        slider.value = value != null ? value : 0;
        slider.dataset.role = role;

        var valEl = document.createElement('span');
        valEl.className = 'dash-slider-value';
        valEl.dataset.role = role;
        valEl.textContent = value != null ? value + '%' : '--';

        bindSlider(slider, function(v) {
            valEl.textContent = v + '%';
            if (role === 'brightness') refreshTile(el, w, { brightness: v, on: v > 0 });
        }, function(v) { executeAction(w.id, action, v); }, 500);

        row.appendChild(slider);
        row.appendChild(valEl);
        el.appendChild(row);
    }

    function renderColor(el, w) {
        el.style.cursor = 'default';

        var caps = w.capabilities || {};
        var isOn = w.on !== false;
        applyLightColor(el, w.rgb, isOn);

        if (caps.toggle) {
            var head = el.querySelector('.dash-tile-head');
            head.classList.add('dash-tile-tap');
            headSwitch(el, 'dash-color-toggle', isOn, function(on) {
                refreshTile(el, w, { on: on });
                executeAction(w.id, on ? 'switchOn' : 'switchOff');
                if (!on) applyLightColor(el, null, false);
            }, head);
        }

        var presetsRow = document.createElement('div');
        presetsRow.className = 'dash-color-presets';

        (w.presets || []).forEach(function(preset) {
            var dot = document.createElement('button');
            dot.className = 'dash-color-preset';
            dot.style.backgroundColor = 'rgb(' + preset.r + ',' + preset.g + ',' + preset.b + ')';
            dot.title = preset.label || '';
            dot.addEventListener('click', function(e) {
                e.stopPropagation();
                executeAction(w.id, 'setColor', { r: preset.r, g: preset.g, b: preset.b });
                var rgb = { r: preset.r, g: preset.g, b: preset.b };
                markPreset(el, rgb);
                applyLightColor(el, rgb, true);
            });
            presetsRow.appendChild(dot);
        });

        // Any other colour: the last dot opens the system colour picker.
        var custom = document.createElement('label');
        custom.className = 'dash-color-preset dash-color-custom';
        custom.title = T.colour;
        var picker = document.createElement('input');
        picker.type = 'color';
        picker.value = w.rgb ? toHex(w.rgb) : '#ffffff';
        picker.addEventListener('change', function(e) {
            e.stopPropagation();
            var v = picker.value;
            var rgb = { r: parseInt(v.substr(1, 2), 16), g: parseInt(v.substr(3, 2), 16), b: parseInt(v.substr(5, 2), 16) };
            executeAction(w.id, 'setColor', rgb);
            markPreset(el, rgb);
            applyLightColor(el, rgb, true);
        });
        custom.appendChild(picker);
        presetsRow.appendChild(custom);

        el.appendChild(presetsRow);
        markPreset(el, w.rgb);

        if (caps.brightness) {
            colorSlider(el, w, 'brightness', 'brightness-high', T.brightness, w.brightness, 'set');
        }
        if (caps.white) {
            colorSlider(el, w, 'white', 'lightbulb', T.white, w.white, 'setWhite');
        }
    }

    // ---- Colour temperature widget ----

    // Approximate RGB of white light at k kelvin (Tanner Helland, as color.kelvinToRGB in Lua)
    function kelvinRGB(k) {
        var t = Math.max(1000, Math.min(40000, k)) / 100;
        function c(v) { return Math.round(Math.max(0, Math.min(255, v))); }
        var r = t <= 66 ? 255 : 329.698727446 * Math.pow(t - 60, -0.1332047592);
        var g = t <= 66 ? 99.4708025861 * Math.log(t) - 161.1195681661 : 288.1221695283 * Math.pow(t - 60, -0.0755148492);
        var b = t >= 66 ? 255 : (t <= 19 ? 0 : 138.5177312231 * Math.log(t - 10) - 305.0447927307);
        return { r: c(r), g: c(g), b: c(b) };
    }

    // The tile's tint: amber to blue, as white light reads poorly on a light tile
    var tintStops = [[2700, [255, 159, 67]], [3800, [240, 190, 90]], [4800, [120, 180, 230]], [6500, [70, 150, 255]]];
    function kelvinTint(k) {
        var a = tintStops[0], b = tintStops[tintStops.length - 1];
        for (var i = 1; i < tintStops.length; i++) {
            if (k <= tintStops[i][0]) { a = tintStops[i - 1]; b = tintStops[i]; break; }
        }
        var t = Math.max(0, Math.min(1, (k - a[0]) / (b[0] - a[0])));
        function c(j) { return Math.round(a[1][j] + (b[1][j] - a[1][j]) * t); }
        return { r: c(0), g: c(1), b: c(2) };
    }

    // "3000 K · ciepła"
    function kelvinText(k) {
        var word = k < 3500 ? T.ctWarm : (k > 5000 ? T.ctCool : T.ctNeutral);
        return Math.round(k) + ' K · ' + word;
    }

    // The track from min to max as the light looks
    function kelvinGradient(min, max) {
        var stops = [];
        for (var i = 0; i <= 6; i++) {
            var rgb = kelvinRGB(min + (max - min) * i / 6);
            stops.push('rgb(' + rgb.r + ',' + rgb.g + ',' + rgb.b + ') ' + Math.round(i * 100 / 6) + '%');
        }
        return 'linear-gradient(to right, ' + stops.join(', ') + ')';
    }

    // Off, or nothing known yet: the track is dimmed
    function ctDimmed(d) {
        return d.on === false || (d.on == null && d.kelvin == null);
    }

    function renderColorTemp(el, w) {
        el.style.cursor = 'default';
        var caps = w.capabilities || {};
        var isOn = w.on !== false;
        if (w.kelvin != null) applyLightColor(el, kelvinTint(w.kelvin), isOn);
        el._data = { on: w.on, kelvin: w.kelvin };

        var row = document.createElement('div');
        row.className = 'dash-slider-row';
        var slider = document.createElement('input');
        slider.type = 'range';
        slider.className = 'dash-slider-input dash-ct-input';
        slider.min = w.min;
        slider.max = w.max;
        slider.step = w.step;
        slider.value = w.kelvin != null ? w.kelvin : (w.min + w.max) / 2;
        slider.dataset.role = 'kelvin';
        slider.setAttribute('aria-label', T.colorTemp);
        slider.style.background = kelvinGradient(w.min, w.max);
        slider.classList.toggle('dimmed', ctDimmed(w));
        bindSlider(slider, function(v) {
            refreshTile(el, w, { kelvin: v });
            if (el._data.on !== false) applyLightColor(el, kelvinTint(v), true);
        }, function(v) { executeAction(w.id, 'setKelvin', v); }, 500);
        row.appendChild(slider);

        if (caps.toggle) {
            var head = el.querySelector('.dash-tile-head');
            head.classList.add('dash-tile-tap');
            headSwitch(el, 'dash-ct-toggle', w.on === true, function(on) {
                refreshTile(el, w, { on: on });
                slider.classList.toggle('dimmed', !on);
                applyLightColor(el, on ? kelvinTint(parseFloat(slider.value)) : null, on);
                executeAction(w.id, on ? 'switchOn' : 'switchOff');
            }, head);
        }
        el.appendChild(row);

        if (caps.brightness) {
            colorSlider(el, w, 'brightness', 'brightness-high', T.brightness, w.brightness, 'set');
        }
    }

    // ---- Chart data helpers ----

    // Moving average smoothing (window=3 by default)
    function smoothValues(vals, win) {
        if (!win) win = 3;
        if (vals.length < win) return vals;
        var out = [];
        var half = Math.floor(win / 2);
        for (var i = 0; i < vals.length; i++) {
            var sum = 0, count = 0;
            for (var j = Math.max(0, i - half); j <= Math.min(vals.length - 1, i + half); j++) {
                sum += vals[j]; count++;
            }
            out.push(Math.round(sum / count * 100) / 100);
        }
        return out;
    }

    // Downsample to ~maxPts points (every-Nth, keeping first and last)
    function downsample(data, maxPts) {
        if (!maxPts) maxPts = 300;
        if (data.length <= maxPts) return data;
        var step = data.length / maxPts;
        var out = [data[0]];
        for (var i = 1; i < maxPts - 1; i++) {
            out.push(data[Math.round(i * step)]);
        }
        out.push(data[data.length - 1]);
        return out;
    }

    // Auto-pad Y axis: ensure at least minRange visible (avoids noise-zoom)
    function calcYBounds(values, wMin, wMax, minRange) {
        if (wMin != null && wMax != null) return {min: wMin, max: wMax};
        if (!minRange) minRange = 2;
        if (!values.length) return {min: wMin, max: wMax};
        var lo = values[0], hi = values[0];
        for (var i = 1; i < values.length; i++) {
            if (values[i] < lo) lo = values[i];
            if (values[i] > hi) hi = values[i];
        }
        var range = hi - lo;
        if (range < minRange) {
            var mid = (lo + hi) / 2;
            lo = mid - minRange / 2;
            hi = mid + minRange / 2;
        } else {
            // Small padding (10%)
            var pad = range * 0.1;
            lo -= pad;
            hi += pad;
        }
        return {
            min: wMin != null ? wMin : Math.floor(lo * 10) / 10,
            max: wMax != null ? wMax : Math.ceil(hi * 10) / 10
        };
    }

    // A theme's colour as the server takes it (themeColorOK): plain characters, no function that loads a file
    var CSS_LOADS = ['url(', 'src(', 'image(', 'image-set(', 'cross-fade(', 'element('];
    function themeColorOk(v) {
        if (typeof v !== 'string' || !/^[#A-Za-z0-9 .,%()\/-]{1,200}$/.test(v)) return false;
        return (v.match(/[A-Za-z-]*\(/g) || []).every(function(f) {
            return CSS_LOADS.indexOf(f.toLowerCase().replace(/^-[a-z]+-/, '')) < 0;
        });
    }

    // The wallpaper is a path of this vclu or an https:// address (media: is resolved by the server)
    function wallpaperOk(u) {
        return typeof u === 'string' && u.length <= 2048 &&
            ((u.charAt(0) === '/' && u.charAt(1) !== '/' && u.charAt(1) !== '\\') || /^https:\/\/[^\/]/i.test(u));
    }

    // url("...") with every character outside a plain URL's written as a CSS escape
    function cssUrl(u) {
        return 'url("' + u.replace(/[^A-Za-z0-9\/:._~?&=%+,#-]/gu, function(c) {
            return '\\' + c.codePointAt(0).toString(16) + ' ';
        }) + '")';
    }

    // The theme's accent as a value a canvas can draw with
    function themeAccent() {
        var c = getComputedStyle(document.documentElement).getPropertyValue('--dash-accent').trim();
        return /^#[0-9a-f]{3}([0-9a-f]{3})?$/i.test(c) ? c : 'rgba(39,194,168,1)';
    }

    // Resolve color to an rgba string (for fill backgrounds)
    function colorToRGBA(c, alpha) {
        // Already rgba
        if (c.indexOf('rgba') === 0) return c.replace(/[\d.]+\)$/, alpha + ')');
        // Hex
        if (c[0] === '#') {
            var hex = c.slice(1);
            if (hex.length === 3) hex = hex[0]+hex[0]+hex[1]+hex[1]+hex[2]+hex[2];
            var r = parseInt(hex.slice(0,2),16), g = parseInt(hex.slice(2,4),16), b = parseInt(hex.slice(4,6),16);
            return 'rgba('+r+','+g+','+b+','+alpha+')';
        }
        // CSS var or named — can't convert, return transparent
        return 'rgba(39,194,168,' + alpha + ')';
    }

    // ---- Chart / Sparkline rendering ----

    function renderChart(el, w) {
        el.classList.add('dash-widget-chart-container');
        el.style.cursor = 'default';

        var wrap = document.createElement('div');
        wrap.className = 'dash-chart-wrap';
        var canvas = document.createElement('canvas');
        canvas.id = 'chart-' + w.id;
        wrap.appendChild(canvas);
        el.appendChild(wrap);
        setState(el, 'unknown', T.unknown);

        var refresh = function() {
            var c = document.getElementById('chart-' + w.id);
            if (c) fetchChartData(w, c);
        };
        if (w.ranges && w.ranges.length > 1) {
            var key = 'vclu.range.' + dashId + '.' + w.id;
            try {
                var saved = localStorage.getItem(key);
                if (saved && w.ranges.indexOf(saved) >= 0) w._range = saved;
            } catch (e) { /* the default range */ }
            var bar = calEl('div', 'dash-chart-ranges');
            bar.setAttribute('role', 'group');
            w.ranges.forEach(function(r) {
                var b = bar.appendChild(calEl('button', 'dash-chart-range', rangeName(r)));
                b.type = 'button';
                b.dataset.range = r;
                b.setAttribute('aria-pressed', String(r === chartRange(w)));
                b.addEventListener('click', function(e) {
                    e.stopPropagation();
                    if (r === chartRange(w)) return;
                    w._range = r;
                    try { localStorage.setItem(key, r); } catch (e2) { /* per page only */ }
                    bar.querySelectorAll('.dash-chart-range').forEach(function(x) {
                        x.setAttribute('aria-pressed', String(x.dataset.range === r));
                    });
                    refresh();
                    startChartTimer(w.id, refresh, chartRefreshMs(w));
                });
            });
            el.insertBefore(bar, wrap);
        }

        fetchChartData(w, canvas);
        startChartTimer(w.id, refresh, chartRefreshMs(w));
    }

    // An x label: the time within a day or two, then the day, then the month
    function chartLabel(ts, secs) {
        var dt = new Date(ts * 1000);
        if (secs <= 36 * 3600) return dt.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' });
        if (secs <= 8 * 86400) return dt.toLocaleDateString(locale, { weekday: 'short', day: 'numeric' });
        if (secs <= 100 * 86400) return dt.toLocaleDateString(locale, { day: 'numeric', month: 'numeric' });
        return dt.toLocaleDateString(locale, { month: 'short', year: '2-digit' });
    }

    function fetchChartData(w, canvas) {
        var range = chartRange(w);
        fetch('/api/dashboard/' + dashId + '/metrics?path=' + encodeURIComponent(w.metricPath) + '&range=' + range)
            .then(okJSON)
            .then(function(data) {
                // Downsample long ranges
                data = downsample(data, 300);

                if (range !== chartRange(w)) return; // the viewer switched while this loaded
                var secs = rangeSecs(range);
                var labels = data.map(function(d) { return chartLabel(d[0], secs); });
                var rawValues = data.map(function(d) { return d[1]; });
                var bu = byteUnit(w.unit, rawValues.reduce(function(m, v) { return Math.max(m, Math.abs(v)); }, 0));
                var unit = bu.unit;
                canvas.$unit = unit; // read by the axis and tooltip, also on the first draw
                if (bu.div !== 1) rawValues = rawValues.map(function(v) { return v / bu.div; });
                var tile = canvas.closest('.dash-widget');
                if (tile && rawValues.length) {
                    setState(tile, 'value', withUnit(Math.round(rawValues[rawValues.length - 1] * 10) / 10, unit));
                }

                // Smooth to reduce sensor jitter
                var values = smoothValues(rawValues, 3);

                var color = resolveColor(w.color) || themeAccent();
                var fillBg = colorToRGBA(color, 0.08);
                var yBounds = calcYBounds(values, w.min != null ? w.min / bu.div : w.min, w.max != null ? w.max / bu.div : w.max, 2);

                if (chartInstances[w.id]) {
                    var chart = chartInstances[w.id];
                    chart.data.labels = labels;
                    chart.data.datasets[0].data = values;
                    chart.options.scales.y.min = yBounds.min;
                    chart.options.scales.y.max = yBounds.max;
                    chart.update('none');
                } else {
                    chartInstances[w.id] = new Chart(canvas, {
                        type: 'line',
                        data: {
                            labels: labels,
                            datasets: [{
                                data: values,
                                borderColor: color,
                                backgroundColor: w.fill === false ? 'transparent' : fillBg,
                                fill: w.fill !== false,
                                borderWidth: 2,
                                pointRadius: 0,
                                tension: 0.3,
                            }]
                        },
                        options: {
                            responsive: true,
                            maintainAspectRatio: false,
                            scales: {
                                x: {
                                    ticks: { color: 'rgba(128,128,128,0.9)', maxTicksLimit: 6, font: {size: 10} },
                                    grid: { color: 'rgba(128,128,128,0.12)' },
                                },
                                y: {
                                    min: yBounds.min,
                                    max: yBounds.max,
                                    ticks: {
                                        color: 'rgba(128,128,128,0.9)', font: {size: 10},
                                        callback: function(v) { return v + (canvas.$unit ? ' ' + canvas.$unit : ''); }
                                    },
                                    grid: { color: 'rgba(128,128,128,0.12)' },
                                }
                            },
                            interaction: { intersect: false, mode: 'index' },
                            plugins: {
                                legend: { display: false },
                                tooltip: {
                                    callbacks: {
                                        title: function(items) {
                                            var idx = items[0].dataIndex;
                                            var ts = data[idx][0] * 1000;
                                            var d = new Date(ts);
                                            if (range === '7d') {
                                                return d.toLocaleDateString(locale, {weekday:'short', month:'short', day:'numeric'})
                                                    + ' ' + d.toLocaleTimeString(locale, {hour:'2-digit', minute:'2-digit'});
                                            } else if (range === '24h') {
                                                return d.toLocaleDateString(locale, {weekday:'short'})
                                                    + ' ' + d.toLocaleTimeString(locale, {hour:'2-digit', minute:'2-digit'});
                                            }
                                            return d.toLocaleTimeString(locale, {hour:'2-digit', minute:'2-digit', second:'2-digit'});
                                        },
                                        label: function(item) {
                                            var v = parseFloat(item.raw);
                                            var formatted = isNaN(v) ? item.formattedValue : v.toFixed(1);
                                            return formatted + (canvas.$unit ? ' ' + canvas.$unit : '');
                                        }
                                    }
                                }
                            },
                            animation: { duration: 0 },
                        }
                    });
                }
            })
            .catch(httpOnly); // a busy or offline vCLU: the next refresh asks again
    }

    function fetchSparkline(w, canvas) {
        var range = w.sparkRange || '2h';
        fetch('/api/dashboard/' + dashId + '/metrics?path=' + encodeURIComponent(w.spark) + '&range=' + range)
            .then(okJSON)
            .then(function(data) {
                data = downsample(data, 60);
                var values = smoothValues(data.map(function(d) { return d[1]; }), 3);
                var color = resolveColor(w.color) || themeAccent();
                var key = 'spark-' + w.id;

                if (chartInstances[key]) {
                    var chart = chartInstances[key];
                    chart.data.labels = values.map(function(_, i) { return i; });
                    chart.data.datasets[0].data = values;
                    chart.update('none');
                } else {
                    chartInstances[key] = new Chart(canvas, {
                        type: 'line',
                        data: {
                            labels: values.map(function(_, i) { return i; }),
                            datasets: [{
                                data: values,
                                borderColor: color,
                                backgroundColor: function(ctx) {
                                    var chart = ctx.chart;
                                    var area = chart.chartArea;
                                    if (!area) return colorToRGBA(color, 0.15);
                                    var grad = chart.ctx.createLinearGradient(0, area.top, 0, area.bottom);
                                    grad.addColorStop(0, colorToRGBA(color, 0.2));
                                    grad.addColorStop(1, colorToRGBA(color, 0.02));
                                    return grad;
                                },
                                fill: true,
                                borderWidth: 1.5,
                                pointRadius: 0,
                                tension: 0.35,
                                borderCapStyle: 'round',
                                borderJoinStyle: 'round',
                            }]
                        },
                        options: {
                            responsive: true,
                            maintainAspectRatio: false,
                            plugins: { legend: { display: false }, tooltip: { enabled: false } },
                            scales: { x: { display: false }, y: { display: false } },
                            animation: { duration: 0 },
                            interaction: { enabled: false },
                        }
                    });
                }
            })
            .catch(httpOnly); // a busy or offline vCLU: the next refresh asks again
    }

    // ---- Bars: one bar per hour or day of the house's zone, aggregated by the server ----

    var bars = {}; // widgetId -> {refresh, observer}

    function barsRefreshMs(w) {
        if (w.refresh) return w.refresh * 1000;
        return w.bucket === '1h' ? 60000 : w.bucket === '1d' ? 300000 : 900000;
    }

    // 1, 2 or 5 times a power of ten, so the grid lines fall on round numbers
    function niceStep(span) {
        if (!(span > 0)) return 1;
        var p = Math.pow(10, Math.floor(Math.log(span) / Math.LN10));
        var f = span / p;
        return (f <= 1 ? 1 : f <= 2 ? 2 : f <= 5 ? 5 : 10) * p;
    }

    function barsDecimals(w, maxAbs) {
        if (w.decimals != null) return w.decimals;
        if (maxAbs >= 100) return 0;
        return maxAbs >= 1 ? 1 : 2;
    }

    // a bucket's month by name: "lis" or "listopad 2026"
    function barsMonth(b, long) {
        var dt = new Date(Number(b.date.slice(0, 4)), Number(b.date.slice(5, 7)) - 1, 15);
        return dt.toLocaleDateString(locale, long ? { month: 'long', year: 'numeric' } : { month: 'short' });
    }

    // "cz 30.10" for a day, "14:00–15:00" for an hour (with the day beyond one day of hours),
    // "od 3.11" for a week, "listopad 2026" for a month
    function barsWhen(w, b, n) {
        var dm = Number(b.date.slice(8)) + '.' + b.date.slice(5, 7);
        if (w.bucket === '1d') return T.weekdays[b.wd] + ' ' + dm;
        if (w.bucket === '1w') return T.weekFrom.replace('{d}', dm);
        if (w.bucket === '1mo') return barsMonth(b, true);
        // the bucket's own end: 01:00–03:00 on a spring-forward night
        var h = pad2(b.h) + ':00–' + pad2(b.eh != null ? b.eh : (b.h + 1) % 24) + ':00';
        return n > 24 ? T.weekdays[b.wd] + ' ' + dm + ', ' + h : h;
    }

    function renderBars(el, w) {
        el.style.cursor = 'default';
        if (w.compare) {
            var legend = calEl('div', 'dash-bars-legend');
            var a = legend.appendChild(calEl('span', 'dash-bars-key'));
            a.appendChild(calEl('i', 'dash-bars-swatch'));
            a.appendChild(document.createTextNode(w.label || ''));
            var b = legend.appendChild(calEl('span', 'dash-bars-key dash-bars-key-cmp'));
            b.appendChild(calEl('i', 'dash-bars-swatch dash-bars-swatch-cmp'));
            b.appendChild(document.createTextNode(w.compareLabel || T.compare));
            el.appendChild(legend);
        }
        var wrap = el.appendChild(calEl('div', 'dash-bars-wrap'));
        wrap.tabIndex = 0;
        var tip = calEl('div', 'dash-bars-tip');
        tip.setAttribute('role', 'status');
        tip.setAttribute('aria-live', 'polite');
        tip.hidden = true;
        wrap.appendChild(tip);
        setState(el, 'unknown', T.unknown);

        var st = { el: el, wrap: wrap, tip: tip, w: w, data: null, sel: -1, drawn: false };
        function load() {
            fetchJSON('/api/dashboard/' + dashId + '/bars?widget=' + encodeURIComponent(w.id))
                .then(function(res) {
                    if (!res || !res.buckets) return;
                    st.data = res;
                    drawBars(st);
                })
                .catch(function() {});
        }
        wrap.addEventListener('keydown', function(e) {
            if (!st.data) return;
            var n = st.data.buckets.length;
            if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
                e.preventDefault();
                var i = st.sel < 0 ? n - 1 : st.sel + (e.key === 'ArrowLeft' ? -1 : 1);
                selectBar(st, Math.max(0, Math.min(n - 1, i)));
            } else if (e.key === 'Escape') {
                selectBar(st, -1);
            }
        });
        wrap.addEventListener('blur', function() { selectBar(st, -1); });
        var observer = null;
        if (window.ResizeObserver) {
            var lastW = 0;
            observer = new ResizeObserver(function() {
                if (wrap.clientWidth !== lastW) { lastW = wrap.clientWidth; drawBars(st); }
            });
            observer.observe(wrap);
        }
        bars[w.id] = { refresh: load, observer: observer };
        load();
        startChartTimer('bars-' + w.id, load, barsRefreshMs(w));
    }

    function drawBars(st) {
        if (!st.data || !st.wrap.isConnected) return;
        var w = st.w, wrap = st.wrap;
        var buckets = st.data.buckets;
        var n = buckets.length;
        var W = wrap.clientWidth || 300, H = wrap.clientHeight || 150;
        var rawMax = 0;
        buckets.forEach(function(b) {
            [b.v, w.compare ? b.c : null].forEach(function(v) { if (v != null) rawMax = Math.max(rawMax, Math.abs(v)); });
        });
        var bu = byteUnit(w.unit, rawMax);
        st.unit = bu.unit;
        st.sv = function(v) { return v == null ? v : v / bu.div; };
        var lo = 0, hi = 0, maxAbs = 0;
        buckets.forEach(function(b) {
            [st.sv(b.v), w.compare ? st.sv(b.c) : null].forEach(function(v) {
                if (v == null) return;
                lo = Math.min(lo, v); hi = Math.max(hi, v); maxAbs = Math.max(maxAbs, Math.abs(v));
            });
        });
        if (hi === lo) hi = lo + 1;
        var step = niceStep((hi - lo) / 3);
        hi = Math.ceil(hi / step - 1e-9) * step;
        lo = Math.floor(lo / step + 1e-9) * step;
        st.dec = barsDecimals(w, maxAbs);
        var tickDec = Math.max(0, -Math.floor(Math.log(step) / Math.LN10 + 1e-9));

        // the widest tick label sets the left margin
        var ticks = [];
        for (var t = lo; t <= hi + step / 2; t += step) ticks.push(Math.round(t / step) * step);
        var labelW = 0;
        ticks.forEach(function(t) { labelW = Math.max(labelW, fmtNum(t, tickDec).length); });
        var padL = 8 + labelW * 6.5, padR = 2, padT = 6, padB = 18;
        var plotW = Math.max(10, W - padL - padR), plotH = Math.max(10, H - padT - padB);
        var y = function(v) { return padT + (hi - v) / (hi - lo) * plotH; };
        var slot = plotW / n;
        st.padL = padL; st.slot = slot; st.W = W;

        var svg = svgEl('svg', { width: W, height: H, viewBox: '0 0 ' + W + ' ' + H, role: 'img' }, 'dash-bars-svg');
        svg.setAttribute('aria-label', w.label || '');
        if (!st.drawn) svg.classList.add('dash-bars-anim');
        st.drawn = true;
        ticks.forEach(function(t) {
            var gy = Math.round(y(t)) + 0.5;
            svg.appendChild(svgEl('line', { x1: padL, x2: W - padR, y1: gy, y2: gy }, t === 0 ? 'dash-bars-zero' : 'dash-bars-grid'));
            var tx = svgEl('text', { x: padL - 6, y: gy + 3.5, 'text-anchor': 'end' }, 'dash-bars-axis');
            tx.textContent = fmtNum(t, tickDec);
            svg.appendChild(tx);
        });

        // x labels at least 30 px apart, counted from the newest bar; hours on round steps
        var every = Math.max(1, Math.ceil(30 / slot));
        if (w.bucket === '1h') {
            var steps = [1, 2, 3, 4, 6, 12, 24];
            for (var k = 0; k < steps.length; k++) if (steps[k] >= every) { every = steps[k]; break; }
        }
        var y0 = y(Math.max(lo, Math.min(0, hi)));
        var gap = w.compare ? 0.12 : 0.18;
        var bw = slot * (1 - 2 * gap) / (w.compare ? 2 : 1);
        st.groups = [];
        buckets.forEach(function(b, i) {
            var x0 = padL + i * slot;
            var g = svgEl('g', {}, 'dash-bars-bucket' + (b.partial ? ' partial' : ''));
            [[st.sv(b.v), 0, 'dash-bars-bar'], [w.compare ? st.sv(b.c) : null, 1, 'dash-bars-bar dash-bars-cmp']].forEach(function(s) {
                if (s[0] == null) return;
                var top = Math.min(y(s[0]), y0), h = Math.max(1, Math.abs(y(s[0]) - y0));
                g.appendChild(svgEl('rect', { x: x0 + slot * gap + s[1] * bw, y: top,
                    width: Math.max(1, bw - (w.compare ? 1 : 0)), height: h, rx: Math.min(3, bw / 4) }, s[2]));
            });
            // a bucket without samples: a mark on the baseline, not a zero bar; none before the retention
            if (b.v == null && !(w.compare && b.c != null) && !b.old) {
                g.appendChild(svgEl('line', { x1: x0 + slot * 0.3, x2: x0 + slot * 0.7, y1: y0, y2: y0 }, 'dash-bars-gap'));
            }
            // the whole column answers hover and tap
            var hit = svgEl('rect', { x: x0, y: 0, width: slot, height: H }, 'dash-bars-hit');
            hit.addEventListener('pointerenter', function(e) { if (e.pointerType === 'mouse') selectBar(st, i); });
            hit.addEventListener('click', function() { selectBar(st, st.sel === i ? -1 : i); });
            g.appendChild(hit);
            svg.appendChild(g);
            st.groups.push(g);
            if ((n - 1 - i) % every === 0) {
                var lx = svgEl('text', { x: x0 + slot / 2, y: H - 4, 'text-anchor': 'middle' }, 'dash-bars-axis');
                lx.textContent = w.bucket === '1h' ? pad2(b.h)
                    : w.bucket === '1mo' ? barsMonth(b, false)
                    : w.bucket === '1w' ? Number(b.date.slice(8)) + '.' + b.date.slice(5, 7)
                    : n > 10 ? String(Number(b.date.slice(8))) : T.weekdays[b.wd];
                svg.appendChild(lx);
            }
        });
        svg.addEventListener('pointerleave', function(e) {
            if (e.pointerType === 'mouse' && document.activeElement !== wrap) selectBar(st, -1);
        });
        var old = wrap.querySelector('svg');
        if (old) wrap.replaceChild(svg, old); else wrap.insertBefore(svg, st.tip);

        // the state line: the newest bar so far
        var last = buckets[n - 1];
        if (last.v != null) {
            var now = { '1h': T.thisHour, '1d': T.today, '1w': T.thisWeek, '1mo': T.thisMonth }[w.bucket] || T.today;
            setState(st.el, 'value', now + ' ' + withUnit(st.sv(last.v), st.unit, st.dec));
        } else {
            setState(st.el, 'unknown', T.noData);
        }
        selectBar(st, st.sel < n ? st.sel : -1);
    }

    // Marks bar i and shows its time and values over it; -1 hides the tip
    function selectBar(st, i) {
        st.sel = i;
        if (!st.groups) return;
        st.groups.forEach(function(g, k) { g.classList.toggle('sel', k === i); });
        var tip = st.tip, w = st.w;
        if (i < 0 || !st.data) { tip.hidden = true; return; }
        var b = st.data.buckets[i];
        var none = b.old ? T.notKept.replace('{n}', st.data.kept) : T.noData;
        var val = function(v) { return v == null ? none : withUnit(st.sv(v), st.unit, st.dec); };
        tip.textContent = '';
        tip.appendChild(calEl('div', 'dash-bars-tip-when', barsWhen(w, b, st.data.buckets.length) + (b.partial ? ' · ' + T.soFar : '')));
        tip.appendChild(calEl('div', 'dash-bars-tip-v', (w.compare ? (w.label || '') + ': ' : '') + val(b.v)));
        if (w.compare) tip.appendChild(calEl('div', 'dash-bars-tip-v dash-bars-tip-cmp', (w.compareLabel || T.compare) + ': ' + val(b.c)));
        tip.hidden = false;
        var cx = st.padL + (i + 0.5) * st.slot;
        var tw = tip.offsetWidth;
        tip.style.left = Math.max(0, Math.min(st.W - tw, cx - tw / 2)) + 'px';
    }

    function startChartTimer(id, fn, ms) {
        stopChartTimer(id);
        chartTimers[id] = setInterval(fn, ms);
    }

    function stopChartTimer(id) {
        if (chartTimers[id]) { clearInterval(chartTimers[id]); delete chartTimers[id]; }
    }

    function stopAllChartTimers() {
        for (var id in chartTimers) stopChartTimer(id);
    }

    function destroyAllCharts() {
        for (var id in chartInstances) {
            chartInstances[id].destroy();
            delete chartInstances[id];
        }
        for (var bid in bars) {
            if (bars[bid].observer) bars[bid].observer.disconnect();
            delete bars[bid];
        }
    }

    // A tap or Enter/Space runs it, unless the chip is disabled
    function bindHeaderTap(el, role, label, tap) {
        el.classList.add('dash-header-tap');
        el.setAttribute('role', role);
        el.setAttribute('aria-label', label);
        el.tabIndex = 0;
        var run = function() { if (!el.classList.contains('disabled')) tap(); };
        el.addEventListener('click', run);
        // one action per key press
        el.addEventListener('keydown', function(e) {
            if (e.key !== 'Enter' && e.key !== ' ') return;
            e.preventDefault();
            if (!e.repeat) run();
        });
    }

    // A header chip (#93): text, icon and colour from its function; no state hides it
    function renderChip(w) {
        var el = document.createElement('div');
        el.className = 'dash-header-item dash-header-chip';
        el.dataset.widgetId = w.id;
        el.dataset.type = 'chip';
        var icon = calEl('span', 'dash-header-icon');
        icon.appendChild(document.createElement('i'));
        el.appendChild(icon);
        el.appendChild(calEl('span', 'dash-header-value'));
        if (w.link) {
            bindHeaderTap(el, 'link', '', function() { openLink(w.link, true); });
        }
        if (w.disabled) {
            el.classList.add('disabled');
            el.setAttribute('aria-disabled', 'true');
        }
        widgetEls[w.id] = el;
        updateChip(el, w, w.chip);
        return el;
    }

    function updateChip(el, w, d) {
        el.hidden = !d;
        if (!d) return;
        var text = d.error ? '--' : (d.text != null ? fmtNum(d.text) : '');
        var ic = String(d.icon || w.icon || 'circle').replace(/[^a-z0-9-]/gi, '');
        el.querySelector('.dash-header-icon i').className = 'bi bi-' + ic;
        el.querySelector('.dash-header-value').textContent = text;
        el.classList.toggle('dash-chip-icon-only', text === '');
        el.dataset.state = d.error ? 'unknown' : (isAlarm(d.color) ? 'alarm' : 'value');
        applyColor(el, d.color);
        if (d.disabled !== undefined) {
            el.classList.toggle('disabled', !!d.disabled);
            if (d.disabled) el.setAttribute('aria-disabled', 'true');
            else el.removeAttribute('aria-disabled');
        }
        var errEl = el.querySelector('.dash-widget-error');
        if (d.error && !errEl) {
            errEl = calEl('span', 'dash-widget-error');
            errEl.innerHTML = '<i class="bi bi-exclamation-triangle-fill"></i>';
            el.querySelector('.dash-header-icon').appendChild(errEl);
        } else if (!d.error && errEl) {
            errEl.remove();
        }
        if (errEl) errEl.title = d.error || '';
        el.classList.toggle('has-error', !!d.error);
        if (w.link) el.setAttribute('aria-label', d.error || text);
        el.title = d.error || text;
    }

    // A bar whose chips are all hidden takes no room
    function syncHeaderBars() {
        var bars = contentEl.querySelectorAll('.dash-header-bar');
        for (var i = 0; i < bars.length; i++) {
            bars[i].hidden = !bars[i].querySelector('.dash-header-item:not([hidden])');
        }
    }

    // A chip: the icon in a small circle coloured by state, the value (status) or the name
    function renderHeaderWidget(w) {
        if (w.type === 'chip') return renderChip(w);
        var el = document.createElement('div');
        el.className = 'dash-header-item';
        el.dataset.widgetId = w.id;
        el.dataset.type = w.type;

        var color = resolveColor(w.color);
        if (color) el.style.setProperty('--widget-color', color);

        var icon = calEl('span', 'dash-header-icon');
        icon.innerHTML = '<i class="bi bi-' + esc(w.icon || typeIcons[w.type] || 'circle') + '"></i>';
        el.appendChild(icon);

        if (w.type === 'latency') {
            el.appendChild(calEl('span', 'dash-header-value', '--'));
        } else if (w.type === 'status') {
            el.appendChild(calEl('span', 'dash-header-value', w.value != null ? fmtNum(w.value, w.decimals) : '--'));
            if (w.unit) el.appendChild(calEl('span', 'dash-header-unit', w.unit));
        } else {
            el.appendChild(calEl('span', 'dash-header-value', w.label));
        }

        var tap = null;
        if (w.type === 'link') {
            tap = function() { openLink(w.url); };
        } else if (w.type === 'toggle') {
            tap = function() {
                var on = !el._data.value;
                refreshTile(el, w, { value: on });
                executeAction(w.id, 'toggle', on);
            };
        } else if (w.type === 'button') {
            tap = function() {
                if (w.confirm && !confirm(w.confirm)) return;
                executeAction(w.id, 'tap', undefined, null, !!w.hold, !!w.confirm);
            };
        }
        if (tap && w.hold) {
            if (w.type === 'toggle') {
                el.setAttribute('role', 'switch');
                tap = function() {
                    var on = !el._data.value;
                    refreshTile(el, w, { value: on });
                    executeAction(w.id, 'toggle', on, null, true);
                };
            }
            el.classList.add('dash-header-tap');
            el.setAttribute('aria-label', w.label || '');
            bindHold(el, el, w.hold, tap);
        } else if (tap) {
            bindHeaderTap(el, w.type === 'toggle' ? 'switch' : (w.type === 'link' ? 'link' : 'button'), w.label || '', tap);
        }
        if (w.disabled) {
            el.classList.add('disabled');
            el.setAttribute('aria-disabled', 'true');
        }

        refreshTile(el, w, w);
        widgetEls[w.id] = el;
        return el;
    }

    // ---- Room tile (#94): name, what is on, climate; a tap opens the room over the page ----

    function renderRoom(el, w) {
        var go = calEl('span', 'dash-room-go');
        var ext = w.link && w.link.charAt(0) !== '/';
        go.innerHTML = '<i class="bi bi-' + (ext ? 'box-arrow-up-right' : 'chevron-right') + '"></i>';
        el.querySelector('.dash-tile-head').appendChild(go);
        var climate = calEl('div', 'dash-room-climate');
        climate.innerHTML = '<span data-role="temperature"><i class="bi bi-thermometer-half"></i><b></b></span>' +
            '<span data-role="humidity"><i class="bi bi-droplet"></i><b></b></span>';
        el.appendChild(climate);
        el.tabIndex = 0;
        el.setAttribute('role', w.link ? 'link' : 'button');
        if (!w.link) el.setAttribute('aria-haspopup', 'dialog');
        var run = function() {
            if (el.classList.contains('disabled')) return;
            if (!w.link) openRoom(w.id, el);
            else openLink(w.link, !ext);
        };
        el.addEventListener('click', run);
        el.addEventListener('keydown', function(e) {
            if (e.key !== 'Enter' && e.key !== ' ') return;
            e.preventDefault();
            if (!e.repeat) run();
        });
    }

    // The climate line, the name read out with the state, and the open room's header
    function updateRoom(el, w, d, text) {
        var parts = [];
        [['temperature', '°C'], ['humidity', '%']].forEach(function(k) {
            var span = el.querySelector('.dash-room-climate [data-role="' + k[0] + '"]');
            var has = typeof d[k[0]] === 'number';
            if (span) {
                span.hidden = !has;
                span.querySelector('b').textContent = has ? withUnit(d[k[0]], k[1]) : '';
                span.title = T[k[0]];
            }
            if (has) parts.push(withUnit(d[k[0]], k[1]));
        });
        var climate = el.querySelector('.dash-room-climate');
        if (climate) climate.hidden = parts.length === 0;
        var full = [text].concat(parts).join(' · ');
        el.setAttribute('aria-label', (w.label || '') + ': ' + full);
        var layer = roomLayers[el.dataset.widgetId];
        if (layer) layer.querySelector('.dash-room-summary').textContent = full;
    }

    // A dialog with the room's widgets, kept in the page (polls update them) and hidden
    function renderRoomLayer(sec, widgets, cols) {
        var layer = calEl('div', 'dash-room-layer');
        layer.hidden = true;
        var dlg = calEl('div', 'dash-room-dialog');
        var titleId = 'dash-room-title-' + Object.keys(roomLayers).length;
        dlg.setAttribute('role', 'dialog');
        dlg.setAttribute('aria-modal', 'true');
        dlg.setAttribute('aria-labelledby', titleId);
        var bar = calEl('div', 'dash-room-bar');
        var back = calEl('button', 'dash-room-back');
        back.type = 'button';
        back.title = T.back;
        back.setAttribute('aria-label', T.back);
        back.innerHTML = '<i class="bi bi-chevron-left"></i>';
        back.addEventListener('click', function() { closeRoom(); });
        var heading = calEl('div', 'dash-room-heading');
        var title = calEl('h2', 'dash-room-title', sec.name || '');
        title.id = titleId;
        heading.appendChild(title);
        heading.appendChild(calEl('div', 'dash-room-summary', ''));
        bar.appendChild(back);
        bar.appendChild(heading);
        var body = calEl('div', 'dash-room-body');
        var grid = calEl('div', 'dash-grid');
        grid.style.cssText = '--dash-columns:' + cols + ';--dash-columns-mid:' + Math.min(cols, 3);
        widgets.forEach(function(w) { grid.appendChild(renderWidget(w, cols)); });
        body.appendChild(grid);
        dlg.appendChild(bar);
        dlg.appendChild(body);
        layer.appendChild(dlg);
        // a tap outside the dialog closes it
        layer.addEventListener('click', function(e) { if (e.target === layer) closeRoom(); });
        roomRoot.appendChild(layer);
        return layer;
    }

    // An open room has a history entry of its own, so the system back button closes it
    function openRoom(id, tile) {
        var layer = roomLayers[id];
        if (!layer) return;
        var prev = openRoomState;
        if (prev) hideRoom(prev, false);
        openRoomState = { id: id, layer: layer, tile: tile, pushed: !!(prev && prev.pushed) };
        layer.hidden = false;
        document.body.classList.add('dash-room-open');
        contentEl.setAttribute('inert', '');
        contentEl.setAttribute('aria-hidden', 'true');
        layer.querySelector('.dash-room-body').scrollTop = 0;
        layer.querySelector('.dash-room-back').focus();
        if (openRoomState.pushed) {
            history.replaceState({ vcluRoom: id }, '');
        } else if (!roomBackPending) {
            history.pushState({ vcluRoom: id }, '');
            openRoomState.pushed = true;
        }
    }

    function hideRoom(st, restore) {
        st.layer.hidden = true;
        document.body.classList.remove('dash-room-open');
        contentEl.removeAttribute('inert');
        contentEl.removeAttribute('aria-hidden');
        if (restore !== false && st.tile && document.body.contains(st.tile)) st.tile.focus();
    }

    // restore = false: the page is redrawn, the tile it came from is gone; fromPop: the
    // browser went back already, otherwise its entry is taken off so the history does not grow
    function closeRoom(restore, fromPop) {
        var st = openRoomState;
        if (!st) return;
        openRoomState = null;
        hideRoom(st, restore);
        if (st.pushed && !fromPop && history.state && history.state.vcluRoom != null) {
            roomBackPending = true;
            history.back();
        }
    }

    window.addEventListener('popstate', function() {
        if (roomBackPending) {
            roomBackPending = false;
            // a room opened while the browser was going back gets its entry now
            if (openRoomState && !openRoomState.pushed) {
                history.pushState({ vcluRoom: openRoomState.id }, '');
                openRoomState.pushed = true;
            }
            return;
        }
        if (openRoomState) closeRoom(true, true);
    });

    // a reload keeps the entry of an open room; the page starts with every room closed
    if (history.state && history.state.vcluRoom != null) history.replaceState(null, '');

    // Escape closes the room; Tab stays inside it
    document.addEventListener('keydown', function(e) {
        if (!openRoomState) return;
        if (e.key === 'Escape') {
            e.preventDefault();
            closeRoom();
            return;
        }
        if (e.key !== 'Tab') return;
        var dlg = openRoomState.layer.querySelector('.dash-room-dialog');
        var list = Array.prototype.filter.call(
            dlg.querySelectorAll('button, [href], input, select, textarea, [tabindex]:not([tabindex="-1"])'),
            function(x) { return !x.disabled && x.offsetParent !== null && !x.closest('.disabled'); });
        if (!list.length) { e.preventDefault(); return; }
        var first = list[0], last = list[list.length - 1];
        if (!dlg.contains(document.activeElement)) {
            e.preventDefault();
            first.focus();
        } else if (e.shiftKey && document.activeElement === first) {
            e.preventDefault();
            last.focus();
        } else if (!e.shiftKey && document.activeElement === last) {
            e.preventDefault();
            first.focus();
        }
    });

    // ---- Update widgets from poll ----

    // Widgets read with getValue: no value in a poll means the function gave nil
    var valueTypes = { toggle: true, slider: true, status: true, select: true };
    var pollKeys = { cover: ['position', 'tilt'], dimmer: ['value', 'on'], color: ['rgb', 'brightness', 'white', 'on'],
        event_scheduler: ['rules', 'next', 'nextIn', 'current', 'running', 'loading', 'count', 'readonly', 'error'] };

    function updateWidget(wid, data, force) {
        var el = widgetEls[wid];
        if (!el) return;

        // Skip stale poll data if widget was recently acted upon
        if (!force && actionGrace[wid] && Date.now() < actionGrace[wid]) return;

        // a scene's entry is its variables, the whole set; an action's reply is not one
        if (el.dataset.type === 'scene') {
            if (!force && el._scene) sceneValues(el._scene, data);
            return;
        }

        // Find widget definition
        var wDef = {};
        if (definition) {
            for (var i = 0; i < definition.widgets.length; i++) {
                if (definition.widgets[i].id === wid) {
                    wDef = definition.widgets[i];
                    break;
                }
            }
        }

        if (el.dataset.type === 'chip') return updateChip(el, wDef, data);
        if (el.dataset.type === 'schedule' && schedules[wid]) schedules[wid].values(data);

        // Disabled state
        if (data.disabled !== undefined) {
            el.classList.toggle('disabled', !!data.disabled);
            if (data.disabled) el.setAttribute('aria-disabled', 'true');
            else el.removeAttribute('aria-disabled');
        }

        // Colour from a function (false: none)
        if (data.color !== undefined) applyColor(el, data.color);

        // Error state: a badge on the icon
        var errEl = el.querySelector('.dash-widget-error');
        if (data.error) {
            el.classList.add('has-error');
            if (!errEl) {
                errEl = document.createElement('span');
                errEl.className = 'dash-widget-error';
                errEl.innerHTML = '<i class="bi bi-exclamation-triangle-fill"></i>';
                (el.querySelector('.dash-widget-icon, .dash-header-icon') || el).appendChild(errEl);
            }
            errEl.title = data.error;
        } else if (errEl) {
            errEl.remove();
            el.classList.remove('has-error');
        }

        var type = el.dataset.type;
        if (!type) return;
        var d = {};
        for (var k in data) if (data.hasOwnProperty(k)) d[k] = data[k];
        if (!force && valueTypes[type] && d.value === undefined) d.value = null;
        if ((type === 'cover' || type === 'covers') && d.value !== undefined) d.position = d.value; // a set's reply
        if (type === 'player') {
            if (d.value !== undefined) { d.volume = d.value; delete d.value; } // a volume reply
            // a poll is the whole state: what it leaves out is gone (a track without an album)
            if (!force) playerKeys.forEach(function(k) { if (!(k in d)) d[k] = null; });
        }
        // a poll is the whole forecast; after an error the last one stays on the tile
        if (type === 'forecast' && !force) {
            ['none', 'error', 'updated'].concat(d.error ? [] : ['days', 'hours']).forEach(function(k) {
                if (!(k in d)) d[k] = null;
            });
        }
        // a poll is the whole list; after an error the last items stay
        if (type === 'list' && !force) {
            ['error'].concat(d.error ? [] : ['items', 'total']).forEach(function(k) {
                if (!(k in d)) d[k] = null;
            });
        }
        // a poll is the whole table; after an error the last rows stay
        if (type === 'table' && !force) {
            ['error'].concat(d.error ? [] : ['rows', 'total']).forEach(function(k) {
                if (!(k in d)) d[k] = null;
            });
        }
        // a poll is the whole state: no value is a dash, no target drops the marker
        if (type === 'gauge' && !force) ['value', 'target', 'error'].forEach(function(k) { if (!(k in d)) d[k] = null; });
        // a poll is the gate's whole state: none means no reading
        if (type === 'gate' && !force) ['state', 'error'].forEach(function(k) { if (!(k in d)) d[k] = null; });
        // a poll leaves out a reading that is nil: it is unknown now, not the last one
        if (!force && pollKeys[type]) pollKeys[type].forEach(function(k) { if (!(k in d)) d[k] = null; });
        if (type === 'color' || type === 'colorTemp') delete d.value; // the reply does not say which slider
        // a poll is the whole state: an error goes away with it, a missing reading is unknown
        if (type === 'colorTemp' && !force) ['kelvin', 'on', 'brightness', 'error'].forEach(function(k) { if (!(k in d)) d[k] = null; });
        if (type === 'thermostat') {
            // a mode's reply says what the thermostat reports now: the chosen one is no longer pending
            if (force && 'mode' in d && el._thermo) el._thermo.mode = null;
            delete d.value; // a set's reply: the tile holds the value itself
            // a poll is the whole state: what it leaves out was not reported (shown as --)
            if (!force) ['current', 'target', 'state', 'mode', 'error'].forEach(function(k) { if (!(k in d)) d[k] = null; });
        }
        var slider = el.querySelector('.dash-slider-input:not([data-role="tilt"])');
        var held = slider && userHolds(slider);
        var toggle;

        if (type === 'cover') {
            if (slider && !held && d.position != null) slider.value = d.position;
            var btns = el.querySelectorAll('.dash-cover-btn');
            if (btns.length === 3 && d.state != null) {
                btns[0].classList.toggle('active', d.state === 1);
                btns[1].classList.toggle('active', d.state === 0);
                btns[2].classList.toggle('active', d.state === 2);
            }
            if (held) { delete d.position; delete d.state; }
            updateCoverTilt(el, d);
        } else if (type === 'covers') {
            updateCovers(el, d);
        } else if (type === 'dimmer') {
            if (slider && !held && d.value != null) slider.value = d.value;
            toggle = el.querySelector('.dash-dimmer-toggle .form-check-input');
            if (toggle && d.on !== undefined) toggle.checked = !!d.on;
            if (slider && d.on !== undefined) slider.classList.toggle('dimmed', !d.on);
            if (held) { delete d.value; delete d.on; }
        } else if (type === 'color') {
            ['brightness', 'white'].forEach(function(role) {
                if (d[role] == null) return;
                var sl = el.querySelector('.dash-slider-input[data-role="' + role + '"]');
                var vs = el.querySelector('.dash-slider-value[data-role="' + role + '"]');
                if (sl && userHolds(sl)) { delete d[role]; return; }
                if (sl) sl.value = d[role];
                if (vs) vs.textContent = d[role] + '%';
            });
            toggle = el.querySelector('.dash-color-toggle .form-check-input');
            if (toggle && d.on !== undefined) toggle.checked = !!d.on;
            if (d.rgb) {
                markPreset(el, d.rgb);
                var pk = el.querySelector('.dash-color-custom input');
                if (pk && document.activeElement !== pk) pk.value = toHex(d.rgb);
            }
            // an action's reply carries only its value: keep the tint until a poll
            if (d.rgb !== undefined || d.on !== undefined) {
                applyLightColor(el, d.rgb, d.on !== false);
            }
        } else if (type === 'colorTemp') {
            var ks = el.querySelector('.dash-slider-input[data-role="kelvin"]');
            if (ks && userHolds(ks)) delete d.kelvin;
            else if (ks && d.kelvin != null) ks.value = d.kelvin;
            var bs = el.querySelector('.dash-slider-input[data-role="brightness"]');
            var bv = el.querySelector('.dash-slider-value[data-role="brightness"]');
            if (bs && userHolds(bs)) delete d.brightness;
            else if (d.brightness != null) {
                if (bs) bs.value = d.brightness;
                if (bv) bv.textContent = d.brightness + '%';
            }
            toggle = el.querySelector('.dash-ct-toggle .form-check-input');
            if (toggle && d.on !== undefined) toggle.checked = d.on === true;
            var known = el._data || {};
            if (ks) ks.classList.toggle('dimmed', ctDimmed({
                on: d.on !== undefined ? d.on : known.on, kelvin: d.kelvin !== undefined ? d.kelvin : known.kelvin }));
            var k = d.kelvin != null ? d.kelvin : known.kelvin;
            var lit = d.on !== undefined ? d.on !== false : known.on !== false;
            if (k != null) applyLightColor(el, kelvinTint(k), lit);
        } else if (type === 'toggle') {
            toggle = el.querySelector('.form-check-input');
            if (toggle && d.value !== undefined) toggle.checked = !!d.value;
            el.classList.toggle('active', !!d.value);
        } else if (type === 'slider') {
            if (slider && !held && d.value != null) slider.value = d.value;
            if (held) delete d.value;
        } else if (type === 'select') {
            var sel = el.querySelector('.dash-select-input');
            if (sel && document.activeElement !== sel && d.value != null) sel.value = String(d.value);
        }

        // Header status: the value is the chip's text
        if (el.classList.contains('dash-header-item') && type === 'status' && d.value !== undefined) {
            var hVal = el.querySelector('.dash-header-value');
            if (hVal) hVal.textContent = d.value != null ? fmtNum(d.value, wDef.decimals) : '--';
        }
        if (el.classList.contains('dash-header-item') && type === 'latency') {
            var lVal = el.querySelector('.dash-header-value');
            if (lVal) lVal.textContent = tileState('latency', wDef, d)[1];
        }

        refreshTile(el, wDef, d);
    }


    // ---- Scene: a drawing described by data (web/static/js/scene.js, docs/scene-contract.md) ----

    var sceneTiles = []; // {el, tile, values} of the scene tiles drawn
    var sceneWaiting = null; // callbacks until scene.js has loaded

    // scene.js, loaded once, only for a dashboard with a scene; done(false) when it fails
    function loadScene(done) {
        if (window.VCLUScene) return done(true);
        if (sceneWaiting) return sceneWaiting.push(done);
        sceneWaiting = [done];
        var s = document.createElement('script');
        s.src = '/static/js/scene.js' + assetVersion;
        var finish = function(ok) {
            var w = sceneWaiting;
            sceneWaiting = null;
            w.forEach(function(f) { f(ok); });
        };
        s.onload = function() { finish(!!window.VCLUScene); };
        s.onerror = function() { finish(false); };
        document.head.appendChild(s);
    }

    // The scene's light or dark palette, by the brightness of the tiles
    function sceneTheme() {
        var c = getComputedStyle(document.documentElement).getPropertyValue('--dash-card-bg').trim();
        var m = /^#([0-9a-f])([0-9a-f])([0-9a-f])$/i.exec(c);
        var rgb = m ? [m[1] + m[1], m[2] + m[2], m[3] + m[3]].map(function(h) { return parseInt(h, 16); }) : null;
        if (!rgb && (m = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})/i.exec(c))) rgb = [1, 2, 3].map(function(i) { return parseInt(m[i], 16); });
        if (!rgb && (m = /rgba?\(\s*([\d.]+)[\s,]+([\d.]+)[\s,]+([\d.]+)/.exec(c))) rgb = [+m[1], +m[2], +m[3]];
        if (!rgb) return 'dark';
        return (0.2126 * rgb[0] + 0.7152 * rgb[1] + 0.0722 * rgb[2]) / 255 > 0.5 ? 'light' : 'dark';
    }

    // What an action of the scene asks first: {hold: ms, confirm: true or a question}
    function sceneActionOpts(w, action) {
        var a = w.actions && w.actions[action];
        return a && typeof a === 'object' ? a : {};
    }

    function renderScene(el, w) {
        el.style.cursor = 'default';
        var host = calEl('div', 'dash-scene-host');
        el.appendChild(host);
        var st = { el: el, tile: null, values: null };
        el._scene = st;
        sceneTiles.push(st);
        loadScene(function(ok) {
            if (sceneTiles.indexOf(st) < 0) return; // drawn again meanwhile
            if (!ok) {
                host.appendChild(calEl('div', 'dash-scene-msg', T.sceneError));
                return;
            }
            st.tile = new window.VCLUScene.Tile(host, {
                id: w.id, scene: w.scene, lang: lang, theme: sceneTheme(),
                texts: { error: T.sceneError, update: T.sceneUpdate },
                holdFor: function(action) { return Number(sceneActionOpts(w, action).hold) || 0; },
                holdStart: function(ms, run) { return holdPress(el, el, ms, run); },
                holdHint: function() { holdHint(el); },
                bindHold: function(target, ms, run) { return bindHold(target, el, ms, run); },
                act: function(region, value, held, onFail) {
                    var ask = sceneActionOpts(w, region.action).confirm;
                    if (ask) {
                        if (!confirm(typeof ask === 'string' ? ask : T.sceneConfirm.replace('{label}', function() { return region.label; }))) {
                            onFail();
                            return;
                        }
                    }
                    flashState(el, T.sent);
                    executeAction(w.id, region.action, value, onFail, held, !!ask);
                }
            });
            if (st.values) st.tile.setValues(st.values);
        });
    }

    function sceneValues(st, data) {
        st.values = data;
        if (st.tile) st.tile.setValues(data);
    }

    // tiles drawn over stop their frames
    function scenePrune() {
        sceneTiles = sceneTiles.filter(function(st) {
            if (st.el.isConnected) return true;
            if (st.tile && st.tile.dispose) st.tile.dispose();
            return false;
        });
    }

    // ---- Values: pushed, else polled ----

    // The whole state, from a poll or the socket: what it leaves out is gone
    function showValues(data) {
        if (data._notFound || data.error) {
            showOverlay();
            return;
        }
        hideOverlay();
        applyHidden(data._hidden, true);
        for (var wid in data) {
            if (!data.hasOwnProperty(wid) || wid === '_hidden') continue;
            var sec = /^_section_(\d+)$/.exec(wid);
            if (sec) updateSectionCovers(+sec[1], data[wid]);
            else updateWidget(wid, data[wid]);
        }
        // a chip left out of the poll is hidden; a scene left out has no values
        for (var cid in widgetEls) {
            if (data.hasOwnProperty(cid)) continue;
            if (widgetEls[cid].dataset.type === 'chip') updateChip(widgetEls[cid], {}, null);
            if (widgetEls[cid].dataset.type === 'scene') updateWidget(cid, {});
        }
        syncHeaderBars();
    }

    // The values pushed over the dashboard's WebSocket, polled while it is not open
    var live = VCLU.dashboardLive('/api/dashboard/' + dashId, {
        interval: function() { return pollInterval; },
        show: showValues,
        failed: showOverlay,
        definition: reloadDefinition,
        latency: showLatency
    });

    // The round trip on the latency tiles; kept for tiles drawn again (a reload)
    var lastLatency;
    function showLatency(l) {
        lastLatency = l;
        for (var id in widgetEls) {
            if (widgetEls.hasOwnProperty(id) && widgetEls[id].dataset.type === 'latency') {
                updateWidget(id, l ? { value: l.ms, via: l.via } : { value: null }, true);
            }
        }
    }

    // The definition again (a Lua reload, another time of day), then the values the socket has
    function reloadDefinition() {
        fetchJSON('/api/dashboard/' + dashId).then(function(def) {
            if (def._notFound || def.error) return;
            renderDashboard(def);
            if (live.values()) showValues(live.values());
            if (lastLatency !== undefined) showLatency(lastLatency);
        }).catch(function() {});
    }

    // ---- Actions ----

    // onFail: called when the action is refused or does not reach the server;
    // held: the press lasted the widget's hold (the server refuses it without)
    // confirmed: the person said yes to the widget's confirm (required through vclu cloud)
    // onAnswer(answer, stale): every action's answer, {error} when it did not reach the server; stale
    // when a later action on the widget was sent meanwhile (its answer decides what is shown)
    function executeAction(widgetId, action, value, onFail, held, confirmed, onAnswer) {
        var body = { widgetId: widgetId, action: action, issuedAt: issuedAt() };
        if (value !== undefined) body.value = value;
        if (held) body.held = true;
        if (confirmed) body.confirmed = true;

        // Protect this widget from stale poll data for 3 seconds
        actionGrace[widgetId] = Date.now() + 3000;
        var seq = actionSeq[widgetId] = (actionSeq[widgetId] || 0) + 1;
        var latest = function() { return actionSeq[widgetId] === seq; };
        // the socket sends only changes: after the grace, show what it has
        setTimeout(function() {
            var v = live.values();
            if (latest() && v && v.hasOwnProperty(widgetId)) updateWidget(widgetId, v[widgetId]);
        }, 3100);

        fetchJSON('/api/dashboard/' + dashId + '/action', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(body)
        }).then(function(result) {
            // a dashboard gone meanwhile ran nothing: the text stays in its field
            var answer = result && result._notFound ? { error: T.notSent } : (result || {});
            // tapped again meanwhile: a later answer decides, an earlier one would undo it
            if (!latest()) {
                if (onAnswer) onAnswer(answer, true);
                if (result && result.message) VCLU.showToast(result.message, 'success');
                return;
            }
            if (onAnswer) onAnswer(answer, false);
            if (result && result.error) {
                revert();
                return;
            }
            if (result && result.value !== undefined) {
                updateWidget(widgetId, result, true);
            }
            if (result && result.message) {
                VCLU.showToast(result.message, 'success');
            }
        }).catch(function(e) {
            var expired = !!(e && e.expired);
            if (expired) VCLU.showToast(T.expired, 'warning');
            // status and body (the server's JSON) let a widget tell its refusals apart
            if (onAnswer) {
                onAnswer({ error: expired ? T.expired : T.notSent, expired: expired,
                    status: e && e.status, body: e && e.body }, !latest());
            }
            if (!latest()) return;
            revert();
        });

        function revert() {
            if (onFail) onFail();
            delete actionGrace[widgetId];
            live.poll();
        }
    }

    // ---- Overlay ----

    function showOverlay() {
        if (overlayEl) overlayEl.style.display = '';
    }

    function hideOverlay() {
        if (overlayEl) overlayEl.style.display = 'none';
    }

    // ---- Helpers ----

    var esc = VCLU.esc;

    // ---- Init ----

    setupFullscreen();
    fetchJSON('/api/dashboard/' + dashId)
        .then(function(def) {
            if (def._notFound || def.error) {
                contentEl.className = '';
                contentEl.innerHTML = '<div class="text-center py-5"><p class="text-muted">' + esc(T.notFound) + '</p></div>';
                return;
            }
            renderDashboard(def);
            live.start();
        })
        .catch(function(err) {
            contentEl.className = '';
            contentEl.innerHTML = '<div class="text-center py-5"><p class="text-danger">' + esc(T.loadError) + '</p></div>';
            if (window.console) console.error(err);
        });

    // Pause the values when page is hidden, resume when visible
    document.addEventListener('visibilitychange', function() {
        if (document.hidden) {
            live.stop();
            stopAllChartTimers();
        } else if (definition) {
            live.start();
            live.poll();
            // Restart chart timers by re-fetching and scheduling
            if (definition) {
                for (var i = 0; i < definition.widgets.length; i++) {
                    var w = definition.widgets[i];
                    if (w.type === 'calendar' && calendars[w.id]) {
                        calendars[w.id].refresh();
                        startChartTimer('cal-' + w.id, calendars[w.id].refresh, 60000);
                    }
                    if (w.type === 'bars' && bars[w.id]) {
                        bars[w.id].refresh();
                        startChartTimer('bars-' + w.id, bars[w.id].refresh, barsRefreshMs(w));
                    }
                    if (w.type === 'chart') {
                        var canvas = document.getElementById('chart-' + w.id);
                        if (canvas) {
                            fetchChartData(w, canvas);
                            startChartTimer(w.id, (function(ww) {
                                return function() {
                                    var c = document.getElementById('chart-' + ww.id);
                                    if (c) fetchChartData(ww, c);
                                };
                            })(w), chartRefreshMs(w));
                        }
                    }
                    if (w.spark) {
                        var sparkCanvas = document.getElementById('spark-' + w.id);
                        if (sparkCanvas) {
                            fetchSparkline(w, sparkCanvas);
                            startChartTimer('spark-' + w.id, (function(ww) {
                                return function() {
                                    var c = document.getElementById('spark-' + ww.id);
                                    if (c) fetchSparkline(ww, c);
                                };
                            })(w), chartRefreshMs({range: w.sparkRange || '2h'}));
                        }
                    }
                }
            }
        }
    });
})();
