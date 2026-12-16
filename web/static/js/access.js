/**
 * AccessControl - Object access management for integrations
 * Uses prototype pattern for modularity
 * @param {Object} options - Configuration options
 */
function AccessControl(options) {
    this.options = options || {};
    this.objects = [];
    this.bots = [];       // MCP bots for dynamic columns
    this.elements = {};
    this.bulkInProgress = false;
}

/**
 * Initialize access control manager
 */
AccessControl.prototype.init = function() {
    var self = this;

    // Cache DOM elements
    this.elements = {
        loading: document.getElementById('objectsLoading'),
        empty: document.getElementById('objectsEmpty'),
        table: document.getElementById('objectsTable'),
        tbody: document.getElementById('objectsTableBody'),
        countBadge: document.getElementById('objectCount'),
        searchInput: document.getElementById('searchFilter'),
        typeFilter: document.getElementById('typeFilter'),
        bulkActions: document.getElementById('bulkActions'),
        bulkProgress: document.getElementById('bulkProgress'),
        bulkProgressText: document.getElementById('bulkProgressText'),
        selectedCount: document.getElementById('selectedCount'),
        selectAll: document.getElementById('selectAll')
    };

    // Bind search filter
    if (this.elements.searchInput) {
        this.elements.searchInput.addEventListener('input', function() {
            self.applyFilters();
        });
    }

    // Bind type filter
    if (this.elements.typeFilter) {
        this.elements.typeFilter.addEventListener('change', function() {
            self.applyFilters();
        });
    }

    // Bind select all checkbox
    if (this.elements.selectAll) {
        this.elements.selectAll.addEventListener('change', function() {
            self.toggleSelectAll(this.checked);
        });
    }

    // Load objects
    this.loadObjects();
};

/**
 * Load objects with access levels from API
 */
AccessControl.prototype.loadObjects = function() {
    var self = this;

    this._showLoading();

    fetch('/api/access')
        .then(function(response) {
            if (!response.ok) {
                return response.json().then(function(d) { throw new Error(d.error || response.statusText); });
            }
            return response.json();
        })
        .then(function(data) {
            self.objects = data.objects || [];
            self.bots = data.bots || [];
            self._render();
        })
        .catch(function(err) {
            self._showError('Error loading objects: ' + err.message);
        });
};

/**
 * Render objects table
 */
AccessControl.prototype._render = function() {
    var self = this;

    this.elements.loading.style.display = 'none';

    if (this.objects.length === 0) {
        this._showEmpty();
        return;
    }

    this.elements.empty.style.display = 'none';
    this.elements.table.style.display = 'block';

    // Render dynamic bot column headers
    this._renderBotHeaders();

    // Clear existing rows
    this.elements.tbody.innerHTML = '';

    // Create rows
    this.objects.forEach(function(obj) {
        var row = self._createRow(obj);
        self.elements.tbody.appendChild(row);
    });

    // Populate type filter from data
    this._populateTypeFilter();

    // Update count
    this._updateCount();

    // Reset selection
    this.elements.selectAll.checked = false;
    this._updateSelectionUI();

    // Show MCP bot link if bots exist
    var mcpLink = document.getElementById('mcpBotLink');
    if (mcpLink) {
        mcpLink.style.display = this.bots.length > 0 ? 'inline' : 'none';
    }
};

/**
 * Populate type filter dropdown from loaded objects
 */
AccessControl.prototype._populateTypeFilter = function() {
    if (!this.elements.typeFilter) return;

    var types = {};
    this.objects.forEach(function(obj) {
        if (obj.type) {
            types[obj.type] = (types[obj.type] || 0) + 1;
        }
    });

    var sortedTypes = Object.keys(types).sort();
    var currentValue = this.elements.typeFilter.value;

    this.elements.typeFilter.innerHTML = '<option value="">All types</option>';
    sortedTypes.forEach(function(type) {
        var option = document.createElement('option');
        option.value = type;
        option.textContent = type + ' (' + types[type] + ')';
        if (type === currentValue) {
            option.selected = true;
        }
        this.elements.typeFilter.appendChild(option);
    }, this);
};

/**
 * Render dynamic bot column header (single "Bots" column)
 */
