// Checks web/static/js/scene.js against the scene contract's test data (pkg/scene/testdata): the
// computations of vectors.json, the regions of every fixture in both languages, the refusal codes
// of invalid.json, and frames drawn on a canvas that only records. Usage:
// node scene_client.js <scene.js> <pkg/scene/testdata>; prints the failures, exits 1.
'use strict';
const fs = require('fs');
const path = require('path');

const S = require(path.resolve(process.argv[2]));
const dir = process.argv[3];
const failures = [];
const fail = (what, got, want) => failures.push(what + ': got ' + JSON.stringify(got) + ', want ' + JSON.stringify(want));
const near = (a, b, eps) => typeof a === 'number' && typeof b === 'number' && Math.abs(a - b) <= (eps || 1e-9);

function sameColor(a, b) {
    const x = S.parseColor(a), y = S.parseColor(b);
    if (!x || !y) return false;
    return [0, 1, 2].every(i => Math.abs(x[i] - y[i]) <= 1) && Math.abs(x[3] - y[3]) <= 0.01;
}

// a result: numbers within 1e-9, colours within 1 per channel, no value as null
function same(got, want) {
    if (got === undefined) got = null;
    if (typeof want === 'number') return near(got, want);
    if (typeof want === 'string' && /^#[0-9a-fA-F]{6,8}$/.test(want)) return sameColor(got, want);
    return JSON.stringify(got) === JSON.stringify(want);
}

const read = f => JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8'));
const v = read('vectors.json');

v.hash.forEach(c => { if (S.hash(c.in) !== c.out) fail('hash ' + c.in, S.hash(c.in), c.out); });
v.rand.forEach(c => {
    const r = S.rand(S.hash(c.seed)), got = c.out.map(() => r());
    if (!got.every((x, i) => x === c.out[i])) fail('rand ' + c.seed, got, c.out);
});
v.format.forEach(c => {
    const got = S.format(c.format, c.value, c.lang);
    if (got !== c.out) fail('format ' + c.format + ' ' + c.value, got, c.out);
});
v.token.forEach(c => {
    const got = S.token(c.in, S.THEMES[c.theme]);
    if (got !== c.out) fail('token ' + c.in, got, c.out);
});
v.mix.forEach(c => {
    const got = S.hex(S.mix(S.parseColor(c.a), S.parseColor(c.b), c.k));
    if (!sameColor(got, c.out)) fail('mix ' + c.a + ' ' + c.b, got, c.out);
});
v.eval.forEach(c => {
    const got = S.resolve(c.binding, { values: c.values, params: c.params, lang: c.lang, i18n: c.i18n, theme: S.THEMES[c.theme] });
    if (!same(got, c.out)) fail('eval ' + c.note, got, c.out);
});
v.tween.forEach(c => {
    const got = S.tween(c.from, c.target, c.dt, c.ms);
    if (!near(got, c.out)) fail('tween', got, c.out);
});
v.drag.forEach(c => {
    const got = S.dragValue(c.drag, c.x, c.y);
    if (!near(got, c.out)) fail('drag ' + JSON.stringify(c.drag) + ' at ' + c.x + ',' + c.y, got, c.out);
});
v.valueText.forEach(c => {
    const got = S.valueText(c.drag, c.value, c.format, c.lang);
    if (got !== c.out) fail('valueText ' + c.value, got, c.out);
});
v.wander.forEach(c => {
    const got = S.wander(c.seed, c.bounds, c.t);
    if (!near(got[0], c.x) || !near(got[1], c.y) || !near(got[2], c.vx)) fail('wander t=' + c.t, got, [c.x, c.y, c.vx]);
});
v.school.forEach(c => {
    const got = S.school(c.seed, c.count);
    c.members.forEach((m, i) => {
        const g = got[i];
        if (!g || !['ox', 'oy', 'ph', 'sz'].every(k => near(g[k], m[k]))) fail('school member ' + i, g, m);
        const o = g && S.offset(g, c.w, c.spread);
        if (!o || !near(o[0], c.offsets[i][0]) || !near(o[1], c.offsets[i][1])) fail('school offset ' + i, o, c.offsets[i]);
    });
});
v.sway.forEach(c => { const got = S.swayPhase(c.seed); if (!near(got, c.phase)) fail('sway ' + c.seed, got, c.phase); });
v.emit.forEach(c => {
    const got = S.emit(c.seed, c.from, c.out.length);
    c.out.forEach((p, i) => { if (!['x', 'ph', 'sz'].every(k => near(got[i][k], p[k]))) fail('emit ' + i, got[i], p); });
});
v.pulse.forEach(c => { const got = S.pulse(c.phase, c.ring); if (!near(got, c.out)) fail('pulse ' + c.phase, got, c.out); });
v.particleAlpha.forEach(c => { const got = S.particleAlpha(c.k); if (!near(got, c.out)) fail('particleAlpha ' + c.k, got, c.out); });
v.depth.forEach(c => {
    const got = S.depth(c.z);
    if (!near(got[0], c.scale) || !near(got[1], c.fog)) fail('depth ' + c.z, got, [c.scale, c.fog]);
});
v.path.forEach(c => {
    let p = null;
    try { p = S.parsePath(c.d); } catch (e) { p = null; }
    if (c.error) {
        if (p) fail('path ' + c.note + ' parsed', 'a path', 'refused');
        return;
    }
    if (!p) { fail('path ' + c.note, 'refused', 'a path'); return; }
    const b = S.pathBounds(p);
    if (!b.every((x, i) => Math.abs(x - c.bounds[i]) <= 0.05)) fail('path bounds ' + c.note, b, c.bounds);
    (c.inside || []).forEach(q => { if (!S.pathContains(p, q[0], q[1])) fail('path ' + c.note + ' inside', q, true); });
    (c.outside || []).forEach(q => { if (S.pathContains(p, q[0], q[1])) fail('path ' + c.note + ' outside', q, false); });
});
v.hit.forEach(c => {
    const got = S.nodeContains(c.shape, c.x, c.y);
    if (got !== c.in) fail('hit ' + JSON.stringify(c.shape) + ' at ' + c.x + ',' + c.y, got, c.in);
});

// A 2D context that records what is drawn; text is 0.55 em wide per character
function context() {
    const calls = {};
    const rec = name => function() { calls[name] = (calls[name] || 0) + 1; };
    const ctx = { calls, font: '12px sans', globalAlpha: 1 };
    ['setTransform', 'clearRect', 'fillRect', 'beginPath', 'moveTo', 'lineTo', 'bezierCurveTo', 'quadraticCurveTo', 'arcTo',
        'rect', 'ellipse', 'closePath', 'fill', 'stroke', 'clip', 'save', 'restore', 'setLineDash', 'fillText', 'drawImage'].forEach(n => { ctx[n] = rec(n); });
    const gradient = () => ({ addColorStop: rec('addColorStop') });
    ctx.createLinearGradient = gradient;
    ctx.createRadialGradient = gradient;
    ctx.measureText = s => ({ width: s.length * 0.55 * parseFloat(/(\d+(\.\d+)?)px/.exec(ctx.font)[1]) });
    // every colour handed to the canvas must be one it reads
    for (const k of ['fillStyle', 'strokeStyle']) {
        let val = '';
        Object.defineProperty(ctx, k, {
            get: () => val,
            set: x => {
                if (typeof x === 'string' && !/^rgba\(\d+,\d+,\d+,[\d.]+\)$/.test(x)) failures.push(k + ' set to ' + x);
                val = x;
            }
        });
    }
    return ctx;
}

const keys = ['id', 'kind', 'label', 'action', 'layer', 'arg', 'bind', 'value', 'state'];
function plain(r) {
    const o = {};
    keys.forEach(k => {
        let x = k === 'value' ? r.valueText : r[k];
        if (x === undefined || x === null || x === '') return;
        o[k] = x;
    });
    return o;
}

// Fixtures: the regions of the first frame, in both languages and themes
const fixtures = fs.readdirSync(path.join(dir, 'fixtures')).filter(f => f.endsWith('.json'));
if (fixtures.length < 9) failures.push('only ' + fixtures.length + ' fixtures');
for (const f of fixtures) {
    const fx = read(path.join('fixtures', f));
    if (S.check(fx.scene) !== null) fail(f + ' refused', S.check(fx.scene), null);
    for (const lang of ['pl', 'en']) {
        for (const theme of ['dark', 'light']) {
            const r = new S.Renderer(fx.scene, { id: fx.widget, lang: lang, theme: theme });
            r.values = fx.values;
            const ctx = context();
            let regions;
            try {
                regions = r.frame(ctx, 0, 2, 1).map(plain);
            } catch (e) {
                failures.push(f + '/' + lang + '/' + theme + ': ' + e.stack);
                continue;
            }
            if (!ctx.calls.fill || !ctx.calls.fillText) failures.push(f + ': nothing drawn');
            const want = JSON.stringify(fx.regions[lang]), got = JSON.stringify(regions);
            if (got !== want) failures.push(f + '/' + lang + '/' + theme + ' regions\n got:  ' + got + '\n want: ' + want);
            // later frames: behaviours run without errors, then stop with reduced motion
            for (let i = 0; i < 40; i++) r.frame(ctx, 0.05, 2, 1);
            if (['aquarium', 'animated'].includes(fx.widget) && !r.moving) failures.push(f + ': nothing moves');
            for (let i = 0; i < 200; i++) r.frame(ctx, 0.05, 2, 0);
            if (r.moving) failures.push(f + ': still moving with reduced motion');
        }
    }
}

// Section 14.5: the thermostat dial and the blind, dragged
(function() {
    const fx = read('fixtures/thermostat.json');
    const r = new S.Renderer(fx.scene, { id: 'thermostat', lang: 'pl' });
    r.values = fx.values;
    const regions = r.frame(context(), 0, 1, 1);
    const dial = regions.find(x => x.bind === 'setpoint'), blind = regions.find(x => x.bind === 'blind');
    const at = (reg, x, y, want, what) => {
        const got = S.regionValue(reg, x, y);
        if (!near(got, want)) fail(what, got, want);
    };
    at(dial, 110, 112 - 74, 21, 'dial at the top');
    at(dial, 110 - 50, 112 + 50, 16, 'dial beyond the left end');
    at(blind, 300, 108 - 68, 0, 'blind at the top');
    at(blind, 300, 108 + 68, 100, 'blind at the bottom');
    if (dial.valueText !== '21,5 °C') fail('dial read aloud', dial.valueText, '21,5 °C');
    // the dragged value shows at once
    r.local.setpoint = 24;
    const again = r.frame(context(), 0.016, 1, 1).find(x => x.bind === 'setpoint');
    if (again.valueText !== '24,0 °C') fail('dragged value read aloud', again.valueText, '24,0 °C');
    if (S.hitRegion(regions, 110, 112, 0) !== dial) failures.push('the dial is not hit at its centre');
    if (S.hitRegion(regions, 5, 5, 0) !== null) failures.push('a corner hits a region');
})();

// A tween follows its target over frames, starting at the result
(function() {
    const sc = { draw: 1, w: 100, h: 100, nodes: [{ kind: 'rect', w: { bind: 'v', range: [0, 1], to: [0, 100], tween: 600 }, h: 10, fill: '#fff',
        tap: { action: 'a', label: 'L' } }] };
    const r = new S.Renderer(sc, { id: 't' });
    r.values = { v: 0.5 };
    let reg = r.frame(context(), 0, 1, 0)[0];
    if (reg.shape.w !== 50) fail('first frame shows the result', reg.shape.w, 50);
    r.values = { v: 1 };
    reg = r.frame(context(), 0.05, 1, 0)[0];
    const want = S.tween(50, 100, 0.05, 600);
    if (!near(reg.shape.w, want)) fail('tween runs with reduced motion', reg.shape.w, want);
    if (!r.moving) failures.push('a tween in progress stands still');
    for (let i = 0; i < 400; i++) r.frame(context(), 0.05, 1, 0);
    if (r.moving || r.regions[0].shape.w !== 100) fail('tween comes to rest', [r.moving, r.regions[0].shape.w], [false, 100]);
})();

// A drag without a valid range, track or axis is no region; the rest draws
(function() {
    const area = [0, 0, 10, 10];
    const sc = { draw: 1, w: 100, h: 100, nodes: [
        { kind: 'group', drag: { bind: 'v', action: 'set', axis: 'angle', label: 'no range', area } },
        { kind: 'group', drag: { bind: 'v', action: 'set', axis: 'angle', range: [0, 'a'], label: 'bad range', area } },
        { kind: 'group', drag: { bind: 'v', action: 'set', axis: 'x', range: [0, 1], label: 'no track', area } },
        { kind: 'group', drag: { bind: 'v', action: 'set', axis: 'z', range: [0, 1], track: [0, 1], label: 'bad axis', area } },
        { kind: 'group', drag: { bind: 'v', action: 'set', axis: 'y', range: [0, 1], track: [0, 1], label: 'ok', area } }] };
    try {
        const got = new S.Renderer(sc, { id: 'd' }).frame(context(), 0, 1, 1).map(r => r.label);
        if (JSON.stringify(got) !== '["ok"]') fail('drags without a valid mapping', got, ['ok']);
    } catch (e) {
        failures.push('drags without a valid mapping: ' + e.stack);
    }
})();

// A long bound text is cut to 200 code points before it is measured, and quickly
(function() {
    const long = 'ż'.repeat(20000);
    const sc = { draw: 1, w: 100, h: 100, nodes: [
        { kind: 'text', text: { bind: 't' }, maxW: 50 },
        { kind: 'rect', w: 10, h: 10, fill: '#fff', tap: { action: 'a', label: { bind: 't' } } }] };
    const r = new S.Renderer(sc, { id: 'l' });
    r.values = { t: long };
    const ctx = context();
    let measured = 0, longest = 0, drawn = '';
    const m = ctx.measureText;
    ctx.measureText = s => { measured++; longest = Math.max(longest, s.length); return m(s); };
    ctx.fillText = s => { drawn = s; };
    const t0 = Date.now();
    const regions = r.frame(ctx, 0, 1, 1);
    if (Date.now() - t0 > 200) failures.push('a 20 000 character text takes ' + (Date.now() - t0) + ' ms');
    if (longest > 201 || measured > 20) fail('measuring a long text', { measured, longest }, 'at most 20 calls of 201 characters');
    if (!drawn.endsWith('…') || drawn.length > 200) fail('a long text drawn', drawn.length, 'cut with an ellipsis');
    if (regions[0].label.length !== 200) fail('a long label', regions[0].label.length, 200);
    if (S.cap('a😀'.repeat(150)).length !== 300) fail('cap by code points', S.cap('a😀'.repeat(150)).length, 300);
})();

// The tile keeps a ratio between 1:8 and 8:1 and fits the scene inside; the canvas stays small
(function() {
    const tall = S.fit({ w: 1, h: 1e7 }, 400, 2);
    if (tall.ch !== 3200 || tall.pw > 8192 || tall.ph > 8192) fail('a very tall scene', tall, 'a 400 x 3200 tile, canvas within 8192');
    if (!near(tall.k * 1e7, 3200, 1e-6) || !near(tall.ox, 200 - tall.k / 2, 1e-6)) fail('a very tall scene fits', tall, 'centred, full height');
    const wide = S.fit({ w: 1e7, h: 1 }, 400, 3);
    if (wide.ch !== 50 || !near(wide.k * 1e7, 400, 1e-6)) fail('a very wide scene', wide, 'a 400 x 50 tile, full width');
    const huge = S.fit({ w: 100, h: 800 }, 5000, 3);
    if (huge.pw > 8192 || huge.ph > 8192) fail('canvas size', [huge.pw, huge.ph], 'at most 8192');
    const usual = S.fit({ w: 400, h: 240 }, 800, 2);
    if (usual.ch !== 480 || usual.k !== 2 || usual.ox !== 0 || usual.pw !== 1600) fail('a usual scene', usual, '800 x 480, k 2');
})();

// The tile on a page that only records: elements, frames and timers run by hand
const page = (function() {
    let now = 0, frames = [], timers = [];
    function elem(tag) {
        const set = new Set(), on = {};
        return {
            tagName: tag.toUpperCase(), children: [], style: {}, dataset: {}, attrs: {}, textContent: '',
            isConnected: true, clientWidth: 400,
            classList: { add: c => set.add(c), remove: c => set.delete(c), contains: c => set.has(c),
                toggle: (c, x) => (x ? set.add(c) : set.delete(c)) },
            setAttribute(k, v) { this.attrs[k] = String(v); },
            getAttribute(k) { return k in this.attrs ? this.attrs[k] : null; },
            removeAttribute(k) { delete this.attrs[k]; },
            addEventListener(t, f) { (on[t] = on[t] || []).push(f); },
            appendChild(c) { this.removeChild(c); this.children.push(c); return c; },
            removeChild(c) { const i = this.children.indexOf(c); if (i >= 0) this.children.splice(i, 1); },
            getBoundingClientRect: () => ({ left: 0, top: 0, width: 400, height: 400 }),
            getContext: () => context(),
            fire(type, props) {
                let stop = false;
                const ev = Object.assign({ type, preventDefault() {}, stopPropagation() {}, stopImmediatePropagation() { stop = true; } }, props);
                for (const f of (on[type] || []).slice()) { if (stop) break; f(ev); }
            }
        };
    }
    global.document = { hidden: false, createElement: elem };
    global.requestAnimationFrame = f => { frames.push(f); return frames.length; };
    global.cancelAnimationFrame = () => {};
    const real = { setTimeout: global.setTimeout, clearTimeout: global.clearTimeout };
    return {
        elem,
        // runs the frames asked for so far, once
        frame() { const fs = frames; frames = []; fs.forEach(f => f(now += 16)); },
        wait(ms) {
            const until = now + ms;
            for (;;) {
                timers.sort((a, b) => a.at - b.at);
                const t = timers[0];
                if (!t || t.at > until) break;
                timers.shift();
                now = t.at;
                t.f();
            }
            now = until;
        },
        fake() {
            let n = 0;
            global.setTimeout = (f, ms) => { timers.push({ id: ++n, at: now + (ms || 0), f }); return n; };
            global.clearTimeout = id => { timers = timers.filter(t => t.id !== id); };
        },
        restore() { Object.assign(global, real); }
    };
})();

// A tap with a layer (layers are not defined yet) is a plain shape: no button, no touch, its label as text
(function() {
    page.fake();
    try {
        const fx = read('fixtures/energy.json'), host = page.elem('div');
        const tile = new S.Tile(host, { id: fx.widget, scene: fx.scene, lang: 'pl', texts: {}, holdFor: () => 0 });
        tile.setValues(fx.values);
        page.frame();
        const layer = tile.r.regions.find(r => r.layer);
        if (!layer) { failures.push('energy: no layer region'); return; }
        const e = tile.sr.children.find(x => x.dataset.region === layer.id);
        if (!e || e.tagName !== 'DIV' || e.tabIndex !== undefined || e.getAttribute('role') !== null || e.getAttribute('aria-label') !== null || e.textContent !== layer.label) {
            fail('a layer region element', e && { tag: e.tagName, tabIndex: e.tabIndex, attrs: e.attrs, text: e.textContent }, { tag: 'DIV', text: layer.label });
        }
        if (tile.sr.children.filter(x => x.tagName === 'BUTTON').length !== tile.r.regions.filter(r => r.kind === 'tap' && r.action).length) {
            failures.push('energy: a button per tap with an action');
        }
        const f = S.fit(fx.scene, 400, 1);
        let inside = null;
        for (let x = 0; x < fx.scene.w && !inside; x += 2) {
            for (let y = 0; y < fx.scene.h && !inside; y += 2) if (S.hitRegion(tile.r.regions, x, y, 0) === layer) inside = [x, y];
        }
        const at = inside && { clientX: inside[0] * f.k + f.ox, clientY: inside[1] * f.k + f.oy, pointerType: 'mouse', button: 0, pointerId: 1 };
        if (!inside) failures.push('energy: the layer region contains no point');
        else if (tile.hit(at, false) === layer || tile.hit(at, true) === layer) failures.push('a layer region is hit');
        else {
            tile.canvas.fire('pointerdown', at);
            if (tile.r.pressed === layer.id) failures.push('a layer region is pressed');
        }
    } finally {
        page.restore();
    }
})();

// A drag held from the keyboard: the keys' value stays shown and is sent by holding Enter
(function() {
    page.fake();
    try {
        const sc = { draw: 1, w: 100, h: 100, nodes: [{ kind: 'rect', w: 100, h: 100, fill: '#fff',
            drag: { bind: 'v', action: 'set', axis: 'x', track: [0, 100], range: [10, 30], step: 0.5, label: 'Temp' } }] };
        const tileWith = hold => {
            const sent = [], hints = [], host = page.elem('div');
            const tile = new S.Tile(host, {
                id: 'k', scene: sc, lang: 'pl', texts: {},
                holdFor: () => hold,
                holdHint: () => hints.push(1),
                act: (r, value, held) => sent.push([value, held]),
                // as dashboard.js: Enter or Space held for ms runs; released early or blur cancels
                bindHold: (target, ms, run) => {
                    let t = null;
                    const cancel = () => { if (t) { clearTimeout(t); t = null; } };
                    target.addEventListener('keydown', e => {
                        if ((e.key === 'Enter' || e.key === ' ') && !e.repeat && !t) t = setTimeout(() => { t = null; run(); }, ms);
                    });
                    target.addEventListener('keyup', e => { if (e.key === 'Enter' || e.key === ' ') cancel(); });
                    target.addEventListener('blur', cancel);
                    return cancel;
                }
            });
            tile.setValues({ v: 20 });
            page.frame();
            const e = tile.sr.children[0];
            const shown = () => { page.frame(); return e.getAttribute('aria-valuenow'); };
            return { tile, e, sent, hints, shown };
        };
        const key = (e, k) => e.fire('keydown', { key: k });

        let t = tileWith(800);
        key(t.e, 'ArrowUp');
        page.wait(600);
        t.tile.setValues({ v: 20 });
        if (t.sent.length || t.hints.length !== 1 || t.shown() !== '20.5') fail('keys rest on a held drag', [t.sent, t.hints.length, t.shown()], [[], 1, '20.5']);
        key(t.e, 'Enter');
        page.wait(300);
        t.e.fire('keyup', { key: 'Enter' });
        if (t.sent.length || t.shown() !== '20') fail('Enter released early', [t.sent, t.shown()], [[], '20']);
        key(t.e, 'ArrowUp');
        key(t.e, 'ArrowUp');
        key(t.e, 'Enter');
        page.wait(800);
        t.e.fire('keyup', { key: 'Enter' });
        if (JSON.stringify(t.sent) !== '[[21,true]]') fail('Enter held', t.sent, [[21, true]]);
        for (const end of ['Escape', 'blur']) {
            t = tileWith(800);
            key(t.e, 'ArrowDown');
            page.wait(600);
            if (end === 'blur') t.e.fire('blur'); else key(t.e, 'Escape');
            key(t.e, 'Enter');
            page.wait(1000);
            if (t.sent.length || t.shown() !== '20') fail(end + ' on a held drag', [t.sent, t.shown()], [[], '20']);
        }
        // Escape or a new value while Enter is held: the press ends, nothing is sent
        for (const between of ['Escape', 'ArrowDown']) {
            t = tileWith(800);
            key(t.e, 'ArrowUp');
            key(t.e, 'Enter');
            page.wait(700);
            key(t.e, between);
            if (between === 'Escape') key(t.e, 'ArrowDown');
            page.wait(150);
            t.e.fire('keyup', { key: 'Enter' });
            page.wait(1000);
            if (t.sent.length) fail(between + ' while Enter is held', t.sent, []);
        }
        t = tileWith(0);
        key(t.e, 'ArrowDown');
        page.wait(500);
        if (JSON.stringify(t.sent) !== '[[19.5,false]]') fail('a drag without hold from the keys', t.sent, [[19.5, false]]);
    } finally {
        page.restore();
    }
})();

// invalid.json: refused with its code, or drawn
for (const c of read('invalid.json').cases) {
    const code = c.bytes ? S.checkJSON(JSON.stringify({ draw: 1, w: 1, h: 1, nodes: [], pad: 'x'.repeat(c.bytes) })) : S.check(c.scene);
    if ((code || undefined) !== c.code) { fail('invalid "' + c.name + '"', code, c.code || null); continue; }
    if (code) continue;
    try {
        const r = new S.Renderer(c.scene, { id: 'x', lang: 'en' });
        r.frame(context(), 0, 1, 1);
        r.frame(context(), 0.05, 1, 1);
    } catch (e) {
        failures.push('invalid "' + c.name + '" does not draw: ' + e.stack);
    }
}
for (const s of ['[1]', 'null', '{']) if (S.checkJSON(s) !== 'bad_json') fail('checkJSON ' + s, S.checkJSON(s), 'bad_json');

if (failures.length) {
    console.log(failures.join('\n'));
    process.exit(1);
}
console.log('ok');
