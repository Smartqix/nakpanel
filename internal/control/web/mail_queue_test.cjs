const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const {source, code} = require('./script_source.cjs');
const tick = () => new Promise(resolve => setImmediate(resolve));

function queuePage() {
  const page = new AbortController();
  const requests = [];
  function node() {
    return {
      dataset: {}, children: [],
      replaceChildren() { this.children.length = 0; },
      appendChild(child) { this.children.push(child); }
    };
  }
  const rows = node(), status = node();
  const context = vm.createContext({
    window: {fetch() {}}, ui: {format: require('./static/format.js')}, AbortController, URLSearchParams,
    document: {createElement: node, querySelector(selector) {
      return {'[data-np-mail-queue-rows]': rows, '[data-np-mail-queue-state]': status}[selector];
    }},
    lifetime: () => page.signal,
    fetch: (url, options) => new Promise(resolve => requests.push({
      url, signal: options.signal,
      async finish(status, payload) {
        resolve({status, ok:status===200, json:async () => {
          if (payload instanceof Error) throw payload;
          return payload;
        }});
        await tick();
      }
    })),
  });
  for (const name of ['replaceTableWithMessage', 'loadMailQueue', 'queueSummary']) {
    vm.runInContext(code(name),context);
  }
  return {status, first:()=>rows.children[0].children[0].textContent,
    size:()=>rows.children[0].children[5].textContent,
    refresh() { context.loadMailQueue(); return requests.at(-1); }};
}

test('queue refresh cancels obsolete reads and ignores late failures', async () => {
  const h=queuePage();
  const first=h.refresh(), second=h.refresh();
  assert.equal(first.signal.aborted,true);
  assert.equal(second.signal.aborted,false);
  await second.finish(200,{ok:true,queue:{messages:[{id:'42',state:'deferred',size_bytes:1536}]}});
  await first.finish(502,{error:'private'});
  assert.equal(h.first(),'42');
  assert.equal(h.size(),'1.5 KB');
  assert.match(h.status.textContent,/1 deferred/);
});

test('queue failures are safe, distinct from empty results and recoverable', async () => {
  const h=queuePage();
  for (const [status,payload,feedback] of [
    [503,{error:'private'},/temporarily/],
    [400,{error:'private'},/filters/],
    [403,{},/administrators/],
    [200,new SyntaxError('private HTML'),/unavailable/],
    [200,{ok:true,queue:{}},/unavailable/],
  ]) {
    await h.refresh().finish(status,payload);
    assert.match(h.status.textContent,feedback);
    assert.doesNotMatch(h.first()+h.status.textContent,/private|empty/);
  }
  await h.refresh().finish(200,{ok:true,queue:{messages:[],truncated:true}});
  assert.match(h.first(),/Narrow/);
  await h.refresh().finish(200,{ok:true,queue:{messages:[]}});
  assert.equal(h.first(),'The mail queue is empty.');
  assert.equal(h.status.textContent,'');
});
