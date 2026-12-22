/**
 * AccessControl - one access table: objects × integration columns (+ MCP bots).
 * Used on /access (all columns, badges) and on the integration pages (one column, selects).
 * Options default to the root's data-* written by the access_table template:
 *   el            element or selector of the root ([data-access-table])
 *   integrations  column keys to show, e.g. ['homekit']; order and labels come from /api/access
 *   cell          'badge' (F/R/H badge with a menu) or 'select'
 *   filter        starting visibility filter: 'all', 'visible' or 'hidden'
 *   bots          show the MCP bots column
 *   onChange      fn({path, integration, access}) after a saved change (also the
 *                 'access-change' event on the root)
 * Everything is looked up inside the root, so two tables can share a page.
 */
function AccessControl(options) {
    options = options || {};
    var root = typeof options.el === 'string' ? document.querySelector(options.el) : options.el;
    var data = (root && root.dataset) || {};
    this.root = root;
    this.integrations = options.integrations || (data.integrations ? data.integrations.split(',') : []);
    this.cell = options.cell || data.cell || 'select';
    this.filter = options.filter || data.filter || 'all';
    this.showBots = options.bots !== undefined ? !!options.bots : data.bots === 'true';
    this.onChange = options.onChange || null;
    this.texts = {};
    this.objects = [];
    this.byPath = {};
    this.columns = [];
    this.bots = [];
    this.elements = {};
    this.bulkInProgress = false;
}

// Levels in menu order, with their badge letter and colour.
var ACCESS_LEVELS = ['full', 'readonly', 'hidden'];
var ACCESS_BADGE = {
    full: { letter: 'F', cls: 'lvl lvl-f' },
    readonly: { letter: 'R', cls: 'lvl lvl-r' },
    hidden: { letter: 'H', cls: 'lvl lvl-h' }
};

/**
 * What Lua says about obj for col (obj.<key>Lua), or null when the page decides.
 * cloudLua is false or {access, roles}; automationsLua is a level.
 */
AccessControl.luaValue = function(obj, col) {
    if (!col.lua) return null;
    var v = obj[col.key + 'Lua'];
    if (v === undefined || v === null || v === '') return null;
    return v;
};

/**
 * The cell of obj in col: the level that counts (Lua's when Lua decides), the level the page
 * keeps, and which levels the page may still set (none, or only Hidden for a Lua-decided one).
 */
AccessControl.cellState = function(obj, col) {
    var kept = (obj.access && obj.access[col.key]) || 'hidden';
    var lua = AccessControl.luaValue(obj, col);
    if (lua === null) {
        return { level: kept, kept: kept, lua: null, settable: ACCESS_LEVELS.slice() };
    }
    var level;
    if (lua === false || lua === 'hidden') {
        level = 'hidden';
    } else if (typeof lua === 'object') {
        level = lua.access === 'readonly' ? 'readonly' : 'full';
    } else {
        level = lua === 'readonly' ? 'readonly' : 'full';
    }
    // A kept level takes over once Lua stops naming the device: the page may only hide it
    return { level: level, kept: kept, lua: lua, settable: kept === 'hidden' ? [] : ['hidden'] };
};

/**
 * Whether obj passes the visibility filter over cols: 'visible' when any column lets it be seen,
 * 'hidden' when none does.
 */
AccessControl.matchesVisibility = function(obj, cols, filter) {
    if (filter !== 'visible' && filter !== 'hidden') return true;
    var seen = cols.some(function(col) { return AccessControl.cellState(obj, col).level !== 'hidden'; });
    return filter === 'visible' ? seen : !seen;
};

/**
 * Bulk set of col to access for objs: the paths to send and how many cannot change (Lua decides
 * and access is not Hidden). Paths already at access are left out.
 */
AccessControl.bulkPlan = function(objs, col, access) {
    var plan = { paths: [], refused: 0 };
    objs.forEach(function(obj) {
        var st = AccessControl.cellState(obj, col);
        if (st.kept === access) return;
        if (st.settable.indexOf(access) === -1) {
            plan.refused++;
            return;
        }
        plan.paths.push(obj.path);
    });
    return plan;
};

AccessControl.prototype.init = function() {
    var self = this;
    var root = this.root;
    if (!root) return;
    root._accessControl = this;

    var q = function(name) { return root.querySelector('[data-ac="' + name + '"]'); };
    this.elements = {
        loading: q('loading'),
        empty: q('empty'),
        table: q('table'),
        head: q('head'),
        tbody: q('body'),
        count: q('count'),
        search: q('search'),
        type: q('type'),
        visibility: q('visibility'),
        refresh: q('refresh'),
        bulk: q('bulk'),
        bulkMenu: q('bulk-menu'),
        bulkButton: q('bulk-button'),
        clear: q('clear'),
        progress: q('progress'),
        progressText: q('progress-text'),
        selected: q('selected'),
        botsNote: q('bots-note')
    };
    var texts = q('texts');
    try { this.texts = texts ? JSON.parse(texts.textContent) : {}; } catch (e) { this.texts = {}; }
    this._emptyHTML = this.elements.empty ? this.elements.empty.innerHTML : '';

    var el = this.elements;
    if (el.visibility) el.visibility.value = this.filter;
    if (el.search) el.search.addEventListener('input', function() { self.applyFilters(); });
    if (el.type) el.type.addEventListener('change', function() { self.applyFilters(); });
    if (el.visibility) el.visibility.addEventListener('change', function() { self.applyFilters(); });
    if (el.refresh) el.refresh.addEventListener('click', function() { self.loadObjects(); });
    if (el.clear) el.clear.addEventListener('click', function() { self.clearSelection(); });

    if (el.tbody) {
        el.tbody.addEventListener('change', function(e) {
            var t = e.target;
            if (t.classList.contains('row-checkbox')) {
                self._updateSelectionUI();
            } else if (t.classList.contains('access-select')) {
                self.setAccess(t.dataset.path, t.dataset.integration, t.value, t);
            }
        });
        el.tbody.addEventListener('click', function(e) { self._onBodyClick(e); });
    }
    if (el.head) {
        el.head.addEventListener('change', function(e) {
            if (e.target.dataset.ac === 'select-all') self.toggleSelectAll(e.target.checked);
        });
        el.head.addEventListener('click', function(e) { self._onHeadClick(e); });
        el.head.addEventListener('keydown', function(e) {
            if (e.key !== 'Enter' && e.key !== ' ') return;
            if (!e.target.closest || !e.target.closest('th.access-col')) return;
            e.preventDefault();
            self._onHeadClick(e);
        });
    }

    this.loadObjects();
};