AccessControl.prototype._renderBotHeaders = function() {
    var headRow = document.getElementById('accessTableHead');
    if (!headRow) return;

    // Remove old dynamic bot header
    headRow.querySelectorAll('.bot-header').forEach(function(th) { th.remove(); });

    // Add single "Bots" column if bots exist
    if (this.bots.length > 0) {
        var th = document.createElement('th');
        th.className = 'text-center bot-header';
        th.innerHTML = '<i class="bi bi-robot"></i> Bots';
        headRow.appendChild(th);
    }

    // Render bot bulk action items in dropdown
    this._renderBotBulkActions();
};

/**
 * Append bot sections to the bulk action dropdown menu
 */
AccessControl.prototype._renderBotBulkActions = function() {
    var menu = document.getElementById('bulkMenu');
    if (!menu) return;

    // Remove old dynamic bot items
    menu.querySelectorAll('.bulk-bot-item').forEach(function(el) { el.remove(); });

    var self = this;
    this.bots.forEach(function(bot) {
        var divider = document.createElement('li');
        divider.className = 'bulk-bot-item';
        divider.innerHTML = '<hr class="dropdown-divider">';
        menu.appendChild(divider);

        var header = document.createElement('li');
        header.className = 'bulk-bot-item';
        header.innerHTML = '<h6 class="dropdown-header"><i class="bi bi-robot"></i> ' + VCLU.esc(bot.name) + '</h6>';
        menu.appendChild(header);

        ['full', 'readonly', 'hidden'].forEach(function(level) {
            var badgeClass = level === 'full' ? 'bg-success' : level === 'readonly' ? 'bg-warning' : 'bg-secondary';
            var label = level.charAt(0).toUpperCase() + level.slice(1);
            var li = document.createElement('li');
            li.className = 'bulk-bot-item';
            var a = document.createElement('a');
            a.className = 'dropdown-item';
            a.href = '#';
            a.innerHTML = '<span class="badge ' + badgeClass + '">' + label.charAt(0) + '</span> ' + label;
            a.addEventListener('click', function(e) {
                e.preventDefault();
                self.bulkSetBotAccess(bot.id, level);
            });
            li.appendChild(a);
            menu.appendChild(li);
        });
    });
};

/**
 * Create table row for object
 * @param {Object} obj - Object data
 * @returns {HTMLElement} Table row element
 */
AccessControl.prototype._createRow = function(obj) {
    var self = this;
    var row = document.createElement('tr');
    var typeIcon = this._getTypeIcon(obj.type);
    var displayName = obj.name || obj.path.split('.').pop();

    row.dataset.path = obj.path;
    row.dataset.type = obj.type;
    row.dataset.name = displayName.toLowerCase();

    var html =
        '<td><input type="checkbox" class="form-check-input row-checkbox"></td>' +
        '<td class="access-name"><i class="bi ' + typeIcon + '"></i>&nbsp;' + VCLU.escWrap(displayName) +
            '<br><code class="small text-muted">' + VCLU.escWrap(obj.path) + '</code></td>' +
        '<td><small>' + VCLU.esc(obj.type) + '</small></td>' +
        '<td class="text-center">' +
            this._createSelect(obj.path, 'mqtt', obj.access.mqtt) +
        '</td>' +
        '<td class="text-center">' +
            this._createSelect(obj.path, 'homekit', obj.access.homekit) +
        '</td>' +
        '<td class="text-center">' + this._createCloudCell(obj) + '</td>' +
        '<td class="text-center">' + this._createAutomationsCell(obj) + '</td>';

    // Single "Bots" column with popover
    if (this.bots.length > 0) {
        var botAccess = obj.botAccess || {};
        html += '<td class="text-center">' +
            this._createBotSummary(obj.path, botAccess) +
        '</td>';
    }

    row.innerHTML = html;

    // Bind checkbox change
    var checkbox = row.querySelector('.row-checkbox');
    checkbox.addEventListener('change', function() {
        self._updateSelectionUI();
    });

    // Bind integration select change handlers
    row.querySelectorAll('.access-select').forEach(function(select) {
        select.addEventListener('change', function() {
            self.setAccess(
                select.dataset.path,
                select.dataset.integration,
                select.value,
                select
            );
        });
    });

    var rolesToggle = row.querySelector('.cloud-roles-toggle');
    if (rolesToggle) {
        rolesToggle.addEventListener('click', function() {
            var open = rolesToggle.textContent === rolesToggle.dataset.more;
            row.querySelectorAll('.cloud-role-extra').forEach(function(el) { el.classList.toggle('d-none', !open); });
            rolesToggle.textContent = open ? '\u2212' : rolesToggle.dataset.more;
        });
    }

    // Bind bot popover trigger
    var botTrigger = row.querySelector('.bot-popover-trigger');
    if (botTrigger) {
        botTrigger.addEventListener('click', function(e) {
            e.stopPropagation();
            self._showBotPopover(botTrigger, obj.path, obj.botAccess || {});
        });
    }

    return row;
};

