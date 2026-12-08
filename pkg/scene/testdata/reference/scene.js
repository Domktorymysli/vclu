// The prototype renderer the fixtures were drawn with (canvas 2D), kept as a reference for the
// clients' renderers: how a scene is walked, transformed, filled, animated and hit-tested.
// It is not shipped; the panel's renderer comes in stage 2 of ticket #228. Where it and
// docs/scene-contract.md or pkg/scene disagree, the contract and pkg/scene win.
//
// A Tile draws one widget: new Tile(canvas, { id, scene, sim, values(sim), fire(region, value) },
// srElement) and tile.frame(performance.now()) on every animation frame while it is visible.
// ───────────────────────── Scene renderer (the part every client implements once) ─────────────────────────
// ───────────────────────── Scene renderer (the part every client implements once) ─────────────────────────
const TAU = Math.PI * 2, DEG = Math.PI / 180;
const SANS = "-apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif";
const MONO = "'SF Mono', 'JetBrains Mono', Consolas, monospace";
const clamp = (v, a, b) => Math.min(b, Math.max(a, v));
const lerp = (a, b, k) => a + (b - a) * k;
const num = (v, d) => (typeof v === 'number' && isFinite(v)) ? v : d;
const truthy = v => typeof v === 'number' ? v > 0.5 : (v === 'false' ? false : !!v);
let MOTION = 1, THEME = 'dark', LANG = 'pl';

// The app's theme: a scene names colours as $token or $token/AA (hex alpha) and every client maps them.
const THEMES = {
  dark: { bg: '#141A21', surface: '#1B2430', surface2: '#1E2833', raised: '#26313D', border: '#2A3441', dim: '#2A3441', text: '#E6EDF3', text2: '#9DA7B3',
    accent: '#27C2A8', onAccent: '#10161C', warn: '#FF7A45', danger: '#F2545B', ok: '#2FAE5F' },
  light: { bg: '#F2F5F8', surface: '#FFFFFF', surface2: '#EEF2F5', raised: '#E4E9EE', border: '#D4DAE0', dim: '#C9D0D6', text: '#141A21', text2: '#6B7785',
    accent: '#1FA88E', onAccent: '#FFFFFF', warn: '#E8692F', danger: '#D93F46', ok: '#2A9D57' },
};
function tok(c, cx) {
  if (typeof c !== 'string' || c[0] !== '$') return c;
  const [name, alpha] = c.slice(1).split('/'), base = cx.theme[name];
  return base ? (alpha ? base + alpha : base) : c;
}
function tr(s, cx) { const d = cx.lang !== 'pl' && cx.scene.i18n && cx.scene.i18n[cx.lang]; return (d && d[s]) || s; }

const UTF8 = new TextEncoder();
function hash(str) { let h = 2166136261; for (const b of UTF8.encode(str)) { h ^= b; h = Math.imul(h, 16777619); } return h >>> 0; } // FNV-1a over UTF-8
function rng(seed) { return function () { seed = (seed + 0x6D2B79F5) | 0; let t = Math.imul(seed ^ (seed >>> 15), 1 | seed); t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t; return ((t ^ (t >>> 14)) >>> 0) / 4294967296; }; }

function parseColor(c) {
  if (typeof c !== 'string') return null;
  if (c[0] === '#') { let h = c.slice(1); if (h.length <= 4) h = [...h].map(x => x + x).join(''); const n = parseInt(h.slice(0, 6), 16); return [n >> 16 & 255, n >> 8 & 255, n & 255, h.length === 8 ? parseInt(h.slice(6), 16) / 255 : 1]; }
  if (c.startsWith('rgba(')) return c.slice(5, -1).split(',').map(Number);
  return null;
}
const toColor = ([r, g, b, a]) => `rgba(${Math.round(r)},${Math.round(g)},${Math.round(b)},${(+a).toFixed(3)})`;
function mixColor(c1, c2, k) { const a = parseColor(c1), b = parseColor(c2); if (!a || !b) return k < .5 ? c1 : c2; return toColor(a.map((v, i) => lerp(v, b[i], k))); }
function colorScale(cols, k) { const s = k * (cols.length - 1), i = Math.min(Math.floor(s), cols.length - 2); return mixColor(cols[i], cols[i + 1], s - i); }
function fogMix(c, cx) {
  const fog = cx.fog || cx.scene.fog;
  if (!cx.fogK || !fog) return c;
  const a = parseColor(c), f = parseColor(tok(fog, cx)); if (!a || !f) return c;
  return toColor([lerp(a[0], f[0], cx.fogK), lerp(a[1], f[1], cx.fogK), lerp(a[2], f[2], cx.fogK), a[3]]);
}