// Text from the access section of the locales, {name} filled from vars.
AccessControl.prototype.t = function(key, vars) {
    var s = this.texts[key];
    if (s === undefined) s = key;
    Object.keys(vars || {}).forEach(function(k) { s = s.split('{' + k + '}').join(String(vars[k])); });
    return s;
};

AccessControl.prototype._levelLabel = function(level) {
    return this.t('level_' + level);
};

AccessControl.prototype._column = function(key) {
    for (var i = 0; i < this.columns.length; i++) {
        if (this.columns[i].key === key) return this.columns[i];
    }
    return null;
};

AccessControl.prototype.loadObjects = function() {
    var self = this;
    this._showLoading();
    VCLU.fetchJSON('/api/access')
        .then(function(data) {
            var wanted = self.integrations;
            self.columns = (data.columns || []).filter(function(col) { return wanted.indexOf(col.key) !== -1; });
            self.bots = self.showBots ? (data.bots || []) : [];
            self.objects = data.objects || [];
            self.byPath = {};
            self.objects.forEach(function(obj) { self.byPath[obj.path] = obj; });
            self._render();
        })
        .catch(function(err) {
            self._showError(self.t('load_error') + ': ' + err.message);
        });
};

AccessControl.prototype._render = function() {
    var self = this;
    var el = this.elements;
    this._closePopover();
    el.loading.style.display = 'none';

    if (this.objects.length === 0) {
        this._showEmpty();
        return;
    }
    el.empty.style.display = 'none';
    el.table.style.display = 'block';
    if (el.botsNote) el.botsNote.style.display = this.bots.length > 0 ? 'block' : 'none';

    this._renderHead();
    this._renderBulkMenu();
    el.tbody.innerHTML = '';
    this.objects.forEach(function(obj) {
        el.tbody.appendChild(self._createRow(obj));
    });
    this._populateTypeFilter();
    this.applyFilters();
};

AccessControl.prototype._renderHead = function() {
    var self = this;
    var html = '<th style="width: 30px;"><input type="checkbox" class="form-check-input" data-ac="select-all" aria-label="' +
        VCLU.esc(this.t('select_all')) + '"></th>' +
        '<th>' + VCLU.esc(this.t('name')) + '</th><th>' + VCLU.esc(this.t('type')) + '</th>';
    this.columns.forEach(function(col) {
        var hint = col.hint ? ' <i class="bi bi-info-circle text-muted"></i>' : '';
        var bulk = self.cell === 'badge' ? ' role="button" tabindex="0"' : '';
        html += '<th class="text-center text-nowrap access-col" data-integration="' + VCLU.esc(col.key) + '"' + bulk +
            (col.hint ? ' title="' + VCLU.esc(col.hint) + '"' : '') + '>' +
            '<i class="bi ' + VCLU.esc(col.icon) + '"></i> ' + VCLU.esc(col.label) + hint + '</th>';
    });
    if (this.bots.length > 0) {
        html += '<th class="text-center"><i class="bi bi-robot"></i> ' + VCLU.esc(this.t('bots')) + '</th>';
    }
    this.elements.head.innerHTML = html;
};

// The "Set all" menu: one section per column, then per bot.
AccessControl.prototype._renderBulkMenu = function() {
    var self = this;
    var menu = this.elements.bulkMenu;
    if (!menu) return;
    menu.innerHTML = '';
    var sections = this.columns.map(function(col) {
        return { icon: col.icon, label: col.label, set: function(level) { self.bulkSetAccess(col.key, level); } };
    }).concat(this.bots.map(function(bot) {
        return { icon: 'bi-robot', label: bot.name, set: function(level) { self.bulkSetBotAccess(bot.id, level); } };
    }));
    sections.forEach(function(sec, i) {
        if (i > 0) menu.appendChild(self._li('<hr class="dropdown-divider">'));
        menu.appendChild(self._li('<h6 class="dropdown-header"><i class="bi ' + VCLU.esc(sec.icon) + '"></i> ' + VCLU.esc(sec.label) + '</h6>'));
        ACCESS_LEVELS.forEach(function(level) {
            var li = self._li('<a class="dropdown-item" href="#">' + self._badge(level) + ' ' + VCLU.esc(self._levelLabel(level)) + '</a>');
            li.firstChild.addEventListener('click', function(e) {
                e.preventDefault();
                sec.set(level);
            });
            menu.appendChild(li);
        });
    });
};

AccessControl.prototype._li = function(html) {
    var li = document.createElement('li');
    li.innerHTML = html;
    return li;
};

AccessControl.prototype._badge = function(level) {
    var b = ACCESS_BADGE[level] || ACCESS_BADGE.hidden;
    return '<span class="' + b.cls + '">' + b.letter + '</span>';
};

AccessControl.prototype._populateTypeFilter = function() {
    var sel = this.elements.type;
    if (!sel) return;
    var types = {};
    this.objects.forEach(function(obj) {
        if (obj.type) types[obj.type] = (types[obj.type] || 0) + 1;
    });
    var current = sel.value;
    sel.innerHTML = '<option value="">' + VCLU.esc(this.t('all_types')) + '</option>';
    Object.keys(types).sort().forEach(function(type) {
        var option = document.createElement('option');
        option.value = type;
        option.textContent = type + ' (' + types[type] + ')';
        if (type === current) option.selected = true;
        sel.appendChild(option);
    });
};

AccessControl.prototype._createRow = function(obj) {
    var row = document.createElement('tr');
    var displayName = obj.name || obj.path.split('.').pop();
    row.dataset.path = obj.path;
    row.dataset.type = obj.type || '';
    row.dataset.name = displayName.toLowerCase();
    row.innerHTML = this._rowHTML(obj, displayName);
    return row;
};

AccessControl.prototype._rowHTML = function(obj, displayName) {
    var self = this;
    var html =
        '<td><input type="checkbox" class="form-check-input row-checkbox" aria-label="' +
            VCLU.esc(this.t('select_row', { name: displayName })) + '"></td>' +
        '<td class="access-name"><i class="bi ' + this._getTypeIcon(obj.type) + '"></i>&nbsp;' + VCLU.escWrap(displayName) +
            '<br><code class="small text-muted">' + VCLU.escWrap(obj.path) + '</code></td>' +
        '<td><small>' + VCLU.esc(obj.type) + '</small></td>';
    this.columns.forEach(function(col) {
        html += '<td class="text-center" data-integration="' + VCLU.esc(col.key) + '">' + self._cellHTML(obj, col) + '</td>';
    });
    if (this.bots.length > 0) {
        html += '<td class="text-center">' + this._createBotSummary(obj.path) + '</td>';
    }
    return html;
};

