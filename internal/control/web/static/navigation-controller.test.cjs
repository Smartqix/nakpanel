const test = require('node:test');
const assert = require('node:assert/strict');
const vm = require('node:vm');
const fs = require('node:fs');
const {readFailure} = require('./forms.js');
const source = fs.readFileSync(require.resolve('./navigation.js'), 'utf8');
const initialURL = 'https://panel.test/dashboard';
const envelope = title => `<template data-np-shell="meta" data-title="${title}" data-body-class="np-app" data-route="sites"></template><template data-np-shell="sidebar"></template><template data-np-shell="topbar"></template><template data-np-shell="support"></template><div data-np-fragment="main"><h1>${title}</h1></div>`;
// What a panel sends to a tab that was opened before its last update.
const updated = title => envelope(title).replace('data-np-shell="meta"', 'data-np-shell="meta" data-build="next"');
function response(title, url = 'https://panel.test/sites', headers = {}) {
 return {ok:true,status:200,url, clone(){return {...this};}, headers:{get:name=>headers[name] ?? (name==='Content-Type'?'text/html':null)},text:async()=>envelope(title)};
}
function deferred() {let resolve;const promise=new Promise(r=>{resolve=r;});return {promise,resolve};}
function harness(enabled = true) {
 const windowEvents = {}, windowCapture = {}, documentEvents = {}, assignments = [], pushes = [], events = [], requests = [];
 let dirty = false, fullSource = false, time = 0, timerID = 0; const timers = new Map(), busy = [];
 class Node {
  constructor(name, children = []) {this.name=name;this.childNodes=children;this.dataset={};this.attributes=[];this.scrollTop=45;this.isConnected=true;this.classes=new Set();this.classList={add:(...names)=>names.forEach(name=>this.classes.add(name)),remove:(...names)=>names.forEach(name=>this.classes.delete(name)),contains:name=>this.classes.has(name),toggle:(name,value)=>value?this.classes.add(name):this.classes.delete(name)};}
  remove() {this.removed=true;if(this.parentElement)this.parentElement.childNodes=this.parentElement.childNodes.filter(child=>child!==this);}
  replaceWith(next) {const parent=this.parentElement;parent.childNodes[parent.childNodes.indexOf(this)]=next;next.parentElement=parent;this.removed=true;}
  contains(node) {return this.childNodes.some(child=>child===node||child.contains(node));}
  setAttribute(name,value) {this.removeAttribute(name);this.attributes.push({name,value});}
  removeAttribute(name) {this.attributes=this.attributes.filter(attr=>attr.name!==name);}
  hasAttribute(name) {return this.attributes.some(attr=>attr.name===name);}
  replaceChildren(...children) {this.childNodes=children;}
  append(...children) {this.childNodes.push(...children);children.forEach(child=>{child.parentElement=this;});}
  appendChild(child) {this.append(child);}
  prepend(child) {this.childNodes.unshift(child);}
  querySelector(selector) {
   if(selector==='.np-notice, [role="alert"], [role="status"]')return this.childNodes.find(child=>child.name==='notice');
   if(selector==='h1')return this.childNodes.find(child=>child.name==='h1');
   if(selector.includes('data-np-dirty-guard'))return dirty?{}:null;
   if(selector.includes('data-np-navigation-error'))return this.childNodes.find(child=>Object.hasOwn(child.dataset,'npNavigationError'));
   return null;
  }
  querySelectorAll() {return [];}
  addEventListener() {}
  reset() {}
  focus() {this.focused=true;}
 }
 const progress = new Node('progress');
 const main = new Node('main', [new Node('old')]), side = new Node('side'), top = new Node('top'), scrim={hidden:false}, dialog=new Node('dialog');
 const closed=[];
 const document = {title:'Old',head:{append(){}},body:Object.assign(new Node('body'),{dataset:{npNav:enabled?'on':undefined},className:'old'}),
  createElement:name=>new Node(name),createTextNode:text=>({text}),
  querySelector:selector=>selector==='#customer-dialog'?document.body.childNodes.find(child=>child.name==='customer-dialog')||null:({'#main-content':main,'.np-nav-progress':progress,'.np-routed-side':side,'.np-routed-top':top,'.np-v2-create':fullSource?{}:null,'[data-np-menu-close]':scrim}[selector]||null),
  querySelectorAll:selector=>selector==='dialog[open]'?[dialog]:[],addEventListener:(type,fn)=>{documentEvents[type]=fn;},dispatchEvent:event=>events.push(event)};
 const location = {href:initialURL,origin:'https://panel.test',assign:url=>assignments.push(url)};
 const history = {state:null,replaceState(state,_,url){this.state=state;location.href=new URL(url,location.href).href;},pushState(state,_,url){this.state=state;location.href=new URL(url,location.href).href;pushes.push(url);}};
 const ui = {forms:{readFailure,showError:(form,failure)=>{form.refusal=failure;}},setBusy:(form,value)=>busy.push(value),dialogs:{close:dialog=>closed.push(dialog)},fetch:async(url,options)=>{requests.push({url,options});return response('Sites');},confirm:async()=>true};
 const window = {navigator:{},setTimeout:(fn,delay)=>{timers.set(++timerID,{fn,at:time+delay});return timerID;},clearTimeout:id=>timers.delete(id),document,NakpanelUI:ui,location,history,scrollY:120,scrollTo:(_,y)=>{window.scrollY=y;},addEventListener:(type,fn,options)=>{(options===true?windowCapture:windowEvents)[type]=fn;}};
 class DOMParser {
  parseFromString(html) {
   const scripts=html.match(/data-np-shell="scripts" data-src="([^"]*)"/)?.[1];
   const heading=new Node('h1');heading.textContent=html.match(/<h1>(.*?)<\/h1>/)?.[1];
   const fragment=new Node('fragment',[heading]);
   if(html.includes('notice-test'))fragment.childNodes.unshift(new Node('notice'));
   const templates={sidebar:{content:{firstElementChild:new Node('side',[new Node('updated-side')])}},topbar:{content:{firstElementChild:new Node('top',[new Node('updated-top')])}},support:{content:{firstElementChild:null}}};
   const shell=html.match(/<template data-np-shell="customer-dialog">(.*?)<\/template>/s);
   if(shell)templates['customer-dialog']={content:{firstElementChild:shell[1]?new Node('customer-dialog',[new Node('fresh-form')]):null}};
   if(scripts)templates.scripts={content:{firstElementChild:null}};
   Object.entries(templates).forEach(([part,template])=>{template.getAttribute=name=>name==='data-src'?scripts:part;template.content.querySelectorAll=()=>[];});
   const messages=Array.from(html.matchAll(/<(h1|h2|p)\b[^>]*>(.*?)<\/\1>/gs),match=>({textContent:match[2].replace(/<[^>]+>/g,'')}));
   return {body:{textContent:'Fallback text',querySelectorAll:selector=>selector==='script, style'?[]:messages},querySelectorAll:selector=>selector==='noscript'?[]:Object.values(templates),querySelector:selector=>selector==='[data-np-fragment="main"]'?fragment:templates[selector.match(/"(.*?)"/)?.[1]]||null};
  }
 }
 class Fields extends FormData {constructor(form,submitter){super();for(const entry of form.entries||[])this.append(...entry);if(submitter&&submitter.name)this.append(submitter.name,submitter.value);}}
 vm.runInNewContext(source,{window,URL,URLSearchParams,FormData:Fields,AbortController,DOMParser,CustomEvent:class{constructor(type,options){this.type=type;this.detail=options.detail;}}});
 windowEvents.DOMContentLoaded?.();
 return {ui,main,progress,windowEvents,windowCapture,documentEvents,busy,timers,Node,advance(ms){time+=ms;for(const [id,timer] of [...timers])if(timer.at<=time){timers.delete(id);timer.fn();}},side,top,scrim,dialog,closed,document,window,history,location,assignments,pushes,events,requests,setDirty:value=>{dirty=value;},setFullSource:value=>{fullSource=value;},
  async pop(url,scrollY) {location.href=url;history.state={npNav:true,scrollY};windowEvents.popstate({state:history.state});await new Promise(resolve=>setImmediate(resolve));}};
}
test('navigation swaps content while retaining region roots and sidebar scroll', async () => {
 const h=harness();const old=h.main.childNodes[0];const signal=h.ui.lifecycle.signal(old);
 await h.ui.navigate('/sites');
 assert.equal(signal.aborted,true);assert.equal(h.main.childNodes[0].textContent,'Sites');
 assert.equal(h.side.scrollTop,45);assert.equal(h.document.title,'Sites');assert.equal(h.window.scrollY,0);
 assert.equal(h.location.href,'https://panel.test/sites');assert.equal(h.pushes.length,1);
 assert.equal(h.main.hasAttribute('aria-busy'),false);assert.equal(h.main.childNodes[0].focused,true);
 assert.equal(h.events[0].type,'nakpanel:navigated');assert.equal(h.events[0].detail.url,'https://panel.test/sites');
});
test('actual superseded fetch and body completions cannot overwrite the current page', async () => {
 const h=harness(), late=deferred();let calls=0;
 h.ui.fetch=async()=>++calls===1?late.promise:response('Latest','https://panel.test/subscriptions');
 const before=h.ui.navigate('/sites');await h.ui.navigate('/subscriptions');late.resolve(response('Late'));await before;
 assert.equal(h.document.title,'Latest');assert.equal(h.pushes.length,1);
 const text=deferred();h.ui.fetch=async()=>({...response('Late'),text:()=>text.promise});const body=h.ui.navigate('/sites');
 await new Promise(resolve=>setImmediate(resolve));h.ui.fetch=async()=>response('Newest');await h.ui.navigate('/sites');
 text.resolve(envelope('Late'));await body;assert.equal(h.document.title,'Newest');
});
test('dirty cancellation keeps the mounted page and restores a cancelled popstate URL', async () => {
 const h=harness();h.setDirty(true);const questions=[];h.ui.confirm=async message=>{questions.push(message);return false;};
 await h.ui.navigate('/sites');assert.equal(h.location.href,initialURL);assert.equal(h.main.childNodes[0].name,'old');
 await h.pop('https://panel.test/subscriptions',35);
 assert.equal(h.location.href,initialURL);assert.equal(h.main.childNodes[0].name,'old');
 assert.equal(questions.length,2);assert.match(questions[0],/Your changes will be lost/);
});
test('successful popstate restores saved scroll without adding a history entry', async () => {
 const h=harness();await h.ui.navigate('/sites');h.ui.fetch=async()=>response('Dashboard',initialURL);
 await h.pop(initialURL,185);assert.equal(h.window.scrollY,185);assert.equal(h.pushes.length,1);
});
test('superseding pending Back with a failed navigation restores the rendered URL and state',async()=>{
 const h=harness();await h.ui.navigate('/sites');const renderedState=h.history.state,back=deferred();let calls=0;
 h.ui.fetch=async()=>{if(++calls===1)return back.promise;throw new Error('offline');};
 await h.pop(initialURL,185);
 const next=h.ui.navigate('/subscriptions');await next;
 assert.equal(h.location.href,'https://panel.test/sites');assert.equal(h.history.state.npKey,renderedState.npKey);
 assert.equal(h.main.childNodes.at(-1).textContent,'Sites');
 back.resolve(response('Dashboard',initialURL));await new Promise(resolve=>setImmediate(resolve));
 assert.equal(h.location.href,'https://panel.test/sites');assert.equal(h.history.state.npKey,renderedState.npKey);
});
test('refresh replaces history and retains scroll', async () => {
 const h=harness();h.ui.fetch=async()=>response('Refreshed',initialURL);await h.ui.refresh();
 assert.equal(h.pushes.length,0);assert.equal(h.window.scrollY,120);assert.equal(h.document.title,'Refreshed');
});
test('failures retain existing content and offer recovery', async () => {
 const h=harness();h.ui.fetch=async()=>{throw new Error('offline');};await h.ui.navigate('/sites');
 assert.equal(h.main.childNodes[1].name,'old');const error=h.main.childNodes[0];
 assert.equal(error.childNodes[0].textContent,"Couldn't load this page.");
 assert.equal(error.childNodes[1].textContent,'Retry');assert.equal(error.childNodes[3].textContent,'Open normally');
 assert.equal(h.location.href,initialURL);assert.equal(h.main.hasAttribute('aria-busy'),false);
});
test('authentication, non-HTML and updated-panel responses navigate normally', async () => {
 for(const result of [Object.assign(new Error('login'),{status:401}),response('Sites',undefined,{'X-Nakpanel-Location':'/login'}),response('Sites',undefined,{'Content-Type':'application/pdf'}),{...response('Editor'),text:async()=>updated('Editor')}]) {
  const h=harness();h.ui.fetch=async()=>{if(result instanceof Error)throw result;return result;};await h.ui.navigate('/sites');
  assert.equal(h.assignments.length,1);assert.equal(h.main.childNodes[0].name,'old');
 }
});
test('disabled navigation leaves links, history and requests alone', () => {
 const h=harness(false);assert.equal(h.ui.navigate,undefined);assert.equal(h.ui.refresh,undefined);assert.equal(h.history.state,null);assert.equal(h.requests.length,0);
});

