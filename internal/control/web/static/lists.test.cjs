const test = require('node:test'), assert = require('node:assert/strict'), vm = require('node:vm'), fs = require('node:fs');
const lists = require('./lists.js');

test('search needs every word and filters need an exact value', () => {
  const row = { dataset: { status: 'active', search: 'owner@example.test' }, textContent: 'Main hosting Ada' };
  assert.ok(lists.matches(row, 'ada main', {}));
  assert.ok(lists.matches(row, 'owner@', { status: 'active' }));
  assert.ok(!lists.matches(row, 'ada other', {}));
  assert.ok(!lists.matches(row, '', { status: 'suspended' }));
});

test('exported text cannot run as a spreadsheet formula', () => {
  assert.equal(lists.csvCell('=HYPERLINK("http://x")'), '"\'=HYPERLINK(""http://x"")"');
  assert.equal(lists.csvCell('@name'), "'@name");
  assert.equal(lists.csvCell('-5'), '-5');
  assert.equal(lists.csvText([{ key: 'name', label: 'Name' }, { key: 'plan', label: 'Plan' }], [{ name: 'Ada, Ltd', plan: 'Small' }]), 'Name,Plan\r\n"Ada, Ltd",Small\r\n');
});

test('the address keeps only what is filtered', () => {
  assert.equal(lists.addressFor('https://panel.test/sites?q=old&tab=x', { q: '', health: 'attention' }, ['q', 'health']), 'https://panel.test/sites?tab=x&health=attention');
});

function harness(search = '', extra = 0) {
  const events = [];
  const listeners = {}, addresses = [];
  const check = (row) => ({ checked: false, closest: (s) => (s === '[data-np-list-row]' || s === '[data-provider-id]' ? row : s === '[data-np-bulk-form]' ? form : list), matches: (s) => s === '[data-np-bulk-check]' });
  const rows = [['Beta', 'active', '1'], ['alpha', 'suspended', '2'], ['Gamma', 'active', '1']].concat(Array.from({length:extra}, (_, i) => ['z'+i, 'active','1'])).map(([name, status, provider]) => {
    const row = { hidden: false, textContent: name, dataset: { name, status }, getAttribute: () => provider };
    row.check = check(row);
    row.querySelectorAll = () => (row.check.checked ? [row.check] : []);
    return row;
  });
  const own = {}, other = { disabled: false, form: {} }, one = {}, actions = {}, count = {}, all = {}, warning = {};
  own.hasAttribute = () => false; one.hasAttribute = () => true; other.hasAttribute = () => false;
  const form = {
    querySelectorAll: (s) => (s === '[data-np-bulk-check]' ? rows.map((r) => r.check) : s === '[data-np-bulk-check]:checked' ? rows.map((r) => r.check).filter((c) => c.checked)
      : s === 'button[type="submit"]' ? [own, one, other] : s === '[data-np-bulk-actions]' ? [actions] : []),
    querySelector: (s) => ({ '[data-np-bulk-all]': all, '[data-np-bulk-count]': count, '[data-np-provider-warning]': warning }[s] || null)
  };
  own.form = one.form = form;
  const body = { appendChild(row) { rows.splice(rows.indexOf(row), 1); rows.push(row); } };
  const status = { value: '', options: [{ value: '' }, { value: 'active' }, { value: 'suspended' }], getAttribute: () => 'status', matches: () => true, closest: () => list };
  const total = {}, more = {hasAttribute: (n) => n === 'data-np-list-more', closest: (s) => s === '[data-np-list]' ? list : more};
  const attrs = {};
  const sort = {
    hasAttribute: (n) => n === 'data-np-list-sort',
    getAttribute: (n) => n === 'data-np-list-sort' ? 'name' : attrs[n] || null,
    setAttribute: (k,v) => { attrs[k] = v; }, removeAttribute: k => {delete attrs[k];},
    closest: s => s === 'th' ? null : s === '[data-np-list]' ? list : sort
  };
  const list = {
    dataset: {}, isConnected: true, dispatchEvent(event) { events.push(event.type); }, hasAttribute: () => true, getAttribute: (n) => (n === 'data-np-list-noun' ? 'things' : null),
    querySelector: (s) => ({ '[data-np-list-more]': extra ? more : null, '[data-np-list-body]': body, '[data-np-list-count]': total, '[data-np-bulk-all]': all }[s] || null),
    querySelectorAll: (s) => (s === '[data-np-list-sort]' ? [sort] : s === '[data-np-list-row]' ? rows.slice() : s === '[data-np-list-filter]' ? [status] : s === '[data-np-bulk-form]' ? [form] : [])
  };
  const document = { addEventListener(t, f) { (listeners[t] ||= []).push(f); }, querySelectorAll: (s) => (s === '[data-np-list]' ? [list] : s === '[data-np-bulk-form]' ? [form] : []) };
  const window = { document, location: { href: 'https://panel.test/things' + search }, clearTimeout() {}, setTimeout: (f) => f(), NakpanelUI: { replaceAddress: (href) => addresses.push(href) } };
  vm.runInNewContext(fs.readFileSync(require.resolve('./lists.js'), 'utf8'), { window, document, URL, WeakMap, CustomEvent: class { constructor(type) { this.type = type; } } });
  return { rows, list, more, sort, events, own, one, other, actions, count, all, total, status, addresses, fire: (type, target) => listeners[type].forEach((f) => f({ type, target })) };
}