// %d, %.Nf (N 0..6), %s, %%; numbers rounded half away from zero (toFixed), "-0" written as "0".
function fmt(f, v, lang) {
  return f.replace(/%(?:\.([0-6]))?([dfs%])/g, (m, prec, t) => {
    if (t === '%') return '%';
    if (t === 's') return typeof v === 'string' ? v : '–';
    if (t === 'f' && prec === undefined) return m;
    if (typeof v !== 'number' || !isFinite(v)) return '–';
    let s = v.toFixed(t === 'd' ? 0 : +prec);
    if (/^-[0.]+$/.test(s)) s = s.slice(1);
    return lang === 'pl' ? s.replace('.', ',') : s;
  });
}

function state(cx, key) { let s = cx.tile.st.get(key); if (!s) { s = {}; cx.tile.st.set(key, s); } return s; }
function varName(name, cx) { return name[0] === '$' ? (cx.params ? cx.params[name.slice(1)] : undefined) : name; }

function evalBinding(b, cx) {
  let raw = cx.values[varName(b.bind, cx)];
  const isNum = typeof raw === 'number' && isFinite(raw);
  if (b.abs && isNum) raw = Math.abs(raw);
  if (b.map) { const k = (isNum || typeof raw === 'string' || typeof raw === 'boolean') ? String(raw) : null; return k !== null && k in b.map ? b.map[k] : b.map.else; }
  if (b.range) {
    const [a0, a1] = b.range; if (!isNum || a0 === a1) return undefined;
    const k = clamp((raw - a0) / (a1 - a0), 0, 1);
    if (b.colors) return colorScale(b.colors.map(c => tok(c, cx)), k);
    const to = b.to || [0, 1]; return lerp(to[0], to[1], k);
  }
  if (b.format) return fmt(tr(b.format, cx), raw, cx.lang);
  return raw;
}

function tweenTo(cx, key, target, ms) {
  const s = state(cx, 'tw:' + key);
  if (!('v' in s)) { s.v = target; return target; }
  const k = 1 - Math.exp(-cx.dt * 1000 / Math.max(1, ms / 3));
  if (typeof target === 'number' && typeof s.v === 'number') s.v = lerp(s.v, target, k);
  else if (typeof target === 'string' && parseColor(target) && parseColor(s.v)) s.v = mixColor(s.v, target, k);
  else s.v = target;
  return s.v;
}

function resolve(v, cx, key) {
  if (typeof v === 'string') return tok(v, cx);
  if (v === null || typeof v !== 'object' || Array.isArray(v)) return v;
  if ('p' in v) return resolve(cx.params ? cx.params[v.p] : undefined, cx, key);
  if (!('bind' in v)) return v;
  const target = tok(evalBinding(v, cx), cx);
  return (v.tween && key) ? tweenTo(cx, key, target, v.tween) : target;
}
function P(n, prop, cx, def) { const v = resolve(n[prop], cx, cx.id + '.' + prop); return v == null ? def : v; }

function makeFill(ctx, f, cx, key) {
  f = resolve(f, cx, key);
  if (f == null) return null;
  if (typeof f === 'string') return fogMix(f, cx);
  if (f.linear || f.radial) {
    let g;
    if (f.linear) { const [x0, y0, x1, y1] = f.linear; g = ctx.createLinearGradient(x0, y0, x1, y1); }
    else { const [x, y, r] = f.radial; g = ctx.createRadialGradient(x, y, 0, x, y, r); }
    f.stops.forEach(([o, c], i) => { const cc = resolve(c, cx, key + ':s' + i); try { g.addColorStop(o, fogMix(cc, cx)); } catch (e) {} });
    return g;
  }
  return null;
}

