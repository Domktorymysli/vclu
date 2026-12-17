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
    var html = '<th style="width: 30px;"><input type="checkbox" class="form-check-input" data-ac="select-all"></th>' +
        '<th>' + VCLU.esc(this.t('name')) + '</th><th>' + VCLU.esc(this.t('type')) + '</th>';
    this.columns.forEach(function(col) {
        var hint = col.hint ? ' <i class="bi bi-info-circle text-muted"></i>' : '';
        var bulk = self.cell === 'badge' ? ' role="button"' : '';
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
        '<td><input type="checkbox" class="form-check-input row-checkbox"></td>' +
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
        return this._levelControl(obj.path, col.key, st.kept, st.settable);
    }
    var kept = st.kept === 'hidden' ? '' :
        '<div class="small text-warning mt-1" title="' + VCLU.esc(this.t(col.key + '_page_kept')) + '">' +
        '<i class="bi bi-exclamation-triangle"></i> ' + this._levelControl(obj.path, col.key, st.kept, [st.kept].concat(st.settable)) + '</div>';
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
AccessControl.prototype._levelControl = function(path, key, current, options) {
    var self = this;
    var attrs = ' data-path="' + VCLU.esc(path) + '" data-integration="' + VCLU.esc(key) + '"' +
        ' data-level="' + VCLU.esc(current) + '" data-options="' + VCLU.esc(options.join(',')) + '"';
    if (this.cell === 'badge') {
        var b = ACCESS_BADGE[current] || ACCESS_BADGE.hidden;
        return '<button type="button" class="' + b.cls + ' access-badge"' + attrs +
            ' title="' + VCLU.esc(this._levelLabel(current)) + '">' + b.letter + '</button>';
    }
    var html = '<select class="form-select form-select-sm access-select" style="width: auto; margin: 0 auto;"' + attrs + '>';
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
        return function(r) { return '<span class="badge text-bg-secondary' + extra + '">' + VCLU.esc(r) + '</span>'; };
    };
    var html = roles.slice(0, CLOUD_ROLES_SHOWN).map(tag('')).join('');
    var rest = roles.slice(CLOUD_ROLES_SHOWN);
    if (rest.length) {
        html += rest.map(tag(' cloud-role-extra d-none')).join('') +
            '<button type="button" class="badge text-bg-light border-0 cloud-roles-toggle" data-more="+' + rest.length +
            '" title="' + VCLU.esc(rest.join(', ')) + '">+' + rest.length + '</button>';
    }
    return html;
};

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
        var open = t.textContent === t.dataset.more;
        row.querySelectorAll('.cloud-role-extra').forEach(function(el) { el.classList.toggle('d-none', !open); });
        t.textContent = open ? '−' : t.dataset.more;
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
        'CLU': 'bi-cpu'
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

// Every access table of the page starts by itself; its instance is root._accessControl.
document.addEventListener('DOMContentLoaded', function() {
    document.querySelectorAll('[data-access-table]').forEach(function(root) {
        if (root._accessControl) return;
        var ac = new AccessControl({ el: root });
        ac.init();
        if (root.id === 'access-table') window.accessControl = ac;
    });
});