test('a shared address opens the same filtered list, and changing it updates the address', () => {
  const page = harness('?status=suspended');
  assert.deepEqual(page.rows.filter((r) => !r.hidden).map((r) => r.dataset.name), ['alpha']);
  assert.equal(page.total.textContent, '1 of 3 match');
  page.status.value = '';
  page.fire('change', page.status);
  assert.equal(page.total.textContent, '3 things');
  assert.deepEqual(page.addresses, ['https://panel.test/things']);
});

test('bulk actions follow the selection, one provider at a time, and drop rows that are filtered away', () => {
  const page = harness();
  assert.equal(page.own.disabled, true);
  assert.equal(page.actions.hidden, true);
  assert.equal(page.other.disabled, false, 'a row action in another form keeps its own state');
  page.rows.forEach((row) => { row.check.checked = true; });
  page.fire('change', page.rows[0].check);
  assert.equal(page.count.textContent, '3 selected');
  assert.equal(page.own.disabled, false);
  assert.equal(page.one.disabled, true, 'plan changes must stay within one provider');
  page.status.value = 'active';
  page.fire('change', page.status);
  assert.equal(page.count.textContent, '2 selected');
  assert.equal(page.rows.find((r) => r.dataset.name === 'alpha').check.checked, false);
  assert.equal(page.one.disabled, false);
});

test('sorting ignores letter case and reverses on the second click', () => {
  const page = harness(), attrs = {};
  const header = { attrs: {}, setAttribute(k, v) { this.attrs[k] = v; }, removeAttribute() {} };
  const button = {
    hasAttribute: (n) => n === 'data-np-list-sort', getAttribute: (n) => (n === 'data-np-list-sort' ? 'name' : attrs[n] || null),
    setAttribute: (k, v) => { attrs[k] = v; }, removeAttribute: (k) => { delete attrs[k]; },
    closest: (s) => (s === 'th' ? header : s === '[data-np-list]' ? page.status.closest() : button)
  };
  page.fire('click', button);
  assert.deepEqual(page.rows.map((r) => r.dataset.name), ['alpha', 'Beta', 'Gamma']);
  assert.equal(header.attrs['aria-sort'], 'ascending');
  page.fire('click', button);
  assert.deepEqual(page.rows.map((r) => r.dataset.name), ['Gamma', 'Beta', 'alpha']);
});

test('select all leaves rows that cannot be changed alone', () => {
  const page = harness('');
  page.rows[1].check.disabled = true;
  page.fire('change', { type: 'checkbox', checked: true, matches: (s) => s === '[data-np-bulk-all]', closest: () => page.own.form });
  assert.deepEqual(page.rows.map((r) => !!r.check.checked), [true, false, true]);
  assert.equal(page.all.checked, true);
});

test('other parts of the page hear about every change, and a list without Show more hides nothing', () => {
  const page = harness('');
  assert.ok(page.events.includes('nakpanel:list-updated'));
  for (let i = page.rows.length; i < 40; i++) page.rows.push({ dataset: { name: 'row ' + i, status: 'active' }, textContent: 'row', hidden: true, check: { closest: () => null }, querySelectorAll: () => [] });
  page.fire('change', page.status);
  assert.equal(page.rows.filter((r) => r.hidden).length, 0);
});

test('backup search uses the listed details and ignores hidden restore instructions', () => {
  const row = {dataset: {npListText: 'shop.example 2 GB Ready'}, textContent: 'shop.example Ready Restore backup This replaces all files'};
  assert.ok(lists.matches(row, 'shop ready', {}));
  assert.ok(!lists.matches(row, 'replaces', {}));
});

test('a bulk action never includes rows hidden by sorting or pagination', () => {
  const page = harness('', 30);
  const first = page.rows[0];
  first.check.checked = true;
  page.fire('change', first.check);
  page.fire('click', page.sort);
  page.fire('click', page.sort);
  assert.equal(first.hidden, true);
  assert.equal(first.check.checked, false);
  assert.equal(page.own.disabled, true);
});

test('show more and sort order survive opening a shared list address', () => {
  const page = harness('', 30);
  page.fire('click', page.sort);
  page.fire('click', page.sort);
  page.fire('click', page.more);
  assert.ok(page.addresses.length > 0);
  const opened = harness(new URL(page.addresses.at(-1)).search, 30);
  assert.equal(opened.rows[0].dataset.name, 'z29');
  assert.equal(opened.rows.filter(r => !r.hidden).length, 33);
});

test('subscription transfers only offer active targets under the selected provider', () => {
  const page = harness(), form = page.one.form;
  const target = {
    value: '', closest: () => form, matches: s => s === '[data-np-bulk-target]',
    options: [{value: ''}, {value:'10', dataset:{providerId:'1'}}, {value:'20', dataset:{providerId:'2'}}]
  };
  const original = form.querySelectorAll;
  form.querySelectorAll = s => s === '[data-np-bulk-target]' ? [target] : original(s);
  form.elements = {customer_id:target};
  page.one.dataset = {npOneProvider:'customer_id'};
  page.rows[0].check.checked = true;
  page.fire('change', page.rows[0].check);
  assert.equal(target.options[1].disabled, false);
  assert.equal(target.options[2].hidden, true);
  assert.equal(page.one.disabled, true);
  target.options[1].selected = true;
  target.value = '10';
  page.fire('change', target);
  assert.equal(page.one.disabled, false);
  page.rows[1].check.checked = true;
  page.fire('change', page.rows[1].check);
  assert.equal(target.value, '');
  assert.equal(target.disabled, true);
  assert.equal(page.one.disabled, true);
  assert.equal(page.own.disabled, false);
});