const PATHS = new Map();
function cachedPath(d) { let p = PATHS.get(d); if (!p) { p = new Path2D(d); PATHS.set(d, p); } return p; }
function rectPath(x, y, w, h, r) {
  const p = new Path2D(); if (w <= 0 || h <= 0) return p;
  r = Math.min(r || 0, w / 2, h / 2);
  if (r > 0) { p.moveTo(x + r, y); p.arcTo(x + w, y, x + w, y + h, r); p.arcTo(x + w, y + h, x, y + h, r); p.arcTo(x, y + h, x, y, r); p.arcTo(x, y, x + w, y, r); p.closePath(); }
  else p.rect(x, y, w, h);
  return p;
}
function shapePath(n, cx) {
  if (n.kind === 'rect') return rectPath(P(n, 'x', cx, 0), P(n, 'y', cx, 0), P(n, 'w', cx, 0), P(n, 'h', cx, 0), P(n, 'r', cx, 0));
  if (n.kind === 'path') return cachedPath(n.d);
  const p = new Path2D(), x = P(n, 'cx', cx, 0), y = P(n, 'cy', cx, 0), rx = P(n, 'rx', cx, 1), ry = P(n, 'ry', cx, rx);
  if (n.arc) {
    const a0 = num(resolve(n.arc[0], cx, cx.id + '.a0'), 0), a1 = num(resolve(n.arc[1], cx, cx.id + '.a1'), 360);
    if (a1 > a0) p.ellipse(x, y, rx, ry, 0, (a0 - 90) * DEG, (a1 - 90) * DEG);
  } else p.ellipse(x, y, rx, ry, 0, 0, TAU);
  return p;
}

// Tap and drag regions; their labels feed screen readers (and the keyboard here).
function addHit(path, o, cx) {
  const spec = o.tap || o.drag;
  const h = { path, m: cx.ctx.getTransform(), id: cx.id, tap: o.tap, drag: o.drag, label: spec.label !== undefined ? tr(String(resolve(spec.label, cx, null)), cx) : null };
  if (o.tap && o.tap.arg !== undefined) h.arg = resolve(o.tap.arg, cx, null);
  if (o.tap && o.tap.state !== undefined) h.state = truthy(resolve(o.tap.state, cx, null));
  if (o.drag) { h.varName = varName(o.drag.bind, cx); h.value = cx.values[h.varName]; h.valueText = valueText(o.drag, h.value, cx); }
  cx.hits.push(h);
}

function paint(n, path, cx) {
  const ctx = cx.ctx;
  const op = P(n, 'opacity', cx, 1); if (op <= 0.001) return;
  if (n.tap) addHit(path, { tap: n.tap }, cx);
  if (n.drag) addHit(path, { drag: n.drag }, cx);
  ctx.globalAlpha = cx.alpha * op;
  if (n.fill != null) { const f = makeFill(ctx, n.fill, cx, cx.id + '.fill'); if (f) { ctx.fillStyle = f; ctx.fill(path); } }
  if (n.stroke != null) {
    const s = makeFill(ctx, n.stroke, cx, cx.id + '.stroke');
    if (!s) return;
    let draw = true;
    if (n.flow) {
      const sp = num(resolve(n.flow.speed, cx, cx.id + '.flow'), 0);
      if (Math.abs(sp) < (n.flow.idle ?? .5)) draw = false;
      else { const st = state(cx, cx.id + '.flow'); st.off = ((st.off || 0) - sp * cx.dt * cx.motion) % 100000; ctx.setLineDash(n.flow.dash || [6, 10]); ctx.lineDashOffset = st.off; }
    } else if (n.dash) ctx.setLineDash(n.dash);
    if (draw) { ctx.lineWidth = P(n, 'sw', cx, 1); ctx.lineCap = n.cap || 'butt'; ctx.lineJoin = 'round'; ctx.strokeStyle = s; ctx.stroke(path); }
    ctx.setLineDash([]);
  }
}

function drawText(n, cx) {
  const ctx = cx.ctx; let t = P(n, 'text', cx, '');
  if (t === '' || t == null) return;
  const op = P(n, 'opacity', cx, 1); if (op <= 0.001) return;
  const f = makeFill(ctx, n.fill ?? '$text', cx, cx.id + '.fill'); if (!f) return;
  ctx.font = `${n.weight || 400} ${P(n, 'size', cx, 12)}px ${n.mono ? MONO : SANS}`;
  ctx.textAlign = n.align || 'center'; ctx.textBaseline = 'middle';
  ctx.globalAlpha = cx.alpha * op; ctx.fillStyle = f;
  let s = tr(String(t), cx);
  const maxW = P(n, 'maxW', cx, 0);
  if (maxW > 0 && ctx.measureText(s).width > maxW) {
    // shrink to fit, down to 60 % of the size, then cut with an ellipsis
    const size = P(n, 'size', cx, 12), w = ctx.measureText(s).width;
    ctx.font = `${n.weight || 400} ${Math.max(size * .6, size * maxW / w)}px ${n.mono ? MONO : SANS}`;
    while (s.length > 1 && ctx.measureText(s).width > maxW) s = s.slice(0, -2) + '…';
  }
  ctx.fillText(s, P(n, 'x', cx, 0), P(n, 'y', cx, 0));
}

