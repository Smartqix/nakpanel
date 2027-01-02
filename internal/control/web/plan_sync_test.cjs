const test = require('node:test');
const assert = require('node:assert/strict');
const ui = require('./static/plan-sync.js');
const fs = require('node:fs');

test('sync rows use a two-column layout rather than icon-slot object rows', () => {
  const source = fs.readFileSync(__dirname + '/static/plan-sync.js', 'utf8');
  assert.match(source, /row.className = "np-plan-sync-row"/);
});

test('WordPress validation rejects enabled zero capacity without changing input', () => {
  const value = {enabled:true, limit:0, unlimited:false, lifecycle:'active'};
  assert.match(ui.wordPressError(value), /positive/);
  assert.equal(value.limit, 0);
  assert.equal(ui.wordPressError({...value, limit:5}), '');
  assert.equal(ui.wordPressError({...value, unlimited:true}), '');
  assert.equal(ui.wordPressError({...value, enabled:false}), '');
  assert.equal(ui.wordPressError({...value, lifecycle:'draft'}), '');
});

test('sync summary distinguishes excluded subscriptions from failures', () => {
  assert.match(ui.summary({synced:2,pending:1,failed:1,excluded:1}), /2 updated.*1 applying.*1 failed.*1 excluded/);
  assert.equal(ui.summary({synced:0,pending:0,failed:0,excluded:0}), 'No linked subscriptions');
  assert.equal(ui.shouldPoll({state:'pending'}), true);
  assert.equal(ui.shouldPoll({state:'failed'}), false);
  assert.equal(ui.shouldPoll({state:'in_sync'}), false);
});

test('sync row labels never claim a pending service is fully applied', () => {
  assert.equal(ui.stateLabel({state:'applying'}), 'Applying services');
  assert.equal(ui.stateLabel({state:'pending'}), 'Waiting for plan update');
  assert.equal(ui.stateLabel({state:'excluded',mode:'locked'}), 'Excluded (locked)');
  assert.equal(ui.stateLabel({state:'failed'}), 'Needs attention');
});

test('hosting requirements identify missing controls without changing the form', () => {
  const a = {nodejs:true, postgresql:true, wordpress_multisite:true, incremental_backups:true, wildcard_tls:true,dnssec:true};
  const limits = {max_sites:1, cpu_percent:0, memory_limit_mb:63, max_tasks:7, max_database_users:0, max_databases:1};
  const issues = ui.requirements(a,limits,'waf');
  for (const text of ['Toolkit','incremental','PostgreSQL','CPU','hosting','SSL/TLS','DNSSEC','firewall']) {
    assert.ok(issues.some(message => message.includes(text)), text);
  }
  assert.equal(limits.cpu_percent,0);
  assert.equal(a.backups,undefined);
  const ready = {...a,hosting_enabled:true,wordpress_toolkit:true,backups:true,tls:true,waf:true,dns:true};
  for (const allowed of [1,-1]) {
    assert.deepEqual(ui.requirements(ready,{...limits,cpu_percent:allowed,memory_limit_mb:allowed<0?-1:64,max_tasks:allowed<0?-1:8,max_database_users:allowed},'waf'),[]);
  }
  assert.deepEqual(ui.requirements({}, {}, 'strict'),[]);
});

test('WordPress warns about missing hosting or database capacity', () => {
  const warnings = ui.requirements({wordpress_toolkit:true}, {max_databases:1}, '');
  assert.match(warnings.join(' '), /hosting.*database user/);
  assert.deepEqual(ui.requirements({wordpress_toolkit:true, hosting_enabled:true},
    {max_sites:1, max_databases:1, max_database_users:-1}, ''), []);
});

test('WordPress automation needs staging and space for its safety backup', () => {
  const access = {hosting_enabled:true, wordpress_toolkit:true, wordpress_auto_updates:true, backups:true};
  const limits = {max_sites:2, max_databases:2, max_database_users:2, max_backups:0, backup_storage_mb:4096};
  assert.match(ui.requirements(access,limits,'').join(' '), /Staging workflows.*backup slots/);
  assert.deepEqual(ui.requirements({...access,staging:true},{...limits,max_backups:-1},''), []);
});