/**
 * Create access select element HTML
 */
AccessControl.prototype._createSelect = function(path, integration, currentValue, only) {
    var options = only || ['full', 'readonly', 'hidden'];
    var html = '<select class="form-select form-select-sm access-select" ' +
               'style="width: auto; margin: 0 auto;" ' +
               'data-path="' + VCLU.esc(path) + '" ' +
               'data-integration="' + integration + '">';

    options.forEach(function(opt) {
        var selected = (currentValue === opt) ? ' selected' : '';
        var label = opt.charAt(0).toUpperCase() + opt.slice(1);
        html += '<option value="' + opt + '"' + selected + '>' + label + '</option>';
    });

    html += '</select>';
    return html;
};

/**
 * Toggle select all visible rows
 */
AccessControl.prototype.toggleSelectAll = function(checked) {
    var visibleRows = this.elements.tbody.querySelectorAll('tr:not([style*="display: none"])');
    visibleRows.forEach(function(row) {
        var checkbox = row.querySelector('.row-checkbox');
        if (checkbox) {
            checkbox.checked = checked;
        }
    });
    this._updateSelectionUI();
};

/**
 * Clear all selections
 */
AccessControl.prototype.clearSelection = function() {
    var checkboxes = this.elements.tbody.querySelectorAll('.row-checkbox');
    checkboxes.forEach(function(cb) {
        cb.checked = false;
    });
    this.elements.selectAll.checked = false;
    this._updateSelectionUI();
};

/**
 * Get selected rows
 */
AccessControl.prototype._getSelectedRows = function() {
    var rows = [];
    var checkboxes = this.elements.tbody.querySelectorAll('.row-checkbox:checked');
    checkboxes.forEach(function(cb) {
        rows.push(cb.closest('tr'));
    });
    return rows;
};

/**
 * Update selection UI (count, show/hide bulk actions)
 */
AccessControl.prototype._updateSelectionUI = function() {
    var selectedRows = this._getSelectedRows();
    var count = selectedRows.length;

    this.elements.selectedCount.textContent = count;

    if (count > 0) {
        this.elements.bulkActions.style.display = 'flex';
    } else {
        this.elements.bulkActions.style.display = 'none';
    }

    // Update select all checkbox state
    var visibleRows = this.elements.tbody.querySelectorAll('tr:not([style*="display: none"])');
    var visibleChecked = this.elements.tbody.querySelectorAll('tr:not([style*="display: none"]) .row-checkbox:checked');
    this.elements.selectAll.checked = visibleRows.length > 0 && visibleRows.length === visibleChecked.length;
    this.elements.selectAll.indeterminate = visibleChecked.length > 0 && visibleChecked.length < visibleRows.length;
};

/**
 * Set access level for single object
 */
AccessControl.prototype.setAccess = function(path, integration, access, selectElement) {
    var self = this;

    selectElement.disabled = true;

    fetch('/api/access', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
            path: path,
            integration: integration,
            access: access
        })
    })
    .then(function(response) {
        return response.json();
    })
    .then(function(result) {
        if (result.error) {
            VCLU.showToast('Error: ' + result.error, 'danger');
            self.loadObjects();
        } else {
            self._flashSuccess(selectElement);
        }
    })
    .catch(function(error) {
        VCLU.showToast('Error: ' + error.message, 'danger');
        self.loadObjects();
    })
    .finally(function() {
        selectElement.disabled = false;
    });
};

/**
 * Cell for vclu cloud: the page's own level (hidden until opened), or, when Lua's
 * expose(...):remote() names the object, a LUA badge with who reaches it and how in its tooltip
 * (grey for :remote(false), which keeps it out of the cloud)
 * @param {Object} obj - an object from /api/access (access.cloud, cloudLua)
 * @returns {string} HTML
 */
