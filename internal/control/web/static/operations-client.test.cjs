const {test}=require('node:test');const assert=require('node:assert/strict');const {createClient}=require('./interaction.js');
test('bodyless acknowledgements and accepted checks still use CSRF',async()=>{for(const status of [204,202]){let options;const client=createClient({baseURL:'https://panel.example',csrf:()=> 'token',fetch:async(_u,o)=>{options=o;return new Response(null,{status})}});const result=await client.fetch('/api/workspace/operations/issues/1/verify',{method:'POST'});assert.equal(result.status,status);assert.equal(options.headers.get('X-Nakpanel-CSRF'),'token')}});

test('repeated fragment mounts keep one timer and abort previous requests',async()=>{
 const {createOperationsPoller}=require('./operations.js'),timers=new Map(),signals=[];let id=0,hidden=false;
 const poller=createOperationsPoller({hidden:()=>hidden,setTimeout:fn=>{timers.set(++id,fn);return id},clearTimeout:key=>timers.delete(key),load:async signal=>{signals.push(signal);return {cursor:1,page:{},events:[]}},render(){},error(){}});
 for(let i=0;i<5;i++){poller.mount('page'+i,0,'actor:1|scope');await new Promise(r=>setImmediate(r));assert.equal(timers.size,1)}
 assert.ok(signals.slice(0,-1).every(s=>s.aborted));hidden=true;poller.visibility();assert.equal(timers.size,0);poller.stop();
});

test('receipt orchestration deduplicates clicks and never invents an unread count',async()=>{
 const {createNotificationActions}=require('./notifications.js');let release,calls=0,count=3,cleared=0,identity='actor:1|all';const pending=[],success=[];
 const actions=createNotificationActions({identity:()=>identity,mutate:async()=>{calls++;await new Promise(r=>release=r)},pending:(...args)=>pending.push(args),clearError:()=>cleared++,success:(...args)=>success.push(args),refresh:async()=>{count=1},error(){}});
 const first=actions.run('all','read-all'),second=actions.run('all','read-all');assert.equal(calls,1);assert.equal(count,3);release();await Promise.all([first,second]);assert.equal(count,1);assert.equal(success.length,1);assert.equal(cleared,1);assert.deepEqual(pending,[["all",true],["all",false]]);
});

test('failed receipts retain state and retry locally; old scope results are ignored',async()=>{
 const {createNotificationActions}=require('./notifications.js');let identity='one',release,success=0,error,retry;
 const actions=createNotificationActions({identity:()=>identity,mutate:async()=>{throw Error('offline')},pending(){},success(){success++},refresh(){},error:(e,r)=>{error=e.message;retry=r}});
 assert.equal(await actions.run(1,'archive'),false);assert.equal(success,0);assert.equal(error,'offline');assert.equal(typeof retry,'function');
 const slow=createNotificationActions({identity:()=>identity,mutate:()=>new Promise(r=>release=r),pending(){},success(){success++},refresh(){},error(){throw Error('stale error')}});
 const waiting=slow.run(1,'read');identity='two';release();await waiting;assert.equal(success,0);
});

test('notification detail marks read only after a current successful load',async()=>{
 const {loadNotificationDetail}=require('./notifications.js');let current=true,release,reads=0,renders=0,errors=0;
 const options={load:async()=>({id:1}),isCurrent:()=>current,render:()=>renders++,read:()=>reads++,error:()=>errors++};
 await loadNotificationDetail(options);assert.equal(reads,1);assert.equal(renders,1);
 await loadNotificationDetail({...options,load:async()=>{throw Object.assign(Error('Not found'),{status:404})}});assert.equal(reads,1);assert.equal(errors,1);
 const delayed=loadNotificationDetail({...options,load:()=>new Promise(r=>release=r)});current=false;release({id:2});await delayed;assert.equal(reads,1);assert.equal(renders,1);
});

