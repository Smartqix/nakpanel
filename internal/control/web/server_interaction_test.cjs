const installLifecycle = require('./lifecycle_harness.cjs');
const test=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const source=fs.readFileSync(__dirname+'/static/app.js','utf8');
test('server forms serialize browser fields and preserve the selected action',async()=>{
 const start=source.indexOf('  function submitServerAdminForm('),end=source.indexOf('\n  function ',start+5);
 let body,url;
 class Fields extends Map {constructor(){super([['service_id','web']])}}
 const form={matches:()=>false,getAttribute:name=>name==='action'?'/tools-settings/services/action':false,action:{namedActionButtons:true}};
 const context=vm.createContext({form,FormData:Fields,URLSearchParams,formStatus:()=>null,csrfToken:()=> 'csrf',setFormBusy(){},clearSensitiveInputs(){},fetch:async(target,opts)=>{url=target;body=opts.body;return {ok:true,json:async()=>({ok:true})}}});
 installLifecycle(context);
 vm.runInContext(source.slice(start,end)+'\nsubmitServerAdminForm(form,{name:"action",value:"reload"});',context);
 await new Promise(r=>setImmediate(r));
 assert.ok(body instanceof URLSearchParams,'request must use the native URL-encoded form contract');
 assert.equal(body.toString(),'service_id=web&action=reload');
 assert.equal(url,'/tools-settings/services/action','a control named action must not replace the form endpoint');
});
test('service progress uses its visible notice rather than the collapsed authorization form',()=>{
 const start=source.indexOf('  function formStatus('),end=source.indexOf('\n  function ',start+5);
 const service={},reauth={},scope={querySelector:selector=>selector==='[data-np-reauth-status]'?reauth:service};
 const form={matches:()=>false,closest:()=>scope};
 const context=vm.createContext({form,document:{querySelector:()=>service}});
 vm.runInContext(source.slice(start,end)+'\nresult=formStatus(form,"[data-np-service-operation]");',context);
 assert.equal(context.result,service);
});
test('closing service menus keeps only the selected menu and restores its opener on Escape',()=>{
 const start=source.indexOf('  function closeServiceMenus('),end=source.indexOf('\n  function ',start+5);
 let focused=0;
 const opener={setAttribute(){},focus(){focused++}},first={open:true,querySelector:()=>opener},second={open:true,querySelector:()=>opener};
 const context=vm.createContext({first,each:(_selector,_root,fn)=>[first,second].filter(m=>m.open).forEach(fn),document:{}});
 vm.runInContext(source.slice(start,end)+'\ncloseServiceMenus(first,false);',context);
 assert.equal(first.open,true);assert.equal(second.open,false);assert.equal(focused,0);
 vm.runInContext('closeServiceMenus(null,true);',context);
 assert.equal(first.open,false);assert.equal(focused,1);
});
test('server administration ignores a second pending submission',()=>{
 const start=source.indexOf('  function submitServerAdminForm(');
 const end=source.indexOf('\n  function ',start+5);
 let busy=false,calls=0;
 const form={matches:()=>false,getAttribute:()=>busy?'true':'false'};
 const context=vm.createContext({form,FormData:class{},URLSearchParams,formStatus:()=>null,csrfToken:()=>'',setFormBusy:(_,value)=>{busy=value;},fetch:()=>{calls++;return new Promise(()=>{});}});
 installLifecycle(context);
  vm.runInContext(source.slice(start,end)+'\nsubmitServerAdminForm(form);submitServerAdminForm(form);',context);
 assert.equal(calls,1);
});
test('operation polling stops when its view is removed',()=>{
 const start=source.indexOf('  function pollServerOperation(');
 const end=source.indexOf('\n  function ',start+5);
 const callbacks=[]; let calls=0;
 const context=vm.createContext({window:{fetch:true,setTimeout:fn=>callbacks.push(fn)},fetch:()=>{calls++;return new Promise(()=>{});},status:{isConnected:false}});
 installLifecycle(context);
  vm.runInContext(source.slice(start,end)+'\npollServerOperation("123",status);',context);
 assert.equal(callbacks.length,0);
 assert.equal(calls,0);
});
test('a long-running operation explains when automatic checking pauses',async()=>{
 const start=source.indexOf('  function pollServerOperation(');
 const end=source.indexOf('\n  function ',start+5);
 const callbacks=[]; let calls=0;
 const status={isConnected:true,setAttribute:()=>{},textContent:''};
 const context=vm.createContext({window:{fetch:true,setTimeout:fn=>callbacks.push(fn)},fetch:async()=>{calls++;return {ok:true,json:async()=>({ok:true,operation:{status:'running'}})};},status});
 installLifecycle(context);
  vm.runInContext(source.slice(start,end)+'\npollServerOperation("123",status);',context);
 while(callbacks.length){ callbacks.shift()(); await new Promise(resolve=>setImmediate(resolve)); }
 assert.equal(calls,40);
 assert.match(status.textContent,/checking paused/);
 assert.match(status.textContent,/do not submit/);
});

