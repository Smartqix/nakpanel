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
    window: {document, NakpanelUI: {}}, Date: {now: () => now},
    setTimeout: (callback, delay) => {scheduled = {callback,delay};}, clearTimeout: () => {scheduled = null;}
  });
  now = 360000;
  await scheduled.callback();
  assert.ok(scheduled && scheduled.delay >= 15000, 'should check again at a reduced rate');
});
