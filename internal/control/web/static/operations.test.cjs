const {test}=require('node:test');const assert=require('node:assert/strict');const {createOperationsPoller}=require('./operations.js');
function setup(){let resolve,rendered=[],events=[],timers=[],failed=[];const env={hidden:()=>false,setTimeout:f=>(timers.push(f),timers.length),clearTimeout:()=>{},load:(_s,cursor)=>new Promise(r=>resolve=r),render:x=>rendered.push(x),events:x=>events.push(...x),error:x=>failed.push(x)};const poller=createOperationsPoller(env);return {poller,env,rendered,events,timers,failed,resolve:x=>resolve(x)}}
test('old response cannot replace a new navigation scope',async()=>{const x=setup();x.poller.mount('one',0);x.poller.mount('two',0);x.resolve({cursor:2,events:[],page:{scope:'two'}});await new Promise(r=>setImmediate(r));assert.deepEqual(x.rendered,[{scope:'two'}]);x.poller.stop()});
test('reconnect replays durable events and preserves data on failure',async()=>{const x=setup();let n=0;x.env.load=async(_s,c)=>{if(n++===0)return {cursor:3,events:[{id:10,kind:'task.failed'}],page:{count:1}};throw Error('offline')};x.poller.mount('one',0);await new Promise(r=>setImmediate(r));x.timers.shift()();await new Promise(r=>setImmediate(r));assert.equal(x.events.length,1);assert.deepEqual(x.rendered,[{count:1}]);assert.equal(x.failed.at(-1),true);x.poller.stop()});
test('stopping aborts in-flight fetch and ignores its result',async()=>{const x=setup();x.poller.mount('one',0);x.poller.stop();x.resolve({cursor:99,events:[],page:{bad:true}});await new Promise(r=>setImmediate(r));assert.equal(x.rendered.length,0)});
test('late response from prior scope is discarded even if abort is ignored',async()=>{const x=setup(),pending=[];x.env.load=(_s,c,scope)=>new Promise(resolve=>pending.push({resolve,scope,c}));x.poller.mount('old',10);x.poller.mount('new',50);pending[1].resolve({cursor:51,page:{scope:'new'},events:[]});await new Promise(r=>setImmediate(r));pending[0].resolve({cursor:11,page:{scope:'old'},events:[]});await new Promise(r=>setImmediate(r));assert.deepEqual(x.rendered,[{scope:'new'}]);assert.equal(pending[1].c,50);x.poller.stop()});
test('hidden tabs cancel polling; reconnect retains the committed feed cursor',async()=>{const x=setup();let hidden=false,received=[];x.env.hidden=()=>hidden;x.env.load=async(_s,c)=>{received.push(c);return {cursor:40,events:c===30?Array.from({length:20},(_,id)=>({id})):[],page:{}}};x.poller.mount('scope',30);await new Promise(r=>setImmediate(r));hidden=true;x.poller.visibility();const before=received.length;hidden=false;x.poller.visibility();await new Promise(r=>setImmediate(r));assert.equal(received.length,before+1);assert.equal(received.at(-1),40);assert.equal(x.events.length,20);x.poller.stop()});

test('navigation preserves consumed cursor within authenticated scope, including cached fragments',async()=>{
 const x=setup(),received=[];x.env.load=async(_s,c)=>{received.push(c);return {cursor:c===10?11:c===11?12:c,events:[],page:{}}};
 x.poller.mount('/activity',10,'user:1|all');await new Promise(r=>setImmediate(r));
 x.poller.stop();x.poller.mount('/sites/51',99,'user:1|all');await new Promise(r=>setImmediate(r));
 x.poller.stop();x.poller.mount('/activity?tab=tasks',2,'user:1|all');await new Promise(r=>setImmediate(r));
 x.poller.mount('/activity',70,'user:2|all');await new Promise(r=>setImmediate(r));
 assert.deepEqual(received,[10,11,12,70]);x.poller.stop();
});

test('all relevant terminal results beyond eight rows are presented once',async()=>{
 const {terminalResults}=require('./operations.js');
 const events=Array.from({length:12},(_,id)=>({id:id+1,cursor:id+1,kind:['task.succeeded','task.cancelled','task.failed'][id%3],trigger:'manual',operation_kind:'create_backup'}));
 const x=setup();x.env.load=async()=>({cursor:12,events,page:{}});x.env.events=e=>x.events.push(...terminalResults(e));
 x.poller.mount('all',0);await new Promise(r=>setImmediate(r));x.poller.refresh();await new Promise(r=>setImmediate(r));
 assert.equal(x.events.length,12);assert.equal(terminalResults([{kind:'task.succeeded',trigger:'scheduled',operation_kind:'reconcile_system'}]).length,0);x.poller.stop();
});