test('paginated All and Unread inboxes reconcile authoritative rows after mark-all',async()=>{
 const {loadOperationsWindow,canRefreshOperationsRows,createOperationsPoller}=require('./operations.js');
 const {createNotificationActions}=require('./notifications.js');
 for(const unreadOnly of [false,true]){
  let marked=false,rendered=[],count=250;
  const loaded=Array.from({length:250},(_,i)=>({id:500-i,read_at:null}));
  const load=async q=>{const items=marked?[{id:999,read_at:null},...loaded.map(n=>({...n,read_at:'now'}))]:loaded;const filtered=unreadOnly?items.filter(n=>!n.read_at):items;const before=Number(q.get('before'))||Infinity,remaining=filtered.filter(n=>n.id<before),limit=Number(q.get('limit'));return {counts:{unread:marked?1:250},notifications:remaining.slice(0,limit),next_before:remaining.length>limit?remaining[limit-1].id:0};};
  const poller=createOperationsPoller({hidden:()=>false,setTimeout:()=>1,clearTimeout(){},load:async signal=>({page:await loadOperationsWindow(load,new URLSearchParams('view=inbox'),250,signal),cursor:1,events:[]}),render:page=>{count=page.counts.unread;if(canRefreshOperationsRows('inbox',true,false,false))rendered=page.notifications;},error(){}});
  poller.mount('inbox',0,'actor|scope');await new Promise(r=>setImmediate(r));assert.equal(rendered.length,250);
  const actions=createNotificationActions({identity:()=> 'actor|scope',mutate:async()=>{marked=true},pending(){},success(){},refresh:()=>poller.refresh(),error(){}});
  await actions.run('all','read-all');assert.equal(count,1);assert.equal(rendered[0].id,999);assert.equal(rendered.length,unreadOnly?1:250);assert.ok(rendered.slice(1).every(n=>n.read_at));poller.stop();
 }
});

test('pagination aborts on unmount and ignores stale success and failure even if transport ignores abort',async()=>{
 const {createOperationsPagination}=require('./operations.js');let context={identity:'A',panel:1},release,signal,appended=[],errors=[];
 const pager=createOperationsPagination({capture:()=>context,isCurrent:old=>old===context,load:(_c,s)=>{signal=s;return new Promise((resolve,reject)=>release={resolve,reject})},append:(c,p)=>appended.push([c,p]),pending(){},error:e=>errors.push(e.message)});
 const first=pager.run();assert.equal(await pager.run(),false);pager.cancel();assert.equal(signal.aborted,true);context={identity:'B',panel:2};release.resolve({notifications:[{id:1}]});assert.equal(await first,false);assert.deepEqual(appended,[]);
 const second=pager.run();context={identity:'C',panel:3};release.reject(Error('old scope failure'));assert.equal(await second,false);assert.deepEqual(errors,[]);
 const third=pager.run();release.resolve({notifications:[{id:3}]});assert.equal(await third,true);assert.equal(appended.length,1);assert.equal(appended[0][0],context);
});

