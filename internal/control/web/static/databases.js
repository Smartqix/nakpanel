/* Databases: connection details, storage and the forms of one website. */
(function () {
  "use strict";
  var ui = window.NakpanelUI, kit = ui.kit, fetch = ui.fetch;
  var claim = kit.claim, clearSensitiveInputs = kit.clearSensitiveInputs, closeDialog = kit.closeDialog,
    csrfToken = kit.csrfToken, each = kit.each, later = kit.later, lifetime = kit.lifetime, openDialog = kit.openDialog,
    setFormBusy = kit.setFormBusy;

  function initDatabaseRefresh(root) {
    var panel = root && root.matches && root.matches('[data-np-domain-databases]') ? root : (root || document).querySelector('[data-np-domain-databases]');
    if (!panel || !claim(panel, 'database')) return;
    var signal = lifetime(panel);
    var attempts = 0;
    async function refresh() {
      if (signal.aborted || document.querySelector('[data-np-domain-databases]') !== panel) return;
      if (++attempts > 150) {
        var feedback = panel.querySelector('[data-np-db-feedback]');
        if (feedback) { feedback.hidden = false; feedback.textContent = 'Still processing. Refresh this page to check again; do not create a duplicate database.'; }
        return;
      }
      var pending = false;
      if (!document.hidden && !panel.querySelector('dialog[open]')) {
        try {
          var response = await fetch(panel.dataset.npDbStatusUrl, {credentials: 'same-origin', cache: 'no-store', headers: {'Accept': 'application/json'}, signal:signal});
          if (response.redirected || response.status === 401 || response.status === 403 || response.status === 404) {
            var feedback = panel.querySelector('[data-np-db-feedback]');
            if (feedback) {feedback.hidden=false;feedback.textContent='Status checks stopped. Refresh this page to check your session and database access.';}
            return;
          }
          if (!response.ok) throw new Error('Database status is temporarily unavailable.');
          var payload = await response.json();
          if (signal.aborted || document.querySelector('[data-np-domain-databases]') !== panel) return;
          var changed = false;
          (payload.databases || []).forEach(function(database) {
            var row = panel.querySelector('[data-np-db-id="'+database.id+'"]');
            if (!row || row.dataset.npDbState !== database.status) changed = true;
            var updating = database.credential_state === 'updating' || database.credential_state === 'unknown';
            if (updating || database.status === 'pending' || database.status === 'provisioning') pending = true;
            if (row) {
              each('.np-domain-db-actions button',row,function(button){if (!button.closest('dialog')) button.disabled=updating;});
              var state = row.querySelector('.np-domain-db-state small');
              if (state && database.status === 'active') state.textContent=updating?'Updating credentials...':database.credential_state==='failed'?'Password change failed. Contact your provider.':'Ready to connect';
            }
          });
          if (changed) {if (await reloadDatabasePanel() !== false) return; pending=true;}
        } catch (_) {pending=true;}
      } else {pending=true;}
      if (pending) later(panel, refresh, 2000);
    }
    later(panel, refresh, 600);
  }

  async function reloadDatabasePanel() {
    var panel = document.querySelector('[data-np-domain-databases]');
    if (!panel || panel.querySelector('dialog[open]')) return false;
    var signal = lifetime(panel);
    var response = await fetch(window.location.href, {credentials:'same-origin',cache:'no-store',headers:{Accept:'text/html'},signal:signal});
    if (!response.ok || response.redirected) throw new Error('Refresh this page to see the latest database status.');
    var next = new DOMParser().parseFromString(await response.text(),'text/html').querySelector('[data-np-domain-databases]');
    if (!next) throw new Error('Refresh this page to see the latest database status.');
    if (!panel.isConnected || signal.aborted || panel.querySelector('dialog[open]')) return false;
    ui.lifecycle.unmount(panel);
    panel.replaceWith(next);
    ui.lifecycle.mount(next);
    return true;
  }

  async function submitDomainDatabase(form) {
    if (form.dataset.npSubmitting === 'true') return;
    var pageSignal = lifetime(document.querySelector('#main-content') || form);
    var error = form.querySelector('[data-np-db-form-error]');
    if (new URL(form.action).pathname === '/databases' && !form.querySelector('[name="idempotency_key"]')) {
      var requestKey = document.createElement('input');
      requestKey.type = 'hidden'; requestKey.name = 'idempotency_key'; requestKey.value = window.crypto.randomUUID();
      form.appendChild(requestKey);
    }
    var body = new URLSearchParams(new FormData(form));
    form.dataset.npSubmitting = 'true';
    setFormBusy(form,true);
    if (error) error.hidden = true;
    try {
      var response = await fetch(form.action,{method:'POST',credentials:'same-origin',body:body,headers:{'X-Nakpanel-SPA':'true','X-Nakpanel-CSRF':csrfToken(),'Accept':'application/json'},signal:pageSignal});
      var payload = await response.json();
      if (pageSignal.aborted) return;
      if (!response.ok || !payload.ok) throw new Error(payload.error || 'The database operation could not be completed.');
      var dialog = form.closest('dialog');
      if (!form.dataset.npDismissed) {
        if (dialog) closeDialog(dialog);
        else clearSensitiveInputs(form);
      }
      var refreshFailed = false;
      try {refreshFailed = await reloadDatabasePanel() === false;} catch (_) {refreshFailed = true;}
      if (pageSignal.aborted) return;
      var feedback = document.querySelector('[data-np-db-feedback]');
      if (feedback) {
        feedback.hidden=false;
        feedback.textContent=(payload.notice || 'Change started. The database status updates here.') +
          (refreshFailed ? ' The operation was accepted, but the list could not refresh. Refresh this page to check progress; do not submit again.' : '');
      }
    } catch (failure) {
      if (pageSignal.aborted) return;
      if (form.dataset.npDismissed) {
        error = document.querySelector('[data-np-db-feedback]');
        if (error) {
          error.hidden = false;
          error.textContent = failure.message;
        }
        return;
      }
      if (error) {
        error.hidden=false;
        error.textContent=failure.message;
        error.tabIndex = -1;
        error.focus();
      }
    } finally {
      delete form.dataset.npDismissed;
      form.dataset.npSubmitting = 'false';
      setFormBusy(form,false);
    }
  }

  function setPasswordVisibility(form, reveal) {
    var password = form.querySelector('[data-np-db-password]');
    var toggle = form.querySelector('[data-np-db-reveal]');
    password.type = reveal ? 'text' : 'password';
    toggle.title = reveal ? 'Hide password' : 'Show password';
    toggle.setAttribute('aria-label', toggle.title);
  }

  kit.onDialog('close', function (dialog) {
    var form = dialog.querySelector('[data-np-domain-db-form]');
    if (!form) return;
    form.reset();
    if (form.dataset.npSubmitting === 'true') form.dataset.npDismissed = 'true';
    delete form.dataset.npUserEdited;
    var key = form.querySelector('[name="idempotency_key"]');
    if (key) key.remove();
    setPasswordVisibility(form, false);
    form.querySelector('[data-np-db-password-help]').textContent = '';
    form.querySelector('[data-np-db-form-error]').hidden = true;
  });

  function generateDatabasePassword() {
    var bytes = new Uint8Array(24);
    window.crypto.getRandomValues(bytes);
    return Array.from(bytes,function(value){return 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_'[value & 63];}).join('');
  }

  function databaseStorageReport(storage) {
    var size = ui.format.size;
    var lines = ['Tables: ' + storage.tables, 'Data: ' + size(storage.data_bytes), 'Indexes: ' + size(storage.index_bytes),
      'Total: ' + size(storage.data_bytes + storage.index_bytes)];
    if (!storage.tables) lines.push('', 'No base tables yet.');
    else {
      lines.push('', 'Largest tables (including indexes)');
      storage.largest.forEach(function (item) {
        lines.push(size(item.bytes) + '  ' + JSON.stringify(item.table));
      });
    }
    return lines.join('\n');
  }

  var databaseDialogRequests = new WeakMap();

  async function openDatabaseConnection(button) {
    var dialog = document.getElementById('database-connection-dialog');
    var format = dialog.querySelector('[data-np-db-format]');
    var output = dialog.querySelector('[data-np-db-connection-output]');
    var help = dialog.querySelector('[data-np-db-connection-help]');
    var copy = dialog.querySelector('[data-np-db-copy-example]');
    var support = button.closest('[data-np-db-support]').dataset.npDbSupport;
    var id = button.dataset.npDbConnection;
    var controller = new AbortController();
    var signal = controller.signal;
    var version = 0;
    var previous = databaseDialogRequests.get(dialog);
    if (previous) previous.abort();
    databaseDialogRequests.set(dialog,controller);
    dialog.addEventListener('close', function () {
      if (!dialog.open) controller.abort();
    }, {signal:signal});
    format.value = 'summary';
    format.disabled = copy.disabled = true;
    help.textContent = '';
    output.textContent = 'Loading connection details…';
    if (!openDialog(dialog.id, button)) return;

    async function read(action) {
      var url = '/databases/' + id + '/' + action + (parseInt(support,10)>0 ? '?support_customer_id='+encodeURIComponent(support) : '');
      var response = await fetch(url,{credentials:'same-origin',headers:{Accept:'application/json'},signal:signal});
      var payload = await response.json();
      if (!response.ok || payload.ok === false || String(payload.database_id) !== id) throw new Error();
      return payload;
    }
    try {
      var info = await read('connection');
      if (signal.aborted) return;
      var wordpress = format.querySelector && format.querySelector('option[value="wordpress"]');
      if (wordpress) wordpress.disabled = wordpress.hidden = info.engine === 'pgsql';
      format.disabled = false;
      var examples = {
        summary:'Database: ' + info.database + '\nUser: ' + info.username + '\nHost: ' + info.host + (info.port ? '\nPort: ' + info.port : '\nSocket: ' + info.socket),
        laravel:info.laravel, wordpress:info.wordpress, pdo:info.pdo
      };
      async function show() {
        var current = ++version;
        var mode = format.value;
        copy.disabled = mode === 'storage';
        if (mode !== 'storage') {
          output.textContent = examples[mode];
          help.textContent = mode === 'summary' ? 'Use the password saved when creating the database. Reset it only if it is lost.' :
            'Replace YOUR_DATABASE_PASSWORD in your application. Keep passwords out of version control.';
          return;
        }
        output.textContent = 'Checking storage for ' + info.database + '…';
        help.textContent = '';
        try {
          var snapshot = await read('storage');
          if (signal.aborted || current !== version) return;
          output.textContent = info.database + '\n' + databaseStorageReport(snapshot.storage);
          help.textContent = info.engine === 'pgsql' ? 'PostgreSQL table and index sizes cover the public schema.' : 'MariaDB estimates for base tables only. Export sizes can differ. Open phpMyAdmin to import or export data.';
          copy.disabled = false;
        } catch (_) {
          if (signal.aborted || current !== version) return;
          output.textContent = 'Storage unavailable for ' + info.database + '.';
          help.textContent = 'Select this view again to retry or ask your provider to check database ownership.';
        }
      }
      format.addEventListener('change',show,{signal:signal});
      copy.addEventListener('click',async function () {
        var current = version;
        try {
          await navigator.clipboard.writeText(output.textContent);
          if (!signal.aborted && current === version) help.textContent = 'Copied. Example passwords are placeholders.';
        } catch (_) {
          if (!signal.aborted && current === version) help.textContent = 'Select and copy the text above manually.';
        }
      },{signal:signal});
      show();
    } catch (_) {
      if (!signal.aborted) output.textContent = 'Connection details are unavailable. Close this dialog and try again.';
    }
  }

  document.addEventListener("input", function (event) {
    var form = event.target.closest(".np-domain-db-create-form");
    if (form) {
      // A retry of unchanged input keeps its key. An edited request is a new operation.
      var key = form.querySelector('[name="idempotency_key"]');
      if (key) key.remove();
    }
    if (event.target.matches('[data-np-db-password]')) {
      event.target.form.querySelector('[data-np-db-password-help]').textContent = '';
    }
    if (!form) return;
    if (event.target.name === "db_user") form.dataset.npUserEdited = "true";
    if (event.target.name === "db_name" && form.dataset.npUserEdited !== "true") form.elements.db_user.value = event.target.value.toLowerCase();
  });

  document.addEventListener("submit", function (event) {
    var form = event.target.closest("[data-np-domain-db-form]");
    if (!form) return;
    event.preventDefault();
    submitDomainDatabase(form);
  });

  document.addEventListener("click", async function (event) {
    var button = event.target.closest("[data-np-db-generate], [data-np-db-copy], [data-np-db-reveal], [data-np-db-connection]");
    if (!button) return;
    if (button.hasAttribute("data-np-db-connection")) {
      await openDatabaseConnection(button);
      return;
    }
    var form = button.closest("form");
    var password = form.querySelector("[data-np-db-password]");
    var help = form.querySelector("[data-np-db-password-help]");
    if (button.hasAttribute("data-np-db-generate")) {
      password.value = generateDatabasePassword();
      password.dispatchEvent(new Event('input', {bubbles:true}));
      help.textContent = "Password generated. Copy and save it before submitting.";
    }
    if (button.hasAttribute("data-np-db-reveal")) {
      setPasswordVisibility(form, password.type === 'password');
    }
    if (button.hasAttribute("data-np-db-copy")) {
      try {
        if (!password.value) {
          help.textContent = "Enter or generate a password first.";
          password.focus();
          return;
        }
        await navigator.clipboard.writeText(password.value);
        help.textContent = "Password copied. Store it securely.";
      } catch (_) {
        help.textContent = "Reveal and select the password to copy it manually.";
      }
    }
  });

  kit.start(initDatabaseRefresh);
})();