AccessControl.prototype._createCloudCell = function(obj) {
    var cloud = obj.cloudLua;
    if (cloud === undefined || cloud === null) {
        return this._createSelect(obj.path, 'cloud', (obj.access && obj.access.cloud) || 'hidden');
    }
    var t = headerText('cloudHeader');
    var keptHTML = this._keptLevel(obj, 'cloud', t('pageKept'));
    if (cloud === false) {
        return luaBadge(t('luaOff'), 'text-bg-secondary') + keptHTML;
    }
    var roles = cloud.roles || [];
    var who = roles.length ? roles.join(', ') : t('everyone');
    var mode = { pin: 'PIN', confirm: t('confirm'), readonly: t('readonly') }[cloud.access];
    return '<span class="d-inline-flex flex-wrap justify-content-center gap-1" style="max-width: 16rem">' +
        luaBadge(t('lua') + '\n' + who + (mode ? ' (' + mode + ')' : ''), 'text-bg-warning') + this._roleBadges(roles) + '</span>' + keptHTML;
};

/**
 * Cell for automations: the page's own level (hidden until opened), or, when Lua's
 * expose(...):automations() names the object, a LUA badge with the level in its tooltip (grey for
 * :automations(false))
 * @param {Object} obj - an object from /api/access (access.automations, automationsLua)
 * @returns {string} HTML
 */
AccessControl.prototype._createAutomationsCell = function(obj) {
    var level = obj.automationsLua;
    if (!level) {
        return this._createSelect(obj.path, 'automations', (obj.access && obj.access.automations) || 'hidden');
    }
    var t = headerText('automationsHeader');
    var keptHTML = this._keptLevel(obj, 'automations', t('pageKept'));
    if (level === 'hidden') {
        return luaBadge(t('luaOff'), 'text-bg-secondary') + keptHTML;
    }
    return luaBadge(t('lua') + '\n' + (level === 'readonly' ? t('readonly') : 'Full'), 'text-bg-warning') + keptHTML;
};

// The header's data-* texts for a cell, by key (the key itself when missing).
function headerText(id) {
    var head = document.getElementById(id);
    return function(key) { return (head && head.dataset[key]) || key; };
}

// One LUA badge; what Lua says is in its tooltip.
function luaBadge(title, cls) {
    return '<span class="badge ' + cls + '" style="cursor: help" title="' + VCLU.esc(title) + '">LUA</span>';
}

/**
 * A level the page still keeps for a device Lua decides about takes over once Lua stops naming
 * it: shown, with a select to hide it
 */
AccessControl.prototype._keptLevel = function(obj, integration, title) {
    var kept = (obj.access && obj.access[integration]) || 'hidden';
    return kept === 'hidden' ? '' :
        '<div class="small text-warning mt-1" title="' + VCLU.esc(title) + '"><i class="bi bi-exclamation-triangle"></i> ' +
        this._createSelect(obj.path, integration, kept, [kept, 'hidden']) + '</div>';
};

// How many roles the cloud cell shows before folding the rest into "+N".
var CLOUD_ROLES_SHOWN = 2;

/**
 * Role badges for the cloud cell: the first CLOUD_ROLES_SHOWN, the rest behind a "+N" toggle
 * so a device with ten roles keeps a one-line row until opened.
 */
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

/**
 * Create bot summary badge HTML for the single Bots column
 */
AccessControl.prototype._createBotSummary = function(path, botAccess) {
    var self = this;
    var counts = { full: 0, readonly: 0, hidden: 0 };

    this.bots.forEach(function(bot) {
        var level = botAccess[bot.id] || 'full';
        counts[level] = (counts[level] || 0) + 1;
    });

    // Build compact summary
    var parts = [];
    if (counts.full > 0) parts.push('<span class="badge bg-success">' + counts.full + 'F</span>');
    if (counts.readonly > 0) parts.push('<span class="badge bg-warning">' + counts.readonly + 'R</span>');
    if (counts.hidden > 0) parts.push('<span class="badge bg-secondary">' + counts.hidden + 'H</span>');

    var summary = parts.length > 0 ? parts.join(' ') : '<span class="badge bg-success">All Full</span>';

    return '<button type="button" class="btn btn-sm btn-outline-secondary bot-popover-trigger" ' +
           'data-path="' + VCLU.esc(path) + '" style="white-space: nowrap;">' +
           summary + '</button>';
};

/**
 * Show popover with per-bot access dropdowns
 */