test('preferences remain unavailable until loaded and stale loads cannot overwrite newer settings',async()=>{
 const {loadPreferenceForm}=require('./operations.js'),controls=[{},{}],pending=[];
 const form={dataset:{},isConnected:true,querySelectorAll:()=>controls};let value;
 const first=loadPreferenceForm(form,()=>new Promise(r=>pending.push(r)),p=>value=p.mode,()=>{});
 assert.ok(controls.every(c=>c.disabled));assert.notEqual(form.dataset.npOpLoaded,'true');
 const second=loadPreferenceForm(form,()=>new Promise(r=>pending.push(r)),p=>value=p.mode,()=>{});
 pending[1]({mode:'immediate'});await second;pending[0]({mode:'off'});await first;
 assert.equal(value,'immediate');assert.equal(form.dataset.npOpLoaded,'true');assert.ok(controls.every(c=>!c.disabled));
 await loadPreferenceForm(form,async()=>{throw Error('offline')},()=>{},()=>{});
 assert.ok(controls.every(c=>c.disabled));assert.notEqual(form.dataset.npOpLoaded,'true');
});

test('settings destinations preserve support context and reject external URLs',()=>{
 const {settingsDestination}=require('./operations.js');
 assert.equal(settingsDestination('/sites/51?tab=ssl','/support/customers/10/activity'),'/support/customers/10/sites/51?tab=ssl');
 assert.equal(settingsDestination('/subscriptions/42?tab=backups','/support/customers/10/activity'),'/support/customers/10/subscriptions/42?tab=backups');
 assert.equal(settingsDestination('/tools-settings/mail','/support/customers/10/activity'),'/tools-settings/mail');
 assert.equal(settingsDestination('/sites/51?tab=mail','/activity'),'/sites/51?tab=mail');
 for(const value of ['https://evil.example/','//evil.example/','/\\evil.example/','javascript:alert(1)','//',''])assert.equal(settingsDestination(value,'/activity'),'');
});

test('poller preserves authentication failure identity for visible sign-in guidance',async()=>{
 const x=setup();let status;x.env.load=async()=>{throw Object.assign(Error('Session expired'),{status:401})};x.env.error=(failed,cause)=>{if(failed)status=cause?.status};
 x.poller.mount('all',0);await new Promise(r=>setImmediate(r));assert.equal(status,401);assert.equal(x.rendered.length,0);x.poller.stop();
});

test('SSE stream parses snapshot and operation_event with monotonic cursor and falls back on error',()=>{
 const {createOperationsStream}=require('./operations.js');
 const sources=[];const timers=new Map();let timerId=0,clock=1000;
 class FakeEventSource{
  constructor(url){this.url=url;this.listeners=new Map();this.closed=false;sources.push(this);}
  addEventListener(type,fn){if(!this.listeners.has(type))this.listeners.set(type,[]);this.listeners.get(type).push(fn);}
  emit(type,data){(this.listeners.get(type)||[]).forEach(fn=>fn({data:typeof data==='string'?data:JSON.stringify(data)}));}
  close(){this.closed=true;}
 }
 const consumed=new Map(),snapshots=[],events=[],pollerStarts=[],pollerStops=[];
 const stream=createOperationsStream({
  EventSource:FakeEventSource,
  consumed,
  now:()=>clock,
  setTimeout:(fn,ms)=>{const id=++timerId;timers.set(id,{fn,at:clock+ms});return id;},
  clearTimeout:id=>timers.delete(id),
  hidden:()=>false,
  scopeQuery:()=>'resource_kind=site&resource_id=51',
  onSnapshot:p=>snapshots.push(p),
  onEvent:e=>events.push(e),
  onError:()=>{},
  startPoller:(s,c,id)=>pollerStarts.push({s,c,id}),
  stopPoller:()=>pollerStops.push(true),
  visibilityPoller:()=>{}
 });

 stream.mount('/sites/51',5,'admin|site:51');
 assert.equal(sources.length,1);
 assert.equal(sources[0].url,'/api/workspace/stream?resource_kind=site&resource_id=51&after=5');

 // Snapshot advances cursor monotonically; stale cursor does not rewind
 sources[0].emit('snapshot',{cursor:12,counts:{unread:2,active_tasks:1},tasks:[]});
 sources[0].emit('snapshot',{cursor:8,counts:{unread:2,active_tasks:1},tasks:[]});
 assert.equal(stream.cursor(),12);
 assert.equal(consumed.get('admin|site:51'),12);
 assert.equal(snapshots.length,2);

 // operation_event skips stale/duplicate cursor <= 12 and accepts > 12 or cursorless events
 sources[0].emit('operation_event',{id:1,cursor:12,kind:'task.succeeded',trigger:'manual',summary:'Stale'});
 sources[0].emit('operation_event',{id:2,cursor:15,kind:'task.succeeded',trigger:'manual',summary:'Fresh'});
 sources[0].emit('operation_event',{id:3,kind:'issue.resolved',summary:'No cursor'});
 assert.deepEqual(events.map(e=>e.id),[2,3]);
 assert.equal(stream.cursor(),15);

 // Error closes EventSource and falls back to poller preserving cursor 15
 sources[0].emit('error',{});
 assert.equal(sources[0].closed,true);
 assert.equal(stream.isPolling(),true);
 assert.deepEqual(pollerStarts,[{s:'/sites/51',c:15,id:'admin|site:51'}]);

 // Unhealthy poll cancels upgrade timer; healthy poll restarts 60s timer and upgrades
 stream.notifyPollResult(false);
 assert.equal(timers.size,0);
 stream.notifyPollResult(true);
 assert.equal(timers.size,1);
 clock+=60000;
 for(const [id,t] of Array.from(timers.entries())){if(t.at<=clock){timers.delete(id);t.fn();}}
 assert.equal(sources.length,2);
 assert.equal(sources[1].url,'/api/workspace/stream?resource_kind=site&resource_id=51&after=15');
 assert.equal(stream.isStreaming(),true);

 // Immediate upgrade on online event after fallback
 sources[1].emit('error',{});
 assert.equal(stream.isPolling(),true);
 stream.online();
 assert.equal(sources.length,3);
 assert.equal(stream.isStreaming(),true);

 stream.stop();
 assert.equal(sources[2].closed,true);

 // auth_expired stops stream and poller immediately and calls onError(true, { status: 401 })
 const authErrors=[];
 let authPollerStopped=0;
 const authStream=createOperationsStream({
  EventSource:FakeEventSource,
  consumed:new Map(),
  setTimeout:(fn,ms)=>{const id=++timerId;timers.set(id,{fn,at:clock+ms});return id;},
  clearTimeout:id=>timers.delete(id),
  hidden:()=>false,
  scopeQuery:()=>'',
  onError:(failed,cause)=>authErrors.push({failed,status:cause?.status}),
  stopPoller:()=>{authPollerStopped++;}
 });
 authStream.mount('/activity',1,'admin|all');
 const authSource=sources.at(-1);
 authSource.emit('auth_expired',{});
 assert.equal(authSource.closed,true);
 assert.equal(authStream.isStarted(),false);
 assert.equal(authPollerStopped>=2,true);
 assert.deepEqual(authErrors,[{failed:true,status:401}]);
});