// Redraws obj's cells after a change, keeping the row and its checkbox.
AccessControl.prototype._refreshRow = function(path) {
    var self = this;
    var obj = this.byPath[path];
    var row = this._rowByPath(path);
    if (!obj || !row) return;
    this.columns.forEach(function(col) {
        var td = row.querySelector('td[data-integration="' + col.key + '"]');
        if (td) td.innerHTML = self._cellHTML(obj, col);
    });
};

AccessControl.prototype._rowByPath = function(path) {
    var rows = this.elements.tbody.querySelectorAll('tr');
    for (var i = 0; i < rows.length; i++) {
        if (rows[i].dataset.path === path) return rows[i];
    }
    return null;
};

/**
 * One cell: the page's own level (a select or a badge with a menu), or, when Lua decides, a LUA
 * badge with what Lua says in its tooltip and, if the page still keeps a level, a control that can
 * only hide it.
 */
AccessControl.prototype._cellHTML = function(obj, col) {
    var st = AccessControl.cellState(obj, col);
    if (st.lua === null) {
        return this._levelControl(obj.path, col, st.kept, st.settable);
    }
    var kept = st.kept === 'hidden' ? '' :
        '<div class="small text-warning mt-1" title="' + VCLU.esc(this.t(col.key + '_page_kept')) + '">' +
        '<i class="bi bi-exclamation-triangle"></i> ' + this._levelControl(obj.path, col, st.kept, [st.kept].concat(st.settable)) + '</div>';
    if (st.lua === false || st.lua === 'hidden') {
        return luaBadge(this.t(col.key + '_lua_off'), 'text-bg-secondary') + kept;
    }
    if (col.key === 'cloud') {
        var roles = st.lua.roles || [];
        var who = roles.length ? roles.join(', ') : this.t('cloud_everyone');
        var mode = { pin: 'PIN', confirm: this.t('cloud_confirm'), readonly: this.t('cloud_readonly') }[st.lua.access];
        return '<span class="d-inline-flex flex-wrap justify-content-center gap-1" style="max-width: 16rem">' +
            luaBadge(this.t('cloud_lua') + '\n' + who + (mode ? ' (' + mode + ')' : ''), 'text-bg-warning') +
            this._roleBadges(roles) + '</span>' + kept;
    }
    var how = st.level === 'readonly' ? this.t(col.key + '_readonly') : this._levelLabel(st.level);
    return luaBadge(this.t(col.key + '_lua') + '\n' + how, 'text-bg-warning') + kept;
};

/**
 * The page's control of one level: a select, or a badge that opens a menu. options are the levels
 * it offers, current first when it is not one of them.
 */
AccessControl.prototype._levelControl = function(path, col, current, options) {
    var self = this;
    var label = col.label || col.key;
    var attrs = ' data-path="' + VCLU.esc(path) + '" data-integration="' + VCLU.esc(col.key) + '"' +
        ' data-level="' + VCLU.esc(current) + '" data-options="' + VCLU.esc(options.join(',')) + '"';
    if (this.cell === 'badge') {
        var b = ACCESS_BADGE[current] || ACCESS_BADGE.hidden;
        return '<button type="button" class="' + b.cls + ' access-badge"' + attrs + ' aria-haspopup="true"' +
            ' aria-label="' + VCLU.esc(label + ': ' + this._levelLabel(current)) + '" title="' + VCLU.esc(this._levelLabel(current)) + '">' +
            b.letter + '</button>';
    }
    var html = '<select class="form-select form-select-sm access-select" style="width: auto; margin: 0 auto;"' + attrs +
        ' aria-label="' + VCLU.esc(label) + '">';
    options.forEach(function(opt) {
        html += '<option value="' + opt + '"' + (opt === current ? ' selected' : '') + '>' + VCLU.esc(self._levelLabel(opt)) + '</option>';
    });
    return html + '</select>';
};

// One LUA badge; what Lua says is in its tooltip. Not a control.
// cls 'text-bg-secondary' is Lua turning access off: grey like H
function luaBadge(title, cls) {
    return '<span class="lvl ' + (cls === 'text-bg-secondary' ? 'lvl-h' : 'lvl-lua') + '" style="cursor: help" title="' + VCLU.esc(title) + '">LUA</span>';
}

// How many roles the cloud cell shows before folding the rest into "+N".
var CLOUD_ROLES_SHOWN = 2;

// Role badges for the cloud cell: the first CLOUD_ROLES_SHOWN, the rest behind a "+N" toggle.
AccessControl.prototype._roleBadges = function(roles) {
    var tag = function(extra) {
        return function(r) { return '<span class="lvl lvl-role' + extra + '">' + VCLU.esc(r) + '</span>'; };
    };
    var html = roles.slice(0, CLOUD_ROLES_SHOWN).map(tag('')).join('');
    var rest = roles.slice(CLOUD_ROLES_SHOWN);
    if (rest.length) {
        html += rest.map(tag(' cloud-role-extra d-none')).join('') +
            '<button type="button" class="badge bg-transparent border text-body-secondary cloud-roles-toggle" data-more="+' + rest.length +
            '" aria-expanded="false" title="' + VCLU.esc(rest.join(', ')) + '">+' + rest.length + '</button>';
    }
    return '<span class="cloud-roles">' + html + '</span>';
};

// The "+N" toggle shows or folds the roles past the first ones, in the table and in the report.
function toggleRoleBadges(btn) {
    var open = btn.getAttribute('aria-expanded') !== 'true';
    btn.closest('.cloud-roles').querySelectorAll('.cloud-role-extra').forEach(function(el) { el.classList.toggle('d-none', !open); });
    btn.setAttribute('aria-expanded', open ? 'true' : 'false');
    btn.textContent = open ? '−' : btn.dataset.more;
}

