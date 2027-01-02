/* Lists: search, filters, sorting, paging, shareable addresses, CSV export and
   bulk selection. Every row is already in the document, so a list of every
   hosted website stays usable without a round trip. */
(function () {
  'use strict';
  var pageSize = 25;

  function each(selector, root, fn) { Array.prototype.forEach.call(root.querySelectorAll(selector), fn); }

  function matches(row, query, filters) {
    for (var key in filters) if (filters[key] && (row.dataset[key] || '') !== filters[key]) return false;
    if (!query) return true;
    var text = ((row.dataset.search || '') + ' ' + (row.dataset.npListText || row.textContent)).toLowerCase();
    return query.split(/\s+/).every(function (term) { return text.indexOf(term) !== -1; });
  }

  // A cell that starts with one of these characters runs as a formula in a
  // spreadsheet, so a customer's name could execute on someone's computer.
  function csvCell(value) {
    var text = String(value == null ? '' : value).replace(/\s+/g, ' ').trim();
    if (/^[=+\-@]/.test(text) && !/^-?\d+(\.\d+)?$/.test(text)) text = "'" + text;
    return /[",\n]/.test(text) ? '"' + text.replace(/"/g, '""') + '"' : text;
  }
  function csvText(columns, records) {
    return [columns.map(function (column) { return csvCell(column.label); })]
      .concat(records.map(function (record) { return columns.map(function (column) { return csvCell(record[column.key]); }); }))
      .map(function (cells) { return cells.join(','); }).join('\r\n') + '\r\n';
  }

  // The address holds only what differs from the plain list.
  function addressFor(href, state, keys) {
    var url = new URL(href);
    keys.forEach(function (key) {
      if (state[key]) url.searchParams.set(key, state[key]); else url.searchParams.delete(key);
    });
    return url.href;
  }

  if (typeof module !== 'undefined' && module.exports) module.exports = {matches: matches, csvCell: csvCell, csvText: csvText, addressFor: addressFor};
  if (typeof window === 'undefined') return;
  var document = window.document, ui = window.NakpanelUI || {}, addressTimers = new WeakMap();

  function rowsOf(list) { return Array.prototype.slice.call(list.querySelectorAll('[data-np-list-row]')); }
  function stateOf(list) {
    var search = list.querySelector('[data-np-list-search]'), state = {q: search ? search.value.trim() : ''};
    each('[data-np-list-filter]', list, function (field) { state[field.getAttribute('data-np-list-filter')] = field.value; });
    return state;
  }

  function apply(list) {
    var state = stateOf(list), query = state.q.toLowerCase(), filters = Object.assign({}, state);
    delete filters.q;
    var rows = rowsOf(list), matched = [], cleared = false;
    // A list without a "Show more" button always shows every row.
    var shown = list.querySelector('[data-np-list-more]') ? Math.max(pageSize, parseInt(list.dataset.npListShown, 10) || 0) : rows.length;
    rows.forEach(function (row) {
      var match = matches(row, query, filters);
      row.hidden = !match || matched.length >= shown;
      if (match) matched.push(row);
      // Form submission includes checked inputs even when their rows are hidden.
      if (row.hidden) each('[data-np-bulk-check]:checked', row, function (input) { input.checked = false; cleared = true; });
    });
    var visible = Math.min(shown, matched.length), filtered = Object.keys(state).some(function (key) { return state[key]; });

    var count = list.querySelector('[data-np-list-count]');
    if (count) {
      var noun = list.getAttribute('data-np-list-noun') || 'items';
      var singular = list.getAttribute('data-np-list-noun-one') || noun;
      count.textContent = matched.length === rows.length
        ? rows.length + ' ' + (rows.length === 1 ? singular : noun)
        : matched.length + ' of ' + rows.length + ' match';
    }
    var status = list.querySelector('[data-np-list-status]');
    if (status) status.textContent = 'Showing ' + visible + ' of ' + matched.length;
    var foot = list.querySelector('[data-np-list-foot]');
    if (foot) foot.hidden = matched.length <= pageSize;
    var more = list.querySelector('[data-np-list-more]');
    if (more) more.hidden = visible >= matched.length;
    var empty = list.querySelector('[data-np-list-empty]');
    if (empty) empty.hidden = rows.length === 0 || matched.length !== 0;
    each('[data-np-list-clear]', list, function (button) { button.hidden = !filtered; });
    each('[data-np-list-export]', list, function (button) { button.disabled = matched.length === 0; });
    if (cleared || list.querySelector('[data-np-bulk-all]')) each('[data-np-bulk-form]', list, updateBulk);
    list.npMatched = matched;
    list.dispatchEvent(new CustomEvent('nakpanel:list-updated', {bubbles: true}));
  }

  function saveAddress(list) {
    if (!list.hasAttribute('data-np-list-address')) return;
    window.clearTimeout(addressTimers.get(list));
    addressTimers.set(list, window.setTimeout(function () {
      if (!list.isConnected) return;
      var state = stateOf(list);
      if (list.querySelector('[data-np-list-more]')) {
        var pages = Number(list.dataset.npListShown) / pageSize;
        state.page = pages > 1 ? String(pages) : '';
      }
      if (list.dataset.npSort) {
        state.sort = list.dataset.npSort;
        state.order = list.dataset.npOrder;
      }
      var href = addressFor(window.location.href, state, Object.keys(state));
      if (href === window.location.href) return;
      if (ui.replaceAddress) ui.replaceAddress(href);
      else window.history.replaceState(window.history.state, '', href);
    }, 300));
  }
  function readAddress(list) {
    if (!list.hasAttribute('data-np-list-address')) return;
    var params = new URL(window.location.href).searchParams;
    var page = Number(params.get('page'));
    if (Number.isSafeInteger(page) && page > 1 && list.querySelector('[data-np-list-more]')) {
      var maxPages = Math.ceil(rowsOf(list).length / pageSize);
      list.dataset.npListShown = String(Math.min(page, maxPages) * pageSize);
    }
    if (params.has('sort')) each('[data-np-list-sort]', list, function (button) {
      if (button.getAttribute('data-np-list-sort') === params.get('sort')) {
        sort(list, button, params.get('order') === 'desc' ? 'desc' : 'asc');
      }
    });
    var search = list.querySelector('[data-np-list-search]');
    if (search && params.has('q')) search.value = params.get('q');
    each('[data-np-list-filter]', list, function (field) {
      var value = params.get(field.getAttribute('data-np-list-filter'));
      if (value && Array.prototype.some.call(field.options, function (option) { return option.value === value; })) field.value = value;
    });
  }

  function sort(list, button, order) {
    var body = list.querySelector('[data-np-list-body]');
    if (!body) return;
    var key = button.getAttribute('data-np-list-sort'), ascending = order ? order === 'asc' : button.getAttribute('data-np-sorted') !== 'asc';
    list.dataset.npSort = key;
    list.dataset.npOrder = ascending ? 'asc' : 'desc';
    each('[data-np-list-sort]', list, function (other) {
      other.removeAttribute('data-np-sorted');
      var header = other.closest('th');
      if (header) header.removeAttribute('aria-sort');
    });
    button.setAttribute('data-np-sorted', ascending ? 'asc' : 'desc');
    var header = button.closest('th');
    if (header) header.setAttribute('aria-sort', ascending ? 'ascending' : 'descending');
    rowsOf(list).sort(function (a, b) {
      var order = (a.dataset[key] || '').localeCompare(b.dataset[key] || '', undefined, {numeric: true, sensitivity: 'base'});
      return ascending ? order : -order;
    }).forEach(function (row) { body.appendChild(row); });
  }

  function exportList(list, button) {
    var columns = button.getAttribute('data-np-list-columns').split('|').map(function (part) {
      var at = part.indexOf('=');
      return {key: part.slice(0, at), label: part.slice(at + 1)};
    });
    var text = csvText(columns, (list.npMatched || rowsOf(list)).map(function (row) { return row.dataset; }));
    // The mark at the start makes Excel read accents and other scripts correctly.
    var url = URL.createObjectURL(new Blob(['\ufeff' + text], {type: 'text/csv;charset=utf-8'}));
    var link = document.createElement('a');
    link.href = url;
    link.download = button.getAttribute('data-np-list-export');
    document.body.appendChild(link);
    link.click();
    link.remove();
    window.setTimeout(function () { URL.revokeObjectURL(url); }, 1000);
  }

  function visibleChecks(form) {
    return Array.prototype.filter.call(form.querySelectorAll('[data-np-bulk-check]'), function (input) {
      var row = input.closest('[data-np-list-row]');
      return !input.disabled && (!row || !row.hidden);
    });
  }
  function updateBulk(form) {
    if (!form) return;
    var checks = visibleChecks(form), chosen = Array.prototype.slice.call(form.querySelectorAll('[data-np-bulk-check]:checked'));
    var all = form.querySelector('[data-np-bulk-all]'), count = form.querySelector('[data-np-bulk-count]');
    if (all) {
      all.checked = checks.length > 0 && checks.every(function (input) { return input.checked; });
      all.indeterminate = chosen.length > 0 && !all.checked;
    }
    if (count) count.textContent = chosen.length + ' selected';
    var providers = {};
    chosen.forEach(function (input) {
      var row = input.closest('[data-provider-id]');
      if (row) providers[row.getAttribute('data-provider-id')] = true;
    });
    var providerIDs = Object.keys(providers), oneProvider = providerIDs.length <= 1;
    each('[data-np-bulk-target]', form, function (select) {
      select.disabled = providerIDs.length !== 1;
      Array.prototype.forEach.call(select.options, function (option) {
        if (!option.value) return;
        option.disabled = option.hidden = select.disabled || option.dataset.providerId !== providerIDs[0];
        if (option.disabled && option.selected) select.value = '';
      });
    });
    each('button[type="submit"]', form, function (button) {
      if (button.form !== form) return;
      var target = button.dataset && button.dataset.npOneProvider;
      button.disabled = chosen.length === 0 || (button.hasAttribute('data-np-one-provider') && !oneProvider) ||
        !!(target && !form.elements[target].value);
    });
    var warning = form.querySelector('[data-np-provider-warning]');
    if (warning) warning.textContent = oneProvider ? '' : 'To change the plan or customer, select subscriptions from one provider at a time.';
    each('[data-np-bulk-actions]', form, function (actions) { actions.hidden = chosen.length === 0; });
  }

  function changed(event) {
    var target = event.target;
    if (!target || !target.matches) return;
    if (target.matches('[data-np-list-search], [data-np-list-filter]')) {
      var list = target.closest('[data-np-list]');
      if (!list) return;
      list.dataset.npListShown = '';
      apply(list);
      saveAddress(list);
    } else if (event.type === 'change' && target.matches('[data-np-bulk-all]')) {
      var form = target.closest('[data-np-bulk-form]');
      visibleChecks(form).forEach(function (input) { input.checked = target.checked; });
      updateBulk(form);
    } else if (event.type === 'change' && (target.matches('[data-np-bulk-check]') || target.matches('[data-np-bulk-target]'))) {
      updateBulk(target.closest('[data-np-bulk-form]'));
    }
  }
  document.addEventListener('input', changed);
  document.addEventListener('change', changed);

  document.addEventListener('click', function (event) {
    var button = event.target.closest ? event.target.closest('[data-np-list-sort], [data-np-list-more], [data-np-list-clear], [data-np-list-export]') : null;
    var list = button && button.closest('[data-np-list]');
    if (!list) return;
    if (button.hasAttribute('data-np-list-sort')) {
      sort(list, button);
      apply(list);
      saveAddress(list);
    } else if (button.hasAttribute('data-np-list-export')) exportList(list, button);
    else if (button.hasAttribute('data-np-list-more')) {
      list.dataset.npListShown = String((parseInt(list.dataset.npListShown, 10) || pageSize) + pageSize);
      apply(list);
      saveAddress(list);
    } else {
      each('[data-np-list-filter]', list, function (field) { field.value = ''; });
      var search = list.querySelector('[data-np-list-search]');
      if (search) { search.value = ''; search.focus(); }
      list.dataset.npListShown = '';
      apply(list);
      saveAddress(list);
    }
  });

  function mount(root) {
    var lists = Array.prototype.slice.call(root.querySelectorAll('[data-np-list]'));
    if (root.matches && root.matches('[data-np-list]')) lists.unshift(root);
    lists.forEach(function (list) { readAddress(list); apply(list); });
    each('[data-np-bulk-form]', root, updateBulk);
  }
  ui.lists = {apply: apply, updateBulk: updateBulk};
  if (ui.lifecycle && ui.lifecycle.onMount) ui.lifecycle.onMount(mount);
  mount(document);
})();
