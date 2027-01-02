(function () {
  'use strict';
  function running(state) { return ['queued','discovering','copying','verifying'].includes(state); }
  function count(value) { return Number.isSafeInteger(value) && value >= 0 ? String(value) : '0'; }
  if (typeof module !== 'undefined' && module.exports) module.exports = {running:running, count:count};
  if (typeof document === 'undefined') return;
  function request(url, options) {
    if (window.NakpanelUI) return window.NakpanelUI.fetch(url, options);
    return fetch(url, options);
  }
  var mounted = new WeakSet();
  function mount(scope) {
    scope.querySelectorAll('[data-mail-import-source]').forEach(function (form) {
      if (mounted.has(form)) return; mounted.add(form);
      var signal = window.NakpanelUI && window.NakpanelUI.lifecycle ? window.NakpanelUI.lifecycle.signal(form) : new AbortController().signal;
      var type = form.querySelector('[name=source_kind]'), button = form.querySelector('button[type=submit]');
      function mode() {
        form.querySelectorAll('[data-mail-source]').forEach(function (group) {
          group.hidden = group.getAttribute('data-mail-source') !== type.value;
          group.querySelectorAll('input').forEach(function (field) { field.disabled = group.hidden;
            field.required = !group.hidden;
            if (group.hidden && (field.type === 'password' || field.type === 'file')) field.value = ''; });
        });
      }
      type.addEventListener('change', mode); mode();
      var dialog = form.closest('dialog'), generation = 0;
      if (dialog) dialog.addEventListener('close', function () {
        generation++;
        if (dialog.open) return;
        form.reset(); mode();
        form.querySelector('[data-mail-import-form-error]').hidden = true;
      });
      form.addEventListener('submit', function (event) {
        event.preventDefault(); if (form.dataset.pending === 'true') return;
        var ticket = ++generation;
        form.dataset.pending = 'true'; button.disabled = true; button.textContent = 'Checking source...';
        var error = form.querySelector('[data-mail-import-form-error]'); error.hidden = true;
        request(form.action, {method:'POST',body:new FormData(form),credentials:'same-origin',headers:{'X-Nakpanel-SPA':'true','X-Nakpanel-CSRF':form.querySelector('[name=csrf_token]').value},signal:signal})
          .then(function (response) { return response.json(); })
          .then(function (data) { if (signal.aborted || generation !== ticket || dialog && !dialog.open || form.isConnected === false) return; if (!data.ok) throw new Error(data.error || 'Source could not be checked.'); window.location.assign(data.redirect); })
          .catch(function (failure) { if (signal.aborted || generation !== ticket || dialog && !dialog.open) return;
            error.textContent = failure instanceof SyntaxError ? 'No response from the import service. Check import history before trying again.' : failure.message || 'Connection failed. Your entries are preserved.'; error.hidden = false; error.focus(); })
          .finally(function () { form.dataset.pending = 'false'; button.disabled = false; button.textContent = 'Check source and review'; });
      });
    });
    scope.querySelectorAll('[data-np-mail-import-progress]').forEach(function (panel) {
      if (mounted.has(panel)) return; mounted.add(panel);
      var timer, attempts = 0, closed = false, state = panel.getAttribute('data-state');
      var signal = window.NakpanelUI && window.NakpanelUI.lifecycle ? window.NakpanelUI.lifecycle.signal(panel) : new AbortController().signal;
      signal.addEventListener('abort', function () { closed = true;window.clearTimeout(timer); }, {once:true});
      var refreshButton = panel.querySelector('[data-mail-import-refresh]');
      function refresh() {
        if (closed) return;
        window.clearTimeout(timer); refreshButton.disabled = true;
        request(panel.getAttribute('data-status-url'), {credentials:'same-origin',headers:{Accept:'application/json'},signal:signal})
          .then(function (response) { if (!response.ok) throw new Error('Could not refresh. Sign in again if your session expired.'); return response.json(); })
          .then(function (data) {
            if (closed) return; var item = data.import;
            panel.querySelectorAll('[data-mail-import-count]').forEach(function (node) { node.textContent = count(item[node.getAttribute('data-mail-import-count')]); });
            panel.querySelector('[data-mail-import-state]').textContent = String(item.state).replaceAll('_',' ');
            var error = panel.querySelector('[data-mail-import-error]'); error.textContent = item.last_error || ''; error.hidden = !item.last_error;
            // A different state may change the available actions, even after a manual refresh.
            if (item.state !== state && !(running(item.state) && running(state))) {
              if (window.NakpanelUI && window.NakpanelUI.refresh) window.NakpanelUI.refresh();
              else window.location.reload();
              return;
            }
            if (running(item.state) && ++attempts < 120) timer = window.setTimeout(refresh, 2000);
          }).catch(function (failure) { if (closed) return; var error = panel.querySelector('[data-mail-import-error]');error.textContent = failure.message;error.hidden = false; })
          .finally(function () { if (!closed) refreshButton.disabled = false; });
      }
      refreshButton.addEventListener('click', function () { attempts = 0;refresh(); });
      window.addEventListener('pagehide', function () { closed = true;window.clearTimeout(timer); }, {once:true,signal:signal});
      if (running(state)) refresh();
    });
  }
  if (window.NakpanelUI && window.NakpanelUI.lifecycle) window.NakpanelUI.lifecycle.onMount(mount);
  mount(document);
}());
