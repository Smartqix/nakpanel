const installLifecycle = require('./lifecycle_harness.cjs');
const test=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const {source, code} = require('./script_source.cjs');
test('server forms serialize browser fields and preserve the selected action',async()=>{
 let body,url;
 class Fields extends Map {constructor(){super([['service_id','web']])}}
 const form={closest:()=>null,getAttribute:name=>name==='action'?'/tools-settings/services/action':false,action:{namedActionButtons:true}};
 const context=vm.createContext({form,FormData:Fields,URLSearchParams,formStatus:()=>null,getServiceTracker:()=>null,csrfToken:()=> 'csrf',setFormBusy(){},clearSensitiveInputs(){},fetch:async(target,opts)=>{url=target;body=opts.body;return {ok:true,json:async()=>({ok:true})}}});
 installLifecycle(context);
 vm.runInContext(code('submitServerAdminForm')+'\nsubmitServerAdminForm(form,{name:"action",value:"reload"});',context);
 await new Promise(r=>setImmediate(r));
 assert.ok(body instanceof URLSearchParams,'request must use the native URL-encoded form contract');
 assert.equal(body.toString(),'service_id=web&action=reload');
 assert.equal(url,'/tools-settings/services/action','a control named action must not replace the form endpoint');
});
test('service progress uses its visible notice rather than the collapsed authorization form',()=>{
 const service={};
 const form={querySelector:()=>null};
 const context=vm.createContext({form,document:{querySelector:()=>service}});
 vm.runInContext(code('formStatus')+'\nresult=formStatus(form);',context);
 assert.equal(context.result,service);
});
test('closing service menus keeps only the selected menu and restores its opener on Escape',()=>{
 let focused=0;
 const opener={setAttribute(){},focus(){focused++}},first={open:true,querySelector:()=>opener},second={open:true,querySelector:()=>opener};
 const context=vm.createContext({first,each:(_selector,_root,fn)=>[first,second].filter(m=>m.open).forEach(fn),document:{}});
 vm.runInContext(code('closeServiceMenus')+'\ncloseServiceMenus(first,false);',context);
 assert.equal(first.open,true);assert.equal(second.open,false);assert.equal(focused,0);
 vm.runInContext('closeServiceMenus(null,true);',context);
 assert.equal(first.open,false);assert.equal(focused,1);
});
test('server administration ignores a second pending submission',()=>{
 let busy=false,calls=0;
 const form={closest:()=>null,getAttribute:()=>busy?'true':'false'};
 const context=vm.createContext({form,FormData:class extends Map{constructor(){super()}},URLSearchParams,formStatus:()=>null,getServiceTracker:()=>null,csrfToken:()=>'',setFormBusy:(_,value)=>{busy=value;},fetch:()=>{calls++;return new Promise(()=>{});}});
 installLifecycle(context);
  vm.runInContext(code('submitServerAdminForm')+'\nsubmitServerAdminForm(form);submitServerAdminForm(form);',context);
 assert.equal(calls,1);
});
test('operation polling stops when its view is removed',()=>{
 const callbacks=[]; let calls=0;
 const context=vm.createContext({window:{fetch:true,setTimeout:fn=>callbacks.push(fn)},fetch:()=>{calls++;return new Promise(()=>{});},status:{isConnected:false}});
 installLifecycle(context);
  vm.runInContext(code('pollServerOperation')+'\npollServerOperation("123",status);',context);
 assert.equal(callbacks.length,0);
 assert.equal(calls,0);
});
test('a long-running operation explains when automatic checking pauses',async()=>{
 const callbacks=[]; let calls=0;
 const status={isConnected:true,setAttribute:()=>{},textContent:''};
 const context=vm.createContext({window:{fetch:true,setTimeout:fn=>callbacks.push(fn)},fetch:async()=>{calls++;return {ok:true,json:async()=>({ok:true,operation:{status:'running'}})};},status});
 installLifecycle(context);
  vm.runInContext(code('pollServerOperation')+'\npollServerOperation("123",status);',context);
 while(callbacks.length){ callbacks.shift()(); await new Promise(resolve=>setImmediate(resolve)); }
 assert.equal(calls,40);
 assert.match(status.textContent,/checking paused/);
 assert.match(status.textContent,/do not submit/);
});