test('successful reauthentication clears the stale service warning without replaying an action',async()=>{
 const start=source.indexOf('  function submitServerAdminForm('),end=source.indexOf('\n  function ',start+5);
 const feedback={hidden:false,textContent:'Recent authentication is required',setAttribute(name,value){this[name]=value}},status={setAttribute(){},getAttribute:()=> 'status'};
 const form={matches:selector=>selector==='[data-np-reauth-form]',getAttribute:name=>name==='action'?'/tools-settings/reauthenticate':null};
 let requests=0;
 const context=vm.createContext({form,FormData:class extends Map{constructor(){super()}},URLSearchParams,formStatus:()=>status,csrfToken:()=> 'csrf',setFormBusy(){},clearSensitiveInputs(){},document:{querySelector:()=>feedback},fetch:async()=>{requests++;return {ok:true,json:async()=>({ok:true})}}});
 installLifecycle(context);
 vm.runInContext(source.slice(start,end)+'\nsubmitServerAdminForm(form);',context);
 await new Promise(r=>setImmediate(r));
 assert.equal(requests,1);assert.match(feedback.textContent,/Authentication refreshed/);assert.equal(feedback.role,'status');
});

test('a server failure retains uncertainty until a successful status check',async()=>{
 const {createServiceTracker}=require('./static/service-controls.js');
 let rendered;
 const tracker=createServiceTracker({load:async()=>{throw Error('status unavailable')},render:items=>rendered=items,isCurrent:()=>true});
 const start=source.indexOf('  function submitServerAdminForm('),end=source.indexOf('\n  function ',start+5);
 const form={matches:s=>s==='[data-np-service-form]',getAttribute:()=>null};
 class Fields extends Map{constructor(){super([['service_id','web'],['action','restart']])}}
 const context=vm.createContext({form,FormData:Fields,URLSearchParams,formStatus:()=>null,getServiceTracker:()=>tracker,csrfToken:()=> '',setFormBusy(){},clearSensitiveInputs(){},fetch:async()=>{const error=Error('upstream unavailable');error.status=502;throw error}});
 installLifecycle(context);
 vm.runInContext(source.slice(start,end)+'\nsubmitServerAdminForm(form);',context);
 await new Promise(r=>setImmediate(r));
 assert.equal(rendered.get('web')?.status,'unknown');
 assert.equal(rendered.get('web')?.action,'restart');
});
test('inventory refresh preserves the form behind an open confirmation, including late responses',async()=>{
 const start=source.indexOf('  function loadServerInventory('),end=source.indexOf('\n  function ',start+5);
 let dialogOpen=true,calls=0,resolve;
 const target={isConnected:true},signal=new AbortController().signal;
 const context=vm.createContext({window:{fetch:true},document:{querySelector:selector=>selector==='[data-np-settings-inventory]'?target:dialogOpen?{}:null},lifetime:()=>signal,each(){},fetch:()=>{calls++;return new Promise(r=>resolve=r)}});
 vm.runInContext(source.slice(start,end)+'\nresult=loadServerInventory();',context);
 assert.equal(calls,0,'an open confirmation must defer inventory requests');assert.equal(await context.result,false);
 dialogOpen=false;vm.runInContext('result=loadServerInventory();',context);assert.equal(calls,1);
 dialogOpen=true;resolve({ok:true,json:async()=>({ok:true,inventory:{services:[]}})});
 assert.equal(await context.result,false,'a late inventory response must not rebuild action forms inside confirmation');
});