test('programmatic navigation respects standalone routes and navigates cleanly from Add Website', async () => {
 for (const path of ['/db', '/support/customers/88/dashboard', '/webmail', '/terminal']) {
  const h=harness();await h.ui.navigate(path);assert.equal(h.assignments.length,1);assert.equal(h.requests.length,0);
 }
 const h=harness();h.setFullSource(true);await h.ui.navigate('/dashboard');
 assert.equal(h.assignments.length,0);assert.equal(h.requests.length,1);
});
test('document navigation supersedes a pending fragment before it can commit',async()=>{
 const h=harness(),pending=deferred();h.ui.fetch=()=>pending.promise;
 const fragment=h.ui.navigate('/sites');await h.ui.navigate('/logout');
 pending.resolve(response('Stale sites'));await fragment;
 assert.deepEqual(h.assignments,['https://panel.test/logout']);assert.equal(h.document.title,'Old');
 assert.equal(h.location.href,initialURL);assert.equal(h.pushes.length,0);
});
test('updated-panel and non-HTML fallbacks honour dirty cancellation during popstate', async () => {
 for(const result of [{...response('Editor'),text:async()=>updated('Editor')},response('Export',undefined,{'Content-Type':'application/pdf'})]) {
  const h=harness();h.setDirty(true);h.ui.confirm=async()=>false;h.ui.fetch=async()=>result;
  await h.pop('https://panel.test/sites/7/files/edit',55);
  assert.equal(h.assignments.length,0);assert.equal(h.location.href,initialURL);assert.equal(h.main.childNodes[0].name,'old');
 }
});
test('a successful document handoff during Back keeps its destination in the address bar',async()=>{
 const h=harness();await h.ui.navigate('/sites');
 h.ui.fetch=async()=>({...response('Editor',initialURL),text:async()=>updated('Editor')});
 await h.pop(initialURL,25);
 assert.deepEqual(h.assignments,[initialURL]);assert.equal(h.location.href,initialURL);
});
test('requested fragment identifiers survive fragment fetches that omit the hash', async () => {
 const h=harness();h.ui.fetch=async()=>response('DNS','https://panel.test/tools-settings/dns?run=4');
 await h.ui.navigate('/tools-settings/dns?run=4#dns-sync');
 assert.equal(h.location.href,'https://panel.test/tools-settings/dns?run=4#dns-sync');
});

test('successful navigation dismisses the persistent mobile scrim and shell dialogs', async () => {
 const h=harness();assert.equal(h.scrim.hidden,false);await h.ui.navigate('/sites');
 assert.equal(h.scrim.hidden,true);assert.deepEqual(h.closed,[h.dialog]);
});
test('fragment commit replaces a stale Add website dialog and mounts a fresh form',async()=>{
 const h=harness(),stale=new h.Node('customer-dialog'),form=new h.Node('form');form.hidden=true;form.dataset.npSubmitting='true';stale.appendChild(form);stale.open=true;h.document.body.appendChild(stale);
 const signal=h.ui.lifecycle.signal(stale),mounted=[];h.ui.lifecycle.onMount(root=>mounted.push(root));
 h.ui.lifecycle.onUnmount(root=>{if(root===stale)assert.ok(h.closed.includes(stale),'close before replacing');});
 h.ui.fetch=async()=>({...response('Sites'),text:async()=>envelope('Sites')+'<template data-np-shell="customer-dialog"><dialog id="customer-dialog"><form></form></dialog></template>'});
 await h.ui.navigate('/sites');const fresh=h.document.querySelector('#customer-dialog');
 assert.notEqual(fresh,stale);assert.ok(fresh);assert.equal(signal.aborted,true);assert.ok(mounted.includes(fresh));
 assert.notEqual(fresh.childNodes[0].dataset.npSubmitting,'true');assert.notEqual(fresh.childNodes[0].hidden,true);
});
test('customer-dialog shell template inserts, removes and preserves keep-shell dialogs',async()=>{
 const h=harness();
 const navigate=async(template,keep=false)=>{h.ui.fetch=async()=>({...response('Sites'),text:async()=>envelope('Sites').replace('data-np-shell="meta"','data-np-shell="meta"'+(keep?' data-keep-shell="true"':''))+template});await h.ui.navigate('/sites');};
 await navigate('<template data-np-shell="customer-dialog"><dialog></dialog></template>');const dialog=h.document.querySelector('#customer-dialog');assert.ok(dialog);
 await navigate('<template data-np-shell="customer-dialog"></template>',true);assert.equal(h.document.querySelector('#customer-dialog'),dialog);
 await navigate('<template data-np-shell="customer-dialog"></template>');assert.equal(h.document.querySelector('#customer-dialog'),null);
});