function passwordStep(answer) {
 let submit, detached=false;
 const status={},notice={textContent:'Recent authentication is required',setAttribute(name,value){this[name]=value}},requests=[],cleared=[];
 status.setAttribute=notice.setAttribute;
 const form={action:'/tools-settings/reauthenticate',getAttribute:()=>null,closest:selector=>selector==='[data-np-reauth-form]'?form:null,
  querySelector:selector=>selector==='[data-np-reauth-status]'?status:null};
 const leaving=new AbortController();
 const window={fetch:async(url,options)=>{requests.push({url,options});return answer},NakpanelUI:{kit:{lifetime:()=>leaving.signal,csrfToken:()=>'csrf',
  setFormBusy(){},clearSensitiveInputs:target=>cleared.push(target),refreshPage(){throw Error('this page does not reload')}}}};
 vm.runInNewContext(fs.readFileSync(__dirname+'/static/reauth.js','utf8'),{window,URLSearchParams,FormData:class{*[Symbol.iterator](){yield['password','typed']}},
  document:{body:{dataset:{npRoute:'settings'}},addEventListener:(_type,fn)=>{submit=fn},querySelector:()=>notice}});
 return {status,notice,requests,cleared,form,leave:()=>leaving.abort(),async send(){submit({target:form,preventDefault(){}});await new Promise(r=>setImmediate(r))}};
}
test('confirming your password clears the stale service warning without replaying an action',async()=>{
 const page=passwordStep({ok:true,json:async()=>({ok:true})});await page.send();
 assert.equal(page.requests.length,1);assert.equal(page.requests[0].url,'/tools-settings/reauthenticate');
 assert.match(page.status.textContent,/refreshed for 10 minutes/);assert.match(page.notice.textContent,/Choose the service action/);assert.equal(page.notice.role,'status');
 assert.deepEqual(page.cleared,[page.form]);
});
test('a wrong password is announced beside the field and the typed value is cleared',async()=>{
 const page=passwordStep({ok:false,json:async()=>({ok:false,error:'That password is not correct.'})});await page.send();
 assert.equal(page.status.textContent,'That password is not correct.');assert.equal(page.status.role,'alert');
 assert.equal(page.notice.textContent,'Recent authentication is required');assert.deepEqual(page.cleared,[page.form]);
});
test('a password answer cannot write to the page that follows',async()=>{
 const page=passwordStep({ok:true,json:async()=>({ok:true})});const sent=page.send();page.leave();await sent;
 assert.equal(page.notice.textContent,'Recent authentication is required');
});

test('a server failure retains uncertainty until a successful status check',async()=>{
 const {createServiceTracker}=require('./static/service-controls.js');
 let rendered;
 const tracker=createServiceTracker({load:async()=>{throw Error('status unavailable')},render:items=>rendered=items,isCurrent:()=>true});
 const form={closest:()=>null,getAttribute:()=>null};
 class Fields extends Map{constructor(){super([['service_id','web'],['action','restart']])}}
 const context=vm.createContext({form,FormData:Fields,URLSearchParams,formStatus:()=>null,getServiceTracker:()=>tracker,csrfToken:()=> '',setFormBusy(){},clearSensitiveInputs(){},fetch:async()=>{const error=Error('upstream unavailable');error.status=502;throw error}});
 installLifecycle(context);
 vm.runInContext(code('submitServerAdminForm')+'\nsubmitServerAdminForm(form);',context);
 await new Promise(r=>setImmediate(r));
 assert.equal(rendered.get('web')?.status,'unknown');
 assert.equal(rendered.get('web')?.action,'restart');
});
test('inventory refresh preserves the form behind an open confirmation, including late responses',async()=>{
 let dialogOpen=true,calls=0,resolve;
 const target={isConnected:true},signal=new AbortController().signal;
 const context=vm.createContext({window:{fetch:true},document:{querySelector:selector=>selector==='[data-np-settings-inventory]'?target:dialogOpen?{}:null},lifetime:()=>signal,each(){},fetch:()=>{calls++;return new Promise(r=>resolve=r)}});
 vm.runInContext(code('loadServerInventory')+'\nresult=loadServerInventory();',context);
 assert.equal(calls,0,'an open confirmation must defer inventory requests');assert.equal(await context.result,false);
 dialogOpen=false;vm.runInContext('result=loadServerInventory();',context);assert.equal(calls,1);
 dialogOpen=true;resolve({ok:true,json:async()=>({ok:true,inventory:{services:[]}})});
 assert.equal(await context.result,false,'a late inventory response must not rebuild action forms inside confirmation');
});

