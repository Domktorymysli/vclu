/**
 * Scene widgets (ticket #228): draws a scene described by data on a canvas, animates its
 * behaviours, and exposes its tap and drag regions as buttons and sliders. docs/scene-contract.md
 * is the format; pkg/scene is the reference of every rule computed here, and
 * pkg/web/testdata/scene_client.js checks this file against pkg/scene/testdata.
 * Loaded by dashboard.js only on a dashboard with a scene. ES5, no dependencies.
 */
(function(root) {
    'use strict';

    var VERSION = 1; // the vocabulary version this renderer knows
    var TAU = Math.PI * 2;
    var SANS = "-apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif";
    var MONO = "'SF Mono', 'JetBrains Mono', Consolas, monospace";
    var NO_VALUE = '–';

    // Limits of pkg/scene/scene.go
    var MAX_NODES = 2000, MAX_DRAWN = 5000, MAX_DEPTH = 24, MAX_SCHOOL = 60, MAX_PARTICLES = 80;
    var MAX_TEXT = 200, MAX_IMAGE = 256 << 10, MAX_JSON = 1024 << 10;

    var THEMES = {
        dark: {
            bg: '#141A21', surface: '#1B2430', surface2: '#1E2833', raised: '#26313D', border: '#2A3441',
            dim: '#2A3441', text: '#E6EDF3', text2: '#9DA7B3', accent: '#27C2A8', onAccent: '#10161C',
            warn: '#FF7A45', danger: '#F2545B', ok: '#2FAE5F'
        },
        light: {
            bg: '#F2F5F8', surface: '#FFFFFF', surface2: '#EEF2F5', raised: '#E4E9EE', border: '#D4DAE0',
            dim: '#C9D0D6', text: '#141A21', text2: '#6B7785', accent: '#1FA88E', onAccent: '#FFFFFF',
            warn: '#E8692F', danger: '#D93F46', ok: '#2A9D57'
        }
    };

    var ICONS = {
        alert: 'M12 3l10 18H2z M12 10v5 M12 18v.5',
        bulb: 'M9 18h6 M10 21h4 M12 3a6 6 0 0 0-3.5 10.9c.6.5 1 1.2 1 2V16h5v-.1c0-.8.4-1.5 1-2A6 6 0 0 0 12 3z',
        drop: 'M12 3c3 4 6 7.5 6 11a6 6 0 0 1-12 0c0-3.5 3-7 6-11z',
        fan: 'M14 12a2 2 0 1 1-4 0a2 2 0 1 1 4 0 M12 10c0-4 1-7 4-7s3 4-1 6 M14 12c4 0 7 1 7 4s-4 3-6-1 M12 14c0 4-1 7-4 7s-3-4 1-6 M10 12c-4 0-7-1-7-4s4-3 6 1',
        filter: 'M3 4h18l-7 8v7l-4 2v-9z',
        flame: 'M12 3c1 4 5 5.5 5 10a5 5 0 0 1-10 0c0-2.5 1.5-3.5 2-5 1 1 1.5 2 1.5 3 1-2 1.5-5 1.5-8z',
        home: 'M3 11l9-8 9 8 M5 10v11h14V10 M10 21v-6h4v6',
        lock: 'M6 11h12v10H6z M8 11V7a4 4 0 0 1 8 0v4',
        power: 'M12 3v8 M6.3 6.3a8 8 0 1 0 11.4 0',
        pylon: 'M12 2L7 22 M12 2l5 20 M5 8h14 M6.4 14h11.2 M9.5 8l5 6 M14.5 8l-5 6',
        shield: 'M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z',
        sun: 'M16 12a4 4 0 1 1-8 0a4 4 0 1 1 8 0 M12 2v2 M12 20v2 M4.9 4.9l1.4 1.4 M17.7 17.7l1.4 1.4 M2 12h2 M20 12h2 M4.9 19.1l1.4-1.4 M17.7 6.3l1.4-1.4',
        thermo: 'M10 13V5a2 2 0 0 1 4 0v8a4 4 0 1 1-4 0z M12 9v7',
        unlock: 'M6 11h12v10H6z M8 11V7a4 4 0 0 1 7.5-2',
        walk: 'M13 4.5a1.5 1.5 0 1 1-3 0a1.5 1.5 0 1 1 3 0 M9 21l2-6 3 3v3 M7 12l3-4 4 1 3 3 M11 15l1-6'
    };

    var mediaFile = /^\/media\/[0-9a-f]{64}\.(jpg|png)$/;
    var dataImage = /^data:image\/(png|jpeg);base64,[A-Za-z0-9+\/]+=*$/;

    function own(o, k) { return o != null && typeof o === 'object' && Object.prototype.hasOwnProperty.call(o, k); }
    function isNum(v) { return typeof v === 'number' && isFinite(v); }
    function num(v, d) { return isNum(v) ? v : d; }
    function isObj(v) { return v !== null && typeof v === 'object' && !Array.isArray(v); }
    function clamp(v, a, b) { return Math.max(a, Math.min(b, v)); }

    // ---- Seeds and random numbers (pkg/scene/rand.go) ----

    function utf8(s) {
        var out = [];
        for (var i = 0; i < s.length; i++) {
            var c = s.charCodeAt(i);
            if (c >= 0xd800 && c < 0xdc00 && i + 1 < s.length) {
                var lo = s.charCodeAt(i + 1);
                if (lo >= 0xdc00 && lo < 0xe000) { c = 0x10000 + ((c - 0xd800) << 10) + (lo - 0xdc00); i++; }
            }
            if (c < 0x80) out.push(c);
            else if (c < 0x800) out.push(0xc0 | c >> 6, 0x80 | c & 63);
            else if (c < 0x10000) out.push(0xe0 | c >> 12, 0x80 | c >> 6 & 63, 0x80 | c & 63);
            else out.push(0xf0 | c >> 18, 0x80 | c >> 12 & 63, 0x80 | c >> 6 & 63, 0x80 | c & 63);
        }
        return out;
    }

    // FNV-1a, 32 bit, over UTF-8
    function hash(s) {
        var h = 2166136261, b = utf8(s);
        for (var i = 0; i < b.length; i++) h = Math.imul(h ^ b[i], 16777619);
        return h >>> 0;
    }

    // mulberry32: a function giving the next number in [0, 1)
    function rand(seed) {
        var s = seed | 0;
        return function() {
            s = (s + 0x6D2B79F5) | 0;
            var t = Math.imul(s ^ (s >>> 15), 1 | s);
            t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
            return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
        };
    }

    // ---- Formats (pkg/scene/format.go) ----

    // x with prec decimals, half away from zero on its exact value (toFixed), no "-0"
    function fixed(x, prec) {
        var s = x.toFixed(prec);
        if (s.charAt(0) === '-' && /^-[0.]*$/.test(s)) s = s.slice(1);
        return s;
    }

    function format(f, v, lang) {
        return f.replace(/%(?:\.([0-6]))?([dfs%])/g, function(m, prec, verb) {
            if (verb === '%') return '%';
            if (verb === 's') return typeof v === 'string' ? v : NO_VALUE;
            if (verb === 'f' && prec === undefined) return m;
            if (!isNum(v)) return NO_VALUE;
            var s = fixed(v, verb === 'd' ? 0 : +prec);
            return lang === 'pl' ? s.replace('.', ',') : s;
        });
    }

    // a number in its shortest form, as Go's FormatFloat(n, 'f', -1, 64)
    function shortNum(n) {
        if (n === 0) return 1 / n < 0 ? '-0' : '0';
        var s = String(n);
        if (s.indexOf('e') < 0) return s;
        var m = /^(-?)(\d)(?:\.(\d+))?e([+-]\d+)$/.exec(s);
        var digits = m[2] + (m[3] || ''), exp = +m[4];
        if (exp > 0) return m[1] + digits + new Array(exp - digits.length + 2).join('0');
        return m[1] + '0.' + new Array(-exp).join('0') + digits;
    }

    // ---- Colours (pkg/scene/color.go) ----

    function token(s, theme) {
        if (typeof s !== 'string' || s.charAt(0) !== '$') return s;
        var slash = s.indexOf('/');
        var name = slash < 0 ? s.slice(1) : s.slice(1, slash);
        var alpha = slash < 0 ? '' : s.slice(slash + 1);
        return own(theme, name) ? theme[name] + alpha : s;
    }

    // [r, g, b, a]: channels 0..255, alpha 0..1; null for anything else
    function parseColor(s) {
        if (typeof s !== 'string' || s.charAt(0) !== '#') return null;
        var h = s.slice(1);
        if (h.length === 3 || h.length === 4) h = h.replace(/./g, '$&$&');
        if ((h.length !== 6 && h.length !== 8) || !/^[0-9a-fA-F]+$/.test(h)) return null;
        var c = [parseInt(h.slice(0, 2), 16), parseInt(h.slice(2, 4), 16), parseInt(h.slice(4, 6), 16), 1];
        if (h.length === 8) c[3] = parseInt(h.slice(6), 16) / 255;
        return c;
    }

    function mix(a, b, k) {
        return [a[0] + (b[0] - a[0]) * k, a[1] + (b[1] - a[1]) * k, a[2] + (b[2] - a[2]) * k, a[3] + (b[3] - a[3]) * k];
    }

    function colorScale(cols, k) {
        if (cols.length === 1) return cols[0];
        var s = k * (cols.length - 1), i = Math.min(Math.floor(s), cols.length - 2);
        return mix(cols[i], cols[i + 1], s - i);
    }

    function hex(c) {
        var out = '#';
        for (var i = 0; i < 4; i++) {
            var v = Math.floor(clamp(i === 3 ? c[3] * 255 : c[i], 0, 255) + 0.5);
            out += (v < 16 ? '0' : '') + v.toString(16);
        }
        return out;
    }

    function cssColor(c) {
        return 'rgba(' + Math.round(clamp(c[0], 0, 255)) + ',' + Math.round(clamp(c[1], 0, 255)) + ',' +
            Math.round(clamp(c[2], 0, 255)) + ',' + Math.round(clamp(c[3], 0, 1) * 1000) / 1000 + ')';
    }

    // ---- Bindings (pkg/scene/binding.go) ----

    // c: { values, params, lang, i18n, theme }
    function tr(s, c) {
        if (!c.lang || c.lang === 'pl') return s;
        var d = c.i18n && c.i18n[c.lang];
        return own(d, s) && typeof d[s] === 'string' ? d[s] : s;
    }

    function varName(name, c) {
        if (typeof name !== 'string') return '';
        if (name.charAt(0) !== '$') return name;
        var p = c.params ? c.params[name.slice(1)] : undefined;
        return typeof p === 'string' ? p : '';
    }

    function mapKey(v) {
        if (typeof v === 'boolean' || typeof v === 'string') return String(v);
        if (isNum(v)) return shortNum(v);
        return null;
    }

    // A binding's result; undefined when it has none (the property keeps its default)
    function evalBinding(b, c) {
        var name = varName(b.bind, c);
        var raw = own(c.values, name) ? c.values[name] : undefined;
        if (b.abs === true && isNum(raw)) raw = Math.abs(raw);
        if (isObj(b.map)) {
            var k = mapKey(raw);
            if (k !== null && own(b.map, k)) return nil(b.map[k]);
            return nil(b.map['else']);
        }
        if (Array.isArray(b.range) && b.range.length === 2) {
            var a0 = b.range[0], a1 = b.range[1];
            if (!isNum(raw) || !isNum(a0) || !isNum(a1) || a0 === a1) return undefined;
            var t = clamp((raw - a0) / (a1 - a0), 0, 1);
            if (Array.isArray(b.colors) && b.colors.length > 0) {
                var cols = [];
                for (var i = 0; i < b.colors.length; i++) {
                    var col = parseColor(token(b.colors[i], c.theme));
                    if (!col) return undefined;
                    cols.push(col);
                }
                return hex(colorScale(cols, t));
            }
            var t0 = 0, t1 = 1;
            if (Array.isArray(b.to) && b.to.length === 2) {
                t0 = num(b.to[0], 0);
                t1 = num(b.to[1], 0);
            }
            return t0 + (t1 - t0) * t;
        }
        if (typeof b.format === 'string') return format(tr(b.format, c), raw, c.lang);
        return nil(raw);
    }
    function nil(v) { return v === null ? undefined : v; }

    // A property's value: a token its colour, a parameter its value, a binding its result
    function resolve(v, c) {
        if (typeof v === 'string') return token(v, c.theme);
        if (isObj(v)) {
            if (typeof v.p === 'string') return resolve(c.params ? c.params[v.p] : undefined, c);
            if (typeof v.bind === 'string') {
                var r = evalBinding(v, c);
                return typeof r === 'string' ? token(r, c.theme) : r;
            }
        }
        return nil(v);
    }

    function truthy(v) {
        if (v == null) return false;
        if (typeof v === 'boolean') return v;
        if (typeof v === 'string') return v !== '' && v !== 'false';
        if (typeof v === 'number') return isFinite(v) && v > 0.5;
        return true;
    }

    // A resolved value as a viewer reads it
    function text(v, c) {
        if (typeof v === 'string') return tr(v, c);
        if (typeof v === 'boolean') return String(v);
        if (isNum(v)) return shortNum(v);
        return '';
    }

    // ---- Behaviours and tweens (pkg/scene/motion.go) ----

    function wanderParams(seed) {
        var r = rand(hash(seed));
        var f = [0.12 + r() * 0.08, 0.27 + r() * 0.15, 0.1 + r() * 0.07, 0.21 + r() * 0.13];
        var p = [r() * 2 * Math.PI, r() * 2 * Math.PI, r() * 2 * Math.PI, r() * 2 * Math.PI];
        return { f: f, p: p };
    }

    // [x, y, vx] at clock t; w is wanderParams(seed)
    function wanderAt(w, bounds, t) {
        var f = w.f, p = w.p;
        var nx = 0.65 * Math.sin(f[0] * t + p[0]) + 0.35 * Math.sin(f[1] * t + p[1]);
        var ny = 0.6 * Math.sin(f[2] * t + p[2]) + 0.4 * Math.sin(f[3] * t + p[3]);
        var vx = 0.65 * f[0] * Math.cos(f[0] * t + p[0]) + 0.35 * f[1] * Math.cos(f[1] * t + p[1]);
        return [bounds[0] + bounds[2] * (0.5 + 0.5 * nx), bounds[1] + bounds[3] * (0.5 + 0.5 * ny), vx];
    }
    function wander(seed, bounds, t) { return wanderAt(wanderParams(seed), bounds, t); }

    function school(seed, count) {
        var r = rand(hash(seed)), out = [];
        for (var i = 0; i < Math.min(count, MAX_SCHOOL); i++) {
            out.push({ ox: r() * 2 - 1, oy: r() * 2 - 1, ph: r() * 2 * Math.PI, sz: 0.8 + r() * 0.4 });
        }
        return out;
    }

    function offset(m, w, spread) {
        return [(m.ox + 0.25 * Math.sin(w * 0.9 + m.ph)) * spread[0], (m.oy + 0.3 * Math.sin(w * 1.3 + m.ph * 2)) * spread[1]];
    }

    function swayPhase(seed) { return rand(hash(seed))() * 2 * Math.PI; }

    function particle(r, from) {
        return { x: from[0] + r() * from[2], ph: r() * 2 * Math.PI, sz: 0.65 + r() * 0.7 };
    }
    function emit(seed, from, n) {
        var r = rand(hash(seed)), out = [];
        for (var i = 0; i < n; i++) out.push(particle(r, from));
        return out;
    }

    function particleAlpha(k) { return Math.max(0, Math.min(1, Math.min(k / 0.1, (1 - k) / 0.3))); }

    function pulse(phase, ring) { return ring ? phase : 0.5 - 0.5 * Math.cos(2 * Math.PI * phase); }

    function tween(cur, target, dt, ms) {
        return cur + (target - cur) * (1 - Math.exp(-dt * 1000 / Math.max(1, ms / 3)));
    }

    function depth(z) { return [1 - 0.45 * z, 0.75 * z]; }

    // ---- Dragging (pkg/scene/drag.go) ----

    function pair(v, d) {
        return Array.isArray(v) && v.length === 2 ? [num(v[0], 0), num(v[1], 0)] : d;
    }

    function dragValue(d, x, y) {
        var k;
        if (d.axis === 'angle') {
            var ctr = pair(d.center, [0, 0]), an = pair(d.angles, [0, 0]);
            var a0 = an[0], a1 = an[1];
            if (a0 === 0 && a1 === 0) { a0 = -135; a1 = 135; }
            var a = Math.atan2(x - ctr[0], -(y - ctr[1])) * 180 / Math.PI;
            k = (Math.max(a0, Math.min(a1, a)) - a0) / (a1 - a0);
        } else {
            var tr0 = pair(d.track, [0, 0]), cc = d.axis === 'x' ? x : y;
            k = Math.max(0, Math.min(1, (cc - tr0[0]) / (tr0[1] - tr0[0])));
        }
        var rg = pair(d.range, [0, 0]), r0 = rg[0], r1 = rg[1], step = num(d.step, 0);
        var v = r0 + (r1 - r0) * k;
        if (step > 0) v = parseFloat(fixed(v / step, 0)) * step;
        v = parseFloat(fixed(v, 4));
        return Math.max(Math.min(r0, r1), Math.min(Math.max(r0, r1), v));
    }

    // How a screen reader says a drag's value; f is the region's format, translated
    function valueText(d, v, f, lang) {
        if (f) return format(f, v, lang);
        var prec = 2, step = num(d.step, 0);
        if (step > 0) {
            var s = fixed(step, 4);
            prec = 0;
            while (prec < 4 && s.slice(s.length - 4 + prec) !== new Array(5 - prec).join('0')) prec++;
        }
        return format(prec === 0 ? '%d' : '%.' + prec + 'f', v, lang);
    }

    // ---- Path data (pkg/scene/path.go) ----

    var CURVE_STEPS = 64, ARC_STEP = Math.PI / 64;

    function isCommand(c) { return 'mlhvcsqtaz'.indexOf(String.fromCharCode(c | 0x20)) >= 0 && c !== 0; }

    function Scanner(d) { this.d = d; this.i = 0; }
    Scanner.prototype.done = function() { return this.i >= this.d.length; };
    Scanner.prototype.space = function() {
        while (this.i < this.d.length && ' \t\n\r,'.indexOf(this.d.charAt(this.i)) >= 0) this.i++;
    };
    Scanner.prototype.fail = function(msg) { throw new Error('path data at ' + this.i + ': ' + msg); };
    Scanner.prototype.digits = function() {
        var n = 0;
        while (this.i < this.d.length && this.d.charAt(this.i) >= '0' && this.d.charAt(this.i) <= '9') { this.i++; n++; }
        return n;
    };
    Scanner.prototype.number = function() {
        this.space();
        var d = this.d, start = this.i;
        if (this.i < d.length && (d.charAt(this.i) === '+' || d.charAt(this.i) === '-')) this.i++;
        var n = this.digits();
        if (this.i < d.length && d.charAt(this.i) === '.') { this.i++; n += this.digits(); }
        if (n === 0) { this.i = start; this.fail('a number expected'); }
        if (this.i < d.length && (d.charAt(this.i) === 'e' || d.charAt(this.i) === 'E')) {
            var j = this.i + 1;
            if (j < d.length && (d.charAt(j) === '+' || d.charAt(j) === '-')) j++;
            if (j < d.length && d.charAt(j) >= '0' && d.charAt(j) <= '9') {
                while (j < d.length && d.charAt(j) >= '0' && d.charAt(j) <= '9') j++;
                this.i = j;
            }
        }
        return parseFloat(d.slice(start, this.i));
    };
    Scanner.prototype.pair = function() { var x = this.number(); return [x, this.number()]; };
    Scanner.prototype.flag = function() {
        this.space();
        var c = this.d.charAt(this.i);
        if (c === '0' || c === '1') { this.i++; return c === '1'; }
        this.fail('an arc flag (0 or 1) expected');
    };

    function arcPoints(p0, p1, rx, ry, rotDeg, large, sweep) {
        if (p0[0] === p1[0] && p0[1] === p1[1]) return [];
        rx = Math.abs(rx); ry = Math.abs(ry);
        if (rx === 0 || ry === 0) return [p1];
        var phi = rotDeg * Math.PI / 180, cos = Math.cos(phi), sin = Math.sin(phi);
        var dx = (p0[0] - p1[0]) / 2, dy = (p0[1] - p1[1]) / 2;
        var x1 = cos * dx + sin * dy, y1 = -sin * dx + cos * dy;
        var l = x1 * x1 / (rx * rx) + y1 * y1 / (ry * ry);
        if (l > 1) { rx = rx * Math.sqrt(l); ry = ry * Math.sqrt(l); }
        var nm = rx * rx * ry * ry - rx * rx * y1 * y1 - ry * ry * x1 * x1;
        var den = rx * rx * y1 * y1 + ry * ry * x1 * x1;
        var k = Math.sqrt(Math.max(0, nm / den));
        if (large === sweep) k = -k;
        var cx1 = k * rx * y1 / ry, cy1 = -k * ry * x1 / rx;
        var cx = cos * cx1 - sin * cy1 + (p0[0] + p1[0]) / 2, cy = sin * cx1 + cos * cy1 + (p0[1] + p1[1]) / 2;
        var angle = function(ux, uy, vx, vy) { return Math.atan2(ux * vy - uy * vx, ux * vx + uy * vy); };
        var t1 = angle(1, 0, (x1 - cx1) / rx, (y1 - cy1) / ry);
        var dt = angle((x1 - cx1) / rx, (y1 - cy1) / ry, (-x1 - cx1) / rx, (-y1 - cy1) / ry);
        if (!sweep && dt > 0) dt -= 2 * Math.PI;
        else if (sweep && dt < 0) dt += 2 * Math.PI;
        var n = Math.max(1, Math.ceil(Math.abs(dt) / ARC_STEP)), out = [];
        for (var i = 1; i <= n; i++) {
            if (i === n) { out.push(p1); break; }
            var t = t1 + dt * i / n, ex = rx * Math.cos(t), ey = ry * Math.sin(t);
            out.push([cos * ex - sin * ey + cx, sin * ex + cos * ey + cy]);
        }
        return out;
    }

    // { subpaths: polygons for filling and hit tests, ops: what a canvas draws }; throws on bad data
    function parsePath(d) {
        var s = new Scanner(d), subpaths = [], ops = [];
        var cur = [0, 0], start = [0, 0], ctrl = [0, 0], sub = null, prev = 0, cmd = 0;
        function flush() { if (sub && sub.length > 1) subpaths.push(sub); sub = null; }
        function lineTo(q) { if (!sub) sub = [cur]; sub.push(q); cur = q; }
        for (;;) {
            s.space();
            if (s.done()) break;
            var c = s.d.charCodeAt(s.i);
            if (isCommand(c)) {
                if (cmd === 0 && (c | 0x20) !== 109) s.fail('a path starts with M');
                cmd = c;
                s.i++;
            } else if (cmd === 0) {
                s.fail('a path starts with M');
            } else if ((cmd | 0x20) === 122) {
                s.fail('numbers after Z');
            }
            var rel = cmd >= 97, base = rel ? cur : [0, 0], p, q, c1, i, t, u;
            switch (String.fromCharCode(cmd | 0x20)) {
            case 'm':
                p = s.pair();
                flush();
                cur = [base[0] + p[0], base[1] + p[1]];
                start = cur;
                sub = [cur];
                ops.push(['M', cur[0], cur[1]]);
                cmd = rel ? 108 : 76;
                break;
            case 'l':
                p = s.pair();
                lineTo([base[0] + p[0], base[1] + p[1]]);
                ops.push(['L', cur[0], cur[1]]);
                break;
            case 'h':
                lineTo([base[0] + s.number(), cur[1]]);
                ops.push(['L', cur[0], cur[1]]);
                break;
            case 'v':
                lineTo([cur[0], base[1] + s.number()]);
                ops.push(['L', cur[0], cur[1]]);
                break;
            case 'c':
            case 's':
                if ((cmd | 0x20) === 99) {
                    p = s.pair();
                    c1 = [base[0] + p[0], base[1] + p[1]];
                } else if ((prev | 0x20) === 99 || (prev | 0x20) === 115) {
                    c1 = [2 * cur[0] - ctrl[0], 2 * cur[1] - ctrl[1]];
                } else {
                    c1 = cur;
                }
                p = s.pair();
                q = s.pair();
                var c2 = [base[0] + p[0], base[1] + p[1]], end = [base[0] + q[0], base[1] + q[1]], p0 = cur;
                for (i = 1; i <= CURVE_STEPS; i++) {
                    t = i / CURVE_STEPS; u = 1 - t;
                    lineTo([u * u * u * p0[0] + 3 * u * u * t * c1[0] + 3 * u * t * t * c2[0] + t * t * t * end[0],
                        u * u * u * p0[1] + 3 * u * u * t * c1[1] + 3 * u * t * t * c2[1] + t * t * t * end[1]]);
                }
                ops.push(['C', c1[0], c1[1], c2[0], c2[1], end[0], end[1]]);
                ctrl = c2;
                break;
            case 'q':
            case 't':
                if ((cmd | 0x20) === 113) {
                    p = s.pair();
                    c1 = [base[0] + p[0], base[1] + p[1]];
                } else if ((prev | 0x20) === 113 || (prev | 0x20) === 116) {
                    c1 = [2 * cur[0] - ctrl[0], 2 * cur[1] - ctrl[1]];
                } else {
                    c1 = cur;
                }
                p = s.pair();
                var qe = [base[0] + p[0], base[1] + p[1]], q0 = cur;
                for (i = 1; i <= CURVE_STEPS; i++) {
                    t = i / CURVE_STEPS; u = 1 - t;
                    lineTo([u * u * q0[0] + 2 * u * t * c1[0] + t * t * qe[0], u * u * q0[1] + 2 * u * t * c1[1] + t * t * qe[1]]);
                }
                ops.push(['Q', c1[0], c1[1], qe[0], qe[1]]);
                ctrl = c1;
                break;
            case 'a':
                var rx = s.number(), ry = s.number(), rot = s.number(), large = s.flag(), sweep = s.flag();
                p = s.pair();
                var pts = arcPoints(cur, [base[0] + p[0], base[1] + p[1]], rx, ry, rot, large, sweep);
                for (i = 0; i < pts.length; i++) {
                    lineTo(pts[i]);
                    ops.push(['L', pts[i][0], pts[i][1]]);
                }
                break;
            case 'z':
                if (sub) lineTo(start);
                flush();
                cur = start;
                ops.push(['Z']);
                break;
            }
            prev = cmd;
        }
        flush();
        return { subpaths: subpaths, ops: ops };
    }

    var pathCache = {}, pathCount = 0;
    // the parsed path, or null for data pkg/scene refuses
    function cachedPath(d) {
        if (typeof d !== 'string') return null;
        if (!own(pathCache, d)) {
            if (++pathCount > 512) { pathCache = {}; pathCount = 1; }
            var p = null;
            try { if (d.trim() !== '') p = parsePath(d); } catch (e) { p = null; }
            pathCache[d] = p;
        }
        return pathCache[d];
    }

    function pathBounds(p) {
        var x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
        p.subpaths.forEach(function(sub) {
            sub.forEach(function(q) {
                x0 = Math.min(x0, q[0]); y0 = Math.min(y0, q[1]); x1 = Math.max(x1, q[0]); y1 = Math.max(y1, q[1]);
            });
        });
        return x0 === Infinity ? [0, 0, 0, 0] : [x0, y0, x1 - x0, y1 - y0];
    }

    // nonzero rule
    function pathContains(p, x, y) {
        var wind = 0;
        p.subpaths.forEach(function(sub) {
            for (var i = 0; i < sub.length; i++) {
                var a = sub[i], b = sub[(i + 1) % sub.length];
                var cross = (b[0] - a[0]) * (y - a[1]) - (x - a[0]) * (b[1] - a[1]);
                if (a[1] <= y) {
                    if (b[1] > y && cross > 0) wind++;
                } else if (b[1] <= y && cross < 0) {
                    wind--;
                }
            }
        });
        return wind !== 0;
    }

    function rectContains(x, y, w, h, r, px, py) {
        if (w <= 0 || h <= 0 || px < x || py < y || px > x + w || py > y + h) return false;
        r = Math.max(0, Math.min(r, Math.min(w, h) / 2));
        var cx = Math.max(x + r, Math.min(px, x + w - r)), cy = Math.max(y + r, Math.min(py, y + h - r));
        return (px - cx) * (px - cx) + (py - cy) * (py - cy) <= r * r;
    }

    function ellipseContains(cx, cy, rx, ry, px, py) {
        if (rx <= 0 || ry <= 0) return false;
        var dx = (px - cx) / rx, dy = (py - cy) / ry;
        return dx * dx + dy * dy <= 1;
    }

    // A region's shape in its own coordinates contains the point
    function shapeContains(s, x, y) {
        if (s.kind === 'rect') return rectContains(s.x, s.y, s.w, s.h, s.r, x, y);
        if (s.kind === 'ellipse') return ellipseContains(s.cx, s.cy, s.rx, s.ry, x, y);
        return pathContains(s.path, x, y);
    }

    function shapeBox(s) {
        if (s.kind === 'rect') return [s.x, s.y, s.w, s.h];
        if (s.kind === 'ellipse') return [s.cx - s.rx, s.cy - s.ry, 2 * s.rx, 2 * s.ry];
        return pathBounds(s.path);
    }

    // ---- Refusing a scene (section 13) ----

    function utf8Length(s) {
        var n = 0;
        for (var i = 0; i < s.length; i++) {
            var c = s.charCodeAt(i);
            if (c < 0x80) n += 1;
            else if (c < 0x800) n += 2;
            else if (c >= 0xd800 && c < 0xdc00) { n += 4; i++; } else n += 3;
        }
        return n;
    }

    function codePoints(s) { return s.length - (s.match(/[\ud800-\udbff][\udc00-\udfff]/g) || []).length; }

    function behaviours(n) {
        if (isObj(n.behave)) return [n.behave];
        if (Array.isArray(n.behave)) return n.behave.filter(isObj);
        return [];
    }

    // The nodes a frame draws at most, as scene.Drawn counts them
    function drawn(sc) {
        var symbols = isObj(sc.symbols) ? sc.symbols : {};
        function list(v, inSym) {
            var d = 0;
            if (!Array.isArray(v)) return 0;
            for (var i = 0; i < v.length; i++) d = Math.min(d + node(v[i], inSym), MAX_DRAWN + 1);
            return d;
        }
        function node(n, inSym) {
            if (!isObj(n)) return 1;
            var d = 1;
            if (own(n, 'clip')) d++;
            if (n.kind === 'use') {
                var sym = symbols[String(n.symbol)];
                if (isObj(sym) && !inSym) d += list(sym.nodes, true);
            } else if (n.kind === 'group') {
                var times = 1;
                behaviours(n).forEach(function(b) {
                    if (b.type === 'school' && isNum(b.count)) times = Math.max(times, Math.trunc(Math.min(b.count, MAX_DRAWN)));
                    if (b.type === 'emit') times = Math.max(times, Math.trunc(Math.min(isNum(b.max) ? b.max : 40, MAX_DRAWN)));
                });
                d += times * list(n.children, inSym);
            }
            return Math.min(d, MAX_DRAWN + 1);
        }
        return list(sc.nodes, false);
    }

    // The code a client refuses a parsed scene for (draw_newer: the update tile), or null to draw it
    function check(sc) {
        if (!isObj(sc)) return 'bad_json';
        if (!isNum(sc.draw) || sc.draw !== Math.floor(sc.draw) || sc.draw < 1) return 'bad_draw';
        if (sc.draw > VERSION) return 'draw_newer';
        if (!isNum(sc.w) || sc.w <= 0 || !isNum(sc.h) || sc.h <= 0) return 'missing_size';
        if (!Array.isArray(sc.nodes)) return 'no_nodes';
        var code = null, count = 0;
        function walk(list, depth, inSym) {
            if (!Array.isArray(list)) return;
            for (var i = 0; i < list.length && !code; i++) node(list[i], depth, inSym);
        }
        function node(n, depth, inSym) {
            count++;
            if (!isObj(n)) return;
            switch (n.kind) {
            case 'text':
                if (typeof n.text === 'string' && codePoints(n.text) > MAX_TEXT) code = 'text_too_long';
                break;
            case 'image':
                if (typeof n.href === 'string' && dataImage.test(n.href) && n.href.length > MAX_IMAGE) code = 'image_too_big';
                break;
            case 'use':
                if (inSym) code = 'symbol_nested';
                break;
            case 'group':
                behaviours(n).forEach(function(b) {
                    if (b.type === 'school' && isNum(b.count) && b.count > MAX_SCHOOL) code = code || 'school_too_big';
                    if (b.type === 'emit' && isNum(b.max) && b.max > MAX_PARTICLES) code = code || 'too_many_particles';
                });
                if (isObj(n.clip) && ['rect', 'ellipse', 'path'].indexOf(n.clip.kind) >= 0) node(n.clip, depth, inSym);
                if (depth + 1 > MAX_DEPTH) code = code || 'too_deep';
                else walk(n.children, depth + 1, inSym);
                break;
            }
        }
        if (isObj(sc.symbols)) {
            Object.keys(sc.symbols).sort().forEach(function(k) {
                if (isObj(sc.symbols[k])) walk(sc.symbols[k].nodes, 0, true);
            });
        }
        walk(sc.nodes, 0, false);
        if (code) return code;
        if (count > MAX_NODES) return 'too_many_nodes';
        if (drawn(sc) > MAX_DRAWN) return 'too_many_drawn';
        return null;
    }

    // check() for the scene's JSON text, its size included
    function checkJSON(json) {
        if (utf8Length(json) > MAX_JSON) return 'scene_too_big';
        var sc;
        try { sc = JSON.parse(json); } catch (e) { return 'bad_json'; }
        return check(sc);
    }

    // ---- Affine matrices [a, b, c, d, e, f], as a canvas transform ----

    var IDENTITY = [1, 0, 0, 1, 0, 0];
    function mTranslate(m, x, y) { return [m[0], m[1], m[2], m[3], m[0] * x + m[2] * y + m[4], m[1] * x + m[3] * y + m[5]]; }
    function mScale(m, sx, sy) { return [m[0] * sx, m[1] * sx, m[2] * sy, m[3] * sy, m[4], m[5]]; }
    function mRotate(m, deg) {
        var r = deg * Math.PI / 180, cs = Math.cos(r), sn = Math.sin(r);
        return [m[0] * cs + m[2] * sn, m[1] * cs + m[3] * sn, m[2] * cs - m[0] * sn, m[3] * cs - m[1] * sn, m[4], m[5]];
    }
    function mApply(m, x, y) { return [m[0] * x + m[2] * y + m[4], m[1] * x + m[3] * y + m[5]]; }
    function mInvert(m) {
        var det = m[0] * m[3] - m[1] * m[2];
        if (!det) return null;
        return [m[3] / det, -m[1] / det, -m[2] / det, m[0] / det,
            (m[2] * m[5] - m[3] * m[4]) / det, (m[1] * m[4] - m[0] * m[5]) / det];
    }

    // ---- The renderer: one widget's scene, its clocks and tweens ----

    var images = {}, imageCount = 0; // href -> Image, shared by every tile
    var imageWaiters = [];

    function Renderer(scene, opts) {
        this.scene = scene;
        this.wid = opts.id || '';
        this.lang = opts.lang || 'pl';
        this.theme = THEMES[opts.theme] || THEMES.dark;
        this.st = {};        // clocks and tweens by key
        this.local = {};     // values the viewer is dragging
        this.values = {};
        this.pressed = null; // the id of the region a finger is on
        this.regions = [];
        this.moving = false;
        this.skipped = {};
    }

    Renderer.prototype.state = function(key) {
        return own(this.st, key) ? this.st[key] : (this.st[key] = {});
    };

    // Draws one frame of dt seconds (motion 0: reduced motion); scale maps scene units to pixels
    // ox, oy: where the scene starts on the canvas, in pixels
    Renderer.prototype.frame = function(ctx, dt, scale, motion, ox, oy) {
        ox = ox || 0;
        oy = oy || 0;
        var values = {}, k;
        for (k in this.values) if (own(this.values, k)) values[k] = this.values[k];
        for (k in this.local) if (own(this.local, k)) values[k] = this.local[k];
        var sc = this.scene;
        var cx = {
            r: this, ctx: ctx, dt: dt, motion: motion, base: scale, ox: ox, oy: oy,
            values: values, params: null, lang: this.lang, i18n: sc.i18n, theme: this.theme,
            id: 'n', m: IDENTITY, alpha: 1, fogK: 0, fog: null, noRegions: false, regions: [], moving: false
        };
        this.moving = false;
        ctx.setTransform(1, 0, 0, 1, 0, 0);
        ctx.globalAlpha = 1;
        if (ctx.canvas) ctx.clearRect(0, 0, ctx.canvas.width, ctx.canvas.height);
        ctx.setTransform(scale, 0, 0, scale, ox, oy);
        var bg = paintOf(sc.bg != null ? sc.bg : '$surface', cx, 'n.bg');
        if (bg) {
            ctx.fillStyle = bg;
            ctx.fillRect(0, 0, sc.w, sc.h);
        }
        drawChildren(sc.nodes, cx);
        this.regions = cx.regions;
        this.moving = cx.moving;
        return cx.regions;
    };

    function prop(n, name, cx, def) {
        var v = resolveTween(n[name], cx, cx.id + '.' + name);
        return v === undefined ? def : v;
    }
    function numProp(n, name, cx, def) { return num(prop(n, name, cx, def), def); }

    // resolve() with the binding's tween: the shown value follows its result
    function resolveTween(v, cx, key) {
        var target = resolve(v, cx);
        if (!isObj(v) || !isNum(v.tween) || v.tween <= 0 || target === undefined || !key) return target;
        var s = cx.r.state('tw:' + key);
        if (!own(s, 'v')) { s.v = target; return target; }
        var col = typeof target === 'string' ? parseColor(target) : null;
        if (isNum(target) && isNum(s.v)) {
            s.v = tween(s.v, target, cx.dt, v.tween);
            if (Math.abs(target - s.v) <= 1e-4 * (1 + Math.abs(target))) s.v = target; else cx.moving = true;
            return s.v;
        }
        if (col && s.c) {
            var c = [0, 1, 2, 3].map(function(i) { return tween(s.c[i], col[i], cx.dt, v.tween); });
            var done = [0, 1, 2].every(function(i) { return Math.abs(c[i] - col[i]) < 0.5; }) && Math.abs(c[3] - col[3]) < 0.005;
            s.c = done ? col : c;
            if (!done) cx.moving = true;
            return hex(s.c);
        }
        s.v = target;
        s.c = col;
        return target;
    }

    // A colour or gradient as a canvas paint, moved towards the fog by the depth
    function paintOf(f, cx, key) {
        f = resolveTween(f, cx, key);
        if (typeof f === 'string') return fogColor(f, cx);
        if (!isObj(f) || !Array.isArray(f.stops)) return null;
        var g = null, a;
        if (Array.isArray(f.linear) && f.linear.length === 4) {
            a = f.linear.map(function(x) { return num(x, 0); });
            g = cx.ctx.createLinearGradient(a[0], a[1], a[2], a[3]);
        } else if (Array.isArray(f.radial) && f.radial.length === 3) {
            a = f.radial.map(function(x) { return num(x, 0); });
            g = cx.ctx.createRadialGradient(a[0], a[1], 0, a[0], a[1], Math.max(0, a[2]));
        }
        if (!g) return null;
        for (var i = 0; i < f.stops.length; i++) {
            var st = f.stops[i];
            if (!Array.isArray(st) || st.length !== 2 || !isNum(st[0])) continue;
            var c = fogColor(resolveTween(st[1], cx, key + ':s' + i), cx);
            if (c) g.addColorStop(clamp(st[0], 0, 1), c);
        }
        return g;
    }

    function fogColor(s, cx) {
        var c = parseColor(s);
        if (!c) return null;
        if (cx.fogK > 0) {
            var fog = parseColor(token(cx.fog != null ? cx.fog : cx.r.scene.fog, cx.theme));
            if (fog) {
                var m = mix(c, fog, cx.fogK);
                m[3] = c[3];
                c = m;
            }
        }
        return cssColor(c);
    }

    function setTransform(cx) {
        var m = cx.m, k = cx.base;
        cx.ctx.setTransform(m[0] * k, m[1] * k, m[2] * k, m[3] * k, m[4] * k + cx.ox, m[5] * k + cx.oy);
    }

    function traceOps(ctx, ops) {
        for (var i = 0; i < ops.length; i++) {
            var o = ops[i];
            if (o[0] === 'M') ctx.moveTo(o[1], o[2]);
            else if (o[0] === 'L') ctx.lineTo(o[1], o[2]);
            else if (o[0] === 'C') ctx.bezierCurveTo(o[1], o[2], o[3], o[4], o[5], o[6]);
            else if (o[0] === 'Q') ctx.quadraticCurveTo(o[1], o[2], o[3], o[4]);
            else ctx.closePath();
        }
    }

    function traceRect(ctx, x, y, w, h, r) {
        if (w <= 0 || h <= 0) return;
        r = Math.max(0, Math.min(r, w / 2, h / 2));
        if (!r) { ctx.rect(x, y, w, h); return; }
        ctx.moveTo(x + r, y);
        ctx.arcTo(x + w, y, x + w, y + h, r);
        ctx.arcTo(x + w, y + h, x, y + h, r);
        ctx.arcTo(x, y + h, x, y, r);
        ctx.arcTo(x, y, x + w, y, r);
        ctx.closePath();
    }

    // The shape of a rect, ellipse or path node: { kind, ..., trace(ctx) }, null when it draws nothing
    function shapeOf(n, cx) {
        var s;
        if (n.kind === 'rect') {
            s = { kind: 'rect', x: numProp(n, 'x', cx, 0), y: numProp(n, 'y', cx, 0), w: numProp(n, 'w', cx, 0),
                h: numProp(n, 'h', cx, 0), r: numProp(n, 'r', cx, 0) };
            s.trace = function(ctx) { traceRect(ctx, s.x, s.y, s.w, s.h, s.r); };
            return s;
        }
        if (n.kind === 'path') {
            var p = cachedPath(n.d);
            if (!p) { cx.r.skipped['path:' + cx.id] = true; return null; }
            return { kind: 'path', path: p, trace: function(ctx) { traceOps(ctx, p.ops); } };
        }
        var rx = numProp(n, 'rx', cx, 0);
        s = { kind: 'ellipse', cx: numProp(n, 'cx', cx, 0), cy: numProp(n, 'cy', cx, 0), rx: rx, ry: numProp(n, 'ry', cx, rx) };
        if (s.rx < 0 || s.ry < 0) return null;
        if (n.arc != null) {
            if (!Array.isArray(n.arc)) return null;
            var a0 = num(resolveTween(n.arc[0], cx, cx.id + '.a0'), 0);
            var a1 = num(resolveTween(n.arc[1], cx, cx.id + '.a1'), 360);
            if (a1 <= a0) return null;
            s.arc = true;
            s.trace = function(ctx) { ctx.ellipse(s.cx, s.cy, s.rx, s.ry, 0, (a0 - 90) * Math.PI / 180, (a1 - 90) * Math.PI / 180); };
        } else {
            s.trace = function(ctx) { ctx.ellipse(s.cx, s.cy, s.rx, s.ry, 0, 0, TAU); };
        }
        return s;
    }

    // A tap or drag region of the node at cx.id, as pkg/scene's Regions lists it, with its place
    function addRegions(n, shape, cx) {
        if (cx.noRegions) return;
        ['tap', 'drag'].forEach(function(kind) {
            var spec = n[kind];
            if (!isObj(spec) || spec.label == null) return;
            var r = { id: cx.id, kind: kind, label: cap(text(resolve(spec.label, cx), cx)), spec: spec, m: cx.m, shape: shape };
            if (kind === 'tap') {
                if (typeof spec.action === 'string') r.action = spec.action;
                if (typeof spec.layer === 'string') r.layer = spec.layer;
                if (own(spec, 'arg')) r.arg = resolve(spec.arg, cx);
                if (own(spec, 'state')) r.state = truthy(resolve(spec.state, cx));
                if (!r.action && !r.layer) return;
            } else {
                if (typeof spec.action !== 'string' || !spec.action || !dragValid(spec)) return;
                r.action = spec.action;
                r.bind = varName(spec.bind, cx);
                r.value = own(cx.values, r.bind) ? cx.values[r.bind] : undefined;
                r.format = typeof spec.value === 'string' && spec.value ? tr(spec.value, cx) : '';
                r.valueText = cap(valueText(spec, r.value, r.format, cx.lang));
            }
            cx.regions.push(r);
        });
    }

    function twoNumbers(v) { return Array.isArray(v) && v.length === 2 && isNum(v[0]) && isNum(v[1]); }

    // a drag pkg/scene's validation lets through; any other is skipped
    function dragValid(d) {
        if (!twoNumbers(d.range)) return false;
        if (d.axis === 'angle') return (d.center == null || twoNumbers(d.center)) && (d.angles == null || twoNumbers(d.angles));
        return (d.axis === 'x' || d.axis === 'y') && twoNumbers(d.track);
    }

    // at most MAX_TEXT code points: what a scene shows or says, a bound value too
    function cap(s) {
        if (s.length <= MAX_TEXT) return s;
        var chars = s.slice(0, 2 * MAX_TEXT).match(/[\ud800-\udbff][\udc00-\udfff]|[\s\S]/g);
        return chars.length > MAX_TEXT ? chars.slice(0, MAX_TEXT).join('') : chars.join('');
    }

    function drawChildren(list, cx) {
        if (!Array.isArray(list)) return;
        var id = cx.id;
        for (var i = 0; i < list.length; i++) {
            cx.id = id + '/' + i;
            drawNode(list[i], cx);
        }
        cx.id = id;
    }

    function drawNode(n, cx) {
        if (!isObj(n)) return;
        if (own(n, 'show') && !truthy(resolveTween(n.show, cx, null))) return;
        switch (n.kind) {
        case 'group': return drawGroup(n, cx);
        case 'use': return drawUse(n, cx);
        case 'text': return drawText(n, cx);
        case 'icon': return drawIcon(n, cx);
        case 'image': return drawImage(n, cx);
        case 'rect':
        case 'ellipse':
        case 'path': return drawShape(n, cx);
        }
        cx.r.skipped['kind:' + n.kind] = true; // a newer kind: the rest of the tile is drawn
    }

    function drawShape(n, cx) {
        var op = numProp(n, 'opacity', cx, 1);
        if (op <= 0.001) return;
        var s = shapeOf(n, cx);
        if (!s) return;
        if (n.fill != null && !s.arc) addRegions(n, s, cx);
        var ctx = cx.ctx;
        setTransform(cx);
        ctx.globalAlpha = cx.alpha * op;
        if (n.fill != null) {
            var f = paintOf(n.fill, cx, cx.id + '.fill');
            if (f) {
                ctx.beginPath();
                s.trace(ctx);
                ctx.fillStyle = f;
                ctx.fill();
            }
        }
        if (n.stroke != null) strokeShape(n, s, cx);
    }

    function strokeShape(n, s, cx) {
        var ctx = cx.ctx, st = paintOf(n.stroke, cx, cx.id + '.stroke');
        if (!st) return;
        var dash = null;
        if (isObj(n.flow)) {
            var sp = num(resolveTween(n.flow.speed, cx, cx.id + '.flow'), 0);
            if (Math.abs(sp) < num(n.flow.idle, 0.5)) return;
            var fl = cx.r.state(cx.id + '.flow');
            fl.off = ((fl.off || 0) + sp * cx.dt * cx.motion) % 100000;
            if (cx.motion && sp) cx.moving = true;
            dash = dashOf(n.flow.dash, [6, 10]);
            ctx.lineDashOffset = -fl.off;
        } else if (Array.isArray(n.dash)) {
            dash = dashOf(n.dash, null);
            ctx.lineDashOffset = 0;
        }
        ctx.setLineDash(dash || []);
        ctx.lineWidth = numProp(n, 'sw', cx, 1);
        ctx.lineCap = n.cap === 'round' || n.cap === 'square' ? n.cap : 'butt';
        ctx.lineJoin = 'round';
        ctx.strokeStyle = st;
        ctx.beginPath();
        s.trace(ctx);
        ctx.stroke();
        ctx.setLineDash([]);
    }

    function dashOf(d, def) {
        if (!Array.isArray(d) || !d.length) return def;
        var out = d.filter(isNum).map(function(x) { return Math.max(0, x); });
        return out.length === d.length ? out : def;
    }

    function font(n, cx, size) {
        var w = numProp(n, 'weight', cx, 400);
        return Math.round(clamp(w, 1, 1000)) + ' ' + size + 'px ' + (n.mono === true ? MONO : SANS);
    }

    function drawText(n, cx) {
        var s = cap(text(prop(n, 'text', cx, ''), cx));
        if (s === '') return;
        var op = numProp(n, 'opacity', cx, 1);
        if (op <= 0.001) return;
        var f = paintOf(n.fill != null ? n.fill : '$text', cx, cx.id + '.fill');
        if (!f) return;
        var ctx = cx.ctx, size = numProp(n, 'size', cx, 12), maxW = numProp(n, 'maxW', cx, 0);
        setTransform(cx);
        ctx.font = font(n, cx, size);
        ctx.textAlign = n.align === 'left' || n.align === 'right' ? n.align : 'center';
        ctx.textBaseline = 'middle';
        if (maxW > 0) {
            var w = ctx.measureText(s).width;
            if (w > maxW) {
                ctx.font = font(n, cx, Math.max(size * 0.6, size * maxW / w));
                // cut by code points, then an ellipsis
                var chars = s.match(/[\ud800-\udbff][\udc00-\udfff]|[\s\S]/g);
                if (ctx.measureText(s).width > maxW) {
                    // the longest start that fits with an ellipsis, at least one character
                    var lo = 0, hi = chars.length - 1;
                    while (lo < hi) {
                        var mid = (lo + hi + 1) >> 1;
                        if (ctx.measureText(chars.slice(0, mid).join('') + '…').width <= maxW) lo = mid; else hi = mid - 1;
                    }
                    s = lo ? chars.slice(0, lo).join('') + '…' : '…';
                }
            }
        }
        ctx.globalAlpha = cx.alpha * op;
        ctx.fillStyle = f;
        ctx.fillText(s, numProp(n, 'x', cx, 0), numProp(n, 'y', cx, 0));
    }

    var iconPaths = {};
    function drawIcon(n, cx) {
        var name = prop(n, 'name', cx, '');
        if (!own(ICONS, name)) { cx.r.skipped['icon:' + name] = true; return; }
        var op = numProp(n, 'opacity', cx, 1);
        if (op <= 0.001) return;
        var col = paintOf(n.fill != null ? n.fill : '$text', cx, cx.id + '.fill');
        if (!col) return;
        var p = iconPaths[name] || (iconPaths[name] = parsePath(ICONS[name]));
        var size = numProp(n, 'size', cx, 24), ctx = cx.ctx, m = cx.m;
        cx.m = mScale(mTranslate(m, numProp(n, 'x', cx, 0) - size / 2, numProp(n, 'y', cx, 0) - size / 2), size / 24, size / 24);
        setTransform(cx);
        cx.m = m;
        ctx.globalAlpha = cx.alpha * op;
        ctx.strokeStyle = col;
        ctx.lineWidth = numProp(n, 'sw', cx, 2);
        ctx.lineCap = 'round';
        ctx.lineJoin = 'round';
        ctx.setLineDash([]);
        ctx.beginPath();
        traceOps(ctx, p.ops);
        ctx.stroke();
    }

    function drawImage(n, cx) {
        var href = prop(n, 'href', cx, '');
        if (typeof href !== 'string' || !(mediaFile.test(href) || (dataImage.test(href) && href.length <= MAX_IMAGE))) return;
        if (typeof Image === 'undefined') return;
        var im = images[href];
        if (!im) {
            if (++imageCount > 64) { images = {}; imageCount = 1; }
            im = images[href] = new Image();
            im.onerror = im.onload = function() {
                var w = imageWaiters;
                imageWaiters = [];
                w.forEach(function(f) { f(); });
            };
            im.src = href;
        }
        if (!im.complete || !im.naturalWidth) {
            if (cx.r.onImage && imageWaiters.indexOf(cx.r.onImage) < 0) imageWaiters.push(cx.r.onImage);
            return; // drawn when it has loaded
        }
        var op = numProp(n, 'opacity', cx, 1);
        if (op <= 0.001) return;
        setTransform(cx);
        cx.ctx.globalAlpha = cx.alpha * op;
        cx.ctx.drawImage(im, numProp(n, 'x', cx, 0), numProp(n, 'y', cx, 0), numProp(n, 'w', cx, im.naturalWidth), numProp(n, 'h', cx, im.naturalHeight));
    }

    function drawUse(n, cx) {
        var syms = cx.r.scene.symbols, sym = isObj(syms) ? syms[n.symbol] : null;
        if (!isObj(sym) || cx.params) { cx.r.skipped['symbol:' + n.symbol] = true; return; }
        var params = {};
        if (isObj(n.params)) for (var k in n.params) if (own(n.params, k)) params[k] = resolve(n.params[k], cx);
        var m = cx.m, sc = numProp(n, 'scale', cx, 1);
        cx.m = mScale(mTranslate(m, numProp(n, 'x', cx, 0), numProp(n, 'y', cx, 0)), sc, sc);
        cx.params = params;
        drawChildren(sym.nodes, cx);
        cx.params = null;
        cx.m = m;
    }

    // Advances a behaviour's clock by the frame's time times its speed
    function tick(s, cx, speed) {
        s.t = (s.t || 0) + cx.dt * cx.motion * speed;
        if (cx.motion && speed) cx.moving = true;
        return s.t;
    }

    function wanderOf(b, s, cx) {
        if (!s.w) s.w = wanderParams(cx.r.wid + cx.id);
        var t = tick(s, cx, num(resolveTween(b.speed, cx, cx.id + '.speed'), 1));
        var bounds = Array.isArray(b.bounds) && b.bounds.length === 4 ? b.bounds.map(function(x) { return num(x, 0); }) : [0, 0, 0, 0];
        var p = wanderAt(s.w, bounds, t);
        if (p[2] > 0.004) s.face = 1; else if (p[2] < -0.004) s.face = -1;
        return { x: p[0], y: p[1], face: s.face || 1 };
    }

    function drawGroup(n, cx) {
        var id = cx.id, beh = behaviours(n);
        var x = numProp(n, 'x', cx, 0), y = numProp(n, 'y', cx, 0), rot = numProp(n, 'rotate', cx, 0);
        var sc = numProp(n, 'scale', cx, 1), op = numProp(n, 'opacity', cx, 1), face = 1, z = null;
        if (n.z != null) {
            z = clamp(numProp(n, 'z', cx, 0), 0, 1);
            sc *= depth(z)[0];
        }
        var schoolB = null, emitB = null;
        for (var i = 0; i < beh.length; i++) {
            var b = beh[i], s = cx.r.state(id + '#' + i);
            switch (b.type) {
            case 'wander':
                var p = wanderOf(b, s, cx);
                x = p.x; y = p.y; face = p.face;
                break;
            case 'school': schoolB = [b, s]; break;
            case 'emit': emitB = [b, s]; break;
            case 'sway':
                if (s.ph == null) s.ph = swayPhase(cx.r.wid + id);
                var t = tick(s, cx, 1);
                rot += num(resolveTween(b.amp, cx, id + '.amp'), 5) * Math.sin(2 * Math.PI * t / Math.max(0.05, num(b.period, 3)) + s.ph);
                break;
            case 'spin':
                var sp = num(resolveTween(b.speed, cx, id + '.spin'), 0);
                s.a = ((s.a || 0) + 360 * sp * cx.dt * cx.motion) % 360;
                if (cx.motion && sp) cx.moving = true;
                rot += s.a;
                break;
            case 'pulse':
                var on = b.when === undefined || truthy(resolve(b.when, cx));
                var per = Math.max(0.05, num(resolveTween(b.period, cx, id + '.period'), 1.5));
                var ring = b.mode === 'ring';
                if (s.ph == null || !on) s.ph = num(b.phase, 0);
                if (on) {
                    s.ph = (s.ph + cx.dt * cx.motion / per) % 1;
                    if (cx.motion) cx.moving = true;
                }
                var k = on ? pulse(s.ph, ring) : 0;
                if (!on && ring) op = 0;
                var ps = pair(b.scale, null), po = pair(b.opacity, null);
                if (ps) sc *= ps[0] + (ps[1] - ps[0]) * k;
                if (po) op *= po[0] + (po[1] - po[0]) * k;
                break;
            default:
                cx.r.skipped['behave:' + b.type] = true;
            }
        }
        var gen = schoolB || emitB;
        if (isObj(n.tap) && !gen) {
            var target = cx.r.pressed === id ? num(n.press, 0.94) : 1;
            var pr = cx.r.state('press:' + id);
            if (pr.v == null) pr.v = target;
            pr.v = tween(pr.v, target, cx.dt, 90);
            if (Math.abs(pr.v - target) < 1e-3) pr.v = target; else cx.moving = true;
            sc *= pr.v;
        }
        if (op <= 0.001) return;

        var ctx = cx.ctx, prev = { m: cx.m, alpha: cx.alpha, fogK: cx.fogK, fog: cx.fog, noRegions: cx.noRegions };
        cx.alpha *= op;
        if (z != null) cx.fogK = Math.max(cx.fogK, depth(z)[1]);
        if (n.fog != null) {
            var fog = resolve(n.fog, cx);
            if (typeof fog === 'string') cx.fog = fog;
        }
        ctx.save();
        if (schoolB) {
            drawSchool(n, schoolB[0], schoolB[1], cx, sc);
        } else {
            cx.m = mTranslate(cx.m, x, y);
            if (rot) cx.m = mRotate(cx.m, rot);
            if (sc !== 1 || face !== 1) cx.m = mScale(cx.m, sc * face, sc);
            if (!emitB) {
                ['tap', 'drag'].forEach(function(kind) {
                    var a = isObj(n[kind]) && Array.isArray(n[kind].area) && n[kind].area.length === 4 ? n[kind].area : null;
                    if (a) {
                        var one = {};
                        one[kind] = n[kind];
                        addRegions(one, { kind: 'rect', x: num(a[0], 0), y: num(a[1], 0), w: num(a[2], 0), h: num(a[3], 0), r: 0 }, cx);
                    }
                });
            }
            if (isObj(n.clip)) clipTo(n.clip, id, cx);
            if (emitB) drawEmit(n, emitB[0], emitB[1], cx); else drawChildren(n.children, cx);
        }
        ctx.restore();
        cx.m = prev.m; cx.alpha = prev.alpha; cx.fogK = prev.fogK; cx.fog = prev.fog; cx.noRegions = prev.noRegions;
    }

    function clipTo(c, id, cx) {
        if (['rect', 'ellipse', 'path'].indexOf(c.kind) < 0) return;
        cx.id = id + '.clip';
        var s = shapeOf(c, cx);
        cx.id = id;
        var ctx = cx.ctx;
        setTransform(cx);
        ctx.beginPath();
        if (s) s.trace(ctx);
        ctx.clip();
    }

    function drawSchool(n, b, s, cx, sc) {
        var id = cx.id, c = wanderOf(b, s, cx), m = cx.m;
        if (!s.members) s.members = school(cx.r.wid + id + 'm', Math.max(1, Math.trunc(num(b.count, 1))));
        s.clock = (s.clock || 0) + cx.dt * cx.motion;
        var spread = pair(b.spread, [30, 15]);
        cx.noRegions = true;
        for (var i = 0; i < s.members.length; i++) {
            var mb = s.members[i], o = offset(mb, s.clock, spread);
            cx.m = mScale(mTranslate(m, c.x + o[0], c.y + o[1]), sc * mb.sz * c.face, sc * mb.sz);
            cx.id = id + '~' + i;
            drawChildren(n.children, cx);
        }
        cx.id = id;
        cx.m = m;
    }

    function drawEmit(n, b, s, cx) {
        var id = cx.id, m = cx.m, alpha = cx.alpha;
        var from = Array.isArray(b.from) ? [num(b.from[0], 0), num(b.from[1], 0), num(b.from[2], 0)] : [0, 0, 0];
        var max = Math.min(Math.trunc(num(b.max, 40)), MAX_PARTICLES), life = Math.max(0.01, num(b.life, 2));
        var vel = pair(b.vel, [0, -20]), drift = num(b.drift, 0);
        if (!s.parts) { s.parts = []; s.rand = rand(hash(cx.r.wid + id)); s.n = 0; s.acc = 0; }
        var rate = Math.max(0, num(resolveTween(b.rate, cx, id + '.rate'), 0));
        s.acc += cx.dt * rate * cx.motion;
        while (s.acc >= 1) {
            s.acc -= 1;
            if (s.parts.length < max) {
                var p = particle(s.rand, from);
                s.n++;
                p.n = s.n;
                p.age = 0;
                s.parts.push(p);
            }
        }
        s.parts = s.parts.filter(function(q) { return (q.age += cx.dt * cx.motion) < life; });
        if (cx.motion && (rate > 0 || s.parts.length)) cx.moving = true;
        cx.noRegions = true;
        for (var i = 0; i < s.parts.length; i++) {
            var q = s.parts[i], a = q.age;
            cx.m = mScale(mTranslate(m, q.x + vel[0] * a + drift * Math.sin(2.5 * a + q.ph), from[1] + vel[1] * a), q.sz, q.sz);
            cx.alpha = alpha * particleAlpha(a / life);
            cx.id = id + '~' + (q.n % 1000);
            drawChildren(n.children, cx);
        }
        cx.id = id;
        cx.m = m;
        cx.alpha = alpha;
    }

    // ---- Regions: hit tests ----

    // The region a point (scene units) goes to: the last drawn that contains it; with minSize (scene
    // units, for touch) a region smaller than it is enlarged, the nearest centre winning
    function hitRegion(regions, x, y, minSize) {
        var i, r, p;
        for (i = regions.length - 1; i >= 0; i--) {
            r = regions[i];
            var inv = mInvert(r.m);
            if (!inv) continue;
            p = mApply(inv, x, y);
            if (shapeContains(r.shape, p[0], p[1])) return r;
        }
        if (!minSize) return null;
        var best = null, bestD = Infinity;
        for (i = 0; i < regions.length; i++) {
            var b = regionBox(regions[i]);
            var cx = b[0] + b[2] / 2, cy = b[1] + b[3] / 2;
            var hw = Math.max(b[2], minSize) / 2, hh = Math.max(b[3], minSize) / 2;
            if (Math.abs(x - cx) > hw || Math.abs(y - cy) > hh) continue;
            var d = (x - cx) * (x - cx) + (y - cy) * (y - cy);
            if (d < bestD) { bestD = d; best = regions[i]; }
        }
        return best;
    }

    // A region's box in scene units: x, y, w, h
    function regionBox(r) {
        var b = shapeBox(r.shape), x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
        [[b[0], b[1]], [b[0] + b[2], b[1]], [b[0], b[1] + b[3]], [b[0] + b[2], b[1] + b[3]]].forEach(function(q) {
            var p = mApply(r.m, q[0], q[1]);
            x0 = Math.min(x0, p[0]); y0 = Math.min(y0, p[1]); x1 = Math.max(x1, p[0]); y1 = Math.max(y1, p[1]);
        });
        return [x0, y0, x1 - x0, y1 - y0];
    }

    // A shape node with constant properties contains the point (its own coordinates)
    function nodeContains(n, x, y) {
        var cx = { r: new Renderer({ w: 1, h: 1, nodes: [] }, {}), values: {}, theme: THEMES.dark, dt: 0, id: 'n' };
        var s = shapeOf(n, cx);
        return !!s && !s.arc && shapeContains(s, x, y);
    }

    // The value of a drag region at a point in scene units
    function regionValue(r, x, y) {
        var inv = mInvert(r.m);
        if (!inv) return undefined;
        var p = mApply(inv, x, y);
        return dragValue(r.spec, p[0], p[1]);
    }

    // ---- The tile: canvas, pointer, keyboard, screen readers, frames ----

    var reduced = root.matchMedia ? root.matchMedia('(prefers-reduced-motion: reduce)') : null;
    var tiles = [];

    function el(tag, cls) {
        var e = document.createElement(tag);
        if (cls) e.className = cls;
        return e;
    }

    // The tile's height for its width: the scene's aspect ratio, kept within 1:8 and 8:1
    function tileRatio(sc) { return clamp(sc.h / sc.w, 1 / 8, 8); }

    // How a scene of a tile cw CSS pixels wide fits it: k CSS pixels per scene unit, the scene
    // centred at ox, oy; d device pixels per CSS pixel, the canvas pw x ph, each at most 8192
    function fit(sc, cw, dpr) {
        var ch = cw * tileRatio(sc), k = Math.min(cw / sc.w, ch / sc.h);
        var d = Math.min(3, dpr, 8192 / cw, 8192 / ch);
        return { cw: cw, ch: ch, k: k, ox: (cw - sc.w * k) / 2, oy: (ch - sc.h * k) / 2, d: d,
            pw: Math.max(1, Math.round(cw * d)), ph: Math.max(1, Math.round(ch * d)) };
    }

    // host: the element the scene fills. opts: id, scene, lang, theme, texts {error, update},
    // act(region, value, held, onFail): sends an action; holdFor(action): ms to hold, 0 for none;
    // holdStart(ms, run): starts a press held on the canvas, gives cancel(hint);
    // bindHold(target, ms, run): the press held on a button, gives cancel(hint)
    function Tile(host, opts) {
        this.host = host;
        this.opts = opts;
        this.timers = [];
        host.classList.add('dash-scene');
        var code = check(opts.scene);
        if (code) { this.refuse(code); return; }
        var self = this, sc = opts.scene;
        this.r = new Renderer(sc, opts);
        this.r.onImage = function() { self.kick(); };
        this.canvas = el('canvas', 'dash-scene-canvas');
        this.canvas.setAttribute('aria-hidden', 'true');
        this.box = el('div', 'dash-scene-box');
        this.box.style.paddingBottom = (tileRatio(sc) * 100) + '%';
        this.sr = el('div', 'dash-scene-regions');
        this.box.appendChild(this.canvas);
        this.box.appendChild(this.sr);
        host.appendChild(this.box);
        this.ctx = this.canvas.getContext('2d');
        if (!this.ctx) { this.refuse('no_canvas'); return; }
        this.cssW = 0;
        this.visible = true;
        this.raf = null;
        this.last = null;
        this.els = {};
        this.sig = '';
        this.bindPointer();
        if (root.IntersectionObserver) {
            this.io = new IntersectionObserver(function(es) {
                self.visible = es[es.length - 1].isIntersecting;
                self.kick();
            });
            this.io.observe(this.box);
        }
        if (root.ResizeObserver) {
            this.ro = new ResizeObserver(function() { self.kick(); });
            this.ro.observe(this.box);
        }
        tiles.push(this);
        this.kick();
        setTimeout(function() { self.kick(); }, 0); // once the tile is on the page
    }

    // The error tile (a code of section 13, or the client's own), or the update tile for draw_newer
    Tile.prototype.refuse = function(code) {
        this.code = code;
        this.dispose();
        this.r = null;
        this.host.textContent = '';
        var msg = el('div', 'dash-scene-msg');
        msg.setAttribute('role', 'note');
        msg.textContent = code === 'draw_newer' ? this.opts.texts.update : this.opts.texts.error;
        if (code !== 'draw_newer') {
            var small = el('small');
            small.textContent = code;
            msg.appendChild(small);
        }
        this.host.appendChild(msg);
        if (root.console) console.warn('scene ' + this.opts.id + ': ' + code);
    };

    // Values of a poll: the whole set, replacing the last
    Tile.prototype.setValues = function(v) {
        if (!this.r) return;
        this.r.values = isObj(v) ? v : {};
        if (!this.dragging && !this.adjusting) this.r.local = {};
        this.kick();
    };

    Tile.prototype.live = function() {
        return this.visible && !document.hidden && this.host.isConnected;
    };

    Tile.prototype.kick = function() {
        if (!this.r || this.raf || !this.live()) return;
        var self = this;
        this.raf = requestAnimationFrame(function(now) {
            self.raf = null;
            self.draw(now);
        });
    };

    Tile.prototype.draw = function(now) {
        if (!this.r || !this.live()) { this.last = null; return; }
        var sc = this.opts.scene, w = this.box.clientWidth;
        if (!w) { this.last = null; return; }
        var dpr = root.devicePixelRatio || 1;
        if (w !== this.cssW || dpr !== this.dpr) {
            this.cssW = w;
            this.dpr = dpr;
            this.fit = fit(sc, w, dpr);
            this.canvas.width = this.fit.pw;
            this.canvas.height = this.fit.ph;
        }
        var dt = this.last == null ? 0 : Math.min(0.05, (now - this.last) / 1000);
        var motion = reduced && reduced.matches ? 0 : 1, f = this.fit;
        try {
            this.r.frame(this.ctx, dt, f.k * f.d, motion, f.ox * f.d, f.oy * f.d);
            this.syncRegions();
        } catch (e) {
            this.refuse('draw_failed');
            return;
        }
        if (this.r.moving) {
            this.last = now;
            this.kick();
        } else {
            this.last = null; // stands still until something changes
        }
    };

    // the point of a pointer event in scene units
    Tile.prototype.point = function(e) {
        var b = this.canvas.getBoundingClientRect(), f = this.fit, k = f.cw / (b.width || 1);
        return [((e.clientX - b.left) * k - f.ox) / f.k, ((e.clientY - b.top) * k - f.oy) / f.k];
    };

    Tile.prototype.hit = function(e, touch) {
        if (!this.r || !this.fit) return null;
        var p = this.point(e);
        return hitRegion(this.r.regions.filter(acts), p[0], p[1], touch ? 44 / this.fit.k : 0);
    };

    // a region that does something: layers are not defined yet, so a tap with one is a plain shape
    function acts(r) { return r.kind === 'drag' || !!r.action; }

    // the current version of a region (labels and values change between frames)
    Tile.prototype.region = function(id, kind) {
        var rs = this.r.regions;
        for (var i = 0; i < rs.length; i++) if (rs[i].id === id && rs[i].kind === kind) return rs[i];
        return null;
    };

    Tile.prototype.bindPointer = function() {
        var self = this, c = this.canvas, down = null, cancelHold = null, pointer = null, startedAt = 0;
        function reset() {
            if (cancelHold) cancelHold(false);
            cancelHold = null;
            down = null;
            pointer = null;
            if (self.r.pressed) { self.r.pressed = null; self.kick(); }
        }
        // a touch on a drag region does not scroll the page
        c.addEventListener('touchstart', function(e) {
            var t = e.touches[0];
            var h = t && self.hit(t, true);
            if (h && h.kind === 'drag') e.preventDefault();
        }, { passive: false });
        c.addEventListener('pointerdown', function(e) {
            if (pointer != null || (e.pointerType === 'mouse' && e.button !== 0)) return;
            var h = self.hit(e, e.pointerType !== 'mouse');
            if (!h) return;
            pointer = e.pointerId;
            startedAt = Date.now();
            if (c.setPointerCapture) { try { c.setPointerCapture(e.pointerId); } catch (err) { /* already released */ } }
            if (h.kind === 'drag') {
                self.dragging = h;
                self.dragTo(e);
                return;
            }
            down = h;
            self.r.pressed = h.id;
            self.kick();
            var ms = h.action ? self.opts.holdFor(h.action) : 0;
            if (ms) {
                cancelHold = self.opts.holdStart(ms, function() {
                    cancelHold = null;
                    var cur = self.region(h.id, 'tap') || h;
                    reset();
                    self.fire(cur, cur.arg, true);
                });
                if (!cancelHold) reset();
            }
        });
        c.addEventListener('pointermove', function(e) {
            if (e.pointerId === pointer && self.dragging) { self.dragTo(e); return; }
            if (e.pointerId === pointer && down) {
                var h = self.hit(e, e.pointerType !== 'mouse');
                if (!h || h.id !== down.id) reset();
                return;
            }
            if (e.pointerType === 'mouse' && pointer == null) c.classList.toggle('can-tap', !!self.hit(e, false));
        });
        c.addEventListener('pointerup', function(e) {
            if (e.pointerId !== pointer) return;
            if (self.dragging) {
                var d = self.dragging, held = Date.now() - startedAt;
                self.dragging = null;
                pointer = null;
                var v = self.r.local[d.bind], ms = self.opts.holdFor(d.action);
                if (v === undefined) return;
                if (ms && held < ms) { self.release(); self.opts.holdHint(); return; }
                self.fire(d, v, !!ms);
                return;
            }
            var h = down && self.hit(e, e.pointerType !== 'mouse');
            var wasHold = !!cancelHold;
            if (cancelHold) { cancelHold(true); cancelHold = null; }
            var tap = h && h.id === down.id && !wasHold ? self.region(h.id, 'tap') : null;
            reset();
            if (tap) self.fire(tap, tap.arg, false);
        });
        c.addEventListener('pointercancel', function() {
            if (self.dragging) { self.dragging = null; self.release(); }
            reset();
        });
        c.addEventListener('lostpointercapture', function(e) {
            if (e.pointerId === pointer && self.dragging) { self.dragging = null; pointer = null; self.release(); }
        });
    };

    // While dragging, the tile shows its own value at once; vclu gets the action on release
    Tile.prototype.dragTo = function(e) {
        var p = this.point(e), r = this.dragging, v = regionValue(r, p[0], p[1]);
        if (v === undefined || isNaN(v)) return;
        this.r.local[r.bind] = v;
        this.kick();
    };

    // back to the polled values
    Tile.prototype.release = function() {
        if (!this.r) return;
        this.r.local = {};
        this.kick();
    };

    Tile.prototype.fire = function(r, value, held) {
        var self = this;
        this.opts.act(r, value, held, function() { self.release(); });
    };

    // One element per region, in drawing order, over the region: what screen readers and the
    // keyboard use; the canvas itself is hidden from them
    Tile.prototype.syncRegions = function() {
        var self = this, rs = this.r.regions, sig = rs.map(function(r) { return r.kind + r.id; }).join('|');
        if (sig !== this.sig) {
            this.sig = sig;
            var keep = {};
            rs.forEach(function(r) {
                var key = r.kind + r.id;
                keep[key] = self.els[key] || self.regionEl(r);
                self.sr.appendChild(keep[key]); // in drawing order
            });
            for (var k in this.els) if (own(this.els, k) && !keep[k]) this.sr.removeChild(this.els[k]);
            this.els = keep;
        }
        var f = this.fit, px = function(v) { return (Math.round(v * 10) / 10) + 'px'; };
        rs.forEach(function(r) {
            var e = self.els[r.kind + r.id], b = regionBox(r);
            setStyle(e, 'left', px(f.ox + b[0] * f.k));
            setStyle(e, 'top', px(f.oy + b[1] * f.k));
            setStyle(e, 'width', px(b[2] * f.k));
            setStyle(e, 'height', px(b[3] * f.k));
            if (!acts(r)) {
                if (e.textContent !== r.label) e.textContent = r.label;
            } else if (r.kind === 'drag') {
                setAttr(e, 'aria-label', r.label);
                var rg = pair(r.spec.range, [0, 0]), lo = Math.min(rg[0], rg[1]), hi = Math.max(rg[0], rg[1]);
                setAttr(e, 'aria-valuemin', String(lo));
                setAttr(e, 'aria-valuemax', String(hi));
                setAttr(e, 'aria-valuenow', isNum(r.value) ? String(r.value) : null);
                setAttr(e, 'aria-valuetext', r.valueText);
            } else {
                setAttr(e, 'aria-label', r.label);
                if (r.state !== undefined) setAttr(e, 'aria-checked', String(r.state));
            }
        });
    };

    function setStyle(e, k, v) { if (e.style[k] !== v) e.style[k] = v; }
    function setAttr(e, k, v) {
        if (v == null) e.removeAttribute(k);
        else if (e.getAttribute(k) !== v) e.setAttribute(k, v);
    }

    Tile.prototype.regionEl = function(r0) {
        var self = this, id = r0.id, kind = r0.kind, e;
        if (!acts(r0)) {
            e = el('div', 'dash-scene-region'); // its label as text, nothing to press
        } else if (kind === 'drag') {
            e = el('div', 'dash-scene-region');
            e.setAttribute('role', 'slider');
            e.tabIndex = 0;
            // with hold, the keys' value stays shown (held) until Enter or Space is held for ms
            var timer = null, ms = this.opts.holdFor(r0.action), held = false, press = null;
            // a press under way ends with the value it started on: Escape and a new value cancel it
            var unpress = function() { if (press) press(false); };
            var revert = function() {
                unpress();
                clearTimeout(timer);
                held = false;
                self.adjusting = false;
                self.release();
            };
            e.addEventListener('keydown', function(ev) {
                if (held && ev.key === 'Escape') { ev.preventDefault(); revert(); return; }
                if (ms && (ev.key === 'Enter' || ev.key === ' ')) {
                    if (held) clearTimeout(timer);
                    else { ev.preventDefault(); ev.stopImmediatePropagation(); } // nothing to send: no press
                    return;
                }
                var r = self.region(id, 'drag');
                if (!r) return;
                var rg = pair(r.spec.range, [0, 0]), lo = Math.min(rg[0], rg[1]), hi = Math.max(rg[0], rg[1]);
                var step = num(r.spec.step, 0) || (hi - lo) / 100, v = num(self.r.local[r.bind], num(r.value, lo));
                var d = { ArrowUp: step, ArrowRight: step, ArrowDown: -step, ArrowLeft: -step, PageUp: step * 10, PageDown: -step * 10 }[ev.key];
                var ends = { Home: lo, End: hi };
                if (d) v = clamp(parseFloat(fixed(v + d, 4)), lo, hi);
                else if (own(ends, ev.key)) v = ends[ev.key];
                else return;
                ev.preventDefault();
                unpress();
                self.r.local[r.bind] = v;
                self.adjusting = true;
                held = !!ms;
                self.kick();
                // once the keys rest: the action, or a hint to hold
                clearTimeout(timer);
                timer = setTimeout(function() {
                    if (held) { self.opts.holdHint(); return; }
                    self.adjusting = false;
                    var cur = self.region(id, 'drag');
                    if (!self.r || !cur || self.r.local[cur.bind] === undefined) return;
                    self.fire(cur, self.r.local[cur.bind], false);
                }, 500);
                self.timers.push(timer);
                if (self.timers.length > 20) self.timers.shift();
            });
            if (ms) {
                press = this.opts.bindHold(e, ms, function() {
                    var cur = self.region(id, 'drag'), v = cur && self.r ? self.r.local[cur.bind] : undefined;
                    if (!held) return;
                    held = false;
                    self.adjusting = false;
                    if (v !== undefined) self.fire(cur, v, true);
                });
                e.addEventListener('keyup', function(ev) {
                    if (held && (ev.key === 'Enter' || ev.key === ' ')) revert(); // released early
                });
                e.addEventListener('blur', function() { if (held) revert(); });
            }
        } else {
            e = el('button', 'dash-scene-region');
            e.type = 'button';
            if (r0.state !== undefined) e.setAttribute('role', 'switch');
            var run = function() {
                var r = self.region(id, 'tap');
                if (r) self.fire(r, r.arg, true);
            };
            var ms = r0.action ? this.opts.holdFor(r0.action) : 0;
            if (ms) {
                this.opts.bindHold(e, ms, run);
            } else {
                e.addEventListener('click', function() {
                    var r = self.region(id, 'tap');
                    if (r) self.fire(r, r.arg, false);
                });
            }
        }
        e.dataset.region = id;
        return e;
    };

    Tile.prototype.dispose = function() {
        (this.timers || []).forEach(clearTimeout);
        this.timers = [];
        if (this.io) this.io.disconnect();
        if (this.ro) this.ro.disconnect();
        if (this.raf) cancelAnimationFrame(this.raf);
        this.raf = null;
        var i = tiles.indexOf(this);
        if (i >= 0) tiles.splice(i, 1);
    };

    function kickAll() {
        tiles.slice().forEach(function(t) {
            if (!t.host.isConnected) t.dispose();
            else t.kick();
        });
    }
    if (typeof document !== 'undefined') {
        document.addEventListener('visibilitychange', kickAll);
        if (reduced && reduced.addEventListener) reduced.addEventListener('change', kickAll);
        else if (reduced && reduced.addListener) reduced.addListener(kickAll);
        if (root.addEventListener) root.addEventListener('resize', kickAll);
    }

    var api = {
        fit: fit, cap: cap,
        VERSION: VERSION, THEMES: THEMES, ICONS: ICONS,
        Tile: Tile, Renderer: Renderer, check: check, checkJSON: checkJSON, drawn: drawn,
        hash: hash, rand: rand, format: format, fixed: fixed, token: token, parseColor: parseColor, mix: mix,
        hex: hex, evalBinding: evalBinding, resolve: resolve, truthy: truthy, text: text, tween: tween,
        dragValue: dragValue, valueText: valueText, wander: wander, school: school, offset: offset,
        swayPhase: swayPhase, emit: emit, particleAlpha: particleAlpha, pulse: pulse, depth: depth,
        parsePath: parsePath, pathBounds: pathBounds, pathContains: pathContains, rectContains: rectContains,
        ellipseContains: ellipseContains, nodeContains: nodeContains, hitRegion: hitRegion, regionValue: regionValue
    };
    if (typeof module === 'object' && module.exports && typeof window === 'undefined') module.exports = api;
    else root.VCLUScene = api;
})(typeof window !== 'undefined' ? window : this);