AccessControl.prototype._showBotPopover = function(trigger, path, botAccess) {
    var self = this;

    // Close any existing popover
    this._closeBotPopover();

    // Build popover content
    var content = document.createElement('div');
    content.className = 'bot-access-popover';
    content.style.cssText = 'min-width: 220px;';

    this.bots.forEach(function(bot) {
        var level = botAccess[bot.id] || 'full';
        var row = document.createElement('div');
        row.className = 'd-flex justify-content-between align-items-center mb-2';
        row.innerHTML =
            '<span class="small me-2"><i class="bi bi-robot"></i> ' + VCLU.esc(bot.name) + '</span>' +
            '<select class="form-select form-select-sm bot-access-select" ' +
            'style="width: auto;" ' +
            'data-path="' + VCLU.esc(path) + '" ' +
            'data-bot-id="' + bot.id + '">' +
            '<option value="full"' + (level === 'full' ? ' selected' : '') + '>Full</option>' +
            '<option value="readonly"' + (level === 'readonly' ? ' selected' : '') + '>Readonly</option>' +
            '<option value="hidden"' + (level === 'hidden' ? ' selected' : '') + '>Hidden</option>' +
            '</select>';
        content.appendChild(row);
    });

    // Bind select change handlers inside popover
    content.querySelectorAll('.bot-access-select').forEach(function(select) {
        select.addEventListener('change', function() {
            self.setBotAccess(select.dataset.botId, select.dataset.path, select.value, select);
            // Update the summary badge in the row after change
            botAccess[select.dataset.botId] = select.value;
            var tr = trigger.closest('tr');
            if (tr) {
                var td = tr.querySelector('.bot-popover-trigger');
                if (td) {
                    td.innerHTML = self._createBotSummaryInner(botAccess);
                }
            }
        });
    });

    // Create popover element
    var popover = document.createElement('div');
    popover.className = 'bot-popover-container card shadow';
    popover.style.cssText = 'position: absolute; z-index: 1050; padding: 12px; min-width: 240px;';
    popover.appendChild(content);

    // Position relative to trigger
    document.body.appendChild(popover);
    var rect = trigger.getBoundingClientRect();
    var popoverRect = popover.getBoundingClientRect();

    // Position to the left of the trigger if it would overflow right
    var left = rect.left + window.scrollX;
    if (left + popoverRect.width > window.innerWidth) {
        left = rect.right + window.scrollX - popoverRect.width;
    }
    var top = rect.bottom + window.scrollY + 4;

    popover.style.left = left + 'px';
    popover.style.top = top + 'px';

    this._activePopover = popover;
    this._activePopoverTrigger = trigger;

    // Close on click outside
    var closeHandler = function(e) {
        if (!popover.contains(e.target) && e.target !== trigger && !trigger.contains(e.target)) {
            self._closeBotPopover();
            document.removeEventListener('click', closeHandler);
        }
    };
    setTimeout(function() {
        document.addEventListener('click', closeHandler);
    }, 0);
    this._popoverCloseHandler = closeHandler;
};

/**
 * Inner HTML for bot summary badges (used to update without replacing the button)
 */
AccessControl.prototype._createBotSummaryInner = function(botAccess) {
    var counts = { full: 0, readonly: 0, hidden: 0 };
    var self = this;

    this.bots.forEach(function(bot) {
        var level = botAccess[bot.id] || 'full';
        counts[level] = (counts[level] || 0) + 1;
    });

    var parts = [];
    if (counts.full > 0) parts.push('<span class="badge bg-success">' + counts.full + 'F</span>');
    if (counts.readonly > 0) parts.push('<span class="badge bg-warning">' + counts.readonly + 'R</span>');
    if (counts.hidden > 0) parts.push('<span class="badge bg-secondary">' + counts.hidden + 'H</span>');

    return parts.length > 0 ? parts.join(' ') : '<span class="badge bg-success">All Full</span>';
};

/**
 * Close active bot popover
 */
AccessControl.prototype._closeBotPopover = function() {
    if (this._activePopover) {
        this._activePopover.remove();
        this._activePopover = null;
    }
    if (this._popoverCloseHandler) {
        document.removeEventListener('click', this._popoverCloseHandler);
        this._popoverCloseHandler = null;
    }
    this._activePopoverTrigger = null;
};

/**
 * Set access level for a bot and object
 */
AccessControl.prototype.setBotAccess = function(botId, path, access, selectElement) {
    var self = this;

    selectElement.disabled = true;

    fetch('/api/access/bot', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
            botId: botId,
            path: path,
            access: access
        })
    })
    .then(function(response) {
        return response.json();
    })
    .then(function(result) {
        if (result.error) {
            VCLU.showToast('Error: ' + result.error, 'danger');
            self.loadObjects();
        } else {
            self._flashSuccess(selectElement);
        }
    })
    .catch(function(error) {
        VCLU.showToast('Error: ' + error.message, 'danger');
        self.loadObjects();
    })
    .finally(function() {
        selectElement.disabled = false;
    });
};