AccessControl.prototype._onBodyClick = function(e) {
    var t = e.target.closest ? e.target.closest('button') : null;
    if (!t || !this.elements.tbody.contains(t)) return;
    var row = t.closest('tr');
    if (t.classList.contains('access-badge')) {
        e.stopPropagation();
        var self = this;
        var path = t.dataset.path, key = t.dataset.integration;
        this._openLevelMenu(t, null, t.dataset.options.split(','), function(level) {
            if (level !== t.dataset.level) self.setAccess(path, key, level, t);
        });
    } else if (t.classList.contains('cloud-roles-toggle')) {
        toggleRoleBadges(t);
    } else if (t.classList.contains('bot-popover-trigger')) {
        e.stopPropagation();
        this._showBotPopover(t, row.dataset.path);
    }
};

// A click on a column header with rows selected offers setting that column for them.
AccessControl.prototype._onHeadClick = function(e) {
    var th = e.target.closest ? e.target.closest('th.access-col') : null;
    if (!th || this.cell !== 'badge' || this._getSelectedRows().length === 0) return;
    e.stopPropagation();
    var self = this;
    var key = th.dataset.integration;
    this._openLevelMenu(th, this.t('set_selected', { n: this._getSelectedRows().length }), ACCESS_LEVELS, function(level) {
        self.bulkSetAccess(key, level);
    });
};

AccessControl.prototype._openLevelMenu = function(trigger, title, levels, pick) {
    var self = this;
    var content = document.createElement('div');
    content.className = 'list-group list-group-flush';
    if (title) {
        var h = document.createElement('div');
        h.className = 'small text-muted px-2 pb-1';
        h.textContent = title;
        content.appendChild(h);
    }
    levels.forEach(function(level) {
        var btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'list-group-item list-group-item-action py-1';
        btn.innerHTML = self._badge(level) + ' ' + VCLU.esc(self._levelLabel(level));
        btn.addEventListener('click', function() {
            self._closePopover();
            pick(level);
        });
        content.appendChild(btn);
    });
    this._openPopover(trigger, content, 160);
};

AccessControl.prototype.toggleSelectAll = function(checked) {
    this._visibleRows().forEach(function(row) {
        var cb = row.querySelector('.row-checkbox');
        if (cb) cb.checked = checked;
    });
    this._updateSelectionUI();
};

AccessControl.prototype.clearSelection = function() {
    this.elements.tbody.querySelectorAll('.row-checkbox').forEach(function(cb) { cb.checked = false; });
    this._updateSelectionUI();
};

AccessControl.prototype._visibleRows = function() {
    var out = [];
    this.elements.tbody.querySelectorAll('tr').forEach(function(row) {
        if (row.style.display !== 'none') out.push(row);
    });
    return out;
};

AccessControl.prototype._getSelectedRows = function() {
    var rows = [];
    // Rows hidden by a filter are left out: a change applies only to what the user sees
    this.elements.tbody.querySelectorAll('.row-checkbox:checked').forEach(function(cb) {
        var row = cb.closest('tr');
        if (row.style.display !== 'none') rows.push(row);
    });
    return rows;
};

AccessControl.prototype._updateSelectionUI = function() {
    var count = this._getSelectedRows().length;
    var el = this.elements;
    el.selected.textContent = count;
    el.bulk.style.display = 'flex';
    if (el.bulkButton) el.bulkButton.disabled = count === 0;

    var all = el.head ? el.head.querySelector('[data-ac="select-all"]') : null;
    if (!all) return;
    var visible = this._visibleRows();
    var checked = visible.filter(function(row) { return row.querySelector('.row-checkbox').checked; }).length;
    all.checked = visible.length > 0 && checked === visible.length;
    all.indeterminate = checked > 0 && checked < visible.length;
};

// Saved: the object's level, its cells, then onChange and the 'access-change' event.
AccessControl.prototype._saved = function(path, integration, access) {
    var obj = this.byPath[path];
    if (obj) {
        obj.access = obj.access || {};
        obj.access[integration] = access;
    }
    this._refreshRow(path);
    var detail = { path: path, integration: integration, access: access };
    if (this.onChange) this.onChange(detail);
    if (this.root && typeof CustomEvent === 'function') {
        this.root.dispatchEvent(new CustomEvent('access-change', { detail: detail, bubbles: true }));
    }
};

AccessControl.prototype._post = function(url, body) {
    return VCLU.fetchJSON(url, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body)
    });
};

AccessControl.prototype.setAccess = function(path, integration, access, control) {
    var self = this;
    if (control) control.disabled = true;
    this._post('/api/access', { path: path, integration: integration, access: access })
        .then(function(result) {
            if (result.error) {
                VCLU.showToast(self.t('error') + ': ' + result.error, 'danger');
                self.loadObjects();
            } else {
                self._saved(path, integration, access);
                self._flashSuccess(self._cellOf(path, integration));
            }
        })
        .catch(function(error) {
            VCLU.showToast(self.t('error') + ': ' + error.message, 'danger');
            self.loadObjects();
        })
        .finally(function() {
            if (control) control.disabled = false;
        });
};

AccessControl.prototype._cellOf = function(path, integration) {
    var row = this._rowByPath(path);
    return row ? row.querySelector('td[data-integration="' + integration + '"] .access-select, td[data-integration="' + integration + '"] .access-badge') : null;
};

AccessControl.prototype.bulkSetAccess = function(integration, access) {
    var self = this;
    var col = this._column(integration);
    if (this.bulkInProgress || !col) return;
    var objs = [];
    this._getSelectedRows().forEach(function(row) {
        if (self.byPath[row.dataset.path]) objs.push(self.byPath[row.dataset.path]);
    });
    var plan = AccessControl.bulkPlan(objs, col, access);
    var failed = plan.refused;
    this._runBulk(plan.paths, function(path) {
        return self._post('/api/access', { path: path, integration: integration, access: access })
            .then(function(result) {
                if (result.error) {
                    failed++;
                } else {
                    self._saved(path, integration, access);
                    self._flashSuccess(self._cellOf(path, integration));
                }
            })
            .catch(function() { failed++; });
    }, function() {
        // e.g. the cloud for devices Lua decides about: the page may only hide those
        if (failed > 0) VCLU.showToast(self.t('not_changed', { n: failed, total: objs.length }), 'warning');
        // Selection is kept, so another column can be set for the same rows
    });
};

AccessControl.prototype.bulkSetBotAccess = function(botId, access) {
    var self = this;
    if (this.bulkInProgress) return;
    var paths = this._getSelectedRows().map(function(row) { return row.dataset.path; });
    this._runBulk(paths, function(path) {
        return self._post('/api/access/bot', { botId: botId, path: path, access: access }).catch(function() {});
    }, function() {
        self.loadObjects();
    });
};

