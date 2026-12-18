// Runs access.js's cell rules in node and prints what they decide, as JSON.
// Usage: node access_table.js <access.js>
'use strict';
const fs = require('fs');
const vm = require('vm');

const esc = (s) => String(s === null || s === undefined ? '' : s)
    .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');
const ctx = {
    console: console,
    JSON: JSON,
    VCLU: { esc: esc, escWrap: esc, showToast() {} },
    document: { addEventListener() {}, querySelectorAll: () => [], querySelector: () => null }
};
ctx.window = ctx;
vm.createContext(ctx);
vm.runInContext(fs.readFileSync(process.argv[2], 'utf8') + '\nthis.AccessControl = AccessControl;', ctx);
const AC = ctx.AccessControl;

const cols = {
    mqtt: { key: 'mqtt', label: 'MQTT', lua: false },
    homekit: { key: 'homekit', lua: false },
    cloud: { key: 'cloud', lua: true },
    automations: { key: 'automations', lua: true }
};
const objs = {
    plain: { path: 'CLU212345678.DOU0001', name: '<b>x</b>', access: { mqtt: 'full', homekit: 'hidden', cloud: 'readonly', automations: 'hidden' } },
    cloudLua: { path: 'CLU212345678.DOU0002', access: { mqtt: 'hidden', homekit: 'hidden', cloud: 'hidden', automations: 'hidden' }, cloudLua: { access: 'confirm', roles: ['biuro'] } },
    cloudLuaKept: { path: 'CLU212345678.DOU0003', access: { mqtt: 'hidden', homekit: 'hidden', cloud: 'full', automations: 'hidden' }, cloudLua: false },
    autoLua: { path: 'CLU212345678.DOU0004', access: { mqtt: 'hidden', homekit: 'hidden', cloud: 'hidden', automations: 'readonly' }, automationsLua: 'full' },
    hidden: { path: 'CLU212345678.DOU0005', access: { mqtt: 'hidden', homekit: 'hidden', cloud: 'hidden', automations: 'hidden' } }
};

function cellHTML(mode, obj, col) {
    const ac = Object.create(AC.prototype);
    ac.cell = mode;
    ac.texts = {};
    return ac._cellHTML(obj, col);
}

const out = { state: {}, visible: {}, bulk: {}, html: {} };
for (const [name, obj] of Object.entries(objs)) {
    out.state[name] = {};
    for (const [key, col] of Object.entries(cols)) {
        const st = AC.cellState(obj, col);
        out.state[name][key] = { level: st.level, kept: st.kept, lua: st.lua !== null, settable: st.settable.slice() };
    }
    out.visible[name] = {
        homekitVisible: AC.matchesVisibility(obj, [cols.homekit], 'visible'),
        allVisible: AC.matchesVisibility(obj, Object.values(cols), 'visible'),
        allHidden: AC.matchesVisibility(obj, Object.values(cols), 'hidden'),
        all: AC.matchesVisibility(obj, Object.values(cols), 'all')
    };
}
const all = Object.values(objs);
for (const level of ['full', 'readonly', 'hidden']) {
    for (const key of ['mqtt', 'cloud', 'automations']) {
        const plan = AC.bulkPlan(all, cols[key], level);
        out.bulk[key + ':' + level] = { paths: plan.paths.slice(), refused: plan.refused };
    }
}
for (const mode of ['badge', 'select']) {
    for (const [name, obj] of Object.entries(objs)) {
        for (const key of ['cloud', 'automations', 'mqtt']) {
            out.html[mode + ':' + name + ':' + key] = cellHTML(mode, obj, cols[key]);
        }
    }
}
// the head and a row: labelled checkboxes, bulk headers reachable by keyboard
const ac = Object.create(AC.prototype);
ac.cell = 'badge';
ac.texts = { select_all: 'Select all shown', select_row: 'Select {name}' };
ac.columns = [cols.mqtt, cols.cloud];
ac.bots = [];
ac.elements = { head: { innerHTML: '' } };
ac._renderHead();
out.head = ac.elements.head.innerHTML;
out.row = ac._rowHTML(objs.plain, 'Lampa');
process.stdout.write(JSON.stringify(out));