for(const outcome of ['reauth-required','accepted'])test('detached service forms cannot change the next page: '+outcome,async()=>{
 let resolve,reject,globalWrites=0,taskRefreshes=0;
 const form={isConnected:true,closest:()=>null,getAttribute:()=>null};
 const status={setAttribute(){},getAttribute:()=> 'status'};
 class Fields extends Map{constructor(){super([['service_id','web'],['action','restart']])}}
 const context=vm.createContext({form,FormData:Fields,URLSearchParams,CustomEvent:class{constructor(type){this.type=type}},formStatus:()=>status,getServiceTracker:()=>null,csrfToken:()=>'',setFormBusy(){},clearSensitiveInputs(){},document:{querySelector(){globalWrites++;return {querySelector(){return {focus(){globalWrites++}}},setAttribute(){globalWrites++}}},dispatchEvent(event){if(event.type==='np:operations-refresh')taskRefreshes++}},fetch:()=>new Promise((done,fail)=>{resolve=done;reject=fail})});
 installLifecycle(context);
 vm.runInContext(code('submitServerAdminForm')+'\nsubmitServerAdminForm(form);',context);
 form.isConnected=false;
 if(outcome==='reauth-required'){const error=Error('reauth required');error.status=428;reject(error)}
 else resolve({ok:true,json:async()=>({ok:true,result:{operation_id:'op_accepted',task_id:41}})});
 await new Promise(r=>setImmediate(r));
 assert.equal(globalWrites,0,'an old response reached the new page');
 assert.equal(taskRefreshes,outcome==='accepted'?1:0,'accepted background work still refreshes Tasks');
});

test('an inventory row replacement on the same page retains an accepted task identity',async()=>{
 const {createServiceTracker}=require('./static/service-controls.js');
 let resolve,rendered;
 const tracker=createServiceTracker({load:async()=>[],render:items=>rendered=items,isCurrent:()=>true});
 const page={isConnected:true},form={isConnected:true,closest:()=>page,getAttribute:()=>null};
 class Fields extends Map{constructor(){super([['service_id','web'],['action','restart']])}}
 const context=vm.createContext({form,FormData:Fields,URLSearchParams,CustomEvent:class{},formStatus:()=>null,getServiceTracker:()=>tracker,csrfToken:()=>'',setFormBusy(){},clearSensitiveInputs(){},document:{dispatchEvent(){}},fetch:()=>new Promise(done=>resolve=done)});
 installLifecycle(context);
 vm.runInContext(code('submitServerAdminForm')+'\nsubmitServerAdminForm(form);',context);
 form.isConnected=false;
 resolve({ok:true,json:async()=>({ok:true,result:{operation_id:'op_accepted',task_id:41}})});
 await new Promise(r=>setImmediate(r));
 assert.equal(rendered.get('web')?.operation_id,'op_accepted');assert.equal(rendered.get('web')?.task_id,41);
});

test('typed host operation posts encoded fields to the form URL and leaves rejected requests visible inside the dialog', async () => {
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
  vm.runInContext(code('submitPhase26Form'), context);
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
  vm.runInContext(code('securityAction', 'bindSecurityControls'), context);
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
  vm.runInContext(code('updateInstallSelection'), context);
  context.updateInstallSelection();
  assert.equal(count.textContent, '2 packages selected');
  assert.equal(review.textContent, 'security-lib, standard-lib');
  assert.equal(button.disabled, false);
  selected.length = 0;
  context.updateInstallSelection();
  assert.equal(button.disabled, true);
  assert.doesNotMatch(review.textContent, /security-lib/);
});

test('dashboard, settings and plan section links focus the requested group after navigation', () => {
  for (const hash of ['', '#home-attention', '#rotation', '#firewall', '#ssh', '#malware', '#postgresql', '#incremental', '#filter', '#plan-security', '#plan-applications', '#plan-filter', '#plan-retention', '#plan-check-42']) {
    const calls = [];
    const target = {
      isConnected:true, closest:()=>null, hasAttribute:()=>false, setAttribute:(k,v)=>calls.push([k,v]),
      focus:()=>calls.push('focus'), scrollIntoView:()=>calls.push('scroll')
    };
    const section = {querySelector:selector=>selector===hash ? target : null};
    const context = vm.createContext({section,
      window:{location:{hash}, requestAnimationFrame:cb=>cb()}
    });
    vm.runInContext(code('followSectionLink')+'followSectionLink(section);',context);
    assert.deepEqual(calls,hash ? [['tabindex','-1'],'focus','scroll'] : []);
  }
});