test('browser runtime keeps SSE alive across #main-content unmount and wires toasts, taskDock, and detail modal',async()=>{
 const fs=require('node:fs'),vm=require('node:vm');
 const {createLifecycle}=require('./navigation.js');

 class MockClassList{
  constructor(){this.set=new Set();}
  add(...n){n.forEach(x=>this.set.add(x));}
  remove(...n){n.forEach(x=>this.set.delete(x));}
  toggle(n,f){if(f===undefined)f=!this.set.has(n);if(f)this.set.add(n);else this.set.delete(n);return f;}
  contains(n){return this.set.has(n);}
 }
 class MockNode{
  constructor(tag,doc){
   this.tagName=tag.toUpperCase();this.ownerDocument=doc;this.children=[];this.parentNode=null;
   this.dataset={};this.attrs={};this.style={};this.classList=new MockClassList();this._className='';
   this.hidden=false;this.textContent='';this.listeners=new Map();this.disabled=false;this.open=false;
  }
  set className(v){this._className=String(v||'');this.classList.set=new Set(this._className.split(/\s+/).filter(Boolean));}
  get className(){return this._className;}
  set id(v){this.attrs.id=String(v);}
  get id(){return this.attrs.id||'';}
  get firstChild(){return this.children[0]||null;}
  get nextSibling(){if(!this.parentNode)return null;const i=this.parentNode.children.indexOf(this);return i>=0&&i+1<this.parentNode.children.length?this.parentNode.children[i+1]:null;}
  get isConnected(){let c=this;while(c){if(c===this.ownerDocument.body||c===this.ownerDocument.documentElement)return true;c=c.parentNode;}return false;}
  insertBefore(n,ref){if(!n)return n;if(n.remove)n.remove();n.parentNode=this;if(!ref){this.children.push(n);return n;}const i=this.children.indexOf(ref);if(i<0)this.children.push(n);else this.children.splice(i,0,n);return n;}
  append(...nodes){for(const n of nodes){if(!n)continue;if(typeof n==='object'&&n.remove)n.remove();this.children.push(n);if(typeof n==='object')n.parentNode=this;}}
  prepend(...nodes){for(let i=nodes.length-1;i>=0;i--){const n=nodes[i];if(!n)continue;if(n.remove)n.remove();this.children.unshift(n);n.parentNode=this;}}
  remove(){if(this.parentNode){const i=this.parentNode.children.indexOf(this);if(i>=0)this.parentNode.children.splice(i,1);this.parentNode=null;}}
  replaceChildren(...nodes){this.children.slice().forEach(n=>n.remove());this.append(...nodes);}
  setAttribute(k,v){this.attrs[k]=String(v);if(k==='class')this.className=v;}
  removeAttribute(k){delete this.attrs[k];}
  getAttribute(k){return Object.prototype.hasOwnProperty.call(this.attrs,k)?this.attrs[k]:null;}
  hasAttribute(k){return Object.prototype.hasOwnProperty.call(this.attrs,k);}
  toggleAttribute(k,f){if(f)this.setAttribute(k,'');else this.removeAttribute(k);}
  addEventListener(t,fn,c=false){const k=t+':'+Boolean(c);if(!this.listeners.has(k))this.listeners.set(k,[]);this.listeners.get(k).push(fn);}
  removeEventListener(t,fn,c=false){const k=t+':'+Boolean(c);const l=this.listeners.get(k);if(l){const i=l.indexOf(fn);if(i>=0)l.splice(i,1);}}
  dispatchEvent(ev){if(!ev.target)ev.target=this;if(!ev.preventDefault)ev.preventDefault=()=>{};if(!ev.stopImmediatePropagation)ev.stopImmediatePropagation=()=>{};(this.listeners.get(ev.type+':true')||[]).slice().forEach(f=>f(ev));(this.listeners.get(ev.type+':false')||[]).slice().forEach(f=>f(ev));if(this.parentNode)this.parentNode.dispatchEvent(ev);else if(this===this.ownerDocument.documentElement)this.ownerDocument.dispatchEvent(ev);}
  contains(n){return n===this||this.children.some(c=>typeof c==='object'&&c.contains(n));}
  matches(sel){
   const parts=sel.trim().split(/\s+/);
   if(parts.length>1){if(!this.matches(parts.at(-1)))return false;let cur=this.parentNode;for(let i=parts.length-2;i>=0;i--){while(cur&&!cur.matches(parts[i]))cur=cur.parentNode;if(!cur)return false;cur=cur.parentNode;}return true;}
   const toks=sel.match(/(#[a-zA-Z0-9_-]+|\[[^\]]+\]|\.[^.\[\s]+|[a-zA-Z0-9_-]+)/g)||[sel];
   return toks.every(tok=>{
    if(tok.startsWith('#'))return this.id===tok.slice(1);
    if(tok.startsWith('.'))return this.classList.contains(tok.slice(1));
    if(tok.startsWith('[')){
     const inner=tok.slice(1,-1),eq=inner.indexOf('=');
     if(eq<0){if(inner.startsWith('data-')){const key=inner.slice(5).replace(/-([a-z])/g,(_m,c)=>c.toUpperCase());return this.dataset[key]!==undefined;}return inner==='open'?this.open||this.hasAttribute('open'):this.hasAttribute(inner);}
     const attr=inner.slice(0,eq),val=inner.slice(eq+1).replace(/^"|"$/g,'');
     if(attr.startsWith('data-')){const key=attr.slice(5).replace(/-([a-z])/g,(_m,c)=>c.toUpperCase());return this.dataset[key]!==undefined&&String(this.dataset[key])===val;}
     return this.getAttribute(attr)===val;
    }
    return this.tagName===tok.toUpperCase();
   });
  }
  querySelectorAll(sel){const out=[];for(const c of this.children){if(typeof c!=='object')continue;if(c.matches(sel))out.push(c);out.push(...c.querySelectorAll(sel));}return out;}
  querySelector(sel){return this.querySelectorAll(sel)[0]||null;}
  closest(sel){let c=this;while(c){if(c.matches&&c.matches(sel))return c;c=c.parentNode;}return null;}
  focus(){this.ownerDocument.activeElement=this;}
  getClientRects(){return [{}];}
  getBoundingClientRect(){return {top:0,bottom:20,left:0,right:300,width:300,height:20};}
  showModal(){this.open=true;this.setAttribute('open','');}
  close(){this.open=false;this.removeAttribute('open');}
  showPopover(){}
  hidePopover(){}
 }

 const docListeners=new Map(),winListeners=new Map(),dispatchedEvents=[],sources=[],fetchCalls=[];
 const doc={
  hidden:false,activeElement:null,
  createElement:t=>new MockNode(t,doc),
  createElementNS:(_ns,t)=>new MockNode(t,doc),
  createTextNode:text=>({textContent:text}),
  addEventListener:(t,f,c=false)=>{const k=t+':'+Boolean(c);if(!docListeners.has(k))docListeners.set(k,[]);docListeners.get(k).push(f);},
  removeEventListener:(t,f,c=false)=>{const k=t+':'+Boolean(c);const l=docListeners.get(k);if(l){const i=l.indexOf(f);if(i>=0)l.splice(i,1);}},
  dispatchEvent:ev=>{dispatchedEvents.push(ev);(docListeners.get(ev.type+':true')||[]).slice().forEach(f=>f(ev));(docListeners.get(ev.type+':false')||[]).slice().forEach(f=>f(ev));},
  querySelector:s=>doc.body.querySelector(s),
  querySelectorAll:s=>doc.body.querySelectorAll(s)
 };
 doc.documentElement=new MockNode('html',doc);
 doc.body=new MockNode('body',doc);
 doc.body.dataset.npRole='admin';
 doc.documentElement.append(doc.body);

 const topbar=new MockNode('header',doc);topbar.className='np-routed-top';
 const shell=new MockNode('div',doc);shell.dataset.npOperationsShell='';shell.dataset.npOperationsScope='';shell.dataset.npOperationsCursor='10';
 const unreadBadge=new MockNode('span',doc);unreadBadge.dataset.npOpCount='unread';
 const activeBadge=new MockNode('span',doc);activeBadge.dataset.npOpCount='active_tasks';
 const quickTasks=new MockNode('div',doc);quickTasks.dataset.npOpQuickTasks='';
 const activityLink=new MockNode('a',doc);activityLink.className='np-routed-nav-item';activityLink.setAttribute('aria-label','Activity');activityLink.setAttribute('data-np-tooltip','Activity');
 const issueBadge=new MockNode('span',doc);issueBadge.className='np-nav-badge';issueBadge.dataset.npOpCount='open_issues';issueBadge.hidden=true;
 activityLink.append(issueBadge);doc.body.append(activityLink);
 const resultSurface=new MockNode('section',doc);resultSurface.dataset.npOpResults='';resultSurface.hidden=true;
 const resultList=new MockNode('div',doc);resultList.dataset.npOpResultList='';
 resultSurface.append(resultList);
 shell.append(unreadBadge,activeBadge,quickTasks,resultSurface);
 topbar.append(shell);

 const main=new MockNode('main',doc);main.id='main-content';
 const opsPanel=new MockNode('section',doc);opsPanel.dataset.npOperations='';opsPanel.dataset.npOperationsView='tasks';opsPanel.dataset.npOpNext='25';
 const opRows=new MockNode('div',doc);opRows.dataset.npOpRows='';
 const moreBtn=new MockNode('button',doc);moreBtn.dataset.npOpMore='';
 opsPanel.append(opRows,moreBtn);main.append(opsPanel);

 const dialog=new MockNode('dialog',doc);dialog.id='np-operation-detail';
 const detailTitle=new MockNode('h2',doc);detailTitle.id='np-op-detail-title';
 const detailBody=new MockNode('div',doc);detailBody.dataset.npOpDetailBody='';
 const detailStatus=new MockNode('p',doc);detailStatus.dataset.npOpDetailStatus='';
 const detailClose=new MockNode('button',doc);detailClose.dataset.npOpClose='';
 dialog.append(detailTitle,detailBody,detailStatus,detailClose);
 doc.body.append(topbar,main,dialog);

 class MockEventSource{
  constructor(url){this.url=url;this.listeners=new Map();this.closed=false;sources.push(this);}
  addEventListener(t,fn){if(!this.listeners.has(t))this.listeners.set(t,[]);this.listeners.get(t).push(fn);}
  emit(t,data){(this.listeners.get(t)||[]).forEach(fn=>fn({data:JSON.stringify(data)}));}
  close(){this.closed=true;}
 }
 class MockCustomEvent{constructor(type,init){this.type=type;this.detail=init?.detail;}}

 let releasePaginate;
 const lifecycle=createLifecycle();
 const timers=new Map();let timerSeq=0;
 const mockSetTimeout=(fn,ms)=>{const id=++timerSeq;timers.set(id,fn);return id;};
 const mockClearTimeout=id=>{timers.delete(id);};
 const win={
  document:doc,
  location:{pathname:'/activity',search:'?tab=tasks',href:'https://panel.example/activity?tab=tasks',origin:'https://panel.example',assign(){}},
  EventSource:MockEventSource,
  CustomEvent:MockCustomEvent,
  setTimeout:mockSetTimeout,clearTimeout:mockClearTimeout,
  addEventListener:(t,f)=>{if(!winListeners.has(t))winListeners.set(t,[]);winListeners.get(t).push(f);},
  removeEventListener:(t,f)=>{const l=winListeners.get(t);if(l){const i=l.indexOf(f);if(i>=0)l.splice(i,1);}},
  NakpanelUI:{
   format:require('./format.js'),
   lifecycle,
   dialogs:{open(d){d.showModal();},close(d){d.close();}},
   async fetch(path,opts){
    fetchCalls.push({path,signal:opts?.signal});
    if(path.includes('before='))return new Promise(r=>releasePaginate={resolve:r,signal:opts.signal});
    if(path.includes('/tasks/41'))return {ok:true,status:200,headers:new Headers({'Content-Type':'application/json'}),json:async()=>({operation:{id:41,title:'Create backup',state:'running',target:'alpha.example'},attempts:[{number:1,state:'running',started_at:'2026-11-30T10:00:00Z'}]})};
    return {ok:true,status:200,headers:new Headers({'Content-Type':'application/json'}),json:async()=>({})};
   }
  }
 };
 win.window=win;

 const ctx=vm.createContext({
  window:win,document:doc,URL,URLSearchParams,Headers,AbortController,DOMException,CustomEvent:MockCustomEvent,EventSource:MockEventSource,setTimeout,clearTimeout,console
 });
 vm.runInContext(fs.readFileSync(require.resolve('./toast.js'),'utf8'),ctx);
 vm.runInContext(fs.readFileSync(require.resolve('./notifications.js'),'utf8'),ctx);
 vm.runInContext(fs.readFileSync(require.resolve('./operations.js'),'utf8'),ctx);

 assert.equal(sources.length,1);
 assert.equal(sources[0].url,'/api/workspace/stream?after=10');

 // Snapshot updates counts, taskDock, quick-tasks, and dispatches nakpanel:operations-update
 sources[0].emit('snapshot',{
  cursor:14,
  counts:{unread:4,active_tasks:1,open_issues:5},
  tasks:[{id:41,title:'Create backup',target:'alpha.example',state:'running',stage:'Uploading',updated_at:'2026-11-30T10:01:00Z'}]
 });
 assert.equal(unreadBadge.textContent,'4');
 assert.equal(activeBadge.textContent,'1');
 assert.equal(issueBadge.textContent,'5');
 assert.equal(issueBadge.hidden,false);
 assert.equal(activityLink.getAttribute('data-np-tooltip'),'Activity (5)');
 assert.equal(quickTasks.querySelectorAll('.np-op-row').length,1);
 const dock=doc.body.querySelector('.np-task-dock');
 assert.ok(dock);
 assert.equal(dock.hidden,false);
 assert.equal(dock.querySelector('.np-task-dock-count').textContent,'1 active task');
 assert.equal(dispatchedEvents.at(-1).type,'nakpanel:operations-update');
 assert.equal(dispatchedEvents.at(-1).detail.cursor,14);

 // operation_event suppresses redundant result box when toastManager is active, and raises toast with "View task" action opening #np-operation-detail
 sources[0].emit('operation_event',{id:201,cursor:15,kind:'task.succeeded',trigger:'manual',operation_kind:'create_backup',operation_id:41,summary:'Backup finished for alpha.example'});
 assert.equal(resultList.querySelectorAll('[data-np-op-result-id="201"]').length,0);
 assert.equal(resultSurface.hidden,true);
 const toast=doc.body.querySelector('.np-toast-stack .np-toast');
 assert.ok(toast);
 const viewBtn=toast.querySelector('.np-toast-action');
 assert.equal(viewBtn.textContent,'View task');
 viewBtn.dispatchEvent({type:'click'});
 await new Promise(r=>setImmediate(r));
 assert.equal(dialog.open,true);
 assert.equal(detailTitle.textContent,'Create backup');

 // Matching operation_event while modal is open live-refreshes detail modal
 const beforeModalFetch=fetchCalls.length;
 sources[0].emit('operation_event',{id:202,cursor:16,kind:'task.failed',trigger:'manual',operation_kind:'create_backup',operation_id:41,summary:'Post-check failed'});
 await new Promise(r=>setImmediate(r));
 assert.equal(fetchCalls.length,beforeModalFetch+1);
 // Close modal so queued toast flushes
 dialog.close();
 doc.dispatchEvent({type:'close',target:dialog});
 await Promise.resolve();
 assert.ok(doc.body.querySelector('[data-np-toast-id="op-event-202"]'));

 // Start pagination in #main-content, then unmount #main-content while .np-routed-top stays mounted
 moreBtn.dispatchEvent({type:'click'});
 assert.ok(releasePaginate);
 lifecycle.unmount(main);
 assert.equal(releasePaginate.signal.aborted,true,'pagination must abort when #main-content unmounts');
 assert.equal(sources[0].closed,false,'SSE must remain alive when only #main-content unmounts');
 assert.equal(sources.length,1);

 // Remount #main-content on new URL without reconnecting SSE
 win.location.pathname='/sites/51';
 win.location.search='';
 lifecycle.mount(main);
 assert.equal(sources.length,1);
 assert.equal(sources[0].closed,false);

 // Unmounting .np-routed-top stops SSE stream
 lifecycle.unmount(topbar);
 assert.equal(sources[0].closed,true,'SSE must close when .np-routed-top unmounts');

 // Remount and verify pagehide destroys toastManager & taskDock
 lifecycle.mount(topbar);
 assert.equal(sources.length,2);
 assert.ok(doc.body.querySelector('[data-np-toast-id="op-event-202"]'), 'same scope retains notifications');
 dialog.open=true;
 sources[1].emit('operation_event',{id:203,cursor:17,kind:'task.failed',operation_id:42,summary:'Private task'});
 shell.dataset.npOperationsScope='resource_kind=customer&resource_id=99';
 lifecycle.mount(main);
 dialog.close();
 doc.dispatchEvent({type:'close',target:dialog});
 await Promise.resolve();
 assert.equal(doc.body.querySelector('[data-np-toast-id="op-event-202"]'),null,'visible result left the customer scope');
 assert.equal(doc.body.querySelector('[data-np-toast-id="op-event-203"]'),null,'queued result left the customer scope');
 assert.equal(sources[1].closed,true);
 assert.equal(sources.length,3);
 (winListeners.get('pagehide')||[]).forEach(fn=>fn());
 assert.equal(sources[2].closed,true);
 assert.equal(doc.body.querySelector('.np-toast-stack'),null);
 assert.equal(doc.body.querySelector('.np-task-dock'),null);
});

test('SSE refreshes quick-inbox and activity rows on count changes and operation_event, and falls back to [data-np-op-results] without NakpanelToasts',async()=>{
 const fs=require('node:fs'),vm=require('node:vm');
 const {createLifecycle}=require('./navigation.js');

 class MockClassList{
  constructor(){this.set=new Set();}
  add(...n){n.forEach(x=>this.set.add(x));}
  remove(...n){n.forEach(x=>this.set.delete(x));}
  toggle(n,f){if(f===undefined)f=!this.set.has(n);if(f)this.set.add(n);else this.set.delete(n);return f;}
  contains(n){return this.set.has(n);}
 }
 class MockNode{
  constructor(tag,doc){
   this.tagName=tag.toUpperCase();this.ownerDocument=doc;this.children=[];this.parentNode=null;
   this.dataset={};this.attrs={};this.style={};this.classList=new MockClassList();this._className='';
   this.hidden=false;this.textContent='';this.listeners=new Map();this.disabled=false;this.open=false;
  }
  set className(v){this._className=String(v||'');this.classList.set=new Set(this._className.split(/\s+/).filter(Boolean));}
  get className(){return this._className;}
  set id(v){this.attrs.id=String(v);}
  get id(){return this.attrs.id||'';}
  get firstChild(){return this.children[0]||null;}
  get nextSibling(){if(!this.parentNode)return null;const i=this.parentNode.children.indexOf(this);return i>=0&&i+1<this.parentNode.children.length?this.parentNode.children[i+1]:null;}
  get isConnected(){let c=this;while(c){if(c===this.ownerDocument.body||c===this.ownerDocument.documentElement)return true;c=c.parentNode;}return false;}
  insertBefore(n,ref){if(!n)return n;if(n.remove)n.remove();n.parentNode=this;if(!ref){this.children.push(n);return n;}const i=this.children.indexOf(ref);if(i<0)this.children.push(n);else this.children.splice(i,0,n);return n;}
  append(...nodes){for(const n of nodes){if(!n)continue;if(typeof n==='object'&&n.remove)n.remove();this.children.push(n);if(typeof n==='object')n.parentNode=this;}}
  prepend(...nodes){for(let i=nodes.length-1;i>=0;i--){const n=nodes[i];if(!n)continue;if(n.remove)n.remove();this.children.unshift(n);n.parentNode=this;}}
  remove(){if(this.parentNode){const i=this.parentNode.children.indexOf(this);if(i>=0)this.parentNode.children.splice(i,1);this.parentNode=null;}}
  replaceChildren(...nodes){this.children.slice().forEach(n=>n.remove());this.append(...nodes);}
  setAttribute(k,v){this.attrs[k]=String(v);if(k==='class')this.className=v;}
  removeAttribute(k){delete this.attrs[k];}
  getAttribute(k){return Object.prototype.hasOwnProperty.call(this.attrs,k)?this.attrs[k]:null;}
  hasAttribute(k){return Object.prototype.hasOwnProperty.call(this.attrs,k);}
  toggleAttribute(k,f){if(f)this.setAttribute(k,'');else this.removeAttribute(k);}
  addEventListener(t,fn,c=false){const k=t+':'+Boolean(c);if(!this.listeners.has(k))this.listeners.set(k,[]);this.listeners.get(k).push(fn);}
  removeEventListener(t,fn,c=false){const k=t+':'+Boolean(c);const l=this.listeners.get(k);if(l){const i=l.indexOf(fn);if(i>=0)l.splice(i,1);}}
  dispatchEvent(ev){if(!ev.target)ev.target=this;if(!ev.preventDefault)ev.preventDefault=()=>{};if(!ev.stopImmediatePropagation)ev.stopImmediatePropagation=()=>{};(this.listeners.get(ev.type+':true')||[]).slice().forEach(f=>f(ev));(this.listeners.get(ev.type+':false')||[]).slice().forEach(f=>f(ev));if(this.parentNode)this.parentNode.dispatchEvent(ev);}
  contains(n){return n===this||this.children.some(c=>typeof c==='object'&&c.contains(n));}
  matches(sel){
   const toks=sel.match(/(#[a-zA-Z0-9_-]+|\[[^\]]+\]|\.[^.\[\s]+|[a-zA-Z0-9_-]+)/g)||[sel];
   return toks.every(tok=>{
    if(tok.startsWith('#'))return this.id===tok.slice(1);
    if(tok.startsWith('.'))return this.classList.contains(tok.slice(1));
    if(tok.startsWith('[')){
     const inner=tok.slice(1,-1),eq=inner.indexOf('=');
     if(eq<0){if(inner.startsWith('data-')){const key=inner.slice(5).replace(/-([a-z])/g,(_m,c)=>c.toUpperCase());return this.dataset[key]!==undefined;}return inner==='open'?this.open||this.hasAttribute('open'):this.hasAttribute(inner);}
     const attr=inner.slice(0,eq),val=inner.slice(eq+1).replace(/^"|"$/g,'');
     if(attr.startsWith('data-')){const key=attr.slice(5).replace(/-([a-z])/g,(_m,c)=>c.toUpperCase());return this.dataset[key]!==undefined&&String(this.dataset[key])===val;}
     return this.getAttribute(attr)===val;
    }
    return this.tagName===tok.toUpperCase();
   });
  }
  querySelectorAll(sel){const out=[];for(const c of this.children){if(typeof c!=='object')continue;if(c.matches(sel))out.push(c);out.push(...c.querySelectorAll(sel));}return out;}
  querySelector(sel){return this.querySelectorAll(sel)[0]||null;}
  closest(sel){let c=this;while(c){if(c.matches&&c.matches(sel))return c;c=c.parentNode;}return null;}
 }

 const docListeners=new Map(),sources=[],fetchPaths=[];
 const doc={
  hidden:false,activeElement:null,
  createElement:t=>new MockNode(t,doc),
  createElementNS:(_ns,t)=>new MockNode(t,doc),
  createTextNode:text=>({textContent:text}),
  addEventListener:(t,f,c=false)=>{const k=t+':'+Boolean(c);if(!docListeners.has(k))docListeners.set(k,[]);docListeners.get(k).push(f);},
  removeEventListener(){},
  dispatchEvent(){},
  querySelector:s=>doc.body.querySelector(s),
  querySelectorAll:s=>doc.body.querySelectorAll(s)
 };
 doc.documentElement=new MockNode('html',doc);
 doc.body=new MockNode('body',doc);
 doc.body.dataset.npRole='admin';
 doc.documentElement.append(doc.body);

 const topbar=new MockNode('header',doc);topbar.className='np-routed-top';
 const shell=new MockNode('div',doc);shell.dataset.npOperationsShell='';shell.dataset.npOperationsScope='';shell.dataset.npOperationsCursor='1';
 const unreadBadge=new MockNode('span',doc);unreadBadge.dataset.npOpCount='unread';unreadBadge.textContent='0';
 const issuesBadge=new MockNode('span',doc);issuesBadge.dataset.npOpCount='open_issues';issuesBadge.textContent='0';
 const inboxPanel=new MockNode('section',doc);inboxPanel.id='np-op-inbox';inboxPanel.hidden=true;
 const quickInbox=new MockNode('div',doc);quickInbox.dataset.npOpQuickInbox='';quickInbox.dataset.npNotificationList='';quickInbox.dataset.npNotificationDensity='compact';
 inboxPanel.append(quickInbox);
 const shellStatus=new MockNode('span',doc);shellStatus.dataset.npOpShellStatus='';
 const resultSurface=new MockNode('section',doc);resultSurface.dataset.npOpResults='';resultSurface.hidden=true;
 const resultList=new MockNode('div',doc);resultList.dataset.npOpResultList='';
 resultSurface.append(resultList);
 shell.append(unreadBadge,issuesBadge,inboxPanel,shellStatus,resultSurface);
 topbar.append(shell);

 const main=new MockNode('main',doc);main.id='main-content';
 const opsPanel=new MockNode('section',doc);opsPanel.dataset.npOperations='';opsPanel.dataset.npOperationsView='issues';
 const opRows=new MockNode('div',doc);opRows.dataset.npOpRows='';
 opsPanel.append(opRows);main.append(opsPanel);
 doc.body.append(topbar,main);

 class MockEventSource{
  constructor(url){this.url=url;this.listeners=new Map();this.closed=false;sources.push(this);}
  addEventListener(t,fn){if(!this.listeners.has(t))this.listeners.set(t,[]);this.listeners.get(t).push(fn);}
  emit(t,data){(this.listeners.get(t)||[]).forEach(fn=>fn({data:JSON.stringify(data)}));}
  close(){this.closed=true;}
 }
 const win={
  document:doc,
  location:{pathname:'/activity',search:'',href:'https://panel.example/activity',origin:'https://panel.example'},
  EventSource:MockEventSource,
  setTimeout,clearTimeout,
  addEventListener(){},removeEventListener(){},
  NakpanelUI:{
   format:require('./format.js'),
   lifecycle:createLifecycle(),
   async fetch(path){
    fetchPaths.push(path);
    if(path.includes('view=inbox'))return {ok:true,status:200,headers:new Headers({'Content-Type':'application/json'}),json:async()=>({notifications:[{id:99,title:'New alert',summary:'Disk 90%',created_at:'2026-11-30T10:00:00Z'}],counts:{unread:2,open_issues:1}})};
    return {ok:true,status:200,headers:new Headers({'Content-Type':'application/json'}),json:async()=>({issues:[{id:55,title:'Disk high',target:'node1',severity:'warning',state:'open',observed_at:'2026-11-30T10:00:00Z'}],counts:{unread:2,open_issues:1},checked_at:'2026-11-30T10:00:00Z'})};
   }
  }
 };
 win.window=win;

 // Note: toast.js is NOT loaded here, so NakpanelToasts is unavailable.
 const ctx=vm.createContext({window:win,document:doc,URL,URLSearchParams,Headers,AbortController,DOMException,EventSource:MockEventSource,setTimeout,clearTimeout,console});
 vm.runInContext(fs.readFileSync(require.resolve('./notifications.js'),'utf8'),ctx);
 vm.runInContext(fs.readFileSync(require.resolve('./operations.js'),'utf8'),ctx);

 // Unread count change refreshes both quick-inbox and /activity rows
 sources[0].emit('snapshot',{cursor:2,counts:{unread:2,active_tasks:0,open_issues:1},tasks:[]});
 await new Promise(r=>setImmediate(r));
 assert.ok(fetchPaths.some(p=>p.includes('view=inbox')));
 assert.ok(fetchPaths.some(p=>p.includes('view=issues')));
 assert.equal(opRows.querySelectorAll('[data-np-op-row-id="55"]').length,1);

 // Without NakpanelToasts, terminal operation_event falls back to [data-np-op-results]
 inboxPanel.hidden=false;
 const beforeEventFetches=fetchPaths.length;
 sources[0].emit('operation_event',{id:301,cursor:3,kind:'task.failed',trigger:'manual',operation_id:77,summary:'Restore failed'});
 await new Promise(r=>setImmediate(r));
 assert.equal(resultList.querySelectorAll('[data-np-op-result-id="301"]').length,1);
 assert.equal(resultSurface.hidden,false);
 assert.ok(fetchPaths.slice(beforeEventFetches).some(p=>p.includes('view=inbox')));
 assert.ok(fetchPaths.slice(beforeEventFetches).some(p=>p.includes('view=issues')));

 // auth_expired closes EventSource and sets stale 401 session expired message
 sources[0].emit('auth_expired',{});
 assert.equal(sources[0].closed,true);
 assert.match(shellStatus.textContent,/session expired/i);
 assert.equal(doc.documentElement.hasAttribute('data-np-operations-stale'),true);
});