// Sends one request per path, one after another, with progress shown; then done().
AccessControl.prototype._runBulk = function(paths, send, done) {
    var self = this;
    var el = this.elements;
    if (paths.length === 0) {
        done();
        return;
    }
    this.bulkInProgress = true;
    this._closePopover();
    el.progress.style.display = 'inline';
    var completed = 0;
    var progress = function() { el.progressText.textContent = completed + '/' + paths.length; };

    function next(i) {
        if (i >= paths.length) {
            self.bulkInProgress = false;
            el.progress.style.display = 'none';
            done();
            return;
        }
        var row = self._rowByPath(paths[i]);
        if (row) row.style.backgroundColor = 'rgba(102, 126, 234, 0.2)';
        send(paths[i]).finally(function() {
            if (row) row.style.backgroundColor = '';
            completed++;
            progress();
            setTimeout(function() { next(i + 1); }, 50);
        });
    }
    progress();
    next(0);
};

// --- MCP bots ---

AccessControl.prototype._botCounts = function(botAccess) {
    var counts = { full: 0, readonly: 0, hidden: 0 };
    this.bots.forEach(function(bot) {
        var level = botAccess[bot.id] || 'full';
        counts[level] = (counts[level] || 0) + 1;
    });
    return counts;
};

AccessControl.prototype._botSummaryInner = function(botAccess) {
    var counts = this._botCounts(botAccess);
    var parts = [];
    ACCESS_LEVELS.forEach(function(level) {
        if (counts[level] > 0) parts.push('<span class="' + ACCESS_BADGE[level].cls + '">' + counts[level] + ACCESS_BADGE[level].letter + '</span>');
    });
    return parts.length > 0 ? parts.join(' ') : '<span class="lvl lvl-f">' + VCLU.esc(this.t('all_full')) + '</span>';
};

AccessControl.prototype._createBotSummary = function(path) {
    var obj = this.byPath[path] || {};
    return '<button type="button" class="btn btn-sm btn-outline-secondary bot-popover-trigger" ' +
        'data-path="' + VCLU.esc(path) + '" style="white-space: nowrap;">' + this._botSummaryInner(obj.botAccess || {}) + '</button>';
};

// Per-bot selects for one object.
AccessControl.prototype._showBotPopover = function(trigger, path) {
    var self = this;
    var obj = this.byPath[path];
    if (!obj) return;
    obj.botAccess = obj.botAccess || {};
    var content = document.createElement('div');
    content.className = 'bot-access-popover';
    content.style.cssText = 'min-width: 220px;';

    this.bots.forEach(function(bot) {
        var level = obj.botAccess[bot.id] || 'full';
        var row = document.createElement('div');
        row.className = 'd-flex justify-content-between align-items-center mb-2';
        var options = ACCESS_LEVELS.map(function(l) {
            return '<option value="' + l + '"' + (l === level ? ' selected' : '') + '>' + VCLU.esc(self._levelLabel(l)) + '</option>';
        }).join('');
        row.innerHTML = '<span class="small me-2"><i class="bi bi-robot"></i> ' + VCLU.esc(bot.name) + '</span>' +
            '<select class="form-select form-select-sm bot-access-select" style="width: auto;">' + options + '</select>';
        var select = row.querySelector('select');
        select.addEventListener('change', function() {
            self.setBotAccess(bot.id, path, select.value, select, trigger);
        });
        content.appendChild(row);
    });
    this._openPopover(trigger, content, 240);
};

AccessControl.prototype.setBotAccess = function(botId, path, access, select, trigger) {
    var self = this;
    select.disabled = true;
    this._post('/api/access/bot', { botId: botId, path: path, access: access })
        .then(function(result) {
            if (result.error) {
                VCLU.showToast(self.t('error') + ': ' + result.error, 'danger');
                self.loadObjects();
                return;
            }
            var obj = self.byPath[path];
            if (obj) obj.botAccess[botId] = access;
            if (trigger) trigger.innerHTML = self._botSummaryInner((obj && obj.botAccess) || {});
            self._flashSuccess(select);
        })
        .catch(function(error) {
            VCLU.showToast(self.t('error') + ': ' + error.message, 'danger');
            self.loadObjects();
        })
        .finally(function() {
            select.disabled = false;
        });
};

// --- Popover (outside the table, so .table-responsive does not clip it) ---

AccessControl.prototype._openPopover = function(trigger, content, minWidth) {
    var self = this;
    this._closePopover();
    var popover = document.createElement('div');
    popover.className = 'access-popover card shadow';
    popover.style.cssText = 'position: absolute; z-index: 1050; padding: 8px; min-width: ' + minWidth + 'px;';
    popover.appendChild(content);
    document.body.appendChild(popover);

    var rect = trigger.getBoundingClientRect();
    var left = rect.left + window.scrollX;
    if (left + popover.getBoundingClientRect().width > window.innerWidth) {
        left = rect.right + window.scrollX - popover.getBoundingClientRect().width;
    }
    popover.style.left = Math.max(0, left) + 'px';
    popover.style.top = (rect.bottom + window.scrollY + 4) + 'px';
    this._popover = popover;

    var close = function(e) {
        if (e.type === 'keydown' && e.key !== 'Escape') return;
        if (e.type === 'click' && (popover.contains(e.target) || trigger.contains(e.target))) return;
        self._closePopover();
    };
    setTimeout(function() {
        document.addEventListener('click', close);
        document.addEventListener('keydown', close);
    }, 0);
    this._popoverClose = close;
};

AccessControl.prototype._closePopover = function() {
    if (this._popover) {
        this._popover.remove();
        this._popover = null;
    }
    if (this._popoverClose) {
        document.removeEventListener('click', this._popoverClose);
        document.removeEventListener('keydown', this._popoverClose);
        this._popoverClose = null;
    }
};

// --- Filters and status ---

AccessControl.prototype.applyFilters = function() {
    var self = this;
    var el = this.elements;
    var search = el.search ? el.search.value.toLowerCase() : '';
    var type = el.type ? el.type.value : '';
    var visibility = el.visibility ? el.visibility.value : this.filter;

    el.tbody.querySelectorAll('tr').forEach(function(row) {
        var obj = self.byPath[row.dataset.path] || {};
        var show = (!search || row.dataset.name.indexOf(search) !== -1 || row.dataset.path.toLowerCase().indexOf(search) !== -1) &&
            (!type || row.dataset.type === type) &&
            AccessControl.matchesVisibility(obj, self.columns, visibility);
        row.style.display = show ? '' : 'none';
    });
    this._updateCount();
    this._updateSelectionUI();
};