test('a newly mounted dashboard can focus the warning panel itself', () => {
  const calls = [];
  const target = {
    matches:selector=>selector==='#home-attention', querySelector:()=>null,
    isConnected:true, closest:()=>null, hasAttribute:()=>true,
    focus:()=>calls.push('focus'), scrollIntoView:()=>calls.push('scroll')
  };
  const context = vm.createContext({target,
    window:{location:{hash:'#home-attention'}, requestAnimationFrame:cb=>cb()}
  });
  assert.match(code('mount'), /mountEach\("[^"]*#home-attention[^"]*", root, followSectionLink\)/);
  vm.runInContext(code('followSectionLink')+'followSectionLink(target);',context);
  assert.deepEqual(calls,['focus','scroll']);
});

test('late archive and jail rows keep the requested section visible until the user moves on', () => {
  for (const hash of ['#rotation', '#incremental', '#malware', '#ssh', '#firewall']) {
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
      lifetime:()=>page.signal, later:(el,fn)=>{expired = fn;}, section});
    vm.runInContext(code('followSectionLink')+'followSectionLink(section);',context);
    resized();
    assert.equal(scrolls, 2);
    if(hash==='#rotation'||hash==='#incremental') win.dispatchEvent(new Event('wheel'));
    if(hash==='#malware') page.abort();
    if(hash==='#ssh') expired();
    if(hash==='#firewall') { context.document.activeElement = null; resized(); }
    assert.ok(stopped);
    resized();
    assert.equal(scrolls, 2);
  }
});

test('polling failures report an uncertain outcome and where to check it', async () => {
  const callbacks = [];
  let calls = 0;
  const status = {isConnected:true, hidden:true, setAttribute(key, value) { this[key] = value; }};
  const context = vm.createContext({
    window:{fetch:true, setTimeout:fn=>callbacks.push(fn)},
    fetch:async()=>{calls++; throw Error('offline');},
  });
  installLifecycle(context);
  vm.runInContext(code('pollServerOperation'), context);
  context.pollServerOperation('op_123', status);
  while (callbacks.length && calls < 20) {
    callbacks.shift()();
    await new Promise(resolve => setImmediate(resolve));
  }
  assert.equal(calls, 10);
  assert.equal(status.hidden, false);
  assert.equal(status.role, 'alert');
  assert.match(status.textContent, /op_123.*Check Activity/);
});

test('MariaDB check warnings survive a later OK for the same table', () => {
  const context = vm.createContext({});
  vm.runInContext(code('showDatabaseCheck'), context);
  const notice = {setAttribute(key, value) { this[key] = value; }};
  context.showDatabaseCheck(notice, {});
  assert.equal(notice.textContent, 'No tables were checked.');
  const ok = {table:'posts',status:'status',message:'OK'};
  context.showDatabaseCheck(notice, {checks:[ok]});
  assert.equal(notice.textContent, '1 table checked. No issues reported.');
  assert.equal(notice.role, 'status');
  context.showDatabaseCheck(notice, {checks:[
    {table:'posts',status:'warning',message:'private message'}, ok, {...ok, table:'comments'},
  ]});
  assert.equal(notice.textContent, '2 tables checked. Review posts.');
  assert.equal(notice.role, 'alert');
});

test('protected database actions open and focus the password step, without replaying an expired request', async () => {
  let calls = 0, focused = false;
  const details = {open:false};
  const password = {closest:()=>details, focus(){focused=true;}};
  const prompt = {hidden:true, setAttribute(key, value){this[key]=value;}};
  const dialog = {open:true, closest:()=>null, querySelector:selector=>({
    '[data-np-reauth-form] input[name="password"]':password,
    '[data-np-reauth-status]':prompt,
  })[selector]};
  const form = {getAttribute:()=>null, closest:s=>s==='dialog'?dialog:null, matches:()=>true};
  const notice = {setAttribute(){}};
  const context = vm.createContext({
    document:{querySelector:()=>notice}, FormData:class extends Map{constructor(){super();}},
    URLSearchParams, csrfToken:()=>'', setFormBusy(){}, clearSensitiveInputs(){}, updateInstallSelection(){},
    fetch:async()=>{calls++;return {ok:false,status:428,json:async()=>({ok:false})};},
  });
  installLifecycle(context);
  vm.runInContext(code('submitPhase26Form'), context);
  context.submitPhase26Form(form, '[data-np-database-operation]');
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(calls,1);
  assert.equal(details.open,true);
  assert.equal(focused,true);
  assert.equal(prompt.hidden,false);
  assert.equal(prompt.role,'alert');
  assert.match(prompt.textContent,/Confirm your administrator password/);
  assert.equal(notice.hidden,true);
});

