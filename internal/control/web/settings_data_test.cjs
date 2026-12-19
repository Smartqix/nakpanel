const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const source = fs.readFileSync(__dirname + '/static/app.js', 'utf8');

function install(name, context) {
  const start = source.indexOf('  function ' + name + '(');
  assert.notEqual(start, -1);
  vm.runInContext(source.slice(start, source.indexOf('\n  }', start) + 4), context);
}

test('queue summary describes the displayed subset and log counts omit duplicate empty notices', () => {
  const env = vm.createContext({ Date: {parse: Date.parse, now: () => Date.parse('2026-01-02T12:30Z')} });
  install('queueSummary', env);
  install('logCount', env);
  assert.equal(env.queueSummary({total: 5, truncated: true, messages: [
    {state: 'deferred', created_at: '2026-01-02T12:02Z'},
    {state: 'queued', created_at: '2026-01-02T11:00Z'},
  ]}), '2 messages shown · 1 deferred · Oldest 1 h · Results truncated');
  assert.equal(env.logCount({entries: []}), '');
  assert.equal(env.logCount({entries: [{}]}), '1 entry');
  assert.match(env.logCount({entries: [{}, {}], truncated: true}), /2 entries · Results truncated/);
});

test('each MariaDB action binds to the chosen row and replaces any previous draft', () => {
  const opened = [];
  function createRow() {
    const buttons = ['role', 'password'].map(action => ({
      dataset: {npDbEdit: action},
      addEventListener(name, handler) { this[name] = handler; }
    }));
    const nodes = {
      '[data-np-db-trigger]': {setAttribute(name, value) { this[name] = value; }},
      '[popover]': {querySelectorAll: () => buttons, hidePopover() { this.hidden = true; }},
      form: {},
      'form button': {setAttribute(name, value) { this[name] = value; }},
    };
    return {buttons, nodes, querySelector: selector => nodes[selector]};
  }
  const form = {getAttribute() { return null; }, reset() { this.draft = ''; }};
  const target = {}, error = {};
  const dialog = {querySelector(selector) {
    return {'[data-np-database-form]': form, '[data-np-db-target]': target, '[data-np-operation-error]': error}[selector];
  }};
  const env = vm.createContext({
    document: {getElementById(id) {
      return id === 'database-actions' ? {content: {cloneNode: createRow}} : {...dialog, id};
    }},
    openDialog(id, trigger) { opened.push([id, trigger['aria-label']]); },
  });
  install('each', env);
  install('databaseActionForm', env);
  const first = env.databaseActionForm({id: 2, name: 'shop', principal: 'reader'});
  const second = env.databaseActionForm({id: 22, name: 'shop2', principal: 'writer'});
  assert.equal(first.nodes.form.action, '/tools-settings/databases/2/check');
  assert.equal(second.nodes.form.action, '/tools-settings/databases/22/check');
  second.buttons[1].click();
  assert.equal(form.action, '/tools-settings/databases/22/password');
  assert.equal(target.textContent, 'Database shop2 · Principal writer');
  assert.ok(error.hidden);
  form.draft = 'temporary';
  first.buttons[0].click();
  assert.equal(form.action, '/tools-settings/databases/2/role');
  assert.equal(form.draft, '');
  assert.equal(target.textContent, 'Database shop · Principal reader');
  assert.ok(first.nodes['[popover]'].hidden);
  assert.deepEqual(opened, [['db-edit-password', 'Actions for shop2'], ['db-edit-role', 'Actions for shop']]);
});
