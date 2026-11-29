/**
 * New-version modal, opened from the notification bell as VCLU.openUpdateModal().
 * Release notes arrive as notes_html, already escaped and rendered by the server.
 * Where the updater is installed an admin can update from here (#199): the progress is read
 * from /api/update/status and the result shown as a banner after the page reloads.
 */
(function() {
    'use strict';

    var script = document.getElementById('updateNoticeScript');
    var t = (script && script.dataset) || {};
    var i18n = {};
    try {
        i18n = JSON.parse(document.getElementById('updateI18n').textContent) || {};
    } catch (err) { /* English fallbacks */ }
    var DOCS_URL = 'https://docs.vclu.pl/docs/getting-started/upgrade/';
    var CMD_SERVICE = 'curl -sSL https://raw.githubusercontent.com/Domktorymysli/vclu/main/deploy/update.sh | sudo bash';
    var CMD_DOCKER = 'docker compose pull && docker compose up -d';
    var STEPS = ['queued', 'backup', 'download', 'verify', 'install', 'restart'];
    var FINAL = { done: true, rolled_back: true, failed: true };
    var PENDING_KEY = 'vclu-update-pending'; // this tab started an update: show its result
    var GIVE_UP = 10 * 60 * 1000;
    var FULL = 3; // newest releases shown with their summary; older ones as one line each

    var modal = null;

    function el(tag, cls, text) {
        var e = document.createElement(tag);
        if (cls) e.className = cls;
        if (text) e.textContent = text;
        return e;
    }

    // el() whose text shows "vclu" as the brand (VCLU.brand from utils.js, where the page has it)
    function brandEl(tag, cls, text) {
        var e = el(tag, cls);
        if (window.VCLU && VCLU.brand) e.innerHTML = VCLU.brand(text);
        else e.textContent = text;
        return e;
    }

    function httpsLink(url, text) {
        if (typeof url !== 'string' || url.indexOf('https://') !== 0) return null;
        var a = el('a', null, text);
        a.href = url;
        a.target = '_blank';
        a.rel = 'noopener noreferrer';
        return a;
    }

    function formatDate(iso) {
        var d = new Date(iso);
        if (!iso || isNaN(d)) return '';
        return d.toLocaleDateString(document.documentElement.lang || undefined);
    }

    // version, date and the release page link
    function releaseHead(r) {
        var head = el('div', 'update-release-head');
        head.appendChild(brandEl('strong', null, 'vclu ' + r.version));
        var date = formatDate(r.published_at);
        if (date) head.appendChild(el('span', 'text-muted small', date));
        var link = httpsLink(r.url, t.releasePage || 'Release page');
        if (link) {
            link.className = 'small ms-auto';
            head.appendChild(link);
        }
        return head;
    }

    function tr(key, fallback, values) {
        var text = i18n['update.' + key] || fallback;
        return String(text).replace(/\{(\w+)\}/g, function(m, k) {
            return values && k in values ? values[k] : m;
        });
    }

    function bare(v) { return String(v || '').replace(/^v/, ''); }

    function pending(on) {
        try {
            if (on === undefined) return sessionStorage.getItem(PENDING_KEY) === '1';
            if (on) sessionStorage.setItem(PENDING_KEY, '1');
            else sessionStorage.removeItem(PENDING_KEY);
        } catch (err) { /* no storage: no banner after the reload */ }
        return false;
    }

    // http on the LAN has no navigator.clipboard: a selected textarea and execCommand instead
    function copyText(text, btn) {
        function ok() {
            btn.textContent = tr('copied', 'Copied');
            setTimeout(function() { btn.textContent = tr('copy', 'Copy'); }, 1500);
        }
        if (navigator.clipboard && window.isSecureContext) {
            navigator.clipboard.writeText(text).then(ok).catch(function() {});
            return;
        }
        var ta = el('textarea');
        ta.value = text;
        ta.style.position = 'fixed';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.select();
        try {
            if (document.execCommand('copy')) ok();
        } catch (err) { /* the text stays selectable */ }
        document.body.removeChild(ta);
    }

    function command(label, cmd) {
        var box = el('div', 'mb-2');
        box.appendChild(el('div', 'small text-muted', label));
        if (cmd) {
            var row = el('div', 'd-flex gap-2 align-items-start');
            var pre = el('pre', 'update-cmd mb-0 flex-grow-1');
            pre.appendChild(el('code', null, cmd));
            row.appendChild(pre);
            var copy = el('button', 'btn btn-sm btn-outline-secondary', tr('copy', 'Copy'));
            copy.type = 'button';
            copy.addEventListener('click', function() { copyText(cmd, copy); });
            row.appendChild(copy);
            box.appendChild(row);
        }
        return box;
    }

    function getJSON(url) {
        return fetch(url, { credentials: 'same-origin', cache: 'no-store' }).then(function(r) {
            if (!r.ok) throw new Error('HTTP ' + r.status);
            return r.json();
        });
    }

    // Polls /api/health until vclu answers, then reloads; the banner tells the result
    function reloadWhenUp(onGiveUp) {
        var start = Date.now();
        (function tick() {
            getJSON('/api/health').then(function() { location.reload(); }).catch(function() {
                if (Date.now() - start > GIVE_UP) onGiveUp();
                else setTimeout(tick, 3000);
            });
        })();
    }

    function stepList(state) {
        var ol = el('ol', 'update-steps small mb-2');
        var at = STEPS.indexOf(state);
        STEPS.forEach(function(s, i) {
            var li = el('li', i < at ? 'text-muted' : (i === at ? 'fw-semibold' : 'text-body-secondary opacity-50'),
                tr('step_' + s, s));
            if (i === at) li.insertBefore(el('span', 'spinner-border spinner-border-sm me-2'), li.firstChild);
            ol.appendChild(li);
        });
        return ol;
    }

    // Follows the updater: steps while it runs, the page reloads once the new vclu answers
    function follow(box) {
        var start = Date.now();
        var noAnswer = function() {
            box.textContent = '';
            box.appendChild(el('div', 'alert alert-warning mb-0', tr('no_answer',
                'vclu has not answered for 10 minutes. Check it over ssh: sudo journalctl -u vclu-update -u vclu')));
        };
        (function tick() {
            getJSON('/api/update/status').then(function(st) {
                if (FINAL[st.state]) {
                    location.reload();
                    return;
                }
                box.textContent = '';
                box.appendChild(stepList(st.state));
                if (st.state === 'restart') box.appendChild(el('div', 'small text-muted', tr('restarting', 'vclu is restarting...')));
                if (Date.now() - start > GIVE_UP) noAnswer();
                else setTimeout(tick, 2000);
            }).catch(function() {
                box.textContent = '';
                box.appendChild(stepList('restart'));
                box.appendChild(el('div', 'small text-muted', tr('restarting', 'vclu is restarting...')));
                reloadWhenUp(noAnswer);
            });
        })();
    }

    // "Update to X.Y.Z", its confirmation, then the progress, all in one box of the modal
    function installBox(data) {
        var target = 'v' + bare(data.latest.version);
        var older = data.current && cmpVersion(target, 'v' + bare(data.current)) < 0;
        var box = el('div', 'update-install mb-3');
        var btn = el('button', 'btn btn-primary', tr('install_button', 'Update to {version}', { version: bare(target) }));
        btn.type = 'button';
        box.appendChild(btn);
        btn.addEventListener('click', function() {
            box.textContent = '';
            var warn = el('div', 'alert alert-warning');
            warn.appendChild(brandEl('div', null, tr('confirm',
                'vclu will restart; lights and automations keep working on the CLUs, vclu automations stop for about a minute.')));
            if (older) warn.appendChild(el('div', 'mt-1 fw-semibold', tr('downgrade_warning', '{version} is older than the running version.', { version: bare(target) })));
            box.appendChild(warn);
            var go = el('button', 'btn btn-primary me-2', tr('confirm_go', 'Update now'));
            go.type = 'button';
            var cancel = el('button', 'btn btn-outline-secondary', tr('cancel', 'Cancel'));
            cancel.type = 'button';
            cancel.addEventListener('click', function() { box.replaceWith(installBox(data)); });
            box.appendChild(go);
            box.appendChild(cancel);
            go.addEventListener('click', function() {
                go.disabled = cancel.disabled = true;
                fetch('/api/update/install', {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    credentials: 'same-origin',
                    body: JSON.stringify({ version: target, downgrade: !!older })
                }).then(function(r) {
                    return r.json().catch(function() { return {}; }).then(function(j) {
                        if (!r.ok) throw new Error(j.error || ('HTTP ' + r.status));
                        pending(true);
                        box.textContent = '';
                        box.appendChild(stepList('queued'));
                        follow(box);
                    });
                }).catch(function(err) {
                    box.appendChild(el('div', 'alert alert-danger mt-2 mb-0', err.message));
                });
            });
        });
        return box;
    }

    function cmpVersion(a, b) {
        var pa = bare(a).split('.'), pb = bare(b).split('.');
        for (var i = 0; i < 3; i++) {
            var x = parseInt(pa[i], 10) || 0, y = parseInt(pb[i], 10) || 0;
            if (x !== y) return x < y ? -1 : 1;
        }
        return 0;
    }

    function buildModal(data) {
        var root = el('div', 'modal fade');
        root.tabIndex = -1;
        root.setAttribute('aria-hidden', 'true');
        var content = el('div', 'modal-content');
        root.appendChild(el('div', 'modal-dialog modal-dialog-scrollable modal-lg')).appendChild(content);

        var header = el('div', 'modal-header');
        header.appendChild(brandEl('h5', 'modal-title', t.title || 'New vclu version'));
        var x = el('button', 'btn-close');
        x.type = 'button';
        x.setAttribute('data-bs-dismiss', 'modal');
        x.setAttribute('aria-label', t.close || 'Close');
        header.appendChild(x);
        content.appendChild(header);

        var body = el('div', 'modal-body');
        if (data.current) body.appendChild(el('p', 'small text-muted', (t.running || 'Running:') + ' ' + data.current));
        var releases = data.releases || [];
        releases.slice(0, FULL).forEach(function(r) {
            var sec = el('section', 'update-release');
            sec.appendChild(releaseHead(r));
            // *_html fields are rendered and escaped by the server
            if (r.highlights_html) {
                var hl = el('p', 'update-highlights');
                hl.innerHTML = r.highlights_html;
                sec.appendChild(hl);
            }
            if (r.before_update_html && r.before_update_html.length) {
                var warn = el('div', 'update-before');
                warn.appendChild(el('div', 'update-before-title', t.beforeUpdate || 'Before you update'));
                var ul = el('ul');
                r.before_update_html.forEach(function(p) {
                    ul.appendChild(el('li')).innerHTML = p;
                });
                warn.appendChild(ul);
                sec.appendChild(warn);
            }
            if (r.notes_html) {
                var more = el('details', 'update-more');
                more.appendChild(el('summary', null, t.more || 'More'));
                more.appendChild(el('div', 'update-notes')).innerHTML = r.notes_html;
                sec.appendChild(more);
            }
            body.appendChild(sec);
        });
        if (releases.length > FULL) {
            var older = el('section', 'update-release');
            older.appendChild(el('div', 'small text-muted mb-1', t.older || 'Older releases'));
            releases.slice(FULL).forEach(function(r) { older.appendChild(releaseHead(r)); });
            body.appendChild(older);
        }

        var inst = data.install || {};
        body.appendChild(el('h6', 'mt-3', t.howTo || 'How to update'));
        if (inst.allowed) {
            body.appendChild(installBox(data));
        } else if (inst.type === 'docker') {
            body.appendChild(command(t.cmdDocker || 'Docker: pull the new image and create the container again.', CMD_DOCKER));
        } else {
            body.appendChild(command(t.cmdService || 'Installed with install.sh (systemd):', CMD_SERVICE));
            body.appendChild(command(t.cmdDocker || 'Docker: pull the new image and create the container again.', CMD_DOCKER));
        }
        var docs = httpsLink(DOCS_URL, t.docs || 'Update guide');
        body.appendChild(el('p', 'small mb-0')).appendChild(docs);
        content.appendChild(body);

        var footer = el('div', 'modal-footer');
        var hide = el('button', 'btn btn-outline-secondary', t.hide || 'Hide until next version');
        hide.type = 'button';
        hide.addEventListener('click', function() {
            fetch('/api/notifications/mute', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ key: 'update:' + data.latest.version, for: 'forever' })
            }).then(function() {
                document.dispatchEvent(new CustomEvent('vclu:notifications-changed'));
            }).catch(function() { /* the entry stays */ });
            bootstrap.Modal.getOrCreateInstance(root).hide();
        });
        var close = el('button', 'btn btn-primary', t.close || 'Close');
        close.type = 'button';
        close.setAttribute('data-bs-dismiss', 'modal');
        footer.appendChild(hide);
        footer.appendChild(close);
        content.appendChild(footer);

        document.body.appendChild(root);
        return root;
    }

    // Release list from /api/update, read when the modal is first opened. Resolves to whether
    // the modal opened: not before the first check, nor with the check off.
    function open() {
        if (modal) {
            bootstrap.Modal.getOrCreateInstance(modal).show();
            return Promise.resolve(true);
        }
        return fetch('/api/update', { credentials: 'same-origin' })
            .then(function(r) { return r.ok ? r.json() : null; })
            .then(function(data) {
                if (!data || !data.latest || !data.latest.version || !window.bootstrap) return false;
                modal = buildModal(data);
                bootstrap.Modal.getOrCreateInstance(modal).show();
                return true;
            })
            .catch(function() { return false; });
    }

    // After the reload: the result of the update this tab started, as a banner under the top bar
    function banner(st) {
        var header = document.querySelector('.main-content > .topbar');
        if (!header) return;
        var kind = { done: 'alert-success', rolled_back: 'alert-warning', failed: 'alert-danger' }[st.state];
        var text = st.state === 'done' ? tr('result_done', 'Updated to {version}', { version: bare(st.to) })
            : st.state === 'rolled_back' ? tr('result_rolled_back', '{to} did not start; {from} was restored', { to: bare(st.to), from: bare(st.from) })
            : tr('result_failed', 'Update to {version} failed', { version: bare(st.to) });
        var box = el('div', 'update-banner alert mb-0 rounded-0 ' + kind);
        box.setAttribute('role', 'alert');
        box.appendChild(brandEl('span', null, text));
        if (st.error) box.appendChild(el('span', null, ': ' + st.error));
        if (st.log) {
            var more = el('details', 'mt-1');
            more.appendChild(el('summary', null, tr('details', 'Details')));
            more.appendChild(el('pre', 'update-log small mb-0', st.log));
            box.appendChild(more);
        }
        var x = el('button', 'btn-close float-end');
        x.type = 'button';
        x.setAttribute('aria-label', t.close || 'Close');
        x.addEventListener('click', function() { box.remove(); });
        box.insertBefore(x, box.firstChild);
        header.insertAdjacentElement('afterend', box);
    }

    function showResult() {
        var start = Date.now();
        (function tick() {
            getJSON('/api/update/status').then(function(st) {
                if (FINAL[st.state]) {
                    pending(false);
                    banner(st);
                } else if (st.state !== 'idle' && Date.now() - start < GIVE_UP) {
                    setTimeout(tick, 3000);
                } else {
                    pending(false);
                }
            }).catch(function() { reloadWhenUp(function() { pending(false); }); });
        })();
    }

    if (pending()) showResult();

    window.VCLU = window.VCLU || {};
    VCLU.openUpdateModal = open;
})();