const ICONS = {
  power: 'M12 3v8 M6.3 6.3a8 8 0 1 0 11.4 0',
  bulb: 'M9 18h6 M10 21h4 M12 3a6 6 0 0 0-3.5 10.9c.6.5 1 1.2 1 2V16h5v-.1c0-.8.4-1.5 1-2A6 6 0 0 0 12 3z',
  fan: 'M14 12a2 2 0 1 1-4 0a2 2 0 1 1 4 0 M12 10c0-4 1-7 4-7s3 4-1 6 M14 12c4 0 7 1 7 4s-4 3-6-1 M12 14c0 4-1 7-4 7s-3-4 1-6 M10 12c-4 0-7-1-7-4s4-3 6 1',
  lock: 'M6 11h12v10H6z M8 11V7a4 4 0 0 1 8 0v4',
  unlock: 'M6 11h12v10H6z M8 11V7a4 4 0 0 1 7.5-2',
  sun: 'M16 12a4 4 0 1 1-8 0a4 4 0 1 1 8 0 M12 2v2 M12 20v2 M4.9 4.9l1.4 1.4 M17.7 17.7l1.4 1.4 M2 12h2 M20 12h2 M4.9 19.1l1.4-1.4 M17.7 6.3l1.4-1.4',
  home: 'M3 11l9-8 9 8 M5 10v11h14V10 M10 21v-6h4v6',
  pylon: 'M12 2L7 22 M12 2l5 20 M5 8h14 M6.4 14h11.2 M9.5 8l5 6 M14.5 8l-5 6',
  drop: 'M12 3c3 4 6 7.5 6 11a6 6 0 0 1-12 0c0-3.5 3-7 6-11z',
  shield: 'M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z',
  thermo: 'M10 13V5a2 2 0 0 1 4 0v8a4 4 0 1 1-4 0z M12 9v7',
  filter: 'M3 4h18l-7 8v7l-4 2v-9z',
  flame: 'M12 3c1 4 5 5.5 5 10a5 5 0 0 1-10 0c0-2.5 1.5-3.5 2-5 1 1 1.5 2 1.5 3 1-2 1.5-5 1.5-8z',
  alert: 'M12 3l10 18H2z M12 10v5 M12 18v.5',
  walk: 'M13 4.5a1.5 1.5 0 1 1-3 0a1.5 1.5 0 1 1 3 0 M9 21l2-6 3 3v3 M7 12l3-4 4 1 3 3 M11 15l1-6',
};
function drawIcon(n, cx) {
  const name = P(n, 'name', cx, ''), d = ICONS[name];
  if (!d) { cx.skipped.add('icon:' + name); return; }
  const op = P(n, 'opacity', cx, 1); if (op <= 0.001) return;
  const col = makeFill(cx.ctx, n.fill ?? '$text', cx, cx.id + '.fill'); if (!col) return;
  const ctx = cx.ctx, size = P(n, 'size', cx, 24);
  ctx.save();
  ctx.translate(P(n, 'x', cx, 0) - size / 2, P(n, 'y', cx, 0) - size / 2); ctx.scale(size / 24, size / 24);
  ctx.globalAlpha = cx.alpha * op; ctx.strokeStyle = col; ctx.lineWidth = n.sw || 2; ctx.lineCap = 'round'; ctx.lineJoin = 'round';
  ctx.stroke(cachedPath(d));
  ctx.restore();
}

const IMAGES = new Map();
function drawImage(n, cx) {
  const href = P(n, 'href', cx, '');
  let im = IMAGES.get(href); if (!im) { im = new Image(); im.src = href; IMAGES.set(href, im); }
  if (!im.complete || !im.naturalWidth) return; // the next frame draws it
  const op = P(n, 'opacity', cx, 1); if (op <= 0.001) return;
  cx.ctx.globalAlpha = cx.alpha * op;
  cx.ctx.drawImage(im, P(n, 'x', cx, 0), P(n, 'y', cx, 0), P(n, 'w', cx, im.naturalWidth), P(n, 'h', cx, im.naturalHeight));
}

