/**
 * New-version modal, opened from the notification bell as VCLU.openUpdateModal().
 * Release notes arrive as notes_html, already escaped and rendered by the server.
 * Where the updater is installed an admin can update from here (#199): a progress window
 * follows /api/update/status, then /api/health while vclu restarts; the result goes to the bell.
 */
(function() {
    'use strict';

    var script = document.getElementById('updateNoticeScript');
    var t = (script && script.dataset) || {};
    var i18n = {};
    try {
        i18n = JSON.parse(document.getElementById('updateI18n').textContent) || {};
    } catch (err) { /* English fallbacks */ }
    var notifyTexts = {}; // notify.update.* name the results, as the bell does
    try {
        notifyTexts = JSON.parse(document.getElementById('notifyI18n').textContent) || {};
    } catch (err) { /* English fallbacks */ }
    var DOCS_URL = 'https://docs.vclu.pl/docs/getting-started/upgrade/';
    var CMD_SERVICE = 'curl -sSL https://raw.githubusercontent.com/Domktorymysli/vclu/main/deploy/update.sh | sudo bash';
    var CMD_DOCKER = 'docker compose pull && docker compose up -d';
    // steps of the progress window; the updater's states map onto the first three
    var STEPS = ['fetch', 'backup', 'install', 'restart', 'up'];
    var STATE_STEP = { idle: 0, queued: 0, download: 0, verify: 0, backup: 1, install: 2, restart: 3 };
    var FINAL = { done: true, rolled_back: true, restore_failed: true, failed: true };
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

    // Resolves to the JSON, or rejects with the HTTP status (0: no answer)
    function getJSON(url) {
        return fetch(url, { credentials: 'same-origin', cache: 'no-store' }).then(function(r) {
            if (!r.ok) throw { status: r.status };
            return r.json();
        }, function() { throw { status: 0 }; });
    }

    function resultText(st) {
        var key = 'notify.update.' + st.state;
        var fallback = { done: 'Updated to vclu {version}', rolled_back: 'Update to {version} rolled back',
            restore_failed: 'Update to {version} rolled back; the configuration of {from} was not restored',
            failed: 'Update to {version} failed' }[st.state] || 'Update to {version} failed';
        var text = notifyTexts[key] || fallback;
        var v = { version: bare(st.to), from: bare(st.from) };
        return text.replace(/\{(\w+)\}/g, function(m, k) { return k in v ? v[k] : m; });
    }

    // The progress window: the update modal's content replaced by steps, open until the end.
    // The updater's status while vclu answers, /api/health while it restarts.
    function progress(root, target) {
        var content = root.querySelector('.modal-content');
        var busy = true;
        root.addEventListener('hide.bs.modal', function(ev) { if (busy) ev.preventDefault(); });
        root.addEventListener('hidden.bs.modal', function() {
            if (!busy) { root.remove(); modal = null; }
        });
        content.textContent = '';
        var header = el('div', 'modal-header');
        header.appendChild(brandEl('h5', 'modal-title', tr('progress_title', 'Updating vclu to {version}', { version: bare(target) })));
        content.appendChild(header);
        var body = el('div', 'modal-body');
        var list = el('ul', 'update-progress list-unstyled mb-2');
        var note = el('div', 'small text-muted', tr('progress_keep_open', 'Keep this window open; it closes by itself.'));
        var extra = el('div');
        body.appendChild(list);
        body.appendChild(note);
        body.appendChild(extra);
        content.appendChild(body);
        var footer = el('div', 'modal-footer d-none');
        content.appendChild(footer);

        var labels = {
            fetch: tr('pstep_fetch', 'Downloading and checking the release'),
            backup: tr('pstep_backup', 'Backup'),
            install: tr('pstep_install', 'Installing'),
            restart: tr('pstep_restart', 'vclu is restarting'),
            up: tr('pstep_up', 'vclu runs - version {version}', { version: bare(target) })
        };
        function render(at, failed) {
            list.textContent = '';
            STEPS.forEach(function(step, i) {
                var li = el('li', 'd-flex align-items-center gap-2 mb-1');
                var icon;
                if (failed && i === at) icon = el('i', 'bi bi-x-circle-fill text-danger');
                else if (i < at || (i === at && at === STEPS.length - 1 && !failed && !busy)) icon = el('i', 'bi bi-check-circle-fill text-success');
                else if (i === at) icon = el('span', 'spinner-border spinner-border-sm text-primary');
                else icon = el('i', 'bi bi-circle text-muted');
                icon.setAttribute('aria-hidden', 'true');
                li.appendChild(icon);
                li.appendChild(brandEl('span', i === at ? 'fw-semibold' : (i > at ? 'text-muted' : ''), labels[step]));
                list.appendChild(li);
            });
        }
        function closable(buttonText, onClick) {
            busy = false;
            note.remove();
            footer.classList.remove('d-none');
            footer.textContent = '';
            var b = el('button', 'btn btn-primary', buttonText);
            b.type = 'button';
            b.addEventListener('click', onClick || function() { bootstrap.Modal.getOrCreateInstance(root).hide(); });
            footer.appendChild(b);
        }
        function fail(at, st) {
            busy = false;
            render(at, true);
            extra.textContent = '';
            extra.appendChild(brandEl('div', 'alert alert-danger mb-2', st ? resultText(st) : tr('result_title_failed', 'The update did not finish')));
            if (st && st.error) extra.appendChild(el('div', 'small mb-2', st.error));
            if (st && st.log) {
                var more = el('details');
                more.appendChild(el('summary', null, tr('details', 'Details')));
                more.appendChild(el('pre', 'update-log small mb-0', st.log));
                extra.appendChild(more);
            }
            closable(t.close || 'Close');
        }
        var start = Date.now();
        var at = 0;
        var wentDown = false;
        var boot = null; // /api/health's id of the running process: another one is the restarted vclu
        function readBoot() {
            return getJSON('/api/health').then(function(h) { if (boot === null && h.boot) boot = h.boot; }, function() {});
        }
        readBoot();
        render(at);

        // The new version answers: back to the page with a live session, else to the login
        // vclu answers again: wait for the updater's result, then back to the page (or the
        // login, when the session went with the restart)
        function up() {
            var until = Date.now() + 5 * 60 * 1000;
            render(STEPS.length - 1);
            (function poll() {
                getJSON('/api/update/status').then(function(st) {
                    if (FINAL[st.state] && st.state !== 'done') return fail(STEPS.length - 1, st);
                    if (st.state === 'done' || Date.now() > until) {
                        busy = false;
                        render(STEPS.length - 1);
                        return setTimeout(function() { location.reload(); }, 1500);
                    }
                    setTimeout(poll, 2000);
                }, function(e) {
                    if (e.status === 401 || e.status === 403 || Date.now() > until) {
                        busy = false;
                        render(STEPS.length - 1);
                        extra.appendChild(el('div', 'small text-muted', tr('to_login', 'Log in again to continue...')));
                        return setTimeout(function() { location.href = '/login'; }, 1500);
                    }
                    setTimeout(poll, 3000); // the web server is up, the rest still starting
                });
            })();
        }
        function giveUp() {
            fail(at, null);
            extra.appendChild(el('div', 'alert alert-warning mb-0', tr('no_answer',
                'vclu has not answered for 10 minutes. Check it over ssh: sudo journalctl -u vclu-update -u vclu')));
        }

        (function tick() {
            if (Date.now() - start > GIVE_UP) return giveUp();
            if (boot === null && !wentDown) readBoot(); // the first read did not get it
            if (!wentDown) {
                getJSON('/api/update/status').then(function(st) {
                    if (FINAL[st.state]) {
                        if (st.state === 'done') return up();
                        return fail(Math.max(at, 3), st);
                    }
                    at = Math.max(at, STATE_STEP[st.state] || 0);
                    render(at);
                    setTimeout(tick, 2000);
                }, function() {
                    // no answer or another process without our session: vclu restarts
                    wentDown = true;
                    at = Math.max(at, 3);
                    render(at);
                    setTimeout(tick, 3000);
                });
                return;
            }
            getJSON('/api/health').then(function(h) {
                // another process answers: the restart is over; up() waits for the result
                if (boot !== null && h.boot && h.boot !== boot) return up();
                // the same process (or one not known): its status tells
                getJSON('/api/update/status').then(function(st) {
                    if (FINAL[st.state]) return st.state === 'done' ? up() : fail(3, st);
                    wentDown = !STATE_STEP.hasOwnProperty(st.state) || st.state === 'restart';
                    setTimeout(tick, 3000);
                }, function(e) {
                    // without our session: a new process
                    if (e.status === 401 || e.status === 403) return up();
                    setTimeout(tick, 3000);
                });
            }, function() { setTimeout(tick, 3000); });
        })();
    }

    // "Update to X.Y.Z" and its confirmation; the progress window follows
    function installBox(data) {
        var target = 'v' + bare(data.latest.version);
        var box = el('div', 'update-install mb-3');
        var btn = el('button', 'btn btn-primary', tr('install_button', 'Update to {version}', { version: bare(target) }));
        btn.type = 'button';
        box.appendChild(btn);
        btn.addEventListener('click', function() {
            box.textContent = '';
            var warn = el('div', 'alert alert-warning');
            warn.appendChild(brandEl('div', null, tr('confirm',
                'vclu will restart; lights and automations keep working on the CLUs, vclu automations stop for about a minute.')));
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
                    body: JSON.stringify({ version: target })
                }).then(function(r) {
                    return r.json().catch(function() { return {}; }).then(function(j) {
                        if (!r.ok) throw new Error(j.error || ('HTTP ' + r.status));
                        progress(box.closest('.modal'), target);
                    });
                }).catch(function(err) {
                    go.disabled = cancel.disabled = false;
                    box.appendChild(el('div', 'alert alert-danger mt-2 mb-0', err.message));
                });
            });
        });
        return box;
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

    // After a reload during an update: the progress window again, at its step
    function resume() {
        if (!window.bootstrap || !document.getElementById('updateI18n')) return;
        getJSON('/api/update/status').then(function(st) {
            if (!st || !STATE_STEP.hasOwnProperty(st.state) || st.state === 'idle' || !st.to) return;
            var root = el('div', 'modal fade');
            root.tabIndex = -1;
            root.setAttribute('aria-hidden', 'true');
            root.appendChild(el('div', 'modal-dialog modal-dialog-scrollable modal-lg')).appendChild(el('div', 'modal-content'));
            document.body.appendChild(root);
            modal = root;
            progress(root, 'v' + bare(st.to));
            bootstrap.Modal.getOrCreateInstance(root, { backdrop: 'static', keyboard: false }).show();
        }, function() { /* no update, or not an admin */ });
    }
    // after load: bootstrap.js may come after this script
    if (document.readyState === 'complete') resume();
    else window.addEventListener('load', resume);

    window.VCLU = window.VCLU || {};
    VCLU.openUpdateModal = open;
})();