AccessControl.prototype._getTypeIcon = function(type) {
    var icons = {
        'RemoteSwitch': 'bi-toggle-on',
        'DOUT': 'bi-toggle-on',
        'RemoteLight': 'bi-lightbulb',
        'DIMMER': 'bi-lightbulb',
        'RemoteCover': 'bi-border-width',
        'ROLLER': 'bi-border-width',
        'ROLLER_SH': 'bi-border-width',
        'RemoteSensor': 'bi-thermometer-half',
        'SENSOR': 'bi-thermometer-half',
        'RemoteValue': 'bi-123',
        'CLU': 'bi-cpu',
        // the types devices are exposed as ("What each person sees")
        'light': 'bi-lightbulb',
        'dimmer': 'bi-lightbulb',
        'switch': 'bi-toggle-on',
        'cover': 'bi-border-width',
        'temperature': 'bi-thermometer-half',
        'humidity': 'bi-thermometer-half',
        'illuminance': 'bi-thermometer-half',
        'sensor': 'bi-thermometer-half',
        'voltage': 'bi-lightning-charge',
        'number': 'bi-123'
    };
    return icons[type] || 'bi-device-hdd';
};

AccessControl.prototype._updateCount = function() {
    if (!this.elements.count) return;
    var total = this.objects.length;
    var shown = this._visibleRows().length;
    this.elements.count.textContent = shown === total ? this.t('count', { n: total }) : this.t('count_of', { shown: shown, n: total });
};

AccessControl.prototype._showLoading = function() {
    var el = this.elements;
    el.loading.style.display = 'block';
    el.empty.style.display = 'none';
    el.table.style.display = 'none';
    if (el.bulk) el.bulk.style.display = 'none';
};

AccessControl.prototype._showEmpty = function() {
    var el = this.elements;
    el.loading.style.display = 'none';
    el.empty.style.display = 'block';
    el.empty.className = 'alert alert-secondary';
    el.empty.innerHTML = this._emptyHTML;
    el.table.style.display = 'none';
    if (el.count) el.count.textContent = this.t('count', { n: 0 });
};

AccessControl.prototype._showError = function(message) {
    var el = this.elements;
    el.loading.style.display = 'none';
    el.empty.style.display = 'block';
    el.empty.className = 'alert alert-danger';
    el.empty.innerHTML = '<i class="bi bi-exclamation-triangle"></i> ' + VCLU.esc(message);
    el.table.style.display = 'none';
};

AccessControl.prototype._flashSuccess = function(element) {
    if (!element) return;
    element.style.outline = '2px solid #27C2A8';
    setTimeout(function() { element.style.outline = ''; }, 1000);
};

// --- What each person sees (#442) ---

// The channels' icons, as the Access page's columns; voice and the app go through the cloud.
var SEES_CHANNEL_ICONS = { app: 'bi-cloud', voice: 'bi-cloud', assistant: 'bi-robot', homekit: 'bi-apple',
    mqtt: 'bi-house-heart', automations: 'bi-lightning-charge' };
var SEES_CHANNELS = ['app', 'voice', 'assistant', 'homekit', 'mqtt'];
// Findings where Lua turns access off: their LUA badge is grey, as on the page
var SEES_LUA_OFF = { kept_home: true, automations_module: true };

// The data-* texts of an element, by key (the key itself when missing).
function dataText(el) {
    return function(key) { return (el && el.dataset[key]) || key; };
}

// The role last chosen, shared by /access and /cloud; storage may be blocked
var SEES_ROLE_KEY = 'vclu.seesRole';
// a stored role is used only when it is one the server can take (a tampered one would stick)
function seesRoleGet() {
    try {
        var r = localStorage.getItem(SEES_ROLE_KEY);
        return r && /^[a-z0-9][a-z0-9_-]{0,31}$/.test(r) ? r : 'everyone';
    } catch (e) { return 'everyone'; }
}
function seesRoleSet(r) { try { localStorage.setItem(SEES_ROLE_KEY, r); } catch (e) { /* not kept */ } }

/**
 * "What a role sees": the report for a role, drawn with the access page's own symbols. data-parts
 * picks its parts: "devices" (/access) or "cloud" (dashboards and app actions, /cloud)
 * @param {HTMLElement} root - the card ([data-what-sees])
 */
function WhatSees(root) {
    this.root = root;
    this.parts = root.dataset.parts || 'devices';
    this.page = AccessControl.prototype; // role badges and type icons
    var q = function(name) { return root.querySelector('[data-sees="' + name + '"]'); };
    this.t = dataText(q('texts'));
    this.select = q('role');
    this.out = q('output');
    this.refresh = q('refresh');
    this.loaded = false;
}

WhatSees.prototype.init = function() {
    var self = this;
    if (!this.select || !this.out) return;
    // the roles come with the first report: ask for the remembered one, pick it when they are in
    this.wanted = seesRoleGet();
    this.select.addEventListener('change', function() { self.wanted = self.select.value; seesRoleSet(self.select.value); self.load(); });
    if (this.refresh) this.refresh.addEventListener('click', function() { self.load(); });
    // asked once the card is shown, and again after a level changed on the page
    var maybe = function() { if (!self.loaded && self.root.offsetParent !== null) self.load(); };
    document.addEventListener('shown.bs.tab', maybe);
    document.addEventListener('access-change', function() { self.loaded = false; });
    maybe();
};

WhatSees.prototype.load = function() {
    var self = this;
    this.loaded = true;
    var seq = this._seq = (this._seq || 0) + 1; // only the newest answer is drawn
    this.out.innerHTML = '<div class="text-center py-2"><span class="spinner-border spinner-border-sm text-primary"></span></div>';
    fetch('/api/access/sees?role=' + encodeURIComponent(this.wanted || this.select.value || 'everyone'))
        .then(function(r) {
            if (!r.ok) return r.json().then(function(d) { throw new Error(d.error || r.statusText); });
            return r.json();
        })
        .then(function(report) {
            if (seq !== self._seq) return;
            self._roles(report.availableRoles || []);
            self.out.innerHTML = self.parts === 'cloud' ? self._renderCloud(report) : self._renderDevices(report);
            self.out.querySelectorAll('.sees-head').forEach(function(h) {
                h.addEventListener('click', function() {
                    var open = h.getAttribute('aria-expanded') !== 'true';
                    h.setAttribute('aria-expanded', open ? 'true' : 'false');
                    self.out.querySelector('#' + h.getAttribute('aria-controls')).hidden = !open;
                });
            });
            self.out.querySelectorAll('.cloud-roles-toggle').forEach(function(b) {
                b.addEventListener('click', function() { toggleRoleBadges(b); });
            });
        })
        .catch(function(err) {
            if (seq !== self._seq) return;
            self.out.innerHTML = '<div class="alert alert-danger mb-0"><i class="bi bi-exclamation-triangle"></i> ' + VCLU.esc(err.message) + '</div>';
        });
};