function wanderPos(b, s, cx, id) {
  const sp = num(resolve(b.speed ?? 1, cx, id + '.speed'), 1);
  s.t = (s.t || 0) + cx.dt * sp * cx.motion;
  if (!s.f) { const R = rng(hash(cx.tile.seed + id)); s.f = [.12 + R() * .08, .27 + R() * .15, .1 + R() * .07, .21 + R() * .13]; s.p = [R() * TAU, R() * TAU, R() * TAU, R() * TAU]; s.fl = 1; }
  const [bx, by, bw, bh] = b.bounds, t = s.t, f = s.f, p = s.p;
  const nx = .65 * Math.sin(f[0] * t + p[0]) + .35 * Math.sin(f[1] * t + p[1]);
  const ny = .6 * Math.sin(f[2] * t + p[2]) + .4 * Math.sin(f[3] * t + p[3]);
  const vx = .65 * f[0] * Math.cos(f[0] * t + p[0]) + .35 * f[1] * Math.cos(f[1] * t + p[1]);
  if (vx > .004) s.fl = 1; else if (vx < -.004) s.fl = -1;
  return { x: bx + bw * (.5 + .5 * nx), y: by + bh * (.5 + .5 * ny), flip: s.fl };
}

function drawSchool(n, b, s, cx, sc) {
  const ctx = cx.ctx, id = cx.id, c = wanderPos(b, s, cx, id);
  if (!s.m) { const R = rng(hash(cx.tile.seed + id + 'm')); s.m = Array.from({ length: Math.min(b.count || 5, 60) }, () => ({ ox: R() * 2 - 1, oy: R() * 2 - 1, ph: R() * TAU, sz: .8 + R() * .4 })); }
  s.w = (s.w || 0) + cx.dt * cx.motion;
  const [sx, sy] = b.spread || [30, 15];
  s.m.forEach((m, i) => {
    ctx.save();
    ctx.translate(c.x + (m.ox + .25 * Math.sin(s.w * .9 + m.ph)) * sx, c.y + (m.oy + .3 * Math.sin(s.w * 1.3 + m.ph * 2)) * sy);
    ctx.scale(sc * m.sz * c.flip, sc * m.sz);
    cx.id = id + '~' + i; drawChildren(n.children, cx);
    ctx.restore();
  });
  cx.id = id;
}

function drawEmit(n, b, s, cx) {
  const ctx = cx.ctx, id = cx.id;
  s.parts ||= []; s.R ||= rng(hash(cx.tile.seed + id));
  const rate = num(resolve(b.rate, cx, id + '.rate'), 0), max = Math.min(b.max || 40, 80);
  s.acc = (s.acc || 0) + cx.dt * rate * cx.motion;
  while (s.acc >= 1) {
    s.acc -= 1;
    if (s.parts.length < max) { const R = s.R, [fx, fy, fw = 0] = b.from || [0, 0, 0]; s.n = (s.n || 0) + 1; s.parts.push({ age: 0, x: fx + R() * fw, y: fy, ph: R() * TAU, sz: .65 + R() * .7, n: s.n }); }
  }
  const life = b.life || 2, [vx, vy] = b.vel || [0, -20], drift = b.drift || 0;
  s.parts = s.parts.filter(p => (p.age += cx.dt * cx.motion) < life);
  for (const p of s.parts) {
    const k = p.age / life, pa = cx.alpha;
    ctx.save();
    ctx.translate(p.x + vx * p.age + drift * Math.sin(p.age * 2.5 + p.ph), p.y + vy * p.age);
    ctx.scale(p.sz, p.sz);
    cx.alpha *= clamp(Math.min(k / .1, (1 - k) / .3), 0, 1);
    cx.id = id + '~' + (p.n % 1000); drawChildren(n.children, cx);
    cx.alpha = pa; ctx.restore();
  }
  cx.id = id;
}