/**
 * Bulk set bot access for selected objects
 */
AccessControl.prototype.bulkSetBotAccess = function(botId, access) {
    var self = this;

    if (this.bulkInProgress) return;

    var selectedRows = this._getSelectedRows();
    var paths = [];

    selectedRows.forEach(function(row) {
        paths.push(row.dataset.path);
    });

    if (paths.length === 0) return;

    this.bulkInProgress = true;
    this.elements.bulkProgress.style.display = 'inline';
    this._closeBotPopover();

    var completed = 0;
    var total = paths.length;

    function updateProgress() {
        self.elements.bulkProgressText.textContent = completed + '/' + total;
    }

    function processNext(index) {
        if (index >= paths.length) {
            self.bulkInProgress = false;
            self.elements.bulkProgress.style.display = 'none';
            // Reload to refresh summary badges
            self.loadObjects();
            return;
        }

        var path = paths[index];
        var row = selectedRows[index];
        row.style.backgroundColor = 'rgba(102, 126, 234, 0.2)';

        fetch('/api/access/bot', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
                botId: botId,
                path: path,
                access: access
            })
        })
        .then(function(response) { return response.json(); })
        .then(function(result) {
            if (!result.error) {
                var btn = row.querySelector('.bot-popover-trigger');
                if (btn) self._flashSuccess(btn);
            }
        })
        .catch(function() {})
        .finally(function() {
            row.style.backgroundColor = '';
            completed++;
            updateProgress();
            setTimeout(function() { processNext(index + 1); }, 50);
        });
    }

    updateProgress();
    processNext(0);
};

/**
 * Bulk set access for selected objects
 */
AccessControl.prototype.bulkSetAccess = function(integration, access) {
    var self = this;

    if (this.bulkInProgress) {
        return;
    }

    var selectedRows = this._getSelectedRows();
    var selects = [];

    selectedRows.forEach(function(row) {
        var select = row.querySelector('.access-select[data-integration="' + integration + '"]');
        if (select && select.value !== access) {
            selects.push(select);
        }
    });

    if (selects.length === 0) {
        return;
    }

    this.bulkInProgress = true;
    this.elements.bulkProgress.style.display = 'inline';

    var completed = 0, failed = 0;
    var total = selects.length;

    function updateProgress() {
        self.elements.bulkProgressText.textContent = completed + '/' + total;
    }

    function processNext(index) {
        if (index >= selects.length) {
            self.bulkInProgress = false;
            self.elements.bulkProgress.style.display = 'none';
            // e.g. the cloud for devices Lua decides about: the page may only hide those
            if (failed > 0) VCLU.showToast(failed + ' / ' + total + ' not changed', 'warning');
            // Keep selection so user can apply another action (e.g., HomeKit after MQTT)
            return;
        }

        var select = selects[index];
        var row = select.closest('tr');

        row.style.backgroundColor = 'rgba(102, 126, 234, 0.2)';
        select.disabled = true;

        fetch('/api/access', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
                path: select.dataset.path,
                integration: integration,
                access: access
            })
        })
        .then(function(response) {
            return response.json();
        })
        .then(function(result) {
            if (!result.error) {
                select.value = access;
                self._flashSuccess(select);
            } else {
                failed++;
            }
        })
        .catch(function() { failed++; })
        .finally(function() {
            select.disabled = false;
            row.style.backgroundColor = '';
            completed++;
            updateProgress();
            setTimeout(function() {
                processNext(index + 1);
            }, 50);
        });
    }

    updateProgress();
    processNext(0);
};

/**
 * Apply search and type filters
 */
AccessControl.prototype.applyFilters = function() {
    var search = this.elements.searchInput ? this.elements.searchInput.value.toLowerCase() : '';
    var typeFilter = this.elements.typeFilter ? this.elements.typeFilter.value : '';

    var rows = this.elements.tbody.querySelectorAll('tr');
    rows.forEach(function(row) {
        var matchSearch = !search ||
            row.dataset.name.indexOf(search) !== -1 ||
            row.dataset.path.toLowerCase().indexOf(search) !== -1;
        var matchType = !typeFilter || row.dataset.type === typeFilter;

        row.style.display = (matchSearch && matchType) ? '' : 'none';
    });

    this._updateCount();
    this._updateSelectionUI();
};

