const installLifecycle = require('./lifecycle_harness.cjs');
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const {source, code} = require('./script_source.cjs');

function harness(responses, options = {}) {
  const nodes = {};
  const node = selector => nodes[selector] ||= {dataset:{},hidden:false,textContent:'',setAttribute(){},focus(){}};
  let closed = false, now = 0, sequence = 0;
  const timers = new Map(), requests = [], navigations = [];
  const dialog = {closest:()=>null,open:true,addEventListener(name,fn){if(name === 'close') this.close = fn;},removeEventListener(name,fn){if(this.close===fn)this.close=null;},querySelector:node,querySelectorAll:()=>[panel]};
  const panel = {dataset:{},isConnected:true,closest:()=>options.page ? null : dialog,querySelector:node,setAttribute(){},hasAttribute:name=>name==="data-np-setup-page" && options.page};
  const context = vm.createContext({URL,AbortController,Date:{now:()=>now},document:{hidden:false,querySelector:()=>options.dirty ? {} : null},window:{location:{href:'https://panel.test/sites/1',origin:'https://panel.test',assign:url=>navigations.push(url)},setTimeout:(fn,delay)=>{timers.set(++sequence,{fn,delay});return sequence;},clearTimeout:id=>timers.delete(id),fetch:async (url,init)=>{requests.push({url,init});const response=responses.shift();if(response instanceof Error) throw response;return {ok:true,status:200,redirected:false,json:async()=>response,...response};}}});
  installLifecycle(context);
  context.window.NakpanelUI={lifecycle:context.testLifecycle};
  if(options.instantNav!==false)context.window.NakpanelUI.navigate=url=>navigations.push(url);
  vm.runInContext('var siteSetupRuns = new WeakMap();\n' + code('renderSiteSetupProgress', 'trackSiteSetup', 'initSiteSetupProgress'),context);
  const data={site_id:7,status_url:'/sites/7/setup/status',redirect:'/sites/7?tab=overview',setup_url:'/sites/7/setup'};
  const begin=()=>context.trackSiteSetup(panel,data);
  async function tick(){const entry=[...timers].find(([,timer])=>timer.delay<10000);assert(entry,'status timer scheduled');timers.delete(entry[0]);await entry[1].fn();}
  return {unmount:()=>context.testLifecycle.unmount(panel),init:()=>context.initSiteSetupProgress(dialog),begin,tick,panel,requests,navigations,nodes,timers,dialog,data,setTime:value=>{now=value;},close:()=>{closed=true;dialog.open=false;dialog.close?.();},get closed(){return closed;}};
}

test('setup rechecks and SSL retries preserve the next tool in support view', () => {
  const h = harness([]);
  const base = '/support/customers/88/sites/7/setup';
  h.data.status_url = base + '/status?next=git';
  h.begin();
  assert.equal(h.nodes['[data-np-setup-check]'].href, base + '?next=git');
  assert.equal(h.nodes['[data-np-setup-retry]'].action, base + '/retry-ssl?next=git');
});

