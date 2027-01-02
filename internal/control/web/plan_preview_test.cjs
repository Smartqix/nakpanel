const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const installLifecycle = require('./lifecycle_harness.cjs');

function deferred() {
  let resolve, reject;
  const promise = new Promise((yes, no) => { resolve = yes; reject = no; });
  return {promise, resolve, reject};
}

// harness runs the plan editor's own script against stand-ins for the page.
function harness() {
  const forms = [], requests = [], previews = [], opened = [], triggers = [], submitted = [], listeners = {};
  const warning = {textContent:'', classList:{add(){}, toggle(){}}}, confirm = {disabled:true};
  const root = {contains:element => forms.includes(element)};
  const document = {querySelectorAll:()=>[], getElementById:()=>({}), addEventListener:(type, fn) => { listeners[type] = fn; },
    querySelector:selector => {
      if (selector === '[data-np-preview-warning]') return warning;
      if (selector === '[data-np-preview-synced]') return {set textContent(value) { previews.push(value); }};
      if (selector === '[data-np-plan-confirm-submit]') return confirm;
      if (selector === '#main-content') return root;
      return null;
    }};
  const context = vm.createContext({document, AbortController, FormData:class {}});
  context.window = {document, NakpanelUI:{ format:require('./static/format.js'),
    fetch:(url, init)=>{ const response = deferred(); requests.push({url, init, response}); return response.promise; }}};
  const lifecycle = context.window.NakpanelUI.lifecycle = installLifecycle(context);
  context.window.NakpanelUI.kit = {csrfToken:()=> 'csrf', each:()=>{}, lifetime:element=>lifecycle.signal(element),
    openDialog:(id, trigger)=>{ opened.push(id); triggers.push(trigger); }, closeDialog:()=>{}};
  vm.runInContext(fs.readFileSync(__dirname + '/static/plans.js', 'utf8'), context);
  function form() {
    const button = {disabled:false};
    const element = {dataset:{npDirty:'true'}, isConnected:true, closest:()=>null, matches:()=>true,
      querySelectorAll:()=>[button], requestSubmit:()=>submitted.push(element)};
    forms.push(element);
    return {element, button};
  }
  async function settle(index, preview) {
    requests[index].response.resolve({ok:true, json:async()=>({ok:true, preview})});
    await new Promise(setImmediate);
  }
  const submit = form => {
    const event = {target:{closest:selector=>selector === '[data-np-plan-editor]' ? form.element : null},
      prevented:false, preventDefault(){this.prevented=true;}};
    listeners.submit(event); return event;
  };
  return {context, form, requests, previews, opened, triggers, warning, submitted, settle, submit, review:submit,
    unmount:()=>lifecycle.unmount(root),
    edit:form=>listeners.input({target:{closest:()=>form.element}}),
    confirm:()=>listeners.click({target:{closest:selector=>selector === '[data-np-plan-confirm-submit]' ? confirm : null}})};
}

test('plan preview requests share the form lifetime and cannot open after unmount', async () => {
  const h = harness(), form = h.form();
  h.review(form);
  assert.equal(h.requests[0].init.signal, h.context.testLifecycle.signal(form.element));
  h.unmount();
  assert.equal(h.requests[0].init.signal.aborted, true);
  await h.settle(0, {synced_subscriptions:'removed plan'});
  assert.deepEqual(h.previews, []);
  assert.deepEqual(h.opened, []);
  assert.equal(form.button.disabled, true);
});

test('an unmounted preview failure cannot reopen the shell dialog or replace its warning', async () => {
  const h = harness(), form = h.form();
  h.review(form); h.unmount();
  h.requests[0].response.reject(new Error('late failure'));
  await new Promise(setImmediate);
  assert.deepEqual(h.opened, []);
  assert.equal(h.warning.textContent, '');
});

test('a superseded preview cannot display results or unlock the newer request', async () => {
  const h = harness(), form = h.form();
  h.review(form); h.review(form);
  await h.settle(0, {synced_subscriptions:'old'});
  assert.deepEqual(h.previews, []);
  assert.deepEqual(h.opened, []);
  assert.equal(form.button.disabled, true);
  await h.settle(1, {synced_subscriptions:'new'});
  assert.deepEqual(h.previews, ['new']);
  assert.equal(h.opened.length, 1);
  assert.equal(form.button.disabled, false);
});

test('an older preview failure cannot overwrite a newer successful review', async () => {
  const h = harness(), form = h.form();
  h.review(form); h.review(form);
  await h.settle(1, {synced_subscriptions:'new'});
  h.requests[0].response.reject(new Error('old failure'));
  await new Promise(setImmediate);
  assert.deepEqual(h.previews, ['new']);
  assert.equal(h.opened.length, 1);
  assert.equal(h.warning.textContent, 'Capacity checks passed.');
});

test('an aborted preview does not show an error dialog', async () => {
  const h = harness(), form = h.form();
  h.review(form);
  h.requests[0].response.reject(Object.assign(new Error('aborted'), {name:'AbortError'}));
  await new Promise(setImmediate);
  assert.deepEqual(h.opened, []);
  assert.equal(h.warning.textContent, '');
});

test('unmount clears plan confirmation and its bypass before another page submits', async () => {
  const h = harness(), first = h.form();
  h.review(first); await h.settle(0, {allowed:true}); h.confirm();
  assert.equal(h.submitted.length, 1);
  h.unmount(); h.confirm();
  assert.equal(h.submitted.length, 1, 'the removed plan cannot be submitted again');
  const next = h.form();
  assert.equal(h.submit(next).prevented, true, 'the next plan still requires review');
  assert.equal(h.requests.length, 2);
});

test('editing a plan invalidates its pending review and unlocks the editor', async () => {
  const h = harness(), form = h.form();
  h.review(form);
  h.edit(form);
  assert.equal(form.button.disabled, false);
  await h.settle(0, {allowed:true, synced_subscriptions:5});
  assert.deepEqual(h.opened, []);
  h.confirm();
  assert.equal(h.submitted.length, 0);
  h.review(form);
  await h.settle(1, {allowed:false});
  assert.equal(h.warning.textContent, 'Resolve the issues below before saving.');
  h.confirm();
  assert.equal(h.submitted.length, 0);
});

test('native validation blocking confirmation does not bypass the next review', async () => {
  const h = harness(), form = h.form();
  h.review(form);
  await h.settle(0, {allowed:true});
  h.confirm();
  assert.equal(form.element.dataset.npDirty, 'true');
  assert.equal(h.submit(form).prevented, true);
});

test('preview returns focus to the visible save button after editing a plan', async () => {
  const h = harness(), form = h.form();
  form.button.getClientRects = () => [];
  const visible = {disabled:false, getClientRects:()=>[{}]};
  form.element.querySelectorAll = () => [form.button, visible];
  h.review(form);
  await h.settle(0, {synced_subscriptions:2});
  assert.equal(h.triggers[0], visible);
  assert.equal(visible.disabled, false);
});
