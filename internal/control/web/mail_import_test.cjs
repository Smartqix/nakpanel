const test = require('node:test');
const assert = require('node:assert/strict');
const ui = require('./static/mail-import.js');
test('mail import polls only active states', () => {
  for (const state of ['queued','discovering','copying','verifying']) assert.equal(ui.running(state), true);
  for (const state of ['complete','attention_required','cancelled','paused']) assert.equal(ui.running(state), false);
});
test('mail counters never display untrusted strings as progress', () => {
  assert.equal(ui.count(5), '5');
  assert.equal(ui.count('<img>'), '0');
  assert.equal(ui.count(-1), '0');
});

test('manual status refresh updates available mail import actions after a state change', async () => {
  const vm = require('node:vm'), fs = require('node:fs');
  const listeners = {}, field = {};
  let refreshes = 0;
  const panel = {
    getAttribute(name) { return name === 'data-state' ? 'paused' : '/status'; },
    querySelector(name) { return name === '[data-mail-import-refresh]' ? {addEventListener(k, fn){listeners[k] = fn;}} : field; },
    querySelectorAll() { return []; }
  };
  const document = {querySelectorAll: selector => selector === '[data-np-mail-import-progress]' ? [panel] : []};
  const window = {clearTimeout, addEventListener(){}, NakpanelUI:{
    fetch: async () => ({ok:true,json:async () => ({import:{state:'complete'}})}),
    refresh() { refreshes++; }
  }};
  vm.runInNewContext(fs.readFileSync(__dirname+'/static/mail-import.js','utf8'), {document,window,AbortController});
  listeners.click();
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(refreshes,1);
});