test('SSE error falls back to poller preserving 401 detection via ui.fetch and stays alive across #main-content unmount',async()=>{
 const fs=require('node:fs'),vm=require('node:vm');
 const {createLifecycle}=require('./navigation.js');

 class MockNode{
  constructor(tag,doc){this.tagName=tag.toUpperCase();this.ownerDocument=doc;this.children=[];this.parentNode=null;this.dataset={};this.attrs={};this.style={};this.hidden=false;this.textContent='';this.listeners=new Map();}
  set id(v){this.attrs.id=String(v);}get id(){return this.attrs.id||'';}
  get isConnected(){let c=this;while(c){if(c===this.ownerDocument.body||c===this.ownerDocument.documentElement)return true;c=c.parentNode;}return false;}
  append(...nodes){for(const n of nodes){if(!n)continue;if(n.remove)n.remove();this.children.push(n);n.parentNode=this;}}
  remove(){if(this.parentNode){const i=this.parentNode.children.indexOf(this);if(i>=0)this.parentNode.children.splice(i,1);this.parentNode=null;}}
  replaceChildren(...nodes){this.children.slice().forEach(n=>n.remove());this.append(...nodes);}
  setAttribute(k,v){this.attrs[k]=String(v);}getAttribute(k){return this.attrs[k]??null;}hasAttribute(k){return Object.prototype.hasOwnProperty.call(this.attrs,k);}
  toggleAttribute(k,f){if(f)this.setAttribute(k,'');else delete this.attrs[k];}
  addEventListener(t,f,c=false){const k=t+':'+Boolean(c);if(!this.listeners.has(k))this.listeners.set(k,[]);this.listeners.get(k).push(f);}
  removeEventListener(){}
  contains(n){return n===this||this.children.some(c=>c.contains(n));}
  matches(sel){
   if(sel.startsWith('#'))return this.id===sel.slice(1);
   if(sel.startsWith('[data-')){const eq=sel.indexOf('='),inner=sel.slice(1,-1);if(eq<0){const k=inner.slice(5).replace(/-([a-z])/g,(_m,c)=>c.toUpperCase());return this.dataset[k]!==undefined;}const k=inner.slice(5,eq-1).replace(/-([a-z])/g,(_m,c)=>c.toUpperCase());return this.dataset[k]===inner.slice(eq).replace(/^"|"$/g,'');}
   return this.tagName===sel.toUpperCase();
  }
  querySelectorAll(sel){const out=[];for(const c of this.children){if(c.matches(sel))out.push(c);out.push(...c.querySelectorAll(sel));}return out;}
  querySelector(sel){return this.querySelectorAll(sel)[0]||null;}
  closest(){return null;}
 }

 const docListeners=new Map(),winListeners=new Map(),sources=[],timers=[];
 const doc={
  hidden:false,activeElement:null,
  createElement:t=>new MockNode(t,doc),createElementNS:(_ns,t)=>new MockNode(t,doc),
  addEventListener:(t,f,c=false)=>{const k=t+':'+Boolean(c);if(!docListeners.has(k))docListeners.set(k,[]);docListeners.get(k).push(f);},
  removeEventListener(){},dispatchEvent(){},
  querySelector:s=>doc.body.querySelector(s),querySelectorAll:s=>doc.body.querySelectorAll(s)
 };
 doc.documentElement=new MockNode('html',doc);doc.body=new MockNode('body',doc);doc.body.dataset.npRole='admin';doc.documentElement.append(doc.body);

 const topbar=new MockNode('header',doc);topbar.className='np-routed-top';
 const shell=new MockNode('div',doc);shell.dataset.npOperationsShell='';shell.dataset.npOperationsScope='';shell.dataset.npOperationsCursor='3';
 const shellStatus=new MockNode('span',doc);shellStatus.dataset.npOpShellStatus='';
 shell.append(shellStatus);topbar.append(shell);

 const main=new MockNode('main',doc);main.id='main-content';
 const opsPanel=new MockNode('section',doc);opsPanel.dataset.npOperations='';opsPanel.dataset.npOperationsView='issues';
 const opStatus=new MockNode('p',doc);opStatus.dataset.npOpStatus='';
 opsPanel.append(opStatus);main.append(opsPanel);
 doc.body.append(topbar,main);

 class MockEventSource{
  constructor(url){this.url=url;this.listeners=new Map();this.closed=false;sources.push(this);}
  addEventListener(t,f){if(!this.listeners.has(t))this.listeners.set(t,[]);this.listeners.get(t).push(f);}
  emit(t,d){(this.listeners.get(t)||[]).forEach(f=>f({data:d}));}
  close(){this.closed=true;}
 }

 let return401=false,pollRequests=0;
 const client=createClient({
  baseURL:'https://panel.example',csrf:()=> 'token',
  fetch:async url=>{
   if(url.includes('/api/workspace/operations'))pollRequests++;
   if(return401)return new Response(null,{status:401});
   if(url.includes('/events'))return new Response(JSON.stringify({cursor:3,events:[],more:false}),{status:200,headers:{'Content-Type':'application/json'}});
   if(url.includes('/tasks'))return new Response(JSON.stringify({items:[]}),{status:200,headers:{'Content-Type':'application/json'}});
   return new Response(JSON.stringify({counts:{unread:0,active_tasks:0,open_issues:0},issues:[],notifications:[],checked_at:'2026-11-30T10:00:00Z'}),{status:200,headers:{'Content-Type':'application/json'}});
  }
 });

 const lifecycle=createLifecycle();
 const win={
  document:doc,location:{pathname:'/activity',search:'',href:'https://panel.example/activity',origin:'https://panel.example',assign(){}},
  EventSource:MockEventSource,
  setTimeout:(fn,ms)=>{timers.push({fn,ms});return timers.length;},clearTimeout(){},
  addEventListener:(t,f)=>{if(!winListeners.has(t))winListeners.set(t,[]);winListeners.get(t).push(f);},removeEventListener(){},
  NakpanelUI:{fetch:client.fetch,lifecycle}
 };
 win.window=win;

 const ctx=vm.createContext({window:win,document:doc,URL,URLSearchParams,Headers,AbortController,DOMException,EventSource:MockEventSource,setTimeout:win.setTimeout,clearTimeout:win.clearTimeout,console});
 vm.runInContext(fs.readFileSync(require.resolve('./notifications.js'),'utf8'),ctx);
 vm.runInContext(fs.readFileSync(require.resolve('./operations.js'),'utf8'),ctx);

 assert.equal(sources.length,1);
 const refreshRequests=docListeners.get('np:operations-refresh:false') || [];
 assert.equal(refreshRequests.length,1,'accepted service actions refresh Tasks even while SSE owns updates');
 await refreshRequests[0]();
 assert.ok(pollRequests>0,'streaming mode fetches the current Tasks state once');
 assert.equal(sources[0].closed,false);
 pollRequests=0;
 return401=true;
 sources[0].emit('error');
 await new Promise(r=>setTimeout(r,20));

 assert.equal(sources[0].closed,true);
 assert.ok(pollRequests>0);
 assert.equal(shellStatus.textContent,'Your session expired. Refresh this page and sign in again.');
 assert.equal(doc.documentElement.hasAttribute('data-np-operations-stale'),true);

 // Unmounting #main-content leaves fallback poller alive; online upgrades back to SSE
 return401=false;
 lifecycle.unmount(main);
 const beforeOnline=sources.length;
 (winListeners.get('online')||[]).forEach(f=>f());
 assert.equal(sources.length,beforeOnline+1);
 assert.equal(sources.at(-1).url,'/api/workspace/stream?after=3');

 // Unmounting .np-routed-top closes the upgraded stream
 lifecycle.unmount(topbar);
 assert.equal(sources.at(-1).closed,true);
});

