const test = require('node:test');
const assert = require('node:assert/strict');
const {matchesBackup, backupStateSignature, backupPending, backupOperationMessage} = require('./backups.js');
test('backup filtering is case insensitive and domain exact', () => {
  assert.equal(matchesBackup('Blog.Example.com','2026-10-19','blog',''),true);
  assert.equal(matchesBackup('blog.example.com','2026-10-19','','example.com'),false);
  assert.equal(matchesBackup('blog.example.com','2026-10-19','2026','blog.example.com'),true);
});
test('fast completion never leaves a permanent removing or creating notice',()=>{
  assert.match(backupOperationMessage(true,{},['12']),/backups removed/);
  assert.match(backupOperationMessage(true,{'12':'delete_failed'},['12']),/could not/);
  assert.match(backupOperationMessage(false,{'12':'active'},['12']),/ready/);
  assert.match(backupOperationMessage(false,{'12':'pending'},['12']),/Creating/);
});
test('polling detects removal and ignores key ordering', () => {
  assert.equal(backupStateSignature({2:'active',1:'pending'}),backupStateSignature({1:'pending',2:'active'}));
  assert.notEqual(backupStateSignature({1:'deleting'}),backupStateSignature({}));
  assert.equal(backupPending({1:'deleting'}),true);
  assert.equal(backupPending({1:'delete_failed'}),false);
});

test('a long restore in Backup Manager keeps polling after five minutes', async () => {
  const vm = require('node:vm'), fs = require('node:fs');
  let now = 0, scheduled;
  const manager = {querySelector: () => null, querySelectorAll: () => []};
  const document = {
    hidden: true, addEventListener() {}, getElementById() {},
    querySelector: s => s === '[data-np-backup-manager]' ? manager :
      s === '[data-np-restores]' ? {hasAttribute: () => true} : null
  };
  vm.runInNewContext(fs.readFileSync(require.resolve('./backups.js'), 'utf8'), {
    window: {document, NakpanelUI: {kit: {onDialog() {}}}}, Date: {now: () => now},
    setTimeout: (callback, delay) => {scheduled = {callback,delay};}, clearTimeout: () => {scheduled = null;}
  });
  now = 360000;
  await scheduled.callback();
  assert.ok(scheduled && scheduled.delay >= 15000, 'should check again at a reduced rate');
});

test('accepted backup with failed list refresh reports progress outside the closed dialog', async () => {
  const vm = require('node:vm'), fs = require('node:fs');
  const notice = {hidden:true};
  const root = {isConnected:true, contains:()=>false,querySelector:s=>s==='[data-np-backup-progress]'?notice:null,querySelectorAll:()=>[]};
  const handlers = {}, dialog = {open:true};
  const document = {
    addEventListener(name, handle) {handlers[name]=handle;}, getElementById() {},
    querySelector: s => s === '[data-np-backup-manager]' ? root : null
  };
  let posts = 0;
  const ui = {kit:{onDialog() {}}, dialogs:{close:d=>{d.open=false;}}, setBusy() {},
    fetch:async()=>{posts++;return {json:async()=>({backup_id:2})};}};
  const form = {action:'/backups',dataset:{},matches:s=>s.includes('[data-np-backup-create-form]'),closest:()=>dialog};
  vm.runInNewContext(fs.readFileSync(require.resolve('./backups.js'),'utf8'),{
    window:{document,NakpanelUI:ui,location:{href:'https://panel.test/subscriptions/1?tab=backups'},fetch:async()=>({ok:false})},
    AbortController,URL,URLSearchParams,setTimeout,clearTimeout,FormData:class { *[Symbol.iterator](){} }
  });
  await handlers.submit({target:form,preventDefault(){}});
  assert.equal(posts,1);
  assert.equal(dialog.open,false);
  assert.equal(notice.hidden,false);
  assert.match(notice.textContent,/accepted.*Refresh/);
  assert.equal(form.dataset.busy,'false');
});