test('queued setup waits and redirects only to the ready child',async()=>{
  const h=harness([{ok:true,site_id:7,state:'pending',message:'Applying DNS',steps:[]},{ok:true,site_id:7,state:'ready',message:'Created',steps:[],redirect:'/sites/7?tab=overview'}]);
  h.begin();assert.equal(h.navigations.length,0);await h.tick();assert.equal(h.navigations.length,0);await h.tick();assert.equal(new URL(h.navigations[0]).pathname,'/sites/7');assert(h.requests.every(r=>r.init.method==='GET'));
});
test('starting recovery immediately hides the previous retry action',()=>{
 const h=harness([]);h.nodes['[data-np-setup-retry]']={hidden:false};h.begin();assert.equal(h.nodes['[data-np-setup-retry]'].hidden,true);
});
for(const state of ['failed','attention']) test(`${state} setup stops without redirect or resubmission`,async()=>{
  const h=harness([{ok:true,site_id:7,state,message:'Review this step',steps:[]}]);h.begin();await h.tick();assert.equal(h.panel.dataset.npSetupState,state);assert.equal(h.navigations.length,0);assert.equal(h.requests.length,1);assert.equal(h.timers.size,0);
});
test('temporary status failure retries GET without replaying creation',async()=>{
  const h=harness([new Error('offline'),{ok:true,site_id:7,state:'ready',steps:[],redirect:'/sites/7?tab=overview'}]);h.begin();await h.tick();assert.equal(h.navigations.length,0);await h.tick();assert.equal(h.navigations.length,1);assert(h.requests.every(r=>r.init.method==='GET'));
});
test('five minute timeout stops polling and keeps background completion available',async()=>{
  const h=harness([]);h.begin();h.setTime(300001);await h.tick();assert.equal(h.requests.length,0);assert.equal(h.navigations.length,0);assert.match(h.nodes['[data-np-setup-message]'].textContent,/background/i);assert.equal(h.timers.size,0);
});
test('closing the dialog cancels automatic navigation',async()=>{
  const h=harness([]);h.begin();const pending=[...h.timers.values()][0].fn;h.close();assert.equal(h.timers.size,0);await pending();assert.equal(h.requests.length,0);assert.equal(h.navigations.length,0);
});
test('superseded setup timers cannot fetch or navigate',async()=>{
  const h=harness([]);h.begin();h.panel.isConnected=false;await h.tick();assert.equal(h.requests.length,0);
});
test('ready setup does not discard unsaved settings',async()=>{
  const h=harness([{ok:true,site_id:7,state:'ready',steps:[],redirect:'/sites/7?tab=overview'}],{dirty:true});h.begin();await h.tick();assert.equal(h.navigations.length,0);assert.equal(h.panel.dataset.npSetupState,'ready');
});
test('website SSL tracker waits through HTTPS activation',async()=>{
 const h=harness([{ok:true,site_id:7,kind:'website',state:'pending',steps:[{code:'tls',state:'active'},{code:'https',state:'pending'}]},{ok:true,site_id:7,kind:'website',state:'ready',steps:[{code:'https',state:'active'}],redirect:'/sites/7?notice=website-secured'}]);h.data.kind='website';h.begin();await h.tick();assert.equal(h.navigations.length,0);assert.equal(h.nodes['[data-np-setup-step="https"]'].textContent,'Waiting');assert.match(h.nodes['[data-np-setup-title]'].textContent,/website/i);await h.tick();assert.equal(h.navigations.length,1);
});
test('generated WordPress credentials prevent automatic navigation until acknowledged',async()=>{
 const h=harness([{ok:true,site_id:7,state:'ready',steps:[],redirect:'/sites/7'}]);h.panel.dataset.npSetupHold='true';h.begin();await h.tick();assert.equal(h.navigations.length,0);assert.equal(h.panel.dataset.npSetupState,'ready');
});
for(const status of [401,403,404]) test(`access change ${status} stops polling`,async()=>{
  const h=harness([{ok:false,status}]);h.begin();await h.tick();assert.equal(h.navigations.length,0);assert.equal(h.timers.size,0);
});
test('cross-origin status URL is rejected',()=>{
  const h=harness([]);h.data.status_url='https://elsewhere.test/sites/7/setup/status';h.begin();assert.equal(h.requests.length,0);assert.equal(h.timers.size,0);
});
test('wrong site result cannot redirect',async()=>{
  const h=harness([{ok:true,site_id:9,state:'ready',steps:[],redirect:'/sites/9?tab=overview'}]);h.begin();await h.tick();assert.equal(h.navigations.length,0);assert.equal(h.timers.size,0);
});