for(const outcome of ['authorized','reauth-required','accepted'])test('detached service forms cannot change the next page: '+outcome,async()=>{
 const start=source.indexOf('  function submitServerAdminForm('),end=source.indexOf('\n  function ',start+5);
 let resolve,reject,globalWrites=0,taskRefreshes=0;
 const form={isConnected:true,matches:s=>s===(outcome==='authorized'?'[data-np-reauth-form]':'[data-np-service-form]'),getAttribute:()=>null};
 const status={setAttribute(){},getAttribute:()=> 'status'};
 class Fields extends Map{constructor(){super([['service_id','web'],['action','restart']])}}
 const context=vm.createContext({form,FormData:Fields,URLSearchParams,CustomEvent:class{constructor(type){this.type=type}},formStatus:()=>status,getServiceTracker:()=>null,csrfToken:()=>'',setFormBusy(){},clearSensitiveInputs(){},document:{querySelector(){globalWrites++;return {querySelector(){return {focus(){globalWrites++}}},setAttribute(){globalWrites++}}},dispatchEvent(event){if(event.type==='np:operations-refresh')taskRefreshes++}},fetch:()=>new Promise((done,fail)=>{resolve=done;reject=fail})});
 installLifecycle(context);
 vm.runInContext(source.slice(start,end)+'\nsubmitServerAdminForm(form);',context);
 form.isConnected=false;
 if(outcome==='reauth-required'){const error=Error('reauth required');error.status=428;reject(error)}
 else resolve({ok:true,json:async()=>({ok:true,...(outcome==='accepted'?{result:{operation_id:'op_accepted',task_id:41}}:{})})});
 await new Promise(r=>setImmediate(r));
 assert.equal(globalWrites,0,'an old response reached the new page');
 assert.equal(taskRefreshes,outcome==='accepted'?1:0,'accepted background work still refreshes Tasks');
});

test('an inventory row replacement on the same page retains an accepted task identity',async()=>{
 const {createServiceTracker}=require('./static/service-controls.js');
 let resolve,rendered;
 const tracker=createServiceTracker({load:async()=>[],render:items=>rendered=items,isCurrent:()=>true});
 const start=source.indexOf('  function submitServerAdminForm('),end=source.indexOf('\n  function ',start+5);
 const page={isConnected:true},form={isConnected:true,closest:()=>page,matches:s=>s==='[data-np-service-form]',getAttribute:()=>null};
 class Fields extends Map{constructor(){super([['service_id','web'],['action','restart']])}}
 const context=vm.createContext({form,FormData:Fields,URLSearchParams,CustomEvent:class{},formStatus:()=>null,getServiceTracker:()=>tracker,csrfToken:()=>'',setFormBusy(){},clearSensitiveInputs(){},document:{dispatchEvent(){}},fetch:()=>new Promise(done=>resolve=done)});
 installLifecycle(context);
 vm.runInContext(source.slice(start,end)+'\nsubmitServerAdminForm(form);',context);
 form.isConnected=false;
 resolve({ok:true,json:async()=>({ok:true,result:{operation_id:'op_accepted',task_id:41}})});
 await new Promise(r=>setImmediate(r));
 assert.equal(rendered.get('web')?.operation_id,'op_accepted');assert.equal(rendered.get('web')?.task_id,41);
});

test('typed host operation posts encoded fields to the form URL and leaves rejected requests visible inside the dialog', async () => {
  const start = source.indexOf('  function submitPhase26Form(');
  const end = source.indexOf('\n  function ', start + 5);
  const message = {hidden: true};
  const dialog = {open: true, closest: () => null, querySelector: () => message};
  const form = {
    action: {name: 'action', value: 'reboot'},
    getAttribute: key => key === 'action' ? '/tools-settings/operations/power' : null,
    closest: () => dialog,
    matches: selector => selector === '[data-np-power-form]',
  };
  const status = {setAttribute() {}};
  class Fields extends Map {
    constructor() {super([['action', 'reboot'], ['confirmation', 'invalid']]);}
  }
  let request;
  const context = vm.createContext({
    form, FormData: Fields, URLSearchParams, csrfToken: () => 'token',
    setFormBusy() {}, clearSensitiveInputs() {}, updateInstallSelection() {},
    document: {querySelector: () => status},
    fetch: async (url, options) => {
      request = {url, body: options.body};
      throw Object.assign(new Error('Typed confirmation does not match'), {status: 400});
    },
  });
  installLifecycle(context);
  vm.runInContext(source.slice(start, end), context);
  context.submitPhase26Form(form, '[data-np-power-operation]');
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(request.url, '/tools-settings/operations/power');
  assert.ok(request.body instanceof URLSearchParams);
  assert.equal(request.body.toString(), 'action=reboot&confirmation=invalid');
  assert.equal(message.hidden, false);
  assert.match(message.textContent, /Typed confirmation/);
  assert.equal(dialog.open, true);
});

