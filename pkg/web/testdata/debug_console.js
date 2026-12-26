// Runs debug.js's level filter and "Show debug" state in node and prints them, as JSON.
// Usage: node debug_console.js <debug.js> <state.json>
'use strict';
const fs = require('fs');
const vm = require('vm');

const esc = (s) => String(s === null || s === undefined ? '' : s)
    .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
const ctx = {
    console: console, JSON: JSON, Math: Math,
    VCLU: { esc: esc },
    setInterval: () => 1, clearInterval() {},
    document: { addEventListener() {}, getElementById: () => null, querySelectorAll: () => [] }
};
ctx.window = ctx;
vm.createContext(ctx);
vm.runInContext(fs.readFileSync(process.argv[2], 'utf8') + '\nthis.DebugConsole = DebugConsole;', ctx);
const DC = ctx.DebugConsole;

const out = {};
for (const min of ['', 'debug', 'info', 'warning', 'error']) {
    out['visible_' + min] = ['debug', 'info', 'warning', 'error', 'other']
        .filter((l) => DC.levelVisible(l, min)).join(',');
}
out.levels = [
    { level: 'error', tag_level: 'debug' },
    { level: 'info', tag_level: 'warning' },
    { level: 'error' },
    {}
].map(DC.entryLevel).join(',');
out.left = [0, 59, 900].map(DC.formatLeft).join(',');

function button() {
    const classes = new Set(['btn-outline-secondary']);
    return {
        dataset: { on: 'Show debug', off: 'Hide debug', always: 'always' },
        innerHTML: '', disabled: false, title: '',
        classList: { toggle(c, on) { if (on) classes.add(c); else classes.delete(c); } },
        cls: () => [...classes].join(' ')
    };
}
function render(state) {
    const dc = new DC();
    const btn = button();
    const left = { textContent: '' };
    dc.elements = { debugBtn: btn, debugLeft: left };
    dc.showDebug(state);
    return btn.innerHTML.replace(/<[^>]*>\s*/g, '') + '|' + left.textContent + '|' + btn.cls();
}
out.button = render(JSON.parse(fs.readFileSync(process.argv[3], 'utf8')));
out.off = render({ on: false });
process.stdout.write(JSON.stringify(out));