/**
 * Get icon class for device type
 */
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
        'number': 'bi-123'
    };
    return icons[type] || 'bi-device-hdd';
};

/**
 * Update object count badge
 */
AccessControl.prototype._updateCount = function() {
    if (!this.elements.countBadge) return;

    var total = this.elements.tbody.querySelectorAll('tr').length;
    var visible = this.elements.tbody.querySelectorAll('tr:not([style*="display: none"])').length;

    if (visible === total) {
        this.elements.countBadge.textContent = total + ' objects';
    } else {
        this.elements.countBadge.textContent = visible + ' / ' + total + ' objects';
    }
};

AccessControl.prototype._showLoading = function() {
    this.elements.loading.style.display = 'block';
    this.elements.empty.style.display = 'none';
    this.elements.table.style.display = 'none';
    if (this.elements.bulkActions) {
        this.elements.bulkActions.style.display = 'none';
    }
};

AccessControl.prototype._showEmpty = function() {
    this.elements.loading.style.display = 'none';
    this.elements.empty.style.display = 'block';
    this.elements.empty.className = 'alert alert-secondary';
    this.elements.empty.innerHTML =
        '<i class="bi bi-info-circle"></i> No objects found in registry. ' +
        'Import OM files from the <a href="/grenton?tab=omfiles">OM Files</a> page first.';
    this.elements.table.style.display = 'none';
    this.elements.countBadge.textContent = '0 objects';
};

AccessControl.prototype._showError = function(message) {
    this.elements.loading.style.display = 'none';
    this.elements.empty.style.display = 'block';
    this.elements.empty.className = 'alert alert-danger';
    this.elements.empty.innerHTML =
        '<i class="bi bi-exclamation-triangle"></i> ' + VCLU.esc(message);
    this.elements.table.style.display = 'none';
};

AccessControl.prototype._flashSuccess = function(element) {
    element.style.borderColor = '#27C2A8';
    setTimeout(function() {
        element.style.borderColor = '';
    }, 1000);
};



// --- What each person sees (#442) ---

// The channels' icons, as the Access page's columns; voice and the app go through the cloud.
var SEES_CHANNEL_ICONS = { app: 'bi-cloud', voice: 'bi-cloud', assistant: 'bi-robot', homekit: 'bi-apple',
    mqtt: 'bi-house-heart', automations: 'bi-lightning-charge' };
var SEES_CHANNELS = ['app', 'voice', 'assistant', 'homekit', 'mqtt'];
var SEES_LEVEL_CLASS = { full: 'bg-success', readonly: 'bg-warning', hidden: 'bg-secondary' };
// Findings where Lua turns access off: their LUA badge is grey, as on the page
var SEES_LUA_OFF = { kept_home: true, automations_module: true };

/**
 * The panel's "What each person sees": the report for a role, drawn with the page's own symbols
 * @param {AccessControl} page - for its role badges and type icons
 */
function WhatSees(page) {
    this.page = page;
    this.t = headerText('seesTexts');
    this.select = document.getElementById('seesRole');
    this.out = document.getElementById('seesOutput');
}

WhatSees.prototype.init = function() {
    var self = this;
    if (!this.select || !this.out) return;
    this.select.addEventListener('change', function() { self.load(); });
    var refresh = document.getElementById('seesRefresh');
    if (refresh) refresh.addEventListener('click', function() { self.load(); });
    this.load();
};

WhatSees.prototype.load = function() {
    var self = this;
    this.out.innerHTML = '<div class="text-center py-2"><span class="spinner-border spinner-border-sm text-primary"></span></div>';
    fetch('/api/access/sees?role=' + encodeURIComponent(this.select.value || 'everyone'))
        .then(function(r) {
            if (!r.ok) return r.json().then(function(d) { throw new Error(d.error || r.statusText); });
            return r.json();
        })
        .then(function(report) {
            self._roles(report.availableRoles || []);
            self.out.innerHTML = self._render(report);
            self.out.querySelectorAll('.cloud-roles-toggle').forEach(function(b) {
                b.addEventListener('click', function() {
                    var open = b.textContent === b.dataset.more;
                    b.parentNode.querySelectorAll('.cloud-role-extra').forEach(function(el) { el.classList.toggle('d-none', !open); });
                    b.textContent = open ? '−' : b.dataset.more;
                });
            });
        })
        .catch(function(err) {
            self.out.innerHTML = '<div class="alert alert-danger mb-0"><i class="bi bi-exclamation-triangle"></i> ' + VCLU.esc(err.message) + '</div>';
        });
};