test('Fail2ban defaults await explicit confirmation once and never offer firewall confirmation', async () => {
  const start = source.indexOf('  async function securityAction(');
  const end = source.indexOf('  function remoteBackupPayload(', start);
  let listener, requests = 0, approved = false, tracked;
  const button = {addEventListener: (_, fn) => {listener = fn;}};
  const root = {querySelector: selector => selector === '[data-np-security-fail2ban-defaults]' ? button : null};
  const notice = {setAttribute() {}};
  const context = vm.createContext({
    document: {activeElement: button, querySelector: selector => selector === '#main-content' ? root : notice},
    askConfirmation: async () => approved, csrfToken: () => 'token',
    pollServerOperation: id => {tracked = id;}, loadServerSecurity() {},
    fetch: async () => {
      requests++;
      return {ok: true, json: async () => ({ok: true, operation_id: 'ban-queue'})};
    },
  });
  installLifecycle(context);
  vm.runInContext(source.slice(start, end), context);
  context.bindSecurityControls(root);
  listener();
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(requests, 0);
  approved = true;
  listener();
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(requests, 1);
  assert.equal(tracked, 'ban-queue');
});

test('update review lists every checked eligible package including filtered rows', () => {
  const start = source.indexOf('  function updateInstallSelection(');
  const end = source.indexOf('\n  function ', start + 5);
  const button = {setAttribute() {}}, review = {}, count = {};
  const form = {getAttribute: () => null, querySelector: selector => ({
    '[data-np-update-install]': button, '[data-np-update-review]': review, '[data-np-update-selected-count]': count,
  })[selector]};
  const selected = [{value: 'security-lib'}, {value: 'standard-lib', hidden: true}];
  const context = vm.createContext({
    document: {querySelector: () => form, querySelectorAll: selector => {
      assert.match(selector, /:checked:not\(:disabled\)/);
      return selected;
    }},
    updateUpdateSelectAll() {},
  });
  vm.runInContext(source.slice(start, end), context);
  context.updateInstallSelection();
  assert.equal(count.textContent, '2 packages selected');
  assert.equal(review.textContent, 'security-lib, standard-lib');
  assert.equal(button.disabled, false);
  selected.length = 0;
  context.updateInstallSelection();
  assert.equal(button.disabled, true);
  assert.doesNotMatch(review.textContent, /security-lib/);
});

test('settings and plan section links focus the requested group after navigation', () => {
  const start = source.indexOf('    mountEach("[data-np-security-state]"');
  const end = source.indexOf('    bindSecurityControls(root);', start);
  for (const hash of ['', '#firewall', '#ssh', '#malware', '#postgresql', '#incremental', '#filter', '#plan-security', '#plan-applications', '#plan-filter']) {
    const calls = [];
    const target = {
      isConnected:true, closest:()=>null, hasAttribute:()=>false, setAttribute:(k,v)=>calls.push([k,v]),
      focus:()=>calls.push('focus'), scrollIntoView:()=>calls.push('scroll')
    };
    const state = {querySelector:selector=>selector===hash ? target : null};
    const context = vm.createContext({
      root:{}, mountEach:(_,root,init)=>init(state),
      loadServerSecurity:()=>calls.push('load'),
      window:{location:{hash}, requestAnimationFrame:cb=>cb()}
    });
    vm.runInContext(source.slice(start,end),context);
    assert.deepEqual(calls,hash ? ['load',['tabindex','-1'],'focus','scroll'] : ['load']);
  }
});

test('late archive and jail rows keep the requested section visible until the user moves on', () => {
  const start = source.indexOf('    mountEach("[data-np-security-state]"');
  const end = source.indexOf('    bindSecurityControls(root);', start);
  for (const hash of ['#incremental', '#malware', '#ssh', '#firewall']) {
    let resized, stopped = false, scrolls = 0, expired;
    const page = new AbortController();
    const win = new EventTarget();
    Object.assign(win, {location:{hash},requestAnimationFrame:cb=>cb(), ResizeObserver:class {
      constructor(fn){ resized = fn; }
      observe(el){ assert.equal(el, section); }
      disconnect(){ stopped = true; }
    }});
    const target = {isConnected:true,closest:()=>null,hasAttribute:()=>true,
      focus(){},scrollIntoView(){scrolls++;}};
    const section = {querySelector:()=>target};
    const context = vm.createContext({window:win, document:{activeElement:target},
      lifetime:()=>page.signal, later:(el,fn)=>{expired = fn;}, root:{},
      mountEach:(_,root,init)=>init(section),loadServerSecurity(){}});
    vm.runInContext(source.slice(start,end),context);
    resized();
    assert.equal(scrolls, 2);
    if(hash==='#incremental') win.dispatchEvent(new Event('wheel'));
    if(hash==='#malware') page.abort();
    if(hash==='#ssh') expired();
    if(hash==='#firewall') { context.document.activeElement = null; resized(); }
    assert.ok(stopped);
    resized();
    assert.equal(scrolls, 2);
  }
});