function drawGroup(n, cx) {
  const ctx = cx.ctx, id = cx.id;
  const beh = n.behave ? (Array.isArray(n.behave) ? n.behave : [n.behave]) : [];
  let x = P(n, 'x', cx, 0), y = P(n, 'y', cx, 0), rot = P(n, 'rotate', cx, 0), sc = P(n, 'scale', cx, 1), op = P(n, 'opacity', cx, 1), flip = 1;
  const z = n.z != null ? clamp(P(n, 'z', cx, 0), 0, 1) : null;
  if (z != null) sc *= 1 - .45 * z;
  let school = null, emit = null;
  for (const b of beh) {
    const s = state(cx, id + '#' + b.type);
    switch (b.type) {
      case 'wander': { const p = wanderPos(b, s, cx, id); x = p.x; y = p.y; flip = p.flip; break; }
      case 'school': school = [b, s]; break;
      case 'emit': emit = [b, s]; break;
      case 'sway': {
        s.t = (s.t || 0) + cx.dt * cx.motion; if (s.ph == null) s.ph = rng(hash(cx.tile.seed + id))() * TAU;
        rot += num(resolve(b.amp, cx, id + '.amp'), 5) * Math.sin(TAU * s.t / (b.period || 3) + s.ph); break;
      }
      case 'spin': s.a = ((s.a || 0) + 360 * num(resolve(b.speed, cx, id + '.spin'), 0) * cx.dt * cx.motion) % 360; rot += s.a; break;
      case 'pulse': {
        const on = b.when === undefined || truthy(resolve(b.when, cx, null));
        const per = Math.max(.05, num(resolve(b.period ?? 1.5, cx, null), 1.5));
        if (s.ph == null) s.ph = b.phase || 0;
        if (on) s.ph = (s.ph + cx.dt * cx.motion / per) % 1; else s.ph = b.phase || 0;
        let k = b.mode === 'ring' ? s.ph : .5 - .5 * Math.cos(TAU * s.ph);
        if (!on) { k = 0; if (b.mode === 'ring') op = 0; }
        if (b.scale) sc *= lerp(b.scale[0], b.scale[1], k);
        if (b.opacity) op *= lerp(b.opacity[0], b.opacity[1], k);
        break;
      }
      default: cx.skipped.add('behave:' + b.type);
    }
  }
  if (n.tap) sc *= tweenTo(cx, id + '.press', cx.tile.pressed === id ? (n.press ?? .94) : 1, 90);
  if (op <= 0.001) return;
  const pa = cx.alpha, pf = cx.fogK, pfog = cx.fog;
  cx.alpha *= op; if (z != null) cx.fogK = Math.max(pf, z * .75); if (n.fog) cx.fog = n.fog;
  ctx.save();
  ctx.translate(x, y);
  if (school) drawSchool(n, school[0], school[1], cx, sc);
  else {
    if (rot) ctx.rotate(rot * DEG);
    if (sc !== 1 || flip !== 1) ctx.scale(sc * flip, sc);
    if (n.tap || n.drag) { const a = (n.tap || n.drag).area || [-20, -20, 40, 40], p = rectPath(a[0], a[1], a[2], a[3], 0); if (n.tap) addHit(p, { tap: n.tap }, cx); if (n.drag) addHit(p, { drag: n.drag }, cx); }
    if (n.clip) { cx.id = id + '.clip'; ctx.clip(shapePath(n.clip, cx)); cx.id = id; }
    if (emit) drawEmit(n, emit[0], emit[1], cx); else drawChildren(n.children, cx);
  }
  ctx.restore();
  cx.alpha = pa; cx.fogK = pf; cx.fog = pfog;
}

function drawUse(n, cx) {
  const sym = cx.scene.symbols && cx.scene.symbols[n.symbol];
  if (!sym) { cx.skipped.add('symbol:' + n.symbol); return; }
  const params = {}; for (const k in (n.params || {})) params[k] = resolve(n.params[k], cx, null);
  const ctx = cx.ctx, prev = cx.params;
  ctx.save(); ctx.translate(P(n, 'x', cx, 0), P(n, 'y', cx, 0)); const sc = P(n, 'scale', cx, 1); if (sc !== 1) ctx.scale(sc, sc);
  cx.params = params; drawChildren(sym.nodes, cx); cx.params = prev;
  ctx.restore();
}