// Fills the picker with the roles the house knows, keeping the choice
WhatSees.prototype._roles = function(roles) {
    var current = this.wanted || this.select.value;
    var self = this;
    this.select.querySelectorAll('option.sees-role').forEach(function(o) { o.remove(); });
    roles.forEach(function(r) {
        var o = document.createElement('option');
        o.className = 'sees-role';
        o.value = r;
        o.textContent = r;
        self.select.appendChild(o);
    });
    this.select.value = roles.indexOf(current) >= 0 ? current : 'everyone';
    if (this.select.value !== current) { this.wanted = this.select.value; seesRoleSet(this.wanted); }
};

// A level as the page shows it: the F/R/H badge, the word in its tooltip
WhatSees.prototype._level = function(level) {
    var b = ACCESS_BADGE[level] || ACCESS_BADGE.hidden;
    return '<span class="' + b.cls + '" title="' + VCLU.esc(this.t(level)) + '">' + b.letter + '</span>';
};

WhatSees.prototype._channel = function(name, level) {
    var label = { app: this.t('cloud'), voice: this.t('voice'), assistant: this.t('assistant'), homekit: 'HomeKit',
        mqtt: 'MQTT/HA', automations: this.t('automations') }[name] || name;
    return '<span class="text-nowrap me-2" title="' + VCLU.esc(label) + '"><i class="bi ' + (SEES_CHANNEL_ICONS[name] || 'bi-question-circle') +
        '"></i>&nbsp;' + this._level(level) + '</span>';
};

WhatSees.prototype._name = function(ref) {
    var html = '<i class="bi ' + this.page._getTypeIcon(ref.type) + '"></i>&nbsp;' + VCLU.escWrap(ref.name || ref.id) +
        '<br><code class="small text-muted">' + VCLU.escWrap(ref.id) + '</code>';
    if (ref.area) html += ' <span class="small text-muted">' + VCLU.esc(ref.area) + '</span>';
    return html;
};

// How to fix a finding: the hint, where (a LUA badge for the module) and the module's line
WhatSees.prototype._fix = function(f, noFile) {
    var fix = f.fix || {};
    var where = { module: 'whereModule', access_page: 'whereAccessPage', object_manager: 'whereObjectManager',
        automations_page: 'whereAutomationsPage' }[fix.where];
    var html = '';
    if (fix.where === 'module') {
        html += luaBadge(this.t(where), SEES_LUA_OFF[f.code] ? 'text-bg-secondary' : 'text-bg-warning') + ' ';
    } else if (where) {
        html += '<span class="small text-muted">' + VCLU.esc(this.t(where)) + '</span> ';
    }
    html += VCLU.esc((fix.hint && fix.hint.text) || '');
    if (fix.file && !noFile) html += ' <code class="small text-muted">' + VCLU.esc(fix.file + ':' + fix.line) + '</code>';
    return html;
};

// Findings with the same reason, roles and fix are one row: what they are about, then the
// reason and the fix once (the module's line in each name's tooltip)
WhatSees.prototype._findings = function(list) {
    var self = this;
    if (!list.length) return this._none();
    var sev = { blocking: 'text-danger', warning: 'text-warning', info: 'text-muted' };
    var groups = [], byKey = {};
    list.forEach(function(f) {
        var fix = f.fix || {};
        var key = [f.code, f.text, f.severity, (f.roles || []).join(','), fix.where, fix.hint && fix.hint.text].join('\u0000');
        if (!byKey[key]) groups.push(byKey[key] = { f: f, items: [] });
        byKey[key].items.push(f);
    });
    return this._table(groups.map(function(g) {
        var f = g.f;
        var names = g.items.map(function(x) { return self._names(x); }).join(', ');
        var roles = f.roles && f.roles.length ? ' ' + self.page._roleBadges(f.roles) : '';
        return '<tr><td class="c-what">' + names + '</td><td><i class="bi bi-circle-fill small ' + (sev[f.severity] || '') + '"></i> ' +
            VCLU.esc(f.text) + roles + '<div class="small text-muted mt-1">' + self._fix(f, !self._oneFile(g.items)) + '</div></td></tr>';
    }));
};

// Whether the findings of a group point at one module line (then it is shown, not only hovered)
WhatSees.prototype._oneFile = function(items) {
    var at = function(x) { return x.fix && x.fix.file ? x.fix.file + ':' + x.fix.line : ''; };
    var first = at(items[0]);
    return first !== '' && items.every(function(x) { return at(x) === first; });
};

// The names one finding is about: a dashboard (a link to it) or devices, each with its icon
WhatSees.prototype._names = function(f) {
    var self = this;
    var where = f.fix && f.fix.file ? f.fix.file + ':' + f.fix.line : '';
    if (f.dashboard) return this._dashboard(f.dashboard, where);
    var devs = f.device ? [f.device] : (f.devices || []);
    return devs.map(function(d) {
        return '<span class="text-nowrap" title="' + VCLU.esc([d.id, d.area, where].filter(Boolean).join(' · ')) + '"><i class="bi ' +
            self.page._getTypeIcon(d.type) + ' sees-icon"></i>' + VCLU.esc(d.name || d.id) + '</span>';
    }).join(', ');
};

WhatSees.prototype._dashboard = function(d, where) {
    return '<span class="text-nowrap" title="' + VCLU.esc(['/d/' + d.id, where].filter(Boolean).join(' · ')) + '"><i class="bi bi-' +
        (/^[a-z0-9-]+$/.test(d.icon || '') ? d.icon : 'grid') + ' sees-icon"></i><a href="/d/' + encodeURIComponent(d.id) + '">' + VCLU.esc(d.name || d.id) + '</a></span>';
};