test('closing a quick Task detail returns focus to Tasks even after its row was replaced',()=>{
 const fs=require('node:fs'),vm=require('node:vm'),source=fs.readFileSync(__dirname+'/operations.js','utf8');
 const {restoreNotificationFocus}=require('./notifications.js');
 for(const origin of ['tasks','inbox']){
  let focused;
  const target=name=>({isConnected:true,getClientRects:()=>[{}],tabIndex:0,focus(){focused=name}});
  const tasks=target('tasks'),inbox=target('inbox'),panel={hidden:origin!=='tasks'},dialog={open:false,classList:{toggle(){}}};
  const context=vm.createContext({returnFocus:{isConnected:false},returnFocusToggle:'inbox',selectedDetail:{kind:origin==='tasks'?'tasks':'notifications'},notifications:{restoreNotificationFocus},ui:{dialogs:{open(){dialog.open=true}}},closeQuick(){panel.hidden=true},$:s=>s==='#np-op-tasks'?panel:s==='[data-np-op-toggle="tasks"]'?tasks:s==='[data-np-op-toggle="inbox"]'?inbox:{focus(){}},dialog});
  for(const name of ['restoreDetailFocus','showDetail']){
   const start=source.indexOf('  function '+name+'(');
   assert.notEqual(start,-1);
   const definition=source.slice(start).split(/\n  (?:async )?function /,1)[0];
   vm.runInContext(definition,context);
  }
  vm.runInContext('showDetail(dialog,returnFocus);restoreDetailFocus();',context);
  assert.equal(focused,origin);
 }
});
