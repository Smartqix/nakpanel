const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

function control(props) {
  const listeners = {}, attributes = {};
  return Object.assign({
    hidden: true, disabled: false, listeners,
    addEventListener(type, fn) { listeners[type] = fn; },
    setAttribute(name, value) { attributes[name] = String(value); },
    getAttribute(name) { return attributes[name] ?? null; },
    removeAttribute(name) { delete attributes[name]; }
  }, props);
}

function load(parts) {
  const window = {addEventListener() {}, history: {length: 1}, location: {assign(url) { window.went = url; }}};
  const document = {querySelectorAll: selector => parts[selector] || []};
  vm.runInNewContext(fs.readFileSync(__dirname + '/static/signin.js', 'utf8'), {window, document, setTimeout: fn => fn()});
  return window;
}

test('the password can be shown and hidden on the sign-in page', () => {
  const field = {type: 'password', focus() { this.focused = true; }};
  const button = control({closest: () => ({querySelector: () => field})});
  load({'[data-np-password-toggle]': [button]});
  assert.equal(button.hidden, false);
  button.listeners.click();
  assert.equal(field.type, 'text');
  assert.equal(button.textContent, 'Hide');
  assert.equal(button.getAttribute('aria-label'), 'Hide password');
  button.listeners.click();
  assert.equal(field.type, 'password');
  assert.equal(button.getAttribute('aria-label'), 'Show password');
  assert.equal(field.focused, true);
});

test('pressing Sign in twice sends one attempt', () => {
  const button = control({}), form = control({querySelector: () => button});
  load({form: [form]});
  let stopped = 0;
  const press = () => form.listeners.submit({preventDefault() { stopped++; }});
  press();
  assert.equal(stopped, 0);
  assert.equal(button.disabled, true);
  press();
  assert.equal(stopped, 1);
});

test('Go back on an error page has somewhere to go without history', () => {
  const button = control({});
  const window = load({'[data-np-error-back]': [button]});
  button.listeners.click();
  assert.equal(window.went, '/dashboard');
});