test('delayed feedback starts at 120 and 300 ms and is cleaned on failure', async()=>{
 const h=harness(),pending=deferred();h.ui.fetch=()=>pending.promise;
 const work=h.ui.navigate('/sites');h.advance(119);assert.equal(h.progress.classList.contains('is-pending'),false);
 h.advance(1);assert.equal(h.progress.classList.contains('is-pending'),true);
 h.advance(179);assert.equal(h.main.classList.contains('np-nav-loading'),false);
 h.advance(1);assert.equal(h.main.classList.contains('np-nav-loading'),true);
 pending.resolve(response('Sites'));await work;
 assert.equal(h.main.classList.contains('np-nav-loading'),false);assert.equal(h.progress.classList.contains('is-complete'),true);
 h.advance(200);assert.equal(h.progress.classList.contains('is-complete'),false);
 h.ui.fetch=async()=>{throw new Error('offline');};await h.ui.navigate('/sites');h.advance(1000);
 assert.equal(h.main.classList.contains('np-nav-loading'),false);assert.equal(h.progress.classList.contains('is-pending'),false);
});
test('fast navigation never shows skeleton and view transitions wrap only the swap', async()=>{
 const h=harness(),pending=deferred();let transitions=0;
 h.document.startViewTransition=fn=>{transitions++;return {updateCallbackDone:Promise.resolve().then(fn)};};
 h.ui.fetch=()=>pending.promise;const work=h.ui.navigate('/sites');assert.equal(transitions,0);
 pending.resolve(response('Sites'));await work;h.advance(500);assert.equal(transitions,1);assert.equal(h.main.classList.contains('np-nav-loading'),false);
 h.window.matchMedia=()=>({matches:true});await h.ui.navigate('/sites');assert.equal(transitions,1);
});
test('POST keep-shell swaps main with no history entry and restores busy state',async()=>{
 const h=harness(),oldSide=h.side.childNodes,oldTop=h.top.childNodes;
 const form=new h.Node('form');form.getAttribute=name=>({method:'post',action:'/rotate'}[name]??null);form.closest=()=>h.main;form.entries=[['name','value']];
 h.ui.fetch=async(url,options)=>{assert.equal(options.method,'POST');assert.equal(options.body.get('intent'),'rotate');assert.equal(options.headers.Accept,'text/html');return {...response('Secret',url),text:async()=>'<template data-np-shell="meta" data-keep-shell="true" data-title="Secret"></template><div data-np-fragment="main"><h1>Secret</h1></div>'};};
 let prevented=false;await h.windowEvents.submit({target:form,submitter:{name:'intent',value:'rotate',hasAttribute:()=>false,getAttribute:()=>null},preventDefault(){prevented=true;}});
 assert.equal(prevented,true);assert.equal(h.main.childNodes[0].textContent,'Secret');assert.equal(h.side.childNodes,oldSide);assert.equal(h.top.childNodes,oldTop);assert.equal(h.pushes.length,0);assert.equal(h.location.href,initialURL);assert.deepEqual(h.busy,[true,false]);
});

for (const fragment of [true, false]) test('drawer is closed before a '+(fragment?'fragment':'standalone')+' POST swap', async()=>{
 const h=harness(), form=new h.Node('form');
 form.getAttribute=name=>({method:'post',action:'/save'}[name]??null);form.closest=()=>h.main;
 h.ui.lifecycle.onUnmount(root=>{if(root===h.main)assert.deepEqual(h.closed,[h.dialog]);});
 h.ui.fetch=async()=>fragment?response('Saved'):({ok:true,status:200,url:initialURL,headers:{get:name=>name==='Content-Type'?'text/html':null},text:async()=>'<html>Saved</html>'});
 await h.windowEvents.submit({target:form,preventDefault(){}});
 assert.deepEqual(h.closed,[h.dialog]);
});

test('a drawer submission captures values before disabling and recovers only after mounting the response',async()=>{
 const h=harness(), form=new h.Node('form'), snapshot={id:'edit',fields:[]};let mounted=false, restored=false;
 form.getAttribute=name=>({method:'post',action:'/save'}[name]??null);form.closest=()=>h.main;
 h.ui.dialogs.capture=source=>{assert.equal(source,form);assert.equal(h.busy.length,0);return snapshot;};
 h.ui.dialogs.restore=(values,main)=>{assert.equal(values,snapshot);assert.equal(main,h.main);assert.equal(mounted,true);restored=true;return true;};
 h.ui.lifecycle.onMount(root=>{if(root===h.main)mounted=true;});
 await h.windowEvents.submit({target:form,preventDefault(){}});
 assert.equal(restored,true);assert.equal(h.main.childNodes[0].focused,undefined);
});
test('POST failures preserve values and never offer an automatic POST retry',async()=>{
 const h=harness();const form=new h.Node('form');form.getAttribute=name=>({method:'post',action:'/save'}[name]??null);form.closest=()=>h.main;form.entries=[['name','kept']];
 let calls=0;h.ui.fetch=async()=>{calls++;throw new Error('offline');};
 await h.windowEvents.submit({target:form,preventDefault(){}});
 assert.equal(calls,1);assert.equal(form.entries[0][1],'kept');assert.match(form.refusal.message,/could not finish/i);assert.equal(form.refusal.link,undefined);assert.deepEqual(h.busy,[true,false]);
});
test('a successful enhanced save clears dirty state before an updated panel reloads',async()=>{
 const h=harness(),form=new h.Node('form');
 form.getAttribute=name=>({method:'post',action:'/save'}[name]??null);form.closest=()=>h.main;
 form.setAttribute('data-np-dirty-guard','');form.dataset.npDirty='true';
 h.ui.fetch=async()=>({...response('Editor','https://panel.test/sites/7/files/edit'),redirected:true,text:async()=>updated('Editor')});
 h.location.assign=url=>{assert.equal(form.dataset.npDirty,'false');h.assignments.push(url);};
 await h.windowEvents.submit({target:form,preventDefault(){}});
 assert.deepEqual(h.assignments,['https://panel.test/sites/7/files/edit']);
});
test('failed HTML POST preserves the mounted form, values, dirty guard and history',async()=>{
 for(const html of ['<main><h1> File changed </h1><p> Reload before saving. </p></main>',envelope('File changed')]) {
  const h=harness(),form=new h.Node('form');
  form.getAttribute=name=>({method:'post',action:'/save'}[name]??null);form.closest=()=>h.main;
  form.setAttribute('data-np-dirty-guard','');form.dataset.npDirty='false';form.entries=[['contents','unsaved edits']];
  h.main.appendChild(form);const old=h.main.childNodes.slice(),signal=h.ui.lifecycle.signal(h.main);
  h.ui.fetch=async()=>({...response('Conflict'),ok:false,status:409,redirected:true,text:async()=>html});
  await h.windowEvents.submit({target:form,preventDefault(){}});
  assert.deepEqual(h.main.childNodes,old);assert.equal(signal.aborted,false);assert.equal(form.entries[0][1],'unsaved edits');
  assert.equal(form.dataset.npDirty,'true');assert.match(form.refusal.message,/File changed/);
  assert.equal(h.pushes.length,0);assert.equal(h.location.href,initialURL);assert.deepEqual(h.busy,[true,false]);
 }
});
test('failed POST messages are readable, bounded and have an HTTP fallback',async()=>{
 for(const [html,expected] of [['<h1> Failed </h1><p>  Try\n again. </p><script>secret()</script>','Failed Try again.'],['<p>'+ 'x'.repeat(500)+'</p>','x'.repeat(300)],['<html></html>','The action failed (HTTP 422)']]) {
  const h=harness(),form=new h.Node('form');form.getAttribute=name=>({method:'post',action:'/save'}[name]??null);form.closest=()=>h.main;
  h.ui.fetch=async()=>({...response('Invalid'),ok:false,status:422,text:async()=>html});
  await h.windowEvents.submit({target:form,preventDefault(){}});
  assert.equal(form.refusal?.message,expected);
 }
});
test('a refused field is passed on by name so the message can sit beside it',async()=>{
 const h=harness(),form=new h.Node('form');form.getAttribute=name=>({method:'post',action:'/save'}[name]??null);form.closest=()=>h.main;
 h.ui.fetch=async()=>new Response(JSON.stringify({ok:false,error:'That password is not correct.',field:'current_password'}),{status:403,headers:{'Content-Type':'application/json'}});
 await h.windowEvents.submit({target:form,preventDefault(){}});
 assert.equal(form.refusal.field,'current_password');assert.equal(form.refusal.message,'That password is not correct.');
 assert.equal(h.pushes.length,0);
});
test('plain-text POST failure keeps its HTTP fallback through the shared client',async()=>{
 const h=harness(),form=new h.Node('form');form.getAttribute=name=>({method:'post',action:'/save'}[name]??null);form.closest=()=>h.main;
 h.ui.fetch=require('./interaction.js').createClient({baseURL:initialURL,fetch:async()=>new Response('Forbidden',{status:403,headers:{'Content-Type':'text/plain'}})}).fetch;
 await h.windowEvents.submit({target:form,preventDefault(){}});
 assert.equal(form.refusal.message,'The action failed (HTTP 403)');
 assert.equal(h.main.childNodes[0].name,'old');assert.equal(h.pushes.length,0);
});
test('the scripts a page needs load once, in order, before it shows',async()=>{
 const h=harness(),added=[];h.document.head.append=node=>added.push(node);
 const page=title=>({...response(title),text:async()=>envelope(title)+'<template data-np-shell="scripts" data-src="/assets/dns.1.js /assets/mail.2.js"></template>'});
 h.ui.fetch=async()=>page('DNS');const visit=h.ui.navigate('/sites');
 await new Promise(setImmediate);
 assert.deepEqual(added.map(node=>[node.src,node.async]),[['https://panel.test/assets/dns.1.js',false],['https://panel.test/assets/mail.2.js',false]]);
 assert.equal(h.main.childNodes[0].name,'old');
 added.forEach(node=>node.onload());await visit;
 assert.equal(h.document.title,'DNS');
 h.ui.fetch=async()=>page('Mail');await h.ui.navigate('/mail-domains');
 assert.equal(h.document.title,'Mail');assert.equal(added.length,2);
});
test('a script that cannot load leaves the current page in place and can be retried',async()=>{
 const h=harness(),added=[];h.document.head.append=node=>added.push(node);
 h.ui.fetch=async()=>({...response('DNS'),text:async()=>envelope('DNS')+'<template data-np-shell="scripts" data-src="/assets/dns.1.js"></template>'});
 let visit=h.ui.navigate('/sites');await new Promise(setImmediate);added[0].onerror();await visit;
 assert.equal(h.document.title,'Old');assert.equal(h.main.childNodes[1].name,'old');assert.equal(h.location.href,initialURL);
 visit=h.ui.navigate('/sites');await new Promise(setImmediate);added[1].onload();await visit;
 assert.equal(h.document.title,'DNS');
});
test('prefetch intent uses cached responses and submit, errors and refresh invalidate them',async()=>{
 for(const invalidation of ['submit','error','refresh']) {
  const h=harness();let calls=0;h.ui.fetch=async(url,options)=>{calls++;if(calls===1){assert.equal(options.headers['X-Nakpanel-Fragment'],'main');assert.equal(options.headers['Sec-Purpose'],'prefetch');assert.equal(options.headers.Purpose,'prefetch');}return response('Sites',url);};
  const anchor={href:'https://panel.test/sites',getAttribute:name=>name==='href'?'/sites':null,hasAttribute:()=>false,closest:selector=>selector==='a[href]'?anchor:null};
  h.documentEvents.pointerenter({target:anchor});h.advance(64);assert.equal(calls,0);h.advance(1);await new Promise(resolve=>setImmediate(resolve));assert.equal(calls,1);
  await h.ui.navigate('/sites');assert.equal(calls,1);
  if(invalidation==='submit')await h.windowEvents.submit({target:{closest:()=>null}});
  if(invalidation==='error'){h.ui.fetch=async()=>{calls++;throw new Error('offline');};await h.ui.navigate('/other');}
  if(invalidation==='refresh')await h.ui.refresh();
  h.ui.fetch=async url=>{calls++;return response('Sites',url);};const before=calls;await h.ui.navigate('/sites');assert.equal(calls,before+1,invalidation);
 }
});
test('leaving intent before 65 ms cancels the prefetch',()=>{
 const h=harness();const anchor={href:'https://panel.test/sites',getAttribute:name=>name==='href'?'/sites':null,hasAttribute:()=>false,closest:selector=>selector==='a[href]'?anchor:null};
 h.documentEvents.pointerenter({target:anchor});h.advance(64);h.documentEvents.pointerleave({target:anchor});h.advance(100);assert.equal(h.requests.length,0);
});