function submissionHarness(payload, status=202) {
  let posts=0;const navigations=[],tracks=[];
  const submit={disabled:false},gate={textContent:'',classList:{add(){}}},panel={hidden:true,querySelector:()=>({focus(){}})};
  const dialog={closest:()=>null,querySelector:selector=>selector==='[data-np-setup-tracker]'?panel:{textContent:''}};
  const form={dataset:{},hidden:false,action:'/sites/1/subdomains',matches:()=>true,closest:()=>dialog,querySelector:selector=>selector==='[data-np-create-submit]'?submit:gate};
  const context=vm.createContext({FormData:class extends Array{constructor(){super();this.push(['label','blog']);}},URLSearchParams,document:{querySelector:()=>null},setFormBusy(){},trackSiteSetup:(...args)=>tracks.push(args),window:{location:{assign:url=>navigations.push(url)},NakpanelUI:{fetch:async()=>{posts++;if(payload instanceof Error)throw payload;return {ok:status<400,status,text:async()=>typeof payload==='string'?payload:JSON.stringify(payload)};}}}});
  installLifecycle(context);
  vm.runInContext(code('refusal','showFieldRefusal','submitSubdomain'),context);
  return {submit:()=>context.submitSubdomain(form),form,posts:()=>posts,navigations,tracks,gate};
}
test('accepted creation stays in its dialog and cannot POST twice',async()=>{
  const h=submissionHarness({ok:true,site_id:7,status_url:'/sites/7/setup/status',redirect:'/sites/7'});
  await h.submit();await h.submit();assert.equal(h.posts(),1);assert.equal(h.tracks.length,1);assert.equal(h.navigations.length,0);assert.equal(h.form.hidden,true);
});
test('accepted creation without a status URL cannot silently redirect or submit again',async()=>{
  const h=submissionHarness({ok:true,site_id:7,redirect:'/sites/7'});
  await h.submit();await h.submit();assert.equal(h.posts(),1);assert.equal(h.navigations.length,0);assert.match(h.gate.textContent,/check Websites/i);
});
for(const response of [new Error('connection lost'),'<html>Unexpected response</html>']) test('uncertain creation result cannot replay POST',async()=>{
  const h=submissionHarness(response);await h.submit();await h.submit();assert.equal(h.posts(),1);assert.equal(h.navigations.length,0);assert.match(h.gate.textContent,/check Websites/i);
});
test('confirmed validation rejection preserves the ability to correct and submit',async()=>{
  const h=submissionHarness({ok:false,error:'Invalid label'},400);await h.submit();await h.submit();assert.equal(h.posts(),2);assert.match(h.gate.textContent,/Invalid label/);
});
test('shared fetch HTTP validation errors allow correction while keeping network uncertainty locked',async()=>{
  const error=new Error('Invalid label');error.status=400;error.payload={error:'Invalid label'};
  const h=submissionHarness(error);await h.submit();await h.submit();assert.equal(h.posts(),2);assert.match(h.gate.textContent,/Invalid label/);
});
test('editing an uncertain request cannot erase its warning or re-enable Create',()=>{
  const form={dataset:{npSubmitting:'true'},querySelector(){throw new Error('must preserve the in-flight request state');}};
  const context=vm.createContext({each:(_selector,_scope,fn)=>fn(form),document:{}});
  installLifecycle(context);
  vm.runInContext(code('updateSubdomainGate'),context);context.updateSubdomainGate();
});

