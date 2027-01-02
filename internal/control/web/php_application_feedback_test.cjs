const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const {createClient} = require('./static/interaction.js');

const {source:app, code} = require('./script_source.cjs');
const handler = code('submitPHPApplication');
const tab = 'https://panel.test/support/customers/88/sites/7/applications?app_tab=environment';

function workspaceWith(result, refreshFails = false) {
  const controller = new AbortController();
  const requests = [];
  const dialog = {open:true};
  const node = () => ({attributes:{}, setAttribute(key, value) {this.attributes[key] = value;}});
  const next = {prepend(notice) {this.notice = notice;}};
  const workspace = {
    querySelector:() => null, querySelectorAll:() => [form], contains:() => false,
    prepend(notice) {this.notice = notice;}, replaceWith(next) {this.replacement = next;}
  };
  const form = Object.assign(node(), {
    dataset:{npDirty:'true'}, action:'https://panel.test/sites/7/php-application/environment',
    elements:[], closest:selector => selector === 'dialog' ? dialog : workspace,
    getAttribute(key) {return this.attributes[key];},
    querySelector:() => null, insertBefore(error) {this.error = error;}
  });
  const ui = createClient({baseURL:tab, csrf:() => 'test-token', fetch:async (url, options) => {
    requests.push({url, options});
    if (options.method === 'POST') return await result;
    if (refreshFails) throw new Error('offline');
    return new Response('<section data-np-php-app></section>', {headers:{'Content-Type':'text/html'}});
  }});
  const context = vm.createContext({
    window:{location:{href:tab}}, document:{createElement:node}, URLSearchParams,
    FormData:class { *[Symbol.iterator]() {yield ['name', 'APP_ENV']; yield ['value', 'test'];} },
    DOMParser:class {parseFromString() {return {querySelector:() => next};}},
    fetch:ui.fetch, setFormBusy:ui.setBusy, clearSensitiveInputs:() => {},
    closeDialog:() => {dialog.open = false;}, lifetime:() => controller.signal,
    ui:{lifecycle:{mount:() => {}, unmount:() => controller.abort()}}
  });
  vm.runInContext(handler, context);
  return {submit:() => context.submitPHPApplication(form), form, workspace, next, dialog, requests, controller};
}

test('a PHP save sends native form fields once and refreshes the selected support tab', async () => {
  let finish;
  const pending = new Promise(resolve => {finish = resolve;});
  const page = workspaceWith(pending);
  const submitting = page.submit();
  await page.submit();
  assert.equal(page.requests.length, 1);
  assert.equal(page.requests[0].options.body.toString(), 'name=APP_ENV&value=test');
  finish(Response.json({ok:true, notice:'PHP environment variable saved.'}));
  await submitting;
  assert.equal(page.requests[1].url, tab);
  assert.equal(page.dialog.open, false);
  assert.equal(page.workspace.replacement, page.next);
  assert.equal(page.next.notice.textContent, 'PHP environment variable saved.');
});

test('unexpected success response keeps the PHP form open with inline feedback', async () => {
  for (const response of [new Response('<html>Sign in</html>'), Response.json({}), new Response('', {status:202})]) {
    const page = workspaceWith(response);
    await page.submit();
    assert.equal(page.requests.length, 1);
    assert.equal(page.dialog.open, true);
    assert.equal(page.form.error.attributes.role, 'alert');
    assert.equal(page.form.getAttribute('aria-busy'), 'false');
    assert.equal(page.form.dataset.npDirty, 'true');
    assert.equal(page.workspace.notice, undefined);
  }
});

test('failed PHP tab refresh preserves the confirmed result without replaying the change', async () => {
  const page = workspaceWith(Response.json({ok:true, notice:'PHP release deployment queued.'}, {status:202}), true);
  await page.submit();
  assert.match(page.workspace.notice.textContent, /deployment queued.*Refresh this tab/);
  assert.equal(page.requests.filter(r => r.options.method === 'POST').length, 1);
  assert.equal(page.form.error, undefined);
});

