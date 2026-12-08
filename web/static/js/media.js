/**
 * Media: pictures for dashboards (#372). Upload by dropping or choosing a file (a phone offers
 * its camera), list with thumbnails and the places dashboards use each, rename, delete.
 */
(function() {
    'use strict';

    var esc = VCLU.esc;
    var T = {};
    try { T = JSON.parse(document.getElementById('mediaI18n').textContent) || {}; } catch (e) { /* keys shown */ }
    function t(key, values) {
        var s = T['media.' + key] || key;
        return s.replace(/\{(\w+)\}/g, function(m, k) { return values && k in values ? values[k] : m; });
    }

    var items = [];
    var chosen = null;
    var editing = null;

    function size(b) {
        if (b >= 1 << 20) return (b / (1 << 20)).toFixed(1) + ' MB';
        return Math.max(1, Math.round(b / 1024)) + ' kB';
    }

    // what a phone or camera names a file says nothing in Lua: those are left for the user
    var MACHINE_NAME = /^([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{24,}|[\d_ -]+|(img|pxl|dsc|dscn|dcim|mvimg|photo|image|screenshot|whatsapp image|signal|zrzut ekranu)[\W_]*[\d_.\- ]*(at[\d_.\- ]*)?(\(\d+\))?(\.mp)?)$/i;

    // a name from the file's: lowercase, letters and digits, the rest as _; empty for a machine's
    function nameFrom(file) {
        var base = file.replace(/\.[^.]*$/, '').trim();
        if (MACHINE_NAME.test(base)) return '';
        base = base.toLowerCase();
        base = base.normalize ? base.normalize('NFD').replace(/[̀-ͯ]/g, '') : base;
        return base.replace(/ł/g, 'l').replace(/[^a-z0-9_-]+/g, '_').replace(/^_+|_+$/g, '').slice(0, 64);
    }

    function place(u) {
        return u.dashboard + ' / ' + (u.widget === 'theme' ? t('wallpaper') : u.widget);
    }

    function load() {
        VCLU.fetchJSON('/api/media').then(function(data) {
            items = data.items || [];
            document.getElementById('mediaUsage').textContent = t('usage', { used: size(data.total || 0), limit: size(data.limit || 0) });
            var missing = document.getElementById('mediaMissing');
            if (data.missing && data.missing.length) {
                missing.innerHTML = esc(t('missing')) + ' ' + data.missing.map(function(n) {
                    return '<code>media:' + esc(n) + '</code>';
                }).join(', ');
                missing.style.display = '';
            } else {
                missing.style.display = 'none';
            }
            render();
        }).catch(function(err) {
            VCLU.showToast(err.message, 'danger');
        });
    }

    function render() {
        var list = document.getElementById('mediaList');
        document.getElementById('mediaEmpty').style.display = items.length ? 'none' : '';
        list.innerHTML = items.map(function(it, i) {
            var used = it.usedIn && it.usedIn.length
                ? it.usedIn.map(function(u) { return '<li>' + esc(place(u)) + '</li>'; }).join('')
                : '<li class="text-muted">' + esc(t('unused')) + '</li>';
            return '<div class="col-12 col-sm-6 col-lg-4 col-xxl-3"><div class="card h-100">' +
                '<a href="' + esc(it.url) + '" target="_blank" rel="noopener" class="d-block bg-body-tertiary text-center">' +
                    '<img src="' + esc(it.url) + '" alt="' + esc(it.description || it.name) + '" loading="lazy" ' +
                    'style="max-width: 100%; height: 160px; object-fit: contain;"></a>' +
                '<div class="card-body p-2 small">' +
                    '<div class="d-flex justify-content-between align-items-start gap-1">' +
                        '<code class="text-break">media:' + esc(it.name) + '</code>' +
                        '<span class="text-muted text-nowrap">' + esc(it.width + '×' + it.height) + ', ' + esc(size(it.size)) + '</span>' +
                    '</div>' +
                    (it.description ? '<div class="mt-1">' + esc(it.description) + '</div>' : '') +
                    '<div class="mt-1 text-muted">' + esc(t('used_in')) + ':</div><ul class="mb-0 ps-3">' + used + '</ul>' +
                '</div>' +
                '<div class="card-footer p-2 d-flex gap-1">' +
                    '<button class="btn btn-sm btn-outline-secondary" data-act="copy" data-i="' + i + '" title="' + esc(t('copy')) + '"><i class="bi bi-clipboard"></i></button>' +
                    '<button class="btn btn-sm btn-outline-secondary" data-act="edit" data-i="' + i + '" title="' + esc(t('edit')) + '"><i class="bi bi-pencil"></i></button>' +
                    '<button class="btn btn-sm btn-outline-danger ms-auto" data-act="delete" data-i="' + i + '" title="' + esc(t('delete')) + '"><i class="bi bi-trash"></i></button>' +
                '</div></div></div>';
        }).join('');
    }

    function choose(file) {
        if (!file) return;
        chosen = file;
        document.getElementById('mediaDropText').textContent = file.name + ' (' + size(file.size) + ')';
        var name = document.getElementById('mediaName');
        if (!name.value) name.value = nameFrom(file.name);
        if (!name.value) name.focus();
        document.getElementById('mediaUploadBtn').disabled = false;
    }

    // A picture over MAX_SIDE is scaled down here first, upright as its camera noted, so the
    // board decodes less; the server still writes every picture again. On any failure: the file.
    var MAX_SIDE = 2048;
    function shrink(file) {
        if (!window.createImageBitmap || !/^image\/(jpeg|png|webp)$/.test(file.type)) return Promise.resolve(file);
        return createImageBitmap(file, { imageOrientation: 'from-image' }).then(function(bmp) {
            var scale = MAX_SIDE / Math.max(bmp.width, bmp.height);
            if (scale >= 1) {
                bmp.close();
                return file;
            }
            var canvas = document.createElement('canvas');
            canvas.width = Math.max(1, Math.round(bmp.width * scale));
            canvas.height = Math.max(1, Math.round(bmp.height * scale));
            var ctx = canvas.getContext('2d');
            ctx.drawImage(bmp, 0, 0, canvas.width, canvas.height);
            bmp.close();
            var type = file.type !== 'image/jpeg' && hasAlpha(ctx, canvas.width, canvas.height) ? 'image/png' : 'image/jpeg';
            return new Promise(function(resolve) {
                canvas.toBlob(function(blob) {
                    resolve(blob ? new File([blob], file.name.replace(/\.[^.]*$/, '') + (type === 'image/png' ? '.png' : '.jpg'), { type: type }) : file);
                }, type, 0.9);
            });
        }).catch(function() { return file; });
    }

    function hasAlpha(ctx, w, h) {
        var px = ctx.getImageData(0, 0, w, h).data;
        for (var i = 3; i < px.length; i += 4) {
            if (px[i] < 255) return true;
        }
        return false;
    }

    function upload(replace) {
        if (!chosen) return;
        var field = document.getElementById('mediaName');
        field.value = field.value.trim();
        if (!field.reportValidity()) return;
        var name = field.value;
        if (!replace && items.some(function(it) { return it.name === name; })) {
            if (!confirm(t('replace_confirm', { name: name }))) return;
            replace = true;
        }
        var btn = document.getElementById('mediaUploadBtn');
        btn.disabled = true;
        btn.innerHTML = '<span class="spinner-border spinner-border-sm"></span> ' + esc(t('uploading'));
        var desc = document.getElementById('mediaDesc').value;
        var max = (window.mediaMaxUploadMB || 10) * (1 << 20);
        shrink(chosen).then(function(file) {
            // over the server's limit (an original that could not be shrunk) it is not sent
            if (file.size > max) throw new Error(t('too_large', { max: max >> 20 }));
            var fd = new FormData();
            fd.append('file', file);
            fd.append('name', name);
            fd.append('description', desc);
            if (replace) fd.append('replace', '1');
            return VCLU.fetchJSON('/api/media', { method: 'POST', body: fd });
        }).then(function() {
            VCLU.showToast(t('uploaded'), 'success');
            chosen = null;
            document.getElementById('mediaForm').reset();
            document.getElementById('mediaFile').value = '';
            document.getElementById('mediaDropText').textContent = t('drop');
            load();
        }).catch(function(err) {
            VCLU.showToast(err.message, 'danger');
        }).then(function() {
            btn.disabled = !chosen;
            btn.innerHTML = '<i class="bi bi-upload"></i> ' + esc(t('upload'));
        });
    }

    function remove(it) {
        var used = it.usedIn || [];
        var msg = used.length
            ? t('delete_used', { name: 'media:' + it.name, places: used.map(function(u) { return '- ' + place(u); }).join('\n') })
            : t('delete_confirm', { name: 'media:' + it.name });
        if (!confirm(msg)) return;
        var url = '/api/media/' + encodeURIComponent(it.name) + (used.length ? '?force=1' : '');
        VCLU.fetchJSON(url, { method: 'DELETE' }).then(function() {
            VCLU.showToast(t('deleted'), 'success');
            load();
        }).catch(function(err) {
            VCLU.showToast(err.message, 'danger');
            load();
        });
    }

    function edit(it) {
        editing = it;
        document.getElementById('mediaEditName').value = it.name;
        document.getElementById('mediaEditDesc').value = it.description || '';
        bootstrap.Modal.getOrCreateInstance(document.getElementById('mediaEditModal')).show();
    }

    function saveEdit() {
        if (!editing) return;
        var body = {
            name: document.getElementById('mediaEditName').value.trim(),
            description: document.getElementById('mediaEditDesc').value
        };
        VCLU.fetchJSON('/api/media/' + encodeURIComponent(editing.name), {
            method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body)
        }).then(function() {
            bootstrap.Modal.getOrCreateInstance(document.getElementById('mediaEditModal')).hide();
            load();
        }).catch(function(err) {
            VCLU.showToast(err.message, 'danger');
        });
    }

    function copy(it) {
        var text = 'media:' + it.name;
        var done = function() { VCLU.showToast(t('copied') + ': ' + text, 'success'); };
        if (navigator.clipboard && window.isSecureContext) {
            navigator.clipboard.writeText(text).then(done);
            return;
        }
        // the panel over plain http on the LAN has no clipboard API
        var ta = document.createElement('textarea');
        ta.value = text;
        document.body.appendChild(ta);
        ta.select();
        try { document.execCommand('copy'); done(); } catch (e) { prompt('', text); }
        ta.remove();
    }

    document.addEventListener('DOMContentLoaded', function() {
        document.getElementById('mediaRules').textContent = t('rules', { max: window.mediaMaxUploadMB || 10 });
        var drop = document.getElementById('mediaDrop');
        document.getElementById('mediaFile').addEventListener('change', function(e) { choose(e.target.files[0]); });
        ['dragenter', 'dragover'].forEach(function(ev) {
            drop.addEventListener(ev, function(e) { e.preventDefault(); drop.classList.add('border-primary'); });
        });
        ['dragleave', 'drop'].forEach(function(ev) {
            drop.addEventListener(ev, function(e) { e.preventDefault(); drop.classList.remove('border-primary'); });
        });
        drop.addEventListener('drop', function(e) {
            if (e.dataTransfer && e.dataTransfer.files.length) choose(e.dataTransfer.files[0]);
        });
        document.getElementById('mediaUploadBtn').addEventListener('click', function() { upload(false); });
        document.getElementById('mediaEditSave').addEventListener('click', saveEdit);
        document.getElementById('mediaList').addEventListener('click', function(e) {
            var b = e.target.closest('button[data-act]');
            if (!b) return;
            var it = items[+b.getAttribute('data-i')];
            if (!it) return;
            if (b.getAttribute('data-act') === 'copy') copy(it);
            else if (b.getAttribute('data-act') === 'edit') edit(it);
            else if (b.getAttribute('data-act') === 'delete') remove(it);
        });
        load();
    });
})();