function drawNode(n, cx) {
  if (!n || typeof n !== 'object') return;
  if (n.show !== undefined && !truthy(resolve(n.show, cx, null))) return;
  switch (n.kind) {
    case 'group': cx.drawn++; return drawGroup(n, cx);
    case 'use': cx.drawn++; return drawUse(n, cx);
    case 'text': cx.drawn++; return drawText(n, cx);
    case 'icon': cx.drawn++; return drawIcon(n, cx);
    case 'image': cx.drawn++; return drawImage(n, cx);
    case 'rect': case 'ellipse': case 'path': cx.drawn++; return paint(n, shapePath(n, cx), cx);
    default: cx.skipped.add(String(n.kind)); // a newer kind: skip the node, keep the tile
  }
}
function drawChildren(list, cx) { if (!list) return; const id = cx.id; list.forEach((c, i) => { cx.id = id + '/' + i; drawNode(c, cx); }); cx.id = id; }

// How a screen reader says a drag's value: its format, else as many decimals as the step has.
function valueText(d, v, cx) {
  if (d.value) return fmt(tr(d.value, cx), v, cx.lang);
  let prec = 2;
  if (d.step) { const s = d.step.toFixed(4); prec = 0; while (prec < 4 && s.slice(s.length - 4 + prec) !== '0'.repeat(4 - prec)) prec++; }
  return fmt(prec ? '%.' + prec + 'f' : '%d', v, cx.lang);
}

// The value a drag gives at a point, in the region's own coordinates.
function dragValue(h, px, py) {
  const d = h.drag, p = h.m.inverse().transformPoint(new DOMPoint(px, py));
  let k;
  if (d.axis === 'angle') {
    const [ox, oy] = d.center || [0, 0], [a0, a1] = d.angles || [-135, 135];
    const a = Math.atan2(p.x - ox, -(p.y - oy)) / DEG;
    k = (clamp(a, a0, a1) - a0) / (a1 - a0);
  } else {
    const [t0, t1] = d.track, c = d.axis === 'x' ? p.x : p.y;
    k = clamp((c - t0) / (t1 - t0), 0, 1);
  }
  const [r0, r1] = d.range, st = d.step || 0;
  let v = lerp(r0, r1, k); if (st) v = Number((v / st).toFixed(0)) * st; // half away from zero
  return clamp(+v.toFixed(4), Math.min(r0, r1), Math.max(r0, r1));
}