test('a late aborted navigation cannot roll back a newer optimistic tab',async()=>{
 const h=harness(),first=deferred(),second=deferred();let calls=0;
 h.ui.fetch=()=>++calls===1?first.promise:second.promise;
 function link(active) {const node=new h.Node('a');if(active)node.classList.add('is-active');node.getAttribute=name=>name==='aria-current'?node.aria??null:null;node.setAttribute=(_,value)=>{node.aria=value;};node.removeAttribute=()=>{node.aria=null;};node.closest=()=>bar;return node;}
 const old=link(true),a=link(false),b=link(false),bar={querySelectorAll:()=>[old,a,b]};
 const one=h.ui.navigate('/sites',{anchor:a});const two=h.ui.navigate('/subscriptions',{anchor:b});
 assert.equal(b.classList.contains('is-active'),true);
 first.resolve(response('Late'));await one;assert.equal(b.classList.contains('is-active'),true);
 second.resolve(response('Latest'));await two;
});
test('POST non-HTML, fallback HTML, and auth never replay the mutation',async()=>{
 for(const mode of ['file','html','auth']) {
  const h=harness();const form=new h.Node('form');form.getAttribute=name=>({method:'post',action:'/save'}[name]??null);form.closest=()=>h.main;
  let calls=0;h.ui.fetch=async()=>{calls++;if(mode==='auth')throw Object.assign(new Error('expired'),{status:401,location:'/login?next=page'});return {...response('Legacy'),redirected:true,text:async()=>'<html><body><p>Fallback text</p><script>bad()</script></body></html>',headers:{get:name=>name==='Content-Type'?(mode==='file'?'application/octet-stream':'text/html'):null}};};
  await h.windowEvents.submit({target:form,preventDefault(){}});assert.equal(calls,1);
  if(mode==='file'){assert.equal(form.refusal.link,initialURL);assert.equal(h.assignments.length,0);}
  if(mode==='html'){assert.equal(h.main.childNodes[0].textContent,'Fallback text');assert.equal(h.assignments.length,0);assert.equal(h.location.href,'https://panel.test/sites');}
  if(mode==='auth')assert.deepEqual(h.assignments,['/login?next=page']);
 }
});

test('what starts on a new website tab already sees its address',async()=>{
 const h=harness(),seen=[];h.ui.fetch=async url=>response('Website',new URL(url,initialURL).href);
 await h.ui.navigate('/sites/1');
 const select=h.Node.prototype.querySelector;
 h.Node.prototype.querySelector=function(selector){return selector==='[data-np-nav-scope-body]'?(this.scope||=new h.Node('scope')):select.call(this,selector);};
 h.ui.lifecycle.onMount(()=>seen.push(h.location.href));
 await h.ui.navigate('/sites/1?tab=ssl');
 assert.ok(seen.length>0);assert.deepEqual([...new Set(seen)],['https://panel.test/sites/1?tab=ssl']);
});
test('same-path tab skeleton leaves tabs visible and abort immediately restores its body',async()=>{
 const h=harness(),pending=deferred(),scope=new h.Node('scope');let calls=0;
 const select=h.main.querySelector.bind(h.main);h.main.querySelector=selector=>selector==='[data-np-nav-scope-body]'?scope:select(selector);
 h.ui.fetch=()=>++calls===1?pending.promise:Promise.resolve(response('Sites'));
 const first=h.ui.navigate('/dashboard?tab=mail');h.advance(300);
 assert.equal(scope.classList.contains('np-nav-loading'),true);assert.equal(h.main.classList.contains('np-nav-loading'),false);assert.equal(scope.inert,true);
 const next=h.ui.navigate('/sites');assert.equal(scope.classList.contains('np-nav-loading'),false);assert.equal(scope.inert,undefined);await next;
 pending.resolve(response('Late'));await first;assert.equal(h.document.title,'Sites');
});
test('GET and confirmed POST submissions include submitter and POST blocks double submission',async()=>{
 const h=harness();const form=new h.Node('form');let method='get',calls=0;
 form.entries=[['q','find me']];form.getAttribute=name=>name==='method'?method:name==='action'?'/search-results':null;form.closest=()=>h.main;
 const submitter={name:'action',value:'find',hasAttribute:()=>false,getAttribute:()=>null,dataset:{npConfirmBypass:'true'}};
 h.ui.fetch=async url=>{calls++;assert.equal(url,'https://panel.test/search-results?q=find+me&action=find');return response('Found',url);};
 await h.windowEvents.submit({target:form,submitter,preventDefault(){}});assert.equal(calls,1);
 method='post';const pending=deferred();h.ui.fetch=async()=>{calls++;return pending.promise;};
 const one=h.windowEvents.submit({target:form,submitter,preventDefault(){}});await h.windowEvents.submit({target:form,submitter,preventDefault(){}});assert.equal(calls,2);
 pending.resolve({...response('Saved','https://panel.test/sites?notice=saved'),redirected:true,text:async()=>envelope('notice-test')});await one;
 assert.equal(h.location.href,'https://panel.test/sites?notice=saved');assert.equal(h.main.childNodes[0].name,'notice');assert.equal(h.main.childNodes[0].focused,true);
});
test('capture invalidates prefetch even if a feature stops propagation at its form',async()=>{
 const h=harness();let calls=0;h.ui.fetch=async url=>{calls++;return response('Sites',url);};
 const anchor={href:'https://panel.test/sites',getAttribute:name=>name==='href'?'/sites':null,hasAttribute:()=>false,closest:selector=>selector==='a[href]'?anchor:null};
 h.documentEvents.pointerenter({target:anchor});h.advance(65);await new Promise(resolve=>setImmediate(resolve));assert.equal(calls,1);
 h.windowCapture.submit({target:{}});await h.ui.navigate('/sites');assert.equal(calls,2);
});

