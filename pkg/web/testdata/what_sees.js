// Runs access.js's WhatSees rendering in node and prints what it draws, as JSON.
// Usage: node what_sees.js <access.js>
'use strict';
const fs = require('fs');
const vm = require('vm');

const esc = (s) => String(s === null || s === undefined ? '' : s)
    .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');
const ctx = {
    console: console,
    JSON: JSON,
    VCLU: { esc: esc, escWrap: esc, showToast() {} },
    document: { addEventListener() {}, querySelectorAll: () => [], querySelector: () => null, documentElement: { lang: 'en' } }
};
ctx.window = ctx;
vm.createContext(ctx);
vm.runInContext(fs.readFileSync(process.argv[2], 'utf8') + '\nthis.WhatSees = WhatSees;', ctx);

const ws = Object.create(ctx.WhatSees.prototype);
ws.page = ctx.AccessControl.prototype;
ws.t = (k) => k;
const fix = (hint, file, line) => ({ where: 'module', hint: { text: hint }, file: file, line: line });
const dash = (id, name, file) => ({ code: 'dashboard_roles', severity: 'info', text: 'only for roles', roles: ['tytus'],
    dashboard: { id: id, name: name, icon: 'grid' }, fix: fix('add the role', file, 3) });
const report = {
    dashboards: {
        seen: [{ id: 'a', name: 'A', icon: 'x position-fixed top-0' }],
        notSeen: [dash('s', 'Start', 'modules/d/s.lua'), dash('k', 'Kuchnia', 'modules/d/k.lua'),
            { code: 'dashboard_roles', severity: 'warning', text: 'only for roles', roles: ['biuro'], dashboard: { id: 'b', name: 'Biuro' }, fix: fix('add the role', 'modules/d/b.lua', 3) }]
    },
    actions: [{ plugin: '@vclu/zakupy', pluginName: 'Zakupy', name: 'add' }, { plugin: '@x/y', pluginName: 'Zakupy', name: 'open' },
        { plugin: '@z/c', pluginName: 'constructor', name: 'go' }],
    counts: { dashboards: 1, dashboardsNotSeen: 3, actions: 3 }
};
let cloud = '', err = '';
try { cloud = ws._renderCloud(report); } catch (e) { err = String(e); }
const one = ws._findings([dash('s', 'Start', 'modules/d/s.lua')]);
// the badges: levels, counts by severity, the PIN flag and the "+N" roles toggle
const levels = ['full', 'readonly', 'hidden'].map((l) => ws._level(l)).join('');
const counts = {
    info: ws._findingsSection('t', [dash('s', 'Start', 'modules/d/s.lua')], 1),
    warning: ws._findingsSection('t', [{ code: 'x', severity: 'warning', text: 'w' }], 1),
    blocking: ws._findingsSection('t', [{ code: 'x', severity: 'blocking', text: 'b' }], 1)
};
const pinned = ws._renderCloud({ dashboards: { seen: [{ id: 'p', name: 'P', pin: true }], notSeen: [] }, actions: [],
    counts: { dashboards: 1, dashboardsNotSeen: 0, actions: 0 } });
const roles = ws.page._roleBadges(['a', 'b', 'c', 'd']);
console.log(JSON.stringify({ cloud: cloud, err: err, one: one, levels: levels, counts: counts, pinned: pinned, roles: roles }));