class Tile {
  constructor(canvas, ex, sr) {
    this.canvas = canvas; this.ex = ex; this.scene = ex.scene; this.seed = ex.id; this.sr = sr;
    this.ctx = canvas.getContext('2d'); this.st = new Map(); this.hits = []; this.pressed = null; this.down = null; this.dragging = null;
    this.local = {}; this.visible = true; this.last = null; this.drawn = 0; this.skipped = new Set(); this.focusId = null; this.sig = '';
    canvas.style.aspectRatio = `${this.scene.w} / ${this.scene.h}`;
    canvas.addEventListener('pointerdown', e => {
      const h = this.hit(e); if (!h) return;
      canvas.setPointerCapture(e.pointerId);
      if (h.drag) { this.dragging = h; this.dragTo(e); } else { this.down = h; this.pressed = h.id; }
    });
    canvas.addEventListener('pointermove', e => {
      if (this.dragging) { this.dragTo(e); return; }
      if (e.pointerType === 'mouse') canvas.classList.toggle('can-tap', !!this.hit(e));
    });
    canvas.addEventListener('pointerup', e => {
      if (this.dragging) { const h = this.dragging; this.dragging = null; this.ex.fire(h, this.local[h.varName]); delete this.local[h.varName]; return; }
      const h = this.hit(e); if (h && this.down && h.id === this.down.id) this.ex.fire(h); this.down = null; this.pressed = null;
    });
    canvas.addEventListener('pointercancel', () => { if (this.dragging) delete this.local[this.dragging.varName]; this.dragging = null; this.down = null; this.pressed = null; });
  }
  point(e) { const r = this.canvas.getBoundingClientRect(), k = this.canvas.width / r.width; return [(e.clientX - r.left) * k, (e.clientY - r.top) * k]; }
  hit(e) {
    const [px, py] = this.point(e), ctx = this.ctx;
    let found = null;
    ctx.save();
    for (let i = this.hits.length - 1; i >= 0; i--) { const h = this.hits[i]; ctx.setTransform(h.m); if (ctx.isPointInPath(h.path, px, py)) { found = h; break; } }
    ctx.restore();
    return found;
  }
  // While dragging, the client shows its own value at once; vclu gets the action on release.
  dragTo(e) { const [px, py] = this.point(e); this.local[this.dragging.varName] = dragValue(this.dragging, px, py); }
  frame(now) {
    const dt = this.last == null ? 0 : Math.min(.05, (now - this.last) / 1000); this.last = now;
    const cw = this.canvas.clientWidth;
    if (cw && cw !== this.cw) { this.cw = cw; const dpr = Math.min(2, window.devicePixelRatio || 1); this.canvas.width = Math.round(cw * dpr); this.canvas.height = Math.round(cw * this.scene.h / this.scene.w * dpr); }
    const ctx = this.ctx, k = this.canvas.width / this.scene.w;
    const cx = { ctx, scene: this.scene, values: { ...this.ex.values(this.ex.sim), ...this.local }, dt, motion: MOTION, theme: THEMES[THEME], lang: LANG,
      params: null, id: 'n', alpha: 1, fogK: 0, fog: null, hits: [], drawn: 0, skipped: new Set(), tile: this };
    ctx.setTransform(k, 0, 0, k, 0, 0); ctx.globalAlpha = 1;
    ctx.clearRect(0, 0, this.scene.w, this.scene.h);
    ctx.fillStyle = tok(this.scene.bg || '$surface', cx); ctx.fillRect(0, 0, this.scene.w, this.scene.h);
    drawChildren(this.scene.nodes, cx);
    this.hits = cx.hits; this.drawn = cx.drawn; this.skipped = cx.skipped;
    const f = this.focusId && this.hits.find(h => h.id === this.focusId);
    if (f) {
      const dpr = this.cw ? this.canvas.width / this.cw : 1;
      ctx.setTransform(f.m); ctx.globalAlpha = 1; ctx.strokeStyle = THEMES[THEME].accent; ctx.setLineDash([]);
      ctx.lineWidth = 2.5 * dpr / Math.hypot(f.m.a, f.m.b); ctx.stroke(f.path);
    }
  }
  // One focusable element per labelled region, as a client hands them to TalkBack or VoiceOver.
  a11y() {
    const hs = this.hits.filter(h => h.label), sig = hs.map(h => h.id).join('|');
    if (sig !== this.sig) {
      this.sig = sig; this.sr.innerHTML = '';
      for (const h of hs) {
        const el = document.createElement(h.drag ? 'div' : 'button');
        el.dataset.id = h.id;
        if (h.drag) { el.setAttribute('role', 'slider'); el.tabIndex = 0; el.setAttribute('aria-valuemin', Math.min(...h.drag.range)); el.setAttribute('aria-valuemax', Math.max(...h.drag.range)); }
        else el.type = 'button';
        el.addEventListener('focus', () => { this.focusId = h.id; });
        el.addEventListener('blur', () => { if (this.focusId === h.id) this.focusId = null; });
        el.addEventListener('click', () => { const c = this.hits.find(x => x.id === h.id); if (c && c.tap) this.ex.fire(c); });
        el.addEventListener('keydown', e => {
          const c = this.hits.find(x => x.id === h.id); if (!c || !c.drag) return;
          const st = c.drag.step || 1, [r0, r1] = c.drag.range, lo = Math.min(r0, r1), hi = Math.max(r0, r1);
          const d = { ArrowUp: st, ArrowRight: st, ArrowDown: -st, ArrowLeft: -st, PageUp: st * 5, PageDown: -st * 5 }[e.key];
          let v = num(c.value, lo);
          if (d) v = clamp(+(v + d).toFixed(4), lo, hi); else if (e.key === 'Home') v = lo; else if (e.key === 'End') v = hi; else return;
          e.preventDefault(); this.ex.fire(c, v);
        });
        this.sr.appendChild(el);
      }
    }
    for (const el of this.sr.children) {
      const h = hs.find(x => x.id === el.dataset.id); if (!h) continue;
      if (h.drag) { el.setAttribute('aria-valuenow', h.value); el.setAttribute('aria-valuetext', h.valueText); el.setAttribute('aria-label', h.label); }
      else {
        if (el.textContent !== h.label) el.textContent = h.label;
        if (h.state === undefined) el.removeAttribute('aria-pressed'); else el.setAttribute('aria-pressed', String(h.state));
      }
    }
  }
}

