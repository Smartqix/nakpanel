// Shared form behaviour: errors beside the field they belong to, a password
// step inside protected forms, and plain summaries before anything is removed.
(function () {
  'use strict';
  var nextID = 0;

  function control(form, name) {
    if (!name || !form.elements) return null;
    var field = form.elements[name] || form.elements['customer_' + name];
    if (!field) return null;
    // Radio groups and checkbox fallbacks share a name.
    if (typeof field.setAttribute !== 'function') {
      field = Array.prototype.find.call(field, function (candidate) { return candidate.type !== 'hidden' && !candidate.disabled; });
    }
    return field && field.type !== 'hidden' ? field : null;
  }

  function clearErrors(form) {
    form.querySelectorAll('[data-np-form-error], [data-np-field-error]').forEach(function (node) { node.remove(); });
    var before = form.previousElementSibling;
    if (before && before.hasAttribute && before.hasAttribute('data-np-form-error')) before.remove();
    form.querySelectorAll('[data-np-error-describedby]').forEach(function (field) {
      var original = field.dataset.npErrorDescribedby;
      if (original) field.setAttribute('aria-describedby', original); else field.removeAttribute('aria-describedby');
      field.removeAttribute('aria-invalid');
      delete field.dataset.npErrorDescribedby;
    });
  }

  function addPasswordField(form) {
    var document = form.ownerDocument;
    var label = document.createElement('label');
    label.className = 'np-password-confirm';
    label.append('Your panel password');
    var input = document.createElement('input');
    input.type = 'password'; input.name = 'current_password'; input.autocomplete = 'current-password'; input.required = true;
    label.append(input);
    var actions = form.querySelector('.np-dialog-actions') || form.querySelector('[type="submit"]');
    if (actions && actions.parentNode) actions.parentNode.insertBefore(label, actions); else form.append(label);
    return input;
  }

  // For forms with their own status line: true only when the field is here.
  function showField(form, failure) {
    if (!control(form, failure.field)) return false;
    showError(form, failure);
    return true;
  }

  // Show a refusal where it can be fixed. Everything typed stays in the form.
  function showError(form, failure) {
    clearErrors(form);
    var document = form.ownerDocument, message = failure.message || 'This could not be saved. Check the form and try again.';
    var field = control(form, failure.field);
    if (!field && failure.field === 'current_password') field = addPasswordField(form);
    var node = document.createElement(field ? 'small' : 'div');
    node.id = 'np-form-error-' + (++nextID);
    if (!field) {
      node.className = 'np-notice np-notice-fail';
      node.setAttribute('role', 'alert'); node.setAttribute('tabindex', '-1'); node.dataset.npFormError = '';
      var text = document.createElement('p'); text.textContent = message; node.append(text);
      if (failure.link) {
        var link = document.createElement('a'); link.href = failure.link; link.dataset.npFullNav = ''; link.textContent = 'Open the form and repeat this action normally'; node.append(link);
      }
      (form.querySelector('.np-drawer-body') || form).prepend(node);
      node.focus();
      return node;
    }
    node.className = 'np-field-error';
    node.setAttribute('role', 'alert'); node.dataset.npFieldError = '';
    node.textContent = message;
    var label = field.closest('label');
    if (label && !/^(checkbox|radio)$/.test(field.type)) label.append(node); else (label || field).after(node);
    field.dataset.npErrorDescribedby = field.getAttribute('aria-describedby') || '';
    field.setAttribute('aria-describedby', [field.dataset.npErrorDescribedby, node.id].filter(Boolean).join(' '));
    field.setAttribute('aria-invalid', 'true');
    // The field may sit inside a closed section.
    for (var parent = field.closest('details'); parent; parent = parent.parentElement && parent.parentElement.closest('details')) parent.open = true;
    field.focus();
    if (field.scrollIntoView) field.scrollIntoView({block: 'center'});
    return node;
  }

  // Read a refused form response, whichever representation the server chose.
  async function readFailure(response, fallback) {
    var type = (response.headers.get('Content-Type') || '').toLowerCase(), failure = {status: response.status, field: '', message: ''};
    if (type.includes('application/json')) {
      try { var data = await response.json(); failure.message = data.error || data.message || ''; failure.field = data.field || ''; } catch (_) {}
    } else if (type.includes('text/html') && fallback) {
      failure.message = fallback(await response.text());
    }
    if (!failure.message) failure.message = 'The action failed (HTTP ' + response.status + ')';
    return failure;
  }

  function names(list) {
    return list.length < 2 ? list.join('') : list.slice(0, -1).join(', ') + ' and ' + list[list.length - 1];
  }

  function addonChanges(form) {
    var added = [], removed = [];
    form.querySelectorAll('[data-np-addon-name]').forEach(function (box) {
      if (box.checked && !box.defaultChecked) added.push(box.dataset.npAddonName);
      if (!box.checked && box.defaultChecked) removed.push(box.dataset.npAddonName);
    });
    return {added: added, removed: removed};
  }

  function updateAddons(form) {
    var changes = addonChanges(form), text = [], button = form.querySelector('[type="submit"]'), summary = form.querySelector('[data-np-addon-changes]');
    if (changes.added.length) text.push('Adds ' + names(changes.added) + '.');
    if (changes.removed.length) text.push('Removes ' + names(changes.removed) + '.');
    if (summary) { summary.hidden = !text.length; summary.textContent = text.join(' '); }
    button.disabled = !text.length;
    if (changes.removed.length) button.setAttribute('data-np-confirm', 'Remove ' + names(changes.removed) + '? The extra limits stop applying to this subscription straight away.' + (changes.added.length ? ' ' + names(changes.added) + ' will be added.' : ''));
    else button.removeAttribute('data-np-confirm');
  }

  // Bulk confirmations state how many websites the ticked rows affect.
  function bulkConfirmation(button) {
    var template = button.getAttribute('data-np-confirm-template'), form = button.form;
    if (!template || !form) return;
    var count = 0, sites = 0;
    form.querySelectorAll('[data-np-bulk-check]:checked').forEach(function (box) { count++; sites += Number(box.dataset.npSites) || 0; });
    button.setAttribute('data-np-confirm', template
      .replace('{count}', String(count)).replace('{sites}', sites === 1 ? '1 website' : sites + ' websites'));
  }

  function mount(root) {
    root.querySelectorAll('[data-np-addon-form]').forEach(updateAddons);
  }

  var api = {showError: showError, showField: showField, clearErrors: clearErrors, readFailure: readFailure, addonChanges: addonChanges, updateAddons: updateAddons, bulkConfirmation: bulkConfirmation, mount: mount};
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
  if (typeof document === 'undefined' || typeof window === 'undefined') return;
  window.NakpanelUI = window.NakpanelUI || {};
  window.NakpanelUI.forms = api;
  document.addEventListener('change', function (event) {
    var form = event.target.closest && event.target.closest('[data-np-addon-form]');
    if (form) updateAddons(form);
  });
  // Capture runs before the shared confirmation dialog reads its text.
  document.addEventListener('click', function (event) {
    var bulk = event.target.closest && event.target.closest('[data-np-confirm-template]');
    if (bulk) bulkConfirmation(bulk);
    var issue = event.target.closest && event.target.closest('[data-np-issue-certificate] [data-np-confirm]');
    if (issue && issue.form) {
      if (!issue.form.reportValidity()) {
        event.preventDefault();
        event.stopPropagation();
        return;
      }
      var fields = issue.form.elements;
      var issuer = fields.issuer.value === 'acme' ? 'an ACME certificate' : 'a self-signed certificate that browsers will flag';
      issue.setAttribute('data-np-confirm', 'Issue ' + issuer + ' for ' + fields.domain.value + '? This replaces any existing certificate.');
    }
  }, true);
  function start() {
    mount(document);
    if (window.NakpanelUI.lifecycle) window.NakpanelUI.lifecycle.onMount(mount);
  }
  // The router, which announces new pages, loads after this file.
  if (document.readyState === 'loading' || !window.NakpanelUI.lifecycle) document.addEventListener('DOMContentLoaded', start, {once: true}); else start();
}());
