const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

const location = '/sites/1?tab=php&notice=site-settings-saved';
const {source, code} = require('./script_source.cjs');

function run({failure, busy = false, memory = '128', router = true} = {}) {
  const requests = [], errors = [], navigation = [];
  const field = {name:'site_php_memory', value:memory, defaultValue:'128'};
  const form = {
    action:'/sites/1/php-settings', dataset:{npDirty:'true'},
    getAttribute: () => busy ? 'true' : 'false',
    querySelector: selector => selector === '.np-php-advanced' ? {querySelectorAll: () => [field]} : null
  };
  class Fields extends FormData {
    constructor() { super(); this.append('desired_php_version','8.5'); this.append(field.name, memory); }
  }
  const context = vm.createContext({
    URLSearchParams, lifetime: () => new AbortController().signal, setFormDirtyState: (target, dirty) => { target.dataset.npDirty = String(dirty); },
    ui: {forms: {clearErrors() {}, showError: (_, failure) => errors.push(failure)}},
    window: {FormData:Fields, location:{assign:url => navigation.push(['document',url])}, NakpanelUI:{
      setBusy: (_, value) => { busy = value; },
      navigate: router && ((url, options) => navigation.push(['fragment',url,options.refresh,form.dataset.npDirty]))
    }},
    fetch: async (url, options) => {
      requests.push(options);
      if (failure) throw failure;
      return {json: async () => ({ok:true,location})};
    }
  });
  vm.runInContext(code('showRefusal', 'submitSitePolicyForm'), context);
  return {requests, errors, navigation, result:context.submitSitePolicyForm(form, null)};
}

test('version-only save retains inherited tuning and refreshes the domain fragment', async () => {
  const f = run(); await f.result;
  assert.equal(f.requests[0].body.get('desired_php_version'), '8.5');
  assert.equal(f.requests[0].body.has('site_php_memory'), false);
  assert.deepEqual(f.navigation, [['fragment',location,true,'false']]);
});

test('tuning edits are submitted and the legacy shell can follow the result', async () => {
  const f = run({memory:'64',router:false}); await f.result;
  assert.equal(f.requests[0].body.get('site_php_memory'), '64');
  assert.deepEqual(f.navigation, [['document',location]]);
});

test('policy forms reject a second pending mutation', async () => {
  const f = run({busy:true}); await f.result;
  assert.equal(f.requests.length, 0);
});

test('policy errors retain field information and never navigate or replay', async () => {
  const payload = {error:'Provider memory ceiling', field:'site_php_memory'};
  const f = run({failure:Object.assign(new Error(payload.error), {payload})}); await f.result;
  assert.deepEqual({...f.errors[0]}, {message:payload.error, field:payload.field});
  assert.deepEqual(f.navigation, []);
  assert.equal(f.requests.length, 1);
});