test('a PHP result arriving after unmount cannot update the new page', async () => {
  const page = workspaceWith(Response.json({ok:true, notice:'PHP environment variable saved.'}));
  const submitting = page.submit();
  page.controller.abort();
  await submitting;
  assert.equal(page.requests.length, 1);
  assert.equal(page.workspace.notice, undefined);
});

test('a PHP refresh keeps another open editor and its draft in place', async () => {
  const page = workspaceWith(Response.json({ok:true, notice:'PHP environment variable saved.'}));
  page.workspace.querySelector = selector => selector.includes('dialog[open]') ? {open:true} : null;
  await page.submit();
  assert.equal(page.workspace.replacement, undefined);
  assert.equal(page.workspace.notice.textContent, 'PHP environment variable saved.');
});

test('Laravel guide sets defaults only for a new managed application', () => {
  const start = app.indexOf('mountEach("[data-np-php-setup]"');
  const setup = app.slice(start, app.indexOf('mountEach("[data-np-php-app] form', start));
  for (const [mode, guide, expected] of [['managed', true, 'plain'], ['classic', false, 'plain'], ['classic', true, 'laravel']]) {
    const fields = {
      profile: {value: 'plain', addEventListener() {}},
      public: {value: ''}, health: {value: '/'}, shared: {value: ''}
    };
    const form = {
      querySelector: selector => fields[selector.replace('[data-np-php-', '').replace(']', '')],
      querySelectorAll: () => [],
      closest: selector => selector === '[data-np-site-scope]'
        ? {querySelector: name => guide && name === '[data-np-guide-return="laravel"]'}
        : selector === '[data-np-php-mode="' + mode + '"]'
    };
    vm.runInNewContext(setup, {root: {}, mountEach: (_, __, mount) => mount(form)});
    assert.equal(fields.profile.value, expected);
    assert.equal(fields.health.value, expected === 'laravel' ? '/up' : '/');
    assert.equal(fields.public.value, expected === 'laravel' ? 'public' : '');
  }
});

test('managed setup advances on Enter and validates every step before showing Review', () => {
  const start = app.indexOf('mountEach("[data-np-php-setup]"');
  const setup = app.slice(start, app.indexOf('mountEach("[data-np-php-app] form', start));
  const handlers = {};
  let invalidFocus = false;
  const invalid = {checkValidity:()=>false,reportValidity(){},focus(){invalidFocus=true;}};
  const panels = [0,1,2,3].map(i=>({querySelectorAll:()=>i===1?[invalid]:[],focus(){}}));
  const links = panels.map(()=>({classList:{toggle(){}}, setAttribute(){}, removeAttribute(){},
    addEventListener(_, fn){this.click=fn;}}));
  const form = {
    classList:{add(){}}, querySelector:()=>null,
    querySelectorAll:s=>s.includes('target')?links:panels,
    addEventListener:(name,fn)=>{handlers[name]=fn;}
  };
  vm.runInNewContext(setup,{root:{},each(){},mountEach:(_,__,mount)=>mount(form)});
  const event = {target:{tagName:'INPUT'},key:'Enter',preventDefault(){this.defaultPrevented=true;}};
  handlers.keydown(event);
  assert.equal(event.defaultPrevented,true);
  assert.equal(panels[1].hidden,false);
  links[0].click(event);
  links[3].click(event);
  assert.equal(panels[1].hidden,false);
  assert.equal(panels[3].hidden,true);
  assert.equal(invalidFocus,true);
  const submit = {preventDefault(){this.defaultPrevented=true;}};
  handlers.submit(submit);
  assert.equal(submit.defaultPrevented,true);
});

test('WordPress dismissal resets uninstall choices', () => {
  const env = {Event};
  vm.runInNewContext(code('clearApplicationDialog'), env);
  const steps = [];
  const form = {reset:()=>steps.push('reset'),querySelector:()=>({dispatchEvent:e=>steps.push(e.type)})};
  env.clearApplicationDialog({id:'wordpress-uninstall-dialog',querySelector:s=>s.includes('uninstall')?form:null});
  assert.deepEqual(steps,['reset','change']);
});