test('refresh invalidates cached intent immediately while its request is pending',async()=>{
 const h=harness(),pending=deferred();let calls=0;
 h.ui.fetch=async url=>{calls++;return response('Sites',url);};
 const anchor={href:'https://panel.test/sites',getAttribute:name=>name==='href'?'/sites':null,hasAttribute:()=>false,closest:selector=>selector==='a[href]'?anchor:null};
 h.documentEvents.pointerenter({target:anchor});h.advance(65);await new Promise(resolve=>setImmediate(resolve));assert.equal(calls,1);
 h.ui.fetch=async url=>{calls++;return calls===2?pending.promise:response('Fresh',url);};
 const refresh=h.ui.refresh();await h.ui.navigate('/sites');assert.equal(calls,3);
 pending.resolve(response('Old refresh'));await refresh;
});
test('optimistic tab selection also clears and restores an active More summary',async()=>{
 const h=harness(),pending=deferred();h.ui.fetch=()=>pending.promise;
 const summary=new h.Node('summary'),clicked=new h.Node('a');summary.classList.add('is-active');
 summary.getAttribute=()=>null;clicked.getAttribute=()=>null;
 const bar={querySelectorAll:selector=>selector.includes('summary')?[summary,clicked]:[clicked]};clicked.closest=()=>bar;
 const work=h.ui.navigate('/sites',{anchor:clicked});assert.equal(clicked.classList.contains('is-active'),true);assert.equal(summary.classList.contains('is-active'),false);
 pending.resolve({...response('Invalid'),text:async()=>''});await work;
 assert.equal(summary.classList.contains('is-active'),true);assert.equal(clicked.classList.contains('is-active'),false);
});

test('same-site deep tab URLs scope loading skeleton to domain body and send targeted headers', async () => {
 const h = harness(), pending = deferred(), scope = new h.Node('scope');
 const select = h.main.querySelector.bind(h.main);
 h.main.querySelector = selector => selector === '[data-np-nav-scope-body]' ? scope : select(selector);
 h.ui.fetch = async (url, opts) => { h.requests.push({url, opts}); return response('Site', 'https://panel.test/sites/7?tab=dns'); };
 await h.ui.navigate('/sites/7?tab=dns');

 h.ui.fetch = async (url, opts) => { h.requests.push({url, opts}); return pending.promise; };
 const anchor = {
  href: 'https://panel.test/sites/7/php',
  dataset: {},
  getAttribute: () => null,
  hasAttribute: () => false,
  closest: selector => selector === '#main-content' ? h.main : null
 };
 const navWork = h.ui.navigate('/sites/7/php', {anchor});
 h.advance(300);
 assert.equal(scope.classList.contains('np-nav-loading'), true);
 assert.equal(h.main.classList.contains('np-nav-loading'), false);
 const skeleton = scope.childNodes.find(n => n.className && n.className.includes('np-nav-skeleton'));
 assert.ok(skeleton);
 assert.match(skeleton.className, /np-nav-skeleton--form/);
 assert.equal(h.requests.at(-1).opts.headers['X-Nakpanel-Target'], 'domain-body');
 assert.equal(h.requests.at(-1).opts.headers['X-Nakpanel-Keep-Shell'], 'true');
 pending.resolve(response('PHP', 'https://panel.test/sites/7/php'));
 await navWork;
 assert.equal(scope.classList.contains('np-nav-loading'), false);
});

test('scoped shared-element view transition assigns and clears np-domain-title across /sites -> /sites/{id}', async () => {
 const h = harness();
 await h.ui.navigate('/sites');
 const anchor = new h.Node('a');
 anchor.style = {};
 const domainHeading = new h.Node('h1');
 domainHeading.style = {};
 domainHeading.setAttribute('id', 'np-domain-title');
 const select = h.main.querySelector.bind(h.main);
 h.main.querySelector = sel => sel === 'h1#np-domain-title' ? domainHeading : select(sel);
 let finishTransition;
 const finishedPromise = new Promise(resolve => { finishTransition = resolve; });
 let sawAnchorNameBeforeSwap = null, sawTitleNameInSwap = null;
 h.document.startViewTransition = fn => {
  sawAnchorNameBeforeSwap = anchor.style.viewTransitionName;
  const updateCallbackDone = Promise.resolve().then(() => {
   fn();
   sawTitleNameInSwap = domainHeading.style.viewTransitionName;
  });
  return {updateCallbackDone, finished: finishedPromise};
 };
 h.ui.fetch = async () => response('example.com', 'https://panel.test/sites/7');
 await h.ui.navigate('/sites/7', {anchor});
 assert.equal(sawAnchorNameBeforeSwap, 'np-domain-title');
 assert.equal(anchor.style.viewTransitionName, '');
 assert.equal(sawTitleNameInSwap, 'np-domain-title');
 finishTransition();
 await new Promise(resolve => setImmediate(resolve));
 assert.equal(domainHeading.style.viewTransitionName, '');
});