function websiteSubmissionHarness(response, sharedClient=false) {
 const submit={disabled:false,focus(){}},gate={textContent:'',setAttribute(){},removeAttribute(){}};
 const form={dataset:{},action:'/websites',querySelector:selector=>selector==='[data-np-v2-create-submit]'?submit:gate};
 let posts=0;
 const transport=async()=>{posts++;if(response instanceof Error)throw response;return response;};
 const request=sharedClient?require('./static/interaction.js').createClient({baseURL:'https://panel.test',csrf:()=> 'token',fetch:transport}).fetch:transport;
 const context=vm.createContext({URL,window:{location:{origin:'https://panel.test'}},FormData:class{},csrfToken:()=> 'token',updateV2CreateGate:f=>{if(f.dataset.npSubmitting!=='true')submit.disabled=false;},fetch:request});
 installLifecycle(context);
  vm.runInContext(code('refusal','showFieldRefusal','submitWebsiteV2'),context);
 return {submit:()=>context.submitWebsiteV2(form),form,gate,button:submit,posts:()=>posts};
}
test('website login redirects preserve input and offer sign-in recovery',async()=>{
 const h=websiteSubmissionHarness({status:200,ok:true,redirected:true,url:'https://panel.test/login',json:async()=>{throw new SyntaxError('HTML');}});
 // Match the real page origin without borrowing a browser session.
 h.form.action='https://panel.test/websites';
 await h.submit();assert.equal(h.form.dataset.npSubmitting,'false');assert.equal(h.button.disabled,false);assert.match(h.gate.textContent,/sign in/i);assert.equal(h.posts(),1);
});
test('website 401 HTML responses have sign-in recovery instead of a parse error',async()=>{
 const h=websiteSubmissionHarness({status:401,ok:false,redirected:false,json:async()=>{throw new SyntaxError('HTML');}});
 await h.submit();assert.equal(h.form.dataset.npSubmitting,'false');assert.match(h.gate.textContent,/sign in/i);
});
test('website network uncertainty keeps creation locked without replay',async()=>{
 const h=websiteSubmissionHarness(new Error('offline'));await h.submit();await h.submit();assert.equal(h.posts(),1);assert.equal(h.button.disabled,true);assert.match(h.gate.textContent,/Check Websites/);
});
test('website outside login redirect remains uncertain and cannot replay',async()=>{
 const h=websiteSubmissionHarness({status:200,ok:true,redirected:true,url:'https://outside.test/login',json:async()=>{throw new SyntaxError('HTML');}});
 await h.submit();await h.submit();assert.equal(h.posts(),1);assert.equal(h.form.dataset.npSubmitting,'true');assert.match(h.gate.textContent,/Check Websites/);
});
test('website shared-client session rejection offers sign-in and preserves input',async()=>{
 const response=new Response('<html>login</html>');Object.defineProperties(response,{redirected:{value:true},url:{value:'https://panel.test/login'}});
 const h=websiteSubmissionHarness(response,true);await h.submit();assert.equal(h.form.dataset.npSubmitting,'false');assert.equal(h.button.disabled,false);assert.match(h.gate.textContent,/sign in/i);assert.equal(h.posts(),1);
});
test('website shared-client validation errors remain correctable',async()=>{
 const h=websiteSubmissionHarness(new Response('{"ok":false,"error":"Invalid domain"}',{status:400,headers:{'Content-Type':'application/json'}}),true);
 await h.submit();assert.equal(h.form.dataset.npSubmitting,'false');assert.match(h.gate.textContent,/Invalid domain/);
});
test('website shared-client server failures cannot replay creation',async()=>{
 const h=websiteSubmissionHarness(new Response('{"ok":false,"error":"Server unavailable"}',{status:503,headers:{'Content-Type':'application/json'}}),true);
 await h.submit();await h.submit();assert.equal(h.posts(),1);assert.equal(h.form.dataset.npSubmitting,'true');assert.match(h.gate.textContent,/Check Websites/);
});

test('page setup polling cancels its timer on unmount',()=>{
 const h=harness([],{page:true});h.begin();assert.equal(h.timers.size,1);
 h.unmount();assert.equal(h.timers.size,0);assert.equal(h.requests.length,0);
});
for(const instantNav of [true,false])test('pending setup resumes on reopen with instant navigation '+(instantNav?'on':'off'),async()=>{
 const h=harness([{ok:true,site_id:7,state:'pending',steps:[]},{ok:true,site_id:7,state:'ready',steps:[],redirect:'/sites/7'}],{instantNav});
 h.dialog.open=false;h.init(); // Initial mount finds a dormant tracker before creation.
 h.dialog.open=true;h.begin();await h.tick();assert.equal(h.requests.length,1);
 h.close();assert.equal(h.timers.size,0);assert.equal(h.requests.length,1);
 h.dialog.open=true;h.init();h.init(); // Repeated mounts must only start one run.
 await h.tick();assert.equal(h.requests.length,2);assert.equal(h.navigations.length,1);assert.equal(h.panel.dataset.npSetupState,'ready');
});