// Fills the picker with the roles the house knows, keeping the choice
WhatSees.prototype._roles = function(roles) {
    var current = this.select.value;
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
};

// A level as the page shows it: the F/R/H badge, the word in its tooltip
WhatSees.prototype._level = function(level) {
    var word = this.t(level) || level;
    return '<span class="badge ' + (SEES_LEVEL_CLASS[level] || 'bg-secondary') + '" title="' + VCLU.esc(word) + '">' +
        VCLU.esc(word.charAt(0).toUpperCase()) + '</span>';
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
WhatSees.prototype._fix = function(f) {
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
    if (fix.file) html += ' <code class="small text-muted">' + VCLU.esc(fix.file + ':' + fix.line) + '</code>';
    return html;
};

WhatSees.prototype._findings = function(list) {
    var self = this;
    if (!list.length) return '<p class="small text-muted mb-0">' + VCLU.esc(this.t('none')) + '</p>';
    var sev = { blocking: 'text-danger', warning: 'text-warning', info: 'text-muted' };
    var rows = list.map(function(f) {
        var subject = f.device ? self._name(f.device) : f.dashboard ? '<i class="bi bi-grid"></i>&nbsp;' + VCLU.escWrap(f.dashboard.name || f.dashboard.id) :
            f.devices ? f.devices.map(function(d) { return self._name(d); }).join('<br>') : '';
        var roles = f.roles && f.roles.length ? ' ' + self.page._roleBadges(f.roles) : '';
        return '<tr><td class="access-name">' + subject + '</td><td><i class="bi bi-circle-fill small ' + (sev[f.severity] || '') +
            '"></i> ' + VCLU.esc(f.text) + roles + '</td><td class="small">' + self._fix(f) + '</td></tr>';
    });
    return '<div class="table-responsive"><table class="table table-sm mb-0"><tbody>' + rows.join('') + '</tbody></table></div>';
};

WhatSees.prototype._section = function(title, count, body) {
    return '<h6 class="mt-3">' + VCLU.esc(title) + ' <span class="badge bg-secondary">' + count + '</span></h6>' + body;
};

WhatSees.prototype._render = function(r) {
    var self = this;
    var html = r.truncated ? '<div class="alert alert-warning py-1 small">' + VCLU.esc(this.t('truncated')) + '</div>' : '';
    var devices = r.devices.length ? '<div class="table-responsive"><table class="table table-sm mb-0"><tbody>' +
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
        }).join('') + '</tbody></table></div>' : '<p class="small text-muted mb-0">' + VCLU.esc(this.t('none')) + '</p>';
    html += this._section(this.t('seen'), r.counts.devices, devices);
    html += this._section(this.t('notSeen'), r.counts.notSeen, this._findings(r.notSeen));
    var dash = r.dashboards.seen.map(function(d) {
        return '<span class="badge text-bg-light me-1"><i class="bi bi-' + VCLU.esc(d.icon || 'grid') + '"></i> ' + VCLU.esc(d.name) +
            (d.pin ? ' <i class="bi bi-lock"></i>' : '') + '</span>';
    }).join('');
    html += this._section(this.t('dashboards'), r.counts.dashboards + r.counts.dashboardsNotSeen,
        (dash ? '<p class="mb-2">' + dash + '</p>' : '') + (r.dashboards.notSeen.length || !dash ? this._findings(r.dashboards.notSeen) : ''));
    if (r.actions.length) {
        html += this._section(this.t('actions'), r.counts.actions, '<p class="mb-0">' + r.actions.map(function(a) {
            var n = a.pluginName;
            if (n && typeof n === 'object') n = n[document.documentElement.lang] || n.en || n.pl;
            return '<span class="badge text-bg-light me-1">' + VCLU.esc((n || a.plugin) + ': ' + a.name) + '</span>';
        }).join('') + '</p>');
    }
    html += this._section(this.t('warnings'), r.counts.warnings, this._findings(r.warnings));
    html += this._section(this.t('automations'), r.counts.automations, this._findings(r.automations));
    return html;
};

// Initialize on DOM ready
document.addEventListener('DOMContentLoaded', function() {
    window.accessControl = new AccessControl();
    window.accessControl.init();
    window.whatSees = new WhatSees(window.accessControl);
    window.whatSees.init();
});