function domHarness(initialBodyHTML, startPath = '/dashboard') {
 const morphSource = fs.readFileSync(require.resolve('./morph.js'), 'utf8');
 class Element {
  constructor(tag, attrs = {}) {
   this.nodeType = 1;
   this.tagName = tag;
   this.attrs = {...attrs};
   this.childNodes = [];
   this.dataset = {};
   this.scrollTop = 0;
   this.classes = new Set((attrs.class || '').split(/\s+/).filter(Boolean));
   this.isConnected = true;
   this.style = {};
   this.classList = {
    add: (...names) => names.forEach(name => { this.classes.add(name); this.attrs.class = Array.from(this.classes).join(' '); }),
    remove: (...names) => names.forEach(name => { this.classes.delete(name); this.attrs.class = Array.from(this.classes).join(' '); }),
    contains: name => this.classes.has(name),
    toggle: (name, on) => {
     const next = on === undefined ? !this.classes.has(name) : Boolean(on);
     if (next) this.classes.add(name); else this.classes.delete(name);
     this.attrs.class = Array.from(this.classes).join(' ');
    }
   };
   for (const [name, value] of Object.entries(attrs)) this.setAttribute(name, value);
   if (tag === 'template') this.content = new Element('fragment');
  }
  get className() { return this.attrs.class || ''; }
  set className(val) { this.setAttribute('class', val); this.classes = new Set(String(val).split(/\s+/).filter(Boolean)); }
  get attributes() { return Object.entries(this.attrs).map(([name, value]) => ({name, value})); }
  get firstElementChild() { return this.childNodes.find(c => c.nodeType === 1) || null; }
  get parentElement() { return this.parent; }
  get nextSibling() {
   if (!this.parent) return null;
   const idx = this.parent.childNodes.indexOf(this);
   return idx >= 0 && idx + 1 < this.parent.childNodes.length ? this.parent.childNodes[idx + 1] : null;
  }
  get nextElementSibling() {
   if (!this.parent) return null;
   const idx = this.parent.childNodes.indexOf(this);
   for (let i = idx + 1; i < this.parent.childNodes.length; i++) {
    if (this.parent.childNodes[i].nodeType === 1) return this.parent.childNodes[i];
   }
   return null;
  }
  after(...nodes) {
   if (!this.parent) return;
   let ref = this.nextSibling;
   nodes.forEach(node => {
    if (typeof node === 'string') node = new TextNode(node);
    this.parent.insertBefore(node, ref);
   });
  }
  get open() { return this.hasAttribute('open'); }
  set open(value) { if (value) this.setAttribute('open', ''); else this.removeAttribute('open'); }
  setAttribute(name, value) {
   this.attrs[name] = String(value);
   if (name === 'class') this.classes = new Set(String(value).split(/\s+/).filter(Boolean));
   if (name.startsWith('data-')) this.dataset[name.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase())] = String(value);
  }
  getAttribute(name) { return Object.hasOwn(this.attrs, name) ? this.attrs[name] : null; }
  hasAttribute(name) { return Object.hasOwn(this.attrs, name); }
  removeAttribute(name) {
   delete this.attrs[name];
   if (name === 'class') this.classes.clear();
   if (name.startsWith('data-')) delete this.dataset[name.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase())];
  }
  appendChild(child) {
   if (child.parent && child.parent !== this) child.remove();
   this.childNodes.push(child); child.parent = this; return child;
  }
  insertBefore(child, ref) {
   if (child.parent) child.parent.removeChild(child);
   child.parent = this;
   if (!ref) { this.childNodes.push(child); return child; }
   const idx = this.childNodes.indexOf(ref);
   if (idx === -1) this.childNodes.push(child); else this.childNodes.splice(idx, 0, child);
   return child;
  }
  removeChild(child) {
   const idx = this.childNodes.indexOf(child);
   if (idx !== -1) this.childNodes.splice(idx, 1);
   child.parent = null;
   return child;
  }
  append(...children) { children.forEach(child => this.appendChild(child)); }
  prepend(child) { this.childNodes.unshift(child); child.parent = this; }
  replaceChildren(...children) {
   this.childNodes.forEach(c => { if (c.parent === this) c.parent = null; });
   this.childNodes = [];
   this.append(...children);
  }
  replaceWith(next) {
   const p = this.parent;
   p.childNodes.splice(p.childNodes.indexOf(this), 1, next);
   next.parent = p; this.parent = null;
  }
  remove() { if (this.parent) this.parent.removeChild(this); }
  before(node) { if (this.parent) { this.parent.childNodes.splice(this.parent.childNodes.indexOf(this), 0, node); node.parent = this.parent; } }
  contains(node) { return this.childNodes.some(child => child === node || (child.contains && child.contains(node))); }
  matches(selector) {
   return selector.split(',').some(part => {
    part = part.trim();
    const tag = part.match(/^[\w-]+/), id = part.match(/#([\w-]+)/), classes = Array.from(part.matchAll(/\.([\w-]+)/g)).map(m => m[1]);
    if (tag && tag[0].toLowerCase() !== this.tagName.toLowerCase()) return false;
    if (id && this.getAttribute('id') !== id[1]) return false;
    if (classes.some(c => !this.classes.has(c))) return false;
    return Array.from(part.matchAll(/\[([\w-]+)(?:="([^"]*)")?\]/g)).every(([, name, value]) => value === undefined ? this.hasAttribute(name) : this.getAttribute(name) === value);
   });
  }
  closest(selector) { return this.matches(selector) ? this : this.parent && this.parent.closest && this.parent.closest(selector); }
  querySelectorAll(selector) {
   const found = [];
   for (const child of this.childNodes) {
    if (child.nodeType === 1) {
     if (child.matches(selector)) found.push(child);
     found.push(...child.querySelectorAll(selector));
    }
   }
   return found;
  }
  querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
  addEventListener() {}
  focus() { this.focused = true; document.activeElement = this; }
  reset() {}
 }
 class TextNode {
  constructor(value) { this.nodeType = 3; this.nodeValue = value; this.parent = null; }
  get textContent() { return this.nodeValue; }
  set textContent(v) { this.nodeValue = String(v); }
  remove() { if (this.parent) this.parent.removeChild(this); }
 }
 function parse(html) {
  const doc = new Element('document'), stack = [doc];
  for (const token of html.matchAll(/<\/?([\w-]+)\b([^>]*)>|([^<]+)/g)) {
   if (!token[1]) {
    const txt = token[3];
    if (txt) {
     const parent = stack.at(-1);
     parent.textContent = (parent.textContent || '') + txt;
     parent.appendChild(new TextNode(txt));
    }
    continue;
   }
   if (token[0].startsWith('</')) { stack.pop(); continue; }
   const attrs = {};
   for (const [, name, value] of token[2].matchAll(/([\w-]+)(?:="([^"]*)")?/g)) attrs[name] = value || '';
   const node = new Element(token[1], attrs);
   if (node.tagName === 'input') node.value = node.getAttribute('value') || '';
   stack.at(-1).appendChild(node);
   if (!['input', 'br', 'hr', 'meta'].includes(node.tagName)) stack.push(node.content || node);
  }
  doc.body = doc;
  return doc;
 }

 const body = parse('<body>' + initialBodyHTML + '</body>').firstElementChild;
 body.dataset.npNav = 'on';
 const windowEvents = {}, documentEvents = {}, pushes = [], requests = [], busy = [];
 const document = {
  body, title: 'Initial', activeElement: null,
  querySelector: selector => body.querySelector(selector),
  querySelectorAll: selector => body.querySelectorAll(selector),
  createElement: tag => new Element(tag),
  createTextNode: text => new TextNode(text),
  addEventListener: (type, fn) => { documentEvents[type] = fn; },
  dispatchEvent() {}
 };
 const base = 'https://panel.test';
 const location = {href: base + startPath, origin: base, assign() {}};
 const history = {
  state: null,
  replaceState(state, _, url) { this.state = state; location.href = new URL(url, location.href).href; },
  pushState(state, _, url) { this.state = state; location.href = new URL(url, location.href).href; pushes.push(url); }
 };
 const ui = {
  forms: {readFailure, showError: (form, failure) => { form.refusal = failure; }},
  fetch: async (url, options) => { requests.push({url, options}); throw new Error('unmocked'); },
  confirm: async () => true,
  setBusy: (form, val) => busy.push([form.getAttribute('id') || form.getAttribute('action'), val]),
  dialogs: {close: d => { d.open = false; }, capture: () => null, restore: () => false}
 };
 const window = {
  document, location, history, NakpanelUI: ui, navigator: {}, scrollY: 0,
  scrollTo: (_, y) => { window.scrollY = y; }, setTimeout: () => 1, clearTimeout() {},
  addEventListener: (type, fn) => { windowEvents[type] = fn; }
 };
 class Fields extends FormData { constructor(form, submitter) { super(); for (const entry of form.entries || []) this.append(...entry); if (submitter && submitter.name) this.append(submitter.name, submitter.value); } }
 const context = {window, document, URL, URLSearchParams, FormData: Fields, AbortController,
  DOMParser: class { parseFromString(html) { return parse(html); } },
  CustomEvent: class { constructor(type, opts) { this.type = type; this.detail = opts && opts.detail; } }};
 vm.runInNewContext(morphSource, context);
 vm.runInNewContext(source, context);
 windowEvents.DOMContentLoaded();
 return {ui, document, body, main: body.querySelector('#main-content'), location, history, pushes, requests, busy, windowEvents, parse};
}

test('persistent shell syncs sidebar and topbar in-place on same scope and swaps on scope change while replacing customer-dialog', async () => {
 const sideHTML = (active) => `<aside class="np-routed-side"><span class="np-brand-mark">n<span class="np-brand-health-dot np-side-health-ok"></span></span><a href="/activity" class="np-side-health np-side-health-ok" title="All services healthy" aria-label="All services healthy"><span class="np-side-health-text">Healthy</span></a><a class="np-routed-nav-item ${active === 'dashboard' ? 'is-active' : ''}" href="/dashboard" data-np-tooltip="Home" ${active === 'dashboard' ? 'aria-current="page"' : ''}>Home</a><a class="np-routed-nav-item ${active === 'sites' ? 'is-active' : ''}" href="/sites" data-np-tooltip="Websites" ${active === 'sites' ? 'aria-current="page"' : ''}>Websites</a><a class="np-routed-nav-item" href="/activity" data-np-tooltip="Activity (1)">Activity<span class="np-nav-badge">1</span></a><a class="np-side-security ${active === 'account-2fa' ? 'is-active' : ''}" href="/account/2fa" ${active === 'account-2fa' ? 'aria-current="page"' : ''}>2FA</a></aside>`;
 const topHTML = (crumb, cursor, tasks) => `<header class="np-routed-top"><span class="np-breadcrumb">${crumb}</span><div data-np-operations-shell data-np-operations-scope="global" data-np-operations-cursor="${cursor}"><span data-np-op-count="active_tasks">${tasks}</span></div></header>`;
 const h = domHarness(sideHTML('dashboard') + topHTML('Home', '10', '0') + '<dialog id="customer-dialog"><form></form></dialog><main id="main-content"><h1>Home</h1></main>', '/dashboard');

 const initialSide = h.body.querySelector('.np-routed-side');
 const initialTop = h.body.querySelector('.np-routed-top');
 const initialDialog = h.body.querySelector('#customer-dialog');
 const sideSignal = h.ui.lifecycle.signal(initialSide);
 const topSignal = h.ui.lifecycle.signal(initialTop);
 const dialogSignal = h.ui.lifecycle.signal(initialDialog);
 let sideUnmounted = 0;
 h.ui.lifecycle.onUnmount(root => { if (root === initialSide) sideUnmounted++; });

 // 1. Same-scope navigation keeps .np-routed-side and .np-routed-top mounted, syncs in-place, and replaces customer-dialog.
 h.ui.fetch = async () => ({
  ok: true, status: 200, url: 'https://panel.test/sites', redirected: false,
  headers: {get: n => n === 'Content-Type' ? 'text/html' : null},
  text: async () => `<template data-np-shell="meta" data-title="Websites" data-body-class="np-app" data-route="sites"></template>` +
   `<template data-np-shell="sidebar"><aside class="np-routed-side"><span class="np-brand-mark">n<span class="np-brand-health-dot np-side-health-pend"></span></span><a href="/dashboard#home-attention" class="np-side-health np-side-health-pend" title="3 warning" aria-label="3 warning"><span class="np-side-health-text">3 warnings</span></a><a class="np-routed-nav-item" href="/dashboard" data-np-tooltip="Home">Home</a><a class="np-routed-nav-item is-active" href="/sites" data-np-tooltip="Websites" aria-current="page">Websites</a><a class="np-routed-nav-item" href="/activity" data-np-tooltip="Activity (3)">Activity<span class="np-nav-badge">3</span></a><a class="np-side-security is-active" href="/account/2fa" aria-current="page">2FA</a></aside></template>` +
   `<template data-np-shell="topbar">${topHTML('Websites', '15', '2')}</template>` +
   `<template data-np-shell="support"></template>` +
   `<template data-np-shell="customer-dialog"><dialog id="customer-dialog"><form id="fresh"></form></dialog></template>` +
   `<div data-np-fragment="main"><h1>Websites</h1></div>`
 });
 await h.ui.navigate('/sites');
 assert.equal(h.body.querySelector('.np-routed-side'), initialSide);
 assert.equal(h.body.querySelector('.np-routed-top'), initialTop);
 assert.equal(sideSignal.aborted, false);
 assert.equal(topSignal.aborted, false);
 assert.equal(sideUnmounted, 0);
 const navLinks = initialSide.querySelectorAll('.np-routed-nav-item');
 assert.equal(navLinks[0].classList.contains('is-active'), false);
 assert.equal(navLinks[0].hasAttribute('aria-current'), false);
 assert.equal(navLinks[1].classList.contains('is-active'), true);
 assert.equal(navLinks[1].getAttribute('aria-current'), 'page');
 assert.equal(navLinks[2].querySelector('.np-nav-badge').textContent, '3');
 assert.equal(navLinks[2].getAttribute('data-np-tooltip'), 'Activity (3)');
 assert.equal(initialSide.querySelector('.np-side-health').classList.contains('np-side-health-pend'), true);
 assert.equal(initialSide.querySelector('.np-side-health').getAttribute('href'), '/dashboard#home-attention');
 assert.equal(initialSide.querySelector('.np-side-health-text').textContent, '3 warnings');
 assert.equal(initialSide.querySelector('.np-brand-health-dot').classList.contains('np-side-health-pend'), true);
 assert.equal(initialSide.querySelector('.np-side-security').classList.contains('is-active'), true);
 assert.equal(initialSide.querySelector('.np-side-security').getAttribute('aria-current'), 'page');
 assert.equal(initialTop.querySelector('.np-breadcrumb').textContent, 'Websites');
 assert.equal(initialTop.querySelector('[data-np-operations-shell]').getAttribute('data-np-operations-cursor'), '15');
 assert.equal(initialTop.querySelector('[data-np-op-count="active_tasks"]').textContent, '2');
 assert.notEqual(h.body.querySelector('#customer-dialog'), initialDialog);
 assert.equal(dialogSignal.aborted, true);
 assert.ok(h.body.querySelector('#customer-dialog #fresh'));

 // 2. Scope change (entering support view) unmounts and swaps sidebar and topbar.
 h.ui.fetch = async () => ({
  ok: true, status: 200, url: 'https://panel.test/customers/5', redirected: false,
  headers: {get: n => n === 'Content-Type' ? 'text/html' : null},
  text: async () => `<template data-np-shell="meta" data-title="Support" data-body-class="np-app" data-route="dashboard"></template>` +
   `<template data-np-shell="sidebar"><aside class="np-routed-side"><a class="np-routed-nav-item is-active" href="/support/customers/5/dashboard" aria-current="page">Home</a></aside></template>` +
   `<template data-np-shell="topbar"><header class="np-routed-top"><span class="np-breadcrumb">Support</span><div data-np-operations-shell data-np-operations-cursor="1"></div></header></template>` +
   `<template data-np-shell="support"><div class="np-support-banner">Support view</div></template>` +
   `<div data-np-fragment="main"><h1>Support</h1></div>`
 });
 await h.ui.navigate('/customers/5');
 assert.equal(sideSignal.aborted, true);
 assert.equal(topSignal.aborted, true);
 assert.equal(sideUnmounted, 1);
 assert.ok(h.body.querySelector('.np-support-banner'));
});

test('same-site targeted swap replaces only domain body on tab switch and morphs on refresh', async () => {
 const domainPage = (tab, bodyHTML) => `<header data-np-domain-context><a href="/${tab}">${tab}</a></header><div class="np-domain-status-strip"><span>${tab}</span></div>` +
  `<nav class="np-domain-primary-nav"><a class="${tab === 'dns' ? 'is-active' : ''}" href="/sites/7?tab=dns" ${tab === 'dns' ? 'aria-current="page"' : ''}>DNS</a><a class="${tab === 'php' ? 'is-active' : ''}" href="/sites/7/php" ${tab === 'php' ? 'aria-current="page"' : ''}>PHP</a></nav>` +
  `<div data-np-nav-scope-body data-np-site-scope="/sites/7">${bodyHTML}</div>`;

 const h = domHarness(
  '<aside class="np-routed-side"></aside><header class="np-routed-top"></header><main id="main-content">' +
  domainPage('dns', '<details id="d1" open><summary>Zone</summary></details><p id="msg">DNS v1</p>') +
  '</main>',
  '/sites/7?tab=dns'
 );
 const nav = h.main.querySelector('.np-domain-primary-nav');
 const strip = h.main.querySelector('.np-domain-status-strip');
 const body = h.main.querySelector('[data-np-nav-scope-body]');
 const oldChild = body.querySelector('#msg');
 const oldSignal = h.ui.lifecycle.signal(oldChild);

 // 1. Same-pathname refresh uses ui.morph, preserving <details open> and keyed node identity
 h.ui.fetch = async () => ({
  ok: true, status: 200, url: 'https://panel.test/sites/7?tab=dns', redirected: false,
  headers: {get: n => n === 'Content-Type' ? 'text/html' : null},
  text: async () => `<template data-np-shell="meta" data-title="DNS Refreshed" data-body-class="np-domain" data-route="site-detail"></template>` +
   `<template data-np-shell="sidebar"></template><template data-np-shell="topbar"></template><template data-np-shell="support"></template>` +
   `<div data-np-fragment="main">${domainPage('dns', '<details id="d1"><summary>Zone</summary></details><p id="msg">DNS v2</p>')}</div>`
 });
 await h.ui.refresh();
 assert.equal(h.main.querySelector('[data-np-nav-scope-body]'), body);
 assert.equal(body.querySelector('#msg'), oldChild);
 assert.equal(oldChild.childNodes[0].nodeValue, 'DNS v2');
 assert.equal(body.querySelector('#d1').open, true);
 assert.equal(oldSignal.aborted, false);

 // 2. Same-site tab switch unmounts body, replaces children, keeps nav/strip mounted, updates title + history
 h.ui.fetch = async () => ({
  ok: true, status: 200, url: 'https://panel.test/sites/7/php', redirected: false,
  headers: {get: n => n === 'Content-Type' ? 'text/html' : null},
  text: async () => `<template data-np-shell="meta" data-title="PHP Settings" data-body-class="np-domain" data-route="site-detail" data-keep-shell="true"></template>` +
   `<div data-np-fragment="main">${domainPage('php', '<h2>PHP 8.4</h2>')}</div>`
 });
 await h.ui.navigate('/sites/7/php');
 assert.equal(h.main.querySelector('.np-domain-primary-nav'), nav);
 assert.equal(h.main.querySelector('.np-domain-status-strip'), strip);
 assert.equal(h.main.querySelector('[data-np-domain-context]').querySelector('a').getAttribute('href'), '/php');
 assert.equal(h.main.querySelector('[data-np-nav-scope-body]'), body);
 assert.equal(oldSignal.aborted, true);
 assert.equal(h.document.title, 'PHP Settings');
 assert.equal(h.location.href, 'https://panel.test/sites/7/php');
 assert.equal(h.pushes.length, 1);
 assert.equal(nav.querySelectorAll('a')[0].classList.contains('is-active'), false);
 assert.equal(nav.querySelectorAll('a')[1].classList.contains('is-active'), true);
});

test('data-np-inline-action supports concurrent submits, morphs targets with lifecycle, and preserves trigger focus', async () => {
 const h = domHarness(
  '<aside class="np-routed-side"></aside><header class="np-routed-top"></header><main id="main-content">' +
  '<h1>Zone</h1>' +
  '<div id="target-a"><form id="form-a" method="post" action="/inline-a" data-np-inline-action data-np-target="#target-a"><button id="btn-a" type="submit">Save A</button><span id="row-a-old">A1</span></form></div>' +
  '<div id="target-b"><form id="form-b" method="post" action="/inline-b" data-np-inline-action data-np-target="#target-b"><button id="btn-b" type="submit">Save B</button><span id="row-b-old">B1</span></form></div>' +
  '</main>',
  '/sites/7?tab=dns'
 );

 const formA = h.main.querySelector('#form-a'), btnA = h.main.querySelector('#btn-a');
 const formB = h.main.querySelector('#form-b'), btnB = h.main.querySelector('#btn-b');
 const oldRowA = h.main.querySelector('#row-a-old');
 const oldRowASignal = h.ui.lifecycle.signal(oldRowA);
 const mounted = [];
 h.ui.lifecycle.onMount(root => mounted.push(root.getAttribute && root.getAttribute('id')));

 const defA = deferred(), defB = deferred();
 const seenHeaders = [];
 h.ui.fetch = async (url, opts) => {
  seenHeaders.push([url, opts.headers['X-Nakpanel-Target']]);
  return url.endsWith('/inline-a') ? defA.promise : defB.promise;
 };

 btnA.focus();
 const subA = h.windowEvents.submit({target: formA, submitter: btnA, preventDefault() {}});
 const subB = h.windowEvents.submit({target: formB, submitter: btnB, preventDefault() {}});

 // Both are concurrently in-flight without setting #main-content aria-busy
 assert.equal(h.main.hasAttribute('aria-busy'), false);
 assert.equal(formA.classList.contains('is-busy'), true);
 assert.equal(btnA.classList.contains('is-busy'), true);
 assert.equal(formB.classList.contains('is-busy'), true);
 assert.equal(btnB.classList.contains('is-busy'), true);

 defA.resolve({
  ok: true, status: 200, url: 'https://panel.test/inline-a', redirected: false,
  headers: {get: n => n === 'Content-Type' ? 'text/html' : null},
  text: async () => '<template data-np-shell="meta" data-keep-shell="true" data-title="Zone"></template>' +
   '<div data-np-fragment="main"><div id="target-a"><form id="form-a" method="post" action="/inline-a" data-np-inline-action data-np-target="#target-a"><button id="btn-a" type="submit">Save A</button><span id="row-a-new">A2</span></form></div></div>'
 });
 defB.resolve({
  ok: true, status: 200, url: 'https://panel.test/inline-b', redirected: false,
  headers: {get: n => n === 'Content-Type' ? 'text/html' : null},
  text: async () => '<template data-np-shell="meta" data-keep-shell="true" data-title="Zone"></template>' +
   '<div data-np-fragment="main"><div id="target-b"><form id="form-b" method="post" action="/inline-b" data-np-inline-action data-np-target="#target-b"><button id="btn-b" type="submit">Save B</button><span id="row-b-old">B2</span></form></div></div>'
 });
 await Promise.all([subA, subB]);

 assert.deepEqual(seenHeaders, [
  ['https://panel.test/inline-a', '#target-a'],
  ['https://panel.test/inline-b', '#target-b']
 ]);
 assert.equal(formA.classList.contains('is-busy'), false);
 assert.equal(btnA.classList.contains('is-busy'), false);
 assert.equal(formB.classList.contains('is-busy'), false);
 assert.equal(oldRowASignal.aborted, true);
 assert.ok(mounted.includes('row-a-new'));
 assert.equal(h.main.querySelector('#row-a-new').childNodes[0].nodeValue, 'A2');
 assert.equal(h.main.querySelector('#row-b-old').childNodes[0].nodeValue, 'B2');
 // Focus stayed off h1 and was preserved on triggering controls
 assert.equal(h.main.querySelector('h1').focused, undefined);
 assert.equal(btnA.focused, true);
 assert.equal(btnB.focused, true);
});

test('same-site navigation bridges routedSiteDetail and routedFileManager, syncs body class, top notice, and domain-tools drawer', async () => {
 const domainPage = (tab, bodyHTML, noticeHTML = '') => `${noticeHTML}<div class="np-domain-status-strip"><span>${tab}</span></div>` +
  `<nav class="np-domain-primary-nav"><a class="${tab === 'php' ? 'is-active' : ''}" href="/sites/7?tab=php" ${tab === 'php' ? 'aria-current="page"' : ''}>PHP</a><a class="${tab === 'files' ? 'is-active' : ''}" href="/sites/7/files" ${tab === 'files' ? 'aria-current="page"' : ''}>Files</a><a class="${tab === 'mail' ? 'is-active' : ''}" href="/sites/7?tab=mail" ${tab === 'mail' ? 'aria-current="page"' : ''}>Mail</a></nav>` +
  `<dialog class="np-dialog np-domain-tools-dialog" id="domain-tools-7"><div class="np-domain-tools-drawer"><section class="np-domain-drawer-group"><a class="${tab === 'php' ? 'is-active' : ''}" href="/sites/7?tab=php" ${tab === 'php' ? 'aria-current="page"' : ''}>PHP</a><a class="${tab === 'files' ? 'is-active' : ''}" href="/sites/7/files" ${tab === 'files' ? 'aria-current="page"' : ''}>Files</a><a class="${tab === 'mail' ? 'is-active' : ''}" href="/sites/7?tab=mail" ${tab === 'mail' ? 'aria-current="page"' : ''}>Mail</a></section></div></dialog>` +
  `<div data-np-nav-scope-body data-np-site-scope="7">${bodyHTML}</div>`;

 const h = domHarness(
  '<aside class="np-routed-side"></aside><header class="np-routed-top"></header><main id="main-content">' +
  domainPage('php', '<h2>PHP 8.4</h2>', '<p class="np-notice">Stale notice</p>') +
  '</main>',
  '/sites/7?tab=php'
 );
 const nav = h.main.querySelector('.np-domain-primary-nav');
 const drawer = h.main.querySelector('#domain-tools-7');
 const body = h.main.querySelector('[data-np-nav-scope-body]');

 // 1. routedFileManager (no data-np-site-scope) matches routedSiteDetail (data-np-site-scope="7"), toggles np-mail-page, removes stale top notice
 const fileManagerHTML = `<div class="np-domain-status-strip"><span>files</span></div>` +
  `<nav class="np-domain-primary-nav"><a href="/sites/7?tab=php">PHP</a><a class="is-active" href="/sites/7/files" aria-current="page">Files</a><a href="/sites/7?tab=mail">Mail</a></nav>` +
  `<dialog class="np-dialog np-domain-tools-dialog" id="domain-tools-7"><div class="np-domain-tools-drawer"><section class="np-domain-drawer-group"><a href="/sites/7?tab=php">PHP</a><a class="is-active" href="/sites/7/files" aria-current="page">Files</a><a href="/sites/7?tab=mail">Mail</a></section></div></dialog>` +
  `<section class="np-file-manager"><h2>Files</h2></section>`;
 h.ui.fetch = async () => ({
  ok: true, status: 200, url: 'https://panel.test/sites/7/files', redirected: false,
  headers: {get: n => n === 'Content-Type' ? 'text/html' : null},
  text: async () => `<template data-np-shell="meta" data-title="Files" data-body-class="np-domain np-files-page" data-route="site-files" data-keep-shell="true"></template>` +
   `<div data-np-fragment="main">${fileManagerHTML}</div>`
 });
 await h.ui.navigate('/sites/7/files');
 assert.equal(h.main.querySelector('.np-domain-primary-nav'), nav);
 assert.equal(h.main.querySelector('[data-np-nav-scope-body]'), body);
 assert.equal(h.document.body.className, 'np-domain np-files-page');
 assert.equal(h.document.body.dataset.npRoute, 'site-files');
 assert.equal(h.main.querySelector('.np-notice'), null);
 assert.equal(drawer.querySelectorAll('a')[0].classList.contains('is-active'), false);
 assert.equal(drawer.querySelectorAll('a')[1].classList.contains('is-active'), true);
 assert.equal(drawer.querySelectorAll('a')[1].getAttribute('aria-current'), 'page');

 // 2. Redirected POST with keepShell=true pushes history, updates bodyClass (np-mail-page), prepends and focuses incoming .np-notice
 const form = h.parse('<form method="post" action="/sites/7/mail-action"><button type="submit">Save</button></form>').firstElementChild;
 body.appendChild(form);
 h.ui.fetch = async () => ({
  ok: true, status: 200, url: 'https://panel.test/sites/7?tab=mail&notice=saved', redirected: true,
  headers: {get: n => n === 'Content-Type' ? 'text/html' : null},
  text: async () => `<template data-np-shell="meta" data-title="Mail" data-body-class="np-domain np-mail-page" data-route="site-detail" data-keep-shell="true"></template>` +
   `<div data-np-fragment="main">${domainPage('mail', '<h2>Mail</h2>', '<p class="np-notice">Mailbox created</p>')}</div>`
 });
 await h.windowEvents.submit({target: form, preventDefault() {}});
 assert.equal(h.document.body.className, 'np-domain np-mail-page');
 assert.equal(h.location.href, 'https://panel.test/sites/7?tab=mail&notice=saved');
 assert.equal(h.pushes.at(-1), 'https://panel.test/sites/7?tab=mail&notice=saved');
 const notice = h.main.childNodes[0];
 assert.equal(notice.classList.contains('np-notice'), true);
 assert.equal(notice.focused, true);
 assert.equal(drawer.querySelectorAll('a')[2].classList.contains('is-active'), true);
});

test('same-site hover prefetch and popstate send targeted keep-shell headers and reuse cached fragments', async () => {
 const h = harness();
 h.ui.fetch = async (url, opts) => { h.requests.push({url, opts}); return response('DNS', 'https://panel.test/sites/7?tab=dns'); };
 await h.ui.navigate('/sites/7?tab=dns');

 let prefetchCalls = 0;
 h.ui.fetch = async (url, opts) => {
  prefetchCalls++;
  h.requests.push({url, opts});
  return {
   ...response('PHP', url),
   text: async () => '<template data-np-shell="meta" data-title="PHP" data-body-class="np-domain" data-route="site-detail" data-keep-shell="true"></template><div data-np-fragment="main"><h1>PHP</h1></div>'
  };
 };
 const anchor = {
  href: 'https://panel.test/sites/7/php',
  dataset: {},
  getAttribute: name => name === 'href' ? '/sites/7/php' : null,
  hasAttribute: () => false,
  closest: selector => selector === 'a[href]' ? anchor : (selector === '#main-content' ? h.main : null)
 };
 h.documentEvents.pointerenter({target: anchor});
 h.advance(65);
 await new Promise(resolve => setImmediate(resolve));
 assert.equal(prefetchCalls, 1);
 assert.equal(h.requests.at(-1).opts.headers['X-Nakpanel-Target'], 'domain-body');
 assert.equal(h.requests.at(-1).opts.headers['X-Nakpanel-Keep-Shell'], 'true');

 await h.ui.navigate('/sites/7/php', {anchor});
 assert.equal(prefetchCalls, 1, 'same-site click hits targeted prefetch cache');

 h.ui.fetch = async (url, opts) => { h.requests.push({url, opts}); return response('DNS', url); };
 await h.pop('https://panel.test/sites/7?tab=dns', 40);
 assert.equal(h.requests.at(-1).opts.headers['X-Nakpanel-Target'], 'domain-body');
 assert.equal(h.requests.at(-1).opts.headers['X-Nakpanel-Keep-Shell'], 'true');
});