test('changing subscription resets an unavailable PHP version and gates DNS, mail and aliases', () => {
  const context = vm.createContext({updateCreationSSLChoice() {}});
  vm.runInContext(code('updateV2CreateGate', 'updateHostingLinks'), context);
  const selected = {value: '12', dataset: {phpVersions: '8.5', defaultVersion: '8.5', allowDns: 'false', allowMail: 'false', aliasFull: 'true'}};
  const php = {value: '8.4', options: [{value: ''}, {value: '8.4'}, {value: '8.5'}]};
  const gate = {}, submit = {}, kind = {value: 'php'};
  const fields = {'[data-np-v2-subscription]': selected, '[name="website_type"]': kind, '[data-np-creation-php]': php,
    '[data-np-v2-create-submit]': submit, '[data-np-v2-create-gate]': gate};
  const form = {dataset: {}, querySelector: key => fields[key]};
  context.updateV2CreateGate(form);
  assert.equal(php.value, '');
  assert.equal(php.options[1].disabled, true);
  assert.equal(php.options[2].hidden, false);
  assert.equal(submit.disabled, false);
  php.dataset = {npMigrationPhp: '8.4'};
  context.updateV2CreateGate(form);
  assert.equal(submit.disabled, true);
  assert.match(gate.textContent, /PHP 8\.4 is unavailable/);
  selected.dataset.phpVersions = '8.4,8.5';
  context.updateV2CreateGate(form);
  assert.equal(php.value, '8.4');
  assert.equal(submit.disabled, false);
  php.value = '8.5';
  context.updateV2CreateGate(form);
  assert.equal(php.value, '8.5');
  for (const [type, message] of [['dns', /DNS/], ['mail', /Mailboxes/], ['alias', /alias slots/]]) {
    kind.value = type;
    if (type === 'alias') fields['[data-np-alias-target]'] = {options: [{value: 'demo.test', dataset: {subscription: '12'}}]};
    context.updateV2CreateGate(form);
    assert.equal(submit.disabled, true);
    assert.match(gate.textContent, message);
  }
});

test('remote backups isolate credentials, omit inactive fields and preserve mail choice', () => {
  const payload = vm.runInNewContext(code('remoteBackupPayload') + '\nremoteBackupPayload');
  const fields = {name:'offsite',host:'storage.test',port:'22',username:'operator',host_key:'SHA256:abc',password:'ssh',access_key:'access',secret_key:'secret',bucket:'daily',retention_days:'0',retention_count:'3'};
  const ssh = payload({...fields,kind:'sftp'});
  assert.equal(ssh.settings.port,22);
  assert.equal(ssh.credential.password,'ssh');
  assert.equal(ssh.retention_days,0);
  assert.equal(ssh.include_mail_data,false);
  assert.doesNotMatch(JSON.stringify(ssh), /secret|daily|access/);
  const s3 = payload({...fields,kind:'s3',include_mail_data:'on'});
  assert.equal(s3.include_mail_data,true);
  assert.equal(s3.credential.secret_key,'secret');
  assert.doesNotMatch(JSON.stringify(s3.settings), /secret|access|ssh|operator/);
  assert.doesNotMatch(JSON.stringify(s3.credential), /password/);
});