test('firewall status reflects the enabled flag independently of permission to edit', async () => {
  const status = {};
  const context = vm.createContext({
    window:{fetch:true},document:{querySelector:s=>s==='[data-np-security-state]'?status:null},
    loadSecurityBans(){},lifetime:()=>new AbortController().signal,
    fetch:async()=>({ok:true,json:async()=>({ok:true,policy:{firewall:{enabled:false}},capabilities:{firewall_mutation:true}})}),
  });
  vm.runInContext(code('loadServerSecurity'),context);
  context.loadServerSecurity();
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(status.textContent,'Managed firewall off');
  assert.match(status.className,/np-pill-pend/);
});

test('the update simulation outcome stays visible after refreshing the inventory', async () => {
  const target = {dataset:{eligible:'1'},replaceChildren(){}};
  const status = {setAttribute(key,value){this[key]=value;}};
  const context = vm.createContext({
    window:{fetch:true}, document:{querySelector:s=>({
      '[data-np-update-packages]':target, '[data-np-update-operation]':status,
    })[s]},
    lifetime:()=>new AbortController().signal, csrfToken:()=>'', each(){},
    filterServerUpdates(){}, updateInstallSelection(){},
    pollServerOperation:(_id,_status,done)=>done(),
    fetch:async(url)=>({ok:true,json:async()=>url.endsWith('/dry-run')?{ok:true,operation_id:'op_test'}:{ok:true,updates:{}}}),
  });
  vm.runInContext(code('loadServerUpdates','renderServerUpdates'),context);
  await context.loadServerUpdates(true);
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(status.hidden,false);
  assert.equal(status.role,'status');
  assert.match(status.textContent,/Simulation completed/);
});

test('a manual host refresh verifies the hostname, ignoring stale reads and blocking shutdown on fallback', async () => {
  const target={dataset:{}}, shutdown={disabled:true}, guidance={hidden:false};
  const requests=[];
  const context=vm.createContext({
    window:{fetch:true},ui:{format:require('./static/format.js')},each(){},
    document:{querySelector:s=>({
      '[data-np-settings-inventory]':target,
      '[data-np-power-action="shutdown"]':shutdown,
      '[data-np-power-guidance]':guidance,
    })[s]},
    csrfToken:()=>'fixture', lifetime:()=>new AbortController().signal,
    fetch:(url,init)=>new Promise(resolve=>requests.push({url,init,
      finish:cached=>resolve({ok:true,json:async()=>({ok:true,cached,inventory:{hostname:'fixture.local'}})}),
    })),
  });
  vm.runInContext(code('loadServerInventory'),context);
  const read=context.loadServerInventory(), live=context.loadServerInventory(true);
  assert.equal(requests[0].url,'/tools-settings/inventory');
  assert.equal(requests[0].init.method,'GET');
  assert.equal(requests[1].url,'/tools-settings/inventory/refresh');
  assert.equal(requests[1].init.method,'POST');
  assert.equal(requests[1].init.headers['X-Nakpanel-CSRF'],'fixture');
  requests[1].finish(false);
  assert.equal(await live,true);
  requests[0].finish(true);
  assert.equal(await read,false);
  assert.equal(shutdown.disabled,false);
  assert.equal(guidance.hidden,true);
  assert.equal(target.dataset.host,'fixture.local');
  const fallback=context.loadServerInventory(true);
  requests[2].finish(true);
  assert.equal(await fallback,false);
  assert.equal(shutdown.disabled,true);
  assert.equal(guidance.hidden,false);
  assert.equal(target.dataset.host,'');
});

test('a cached service snapshot cannot start a refresh loop for a completed operation', async () => {
  const progress={dataset:{renderKey:'op|succeeded|||'}};
  const row={dataset:{npServiceId:'web'},querySelector:s=>s==='[data-np-service-progress]'?progress:null};
  let reads=0;
  const context=vm.createContext({
    serviceInventoryResult:'',serviceTrackerRoot:{},
    each:(s,_root,fn)=>{if(s==='[data-np-service-id]')fn(row);},
    loadServerInventory:async()=>{reads++;return false;},
    window:{NakpanelServices:require('./static/service-controls.js')},
  });
  vm.runInContext(code('renderServiceOperations'),context);
  const items=new Map([['web',{operation_id:'op',status:'succeeded'}]]);
  context.renderServiceOperations(items);
  await new Promise(resolve=>setImmediate(resolve));
  context.renderServiceOperations(items);
  assert.equal(reads,1);
});