WhatSees.prototype._table = function(rows) {
    return '<table class="table table-sm mb-0 align-middle table-card-edge sees-table"><tbody>' + rows.join('') + '</tbody></table>';
};

WhatSees.prototype._none = function() {
    return '<p class="small text-muted px-3 mb-2">' + VCLU.esc(this.t('none')) + '</p>';
};

// A findings part opens and is coloured only for a warning or worse: info is how it was set up
WhatSees.prototype._findingsSection = function(title, list, count) {
    var worst = list.some(function(f) { return f.severity === 'blocking'; }) ? 'blocking' :
        list.some(function(f) { return f.severity === 'warning'; }) ? 'warning' : 'info';
    return this._section(title, count, this._findings(list), worst !== 'info', worst);
};

// A part's count: neutral, outlined in the warning or danger colour when the part needs a look
var SEES_COUNT_CLASS = {
    info: 'badge rounded-pill text-bg-secondary fw-normal',
    warning: 'badge rounded-pill bg-transparent border border-warning text-warning fw-normal',
    blocking: 'badge rounded-pill bg-transparent border border-danger text-danger fw-normal'
};

// One part of the report: a header in the card (click folds it) and its table
WhatSees.prototype._section = function(title, count, body, open, severity) {
    var id = 'sees-' + (this._n = (this._n || 0) + 1);
    return '<button type="button" class="sees-head d-flex align-items-center gap-2 w-100 px-3 py-2 border-0 border-top bg-transparent text-start" ' +
        'aria-expanded="' + (open ? 'true' : 'false') + '" aria-controls="' + id + '"><i class="bi bi-chevron-right small"></i>' +
        '<span class="fw-semibold">' + VCLU.esc(title) + '</span><span class="sees-count ' + (SEES_COUNT_CLASS[severity] || SEES_COUNT_CLASS.info) + '">' + count + '</span></button>' +
        '<div id="' + id + '"' + (open ? '' : ' hidden') + '>' + body + '</div>';
};

WhatSees.prototype._renderDevices = function(r) {
    var self = this;
    var html = r.truncated ? '<div class="alert alert-warning py-1 small">' + VCLU.esc(this.t('truncated')) + '</div>' : '';
    var devices = r.devices.length ? '<div class="table-responsive"><table class="table table-sm mb-0 align-middle table-card-edge sees-table"><tbody>' +
        r.devices.map(function(d) {
            var flags = (d.pin ? ' <span class="badge text-bg-secondary">PIN</span>' : '') +
                (d.confirm ? ' <span class="badge text-bg-secondary">' + VCLU.esc(self.t('confirm')) + '</span>' : '') +
                (d.readable === false ? ' <span class="badge text-bg-warning">' + VCLU.esc(self.t('unreadable')) + '</span>' : '');
            // the known ones in the page's order, then any new one
            var names = SEES_CHANNELS.filter(function(c) { return c in d.channels; })
                .concat(Object.keys(d.channels).filter(function(c) { return SEES_CHANNELS.indexOf(c) < 0; }));
            var channels = names.map(function(c) { return self._channel(c, d.channels[c]); }).join('') +
                self._channel('automations', d.automations);
            return '<tr><td class="access-name">' + self._name(d) + flags + '</td><td>' + channels + '</td></tr>';
        }).join('') + '</tbody></table></div>' : this._none();
    var notes = r.warnings.concat(r.automations);
    var notesCount = r.counts.warnings + r.counts.automations;
    html += this._findingsSection(this.t('notSeen'), r.notSeen, r.counts.notSeen);
    html += this._section(this.t('seen'), r.counts.devices, devices, false);
    html += this._findingsSection(this.t('notes'), notes, notesCount);
    return html;
};

WhatSees.prototype._renderCloud = function(r) {
    var self = this;
    var seen = r.dashboards.seen.length ? this._table(r.dashboards.seen.map(function(d) {
        return '<tr><td>' + self._dashboard(d, '') + ' <span class="text-muted small">/d/' + VCLU.esc(d.id) + '</span></td>' +
            '<td class="text-end">' + (d.pin ? '<span class="badge text-bg-secondary"><i class="bi bi-lock"></i> PIN</span>' : '') + '</td></tr>';
    })) : this._none();
    // the app actions by app
    // by the plugin's id: two plugins with one name stay two rows
    var apps = [], byApp = Object.create(null);
    r.actions.forEach(function(a) {
        var n = a.pluginName;
        if (n && typeof n === 'object') n = n[document.documentElement.lang] || n.en || n.pl;
        if (!byApp[a.plugin]) apps.push(byApp[a.plugin] = { id: a.plugin, name: n || a.plugin, actions: [] });
        byApp[a.plugin].actions.push(a.name);
    });
    var actions = apps.length ? this._table(apps.map(function(g) {
        return '<tr><td class="c-what" title="' + VCLU.esc(g.id) + '"><i class="bi bi-puzzle sees-icon"></i>' + VCLU.esc(g.name) +
            (g.name !== g.id ? ' <span class="text-muted small">' + VCLU.esc(g.id) + '</span>' : '') + '</td><td>' +
            g.actions.map(function(n) { return '<span class="badge text-bg-secondary me-1">' + VCLU.esc(n) + '</span>'; }).join('') + '</td></tr>';
    })) : this._none();
    var cut = r.dashboards.seen.length < r.counts.dashboards || r.dashboards.notSeen.length < r.counts.dashboardsNotSeen ||
        r.actions.length < r.counts.actions;
    var html = cut ? '<div class="alert alert-warning py-1 small mx-3">' + VCLU.esc(this.t('truncated')) + '</div>' : '';
    html += this._section(this.t('dashboards'), r.counts.dashboards, seen, true);
    if (r.counts.dashboardsNotSeen) {
        html += this._findingsSection(this.t('notSeen'), r.dashboards.notSeen, r.counts.dashboardsNotSeen);
    }
    html += this._section(this.t('actions'), r.counts.actions, actions, true);
    return html;
};

// Every access table of the page starts by itself; its instance is root._accessControl.
document.addEventListener('DOMContentLoaded', function() {
    document.querySelectorAll('[data-access-table]').forEach(function(root) {
        if (root._accessControl) return;
        var ac = new AccessControl({ el: root });
        ac.init();
        if (root.id === 'access-table') window.accessControl = ac;
    });
    document.querySelectorAll('[data-what-sees]').forEach(function(root) {
        new WhatSees(root).init();
    });
});