test('setup shortcuts follow plan, application and PHP changes without stale links', () => {
  const context = vm.createContext({updateCreationSSLChoice() {}});
  vm.runInContext(code('updateV2CreateGate', 'updateHostingLinks'), context);
  const links = {};
  const selected = {dataset: {planId:'17', defaultVersion:'8.4', phpVersions:'8.4,8.5', websiteBlocks:'{"python":"Disabled by plan"}'}};
  const kind = {}, submit = {}, gate = {};
  const fields = {
    '[data-np-v2-subscription]':selected, '[name="website_type"]':kind,
    '[data-np-v2-create-submit]':submit, '[data-np-v2-create-gate]':gate,
    '[data-np-setup-links]':{querySelector(key) {return links[key] ||= {removeAttribute(name){delete this[name]}}}}
  };
  const form = {dataset:{},querySelector:key=>fields[key]};
  for (const [value, component, section] of [
    ['node','#nodejs'], ['python','#python'], ['wordpress','#wp-cli','wordpress'],
    ['laravel','#composer'], ['git','#runtime-8.4'], ['static',''], ['dns','','security'], ['mail','','access']
  ]) {
    kind.value = value;
    context.updateV2CreateGate(form);
    assert.equal(links['[data-np-setup-components]'].href,'/tools-settings/components'+component);
    assert.equal(links['[data-np-setup-plan]'].href,'/service-plans/17?tab=services#plan-'+(section || 'applications'));
    assert.equal(links['[data-np-setup-limits]'].href,'/service-plans/17?tab=resources');
    assert.equal(submit.disabled, value==='python');
  }
  kind.value='php';
  selected.dataset.planId='9';
  fields['[data-np-creation-php]']={value:'8.5',options:[{value:''}]};
  context.updateV2CreateGate(form);
  assert.match(links['[data-np-setup-components]'].href, /#runtime-8\.5$/);
  assert.match(links['[data-np-setup-plan]'].href, /plans\/9\?/);
  selected.dataset.planId='0';
  selected.dataset.phpVersions='';
  kind.value='wordpress';
  context.updateV2CreateGate(form);
  assert.ok(submit.disabled);
  assert.match(gate.textContent,/PHP-FPM/);
  for (const key of ['[data-np-setup-plan]', '[data-np-setup-limits]']) {
    assert.ok(links[key].hidden);
    assert.equal(links[key].href, undefined);
  }
});

test('a mistyped domain is refused beside its field, before the review', () => {
  let refused, reviewed = 0, cleared = 0;
  const context = vm.createContext({
    ui: {forms: {clearErrors: () => { cleared++; }}},
    selectedOption:el=>el, normalizeOnboardingDomain:d=>d.replace(/[/].*$/, ''),
    refusal:data=>data, showFieldRefusal:(form, failure)=>{refused=failure},
    askConfirmation:async()=>{reviewed++;return false}
  });
  vm.runInContext(source.slice(source.indexOf('  function hostingLabel('),source.indexOf('  async function submitOnboardingForm(')), context);
  const review = (value, extra = {}) => {
    refused = null;
    context.reviewHosting({dataset:{},querySelector:()=>({}),elements:{subscription_id:{dataset:{owner:'Team'}},website_type:{value:'static'},domain:{value},...extra}},assert.fail);
  };
  for (const value of ['invalid/domain', 'example', 'exa mple.com', 'example.', '']) { review(value); assert.equal(refused.field, 'domain', value); }
  assert.equal(reviewed, 0);
  for (const value of ['example.com', 'shop.example.co.uk', 'müller.example']) { review(value); assert.equal(refused, null, value); }
  assert.equal(reviewed, 3);
  assert.equal(cleared, 8, 'a fresh review clears earlier field errors');
});

test('review only describes active hosting fields and never echoes a password', async () => {
  let copy;
  const context = vm.createContext({
    ui: {forms: {clearErrors() {}}},
    selectedOption:el=>el, normalizeOnboardingDomain:d=>d,
    askConfirmation:async value=>{copy=value;return false}
  });
  vm.runInContext(source.slice(source.indexOf('  function hostingLabel('),source.indexOf('  async function submitOnboardingForm(')), context);
  const fields = {subscription_id:{dataset:{owner:'Team',defaultVersion:'8.4'}},website_type:{value:'php'},
    domain:{value:'site.test'},php_version:{value:'8.5'},source:{textContent:'Git repository'},
    admin_password:{value:'test-only'},admin_email:{value:'owner@site.test'},spa:{checked:true}};
  for(const kind of ['php','wordpress','static','python']){
    fields.website_type.value=kind;
    fields.php_version.disabled=kind!=='php';
    context.reviewHosting({dataset:{},elements:fields,querySelector:()=>({})},assert.fail);
    await Promise.resolve();
    assert.equal(copy.includes('PHP 8.5'),kind==='php');
    assert.equal(copy.includes('Git repository'),kind==='php');
    assert.equal(copy.includes('PHP 8.4'),kind==='wordpress');
    assert.equal(copy.includes('owner@site.test'),kind==='wordpress');
    assert.equal(copy.includes('index.html'),kind==='static');
    assert.doesNotMatch(copy,/test-only/);
  }
});

test('pending setup keeps the requested tool and never claims failed hosting was created', async () => {
  const h = harness([{ok:true, site_id:7, state:'failed', message:'Hosting setup failed.'}], {page:true});
  h.nodes['[data-np-setup-view]'] = {href:'/sites/7?tab=overview&guide=git'};
  h.begin();
  assert.equal(h.nodes['[data-np-setup-view]'].href, '/sites/7?tab=overview&guide=git');
  await h.tick();
  assert.equal(h.nodes['[data-np-setup-title]'].textContent, 'Setup needs attention');
  assert.deepEqual(h.navigations, []);
});
