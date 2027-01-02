// Focused, opt-in UI regressions against TestOperationsBrowserPreview.
const assert=require('node:assert/strict');
const {chromium}=require(process.env.NP_PLAYWRIGHT_MODULE||'playwright');
const base=new URL(process.env.NP_OPERATIONS_PREVIEW_URL);
if(!['localhost','127.0.0.1','[::1]'].includes(base.hostname))throw Error('Loopback preview required');
(async()=>{
 const browser=await chromium.launch({executablePath:process.env.NP_CHROME_BINARY,headless:true}),results=[];
 const issue={id:9,operation_id:0,resource:{kind:'site',id:51},resource_available:true,kind:'tls',condition:'certificate',title:'Certificate needs attention',target:'studio.example',summary:'Review certificate settings.',severity:'critical',state:'open',occurrences:1,observed_at:new Date().toISOString(),settings_url:'/sites/51?tab=ssl',settings_label:'Open SSL/TLS settings'};
 async function run(name,check){if(process.env.NP_OPERATIONS_UX_CASE&&!name.includes(process.env.NP_OPERATIONS_UX_CASE))return;const page=await browser.newPage();page.setDefaultTimeout(2000);const errors=[];page.on('pageerror',e=>errors.push(e.message));try{await check(page);assert.deepEqual(errors,[]);results.push({name,passed:true})}catch(e){results.push({name,passed:false,error:e.message})}finally{await page.close()}}
 async function fixture(page,{poll=false,detail=issue,denied=false,readFailure=false}={}){
  const posts=[];
  // Pause polling for SSR checks; otherwise use the real production row renderer.
  if(!poll)await page.route('**/api/workspace/operations?*',r=>r.abort());
  await page.route('**/api/workspace/operations/issues/9',r=>r.fulfill(denied?{status:404,json:{error:'Not found'}}:{json:detail}));
  await page.route('**/api/workspace/operations/notifications/17/read',r=>{posts.push(r.request().url());return r.fulfill({status:readFailure?503:204})});
  page.on('request',r=>{if(r.method()==='POST'&&!r.url().endsWith('/notifications/17/read'))posts.push('UNEXPECTED '+r.url())});
  return posts;
 }
 try {
  for(const kind of ['issue','task'])await run('direct '+kind+' link survives dialog remount and explains failure',async page=>{
   const task={operation:{id:17,title:'Deploy release',kind:'deploy_php_release',target:'studio.example',state:'failed'},attempts:[]};
   const path=kind==='issue'?'issues/9':'tasks/17';
   await page.route('**/api/workspace/operations/'+path,async route=>{
    await new Promise(resolve=>setTimeout(resolve,120));
    await route.fulfill({json:kind==='issue'?issue:task});
   });
   await page.goto(new URL('/activity?tab='+kind+'s&'+kind+'='+(kind==='issue'?9:17),base).href);
   const dialog=page.locator('#np-operation-detail[open]');
   assert.equal(await dialog.getByText('Waiting to start.',{exact:true}).count(),0);
   await dialog.getByText('More to check',{exact:true}).click();
   await dialog.locator('details[open] p').waitFor();
   await page.keyboard.press('Escape');
   await dialog.waitFor({state:'detached'});
  });
  for(const status of ['', 'unread'])await run('paginated '+(status||'all')+' inbox refreshes after mark all read',async page=>{
   await fetch(new URL('/__reset?mode=many',base),{method:'POST'});
   await page.goto(new URL('/activity?tab=inbox'+(status?'&status='+status:''),base).href);
   await page.getByRole('button',{name:'Show more',exact:true}).click();
   const rows=page.locator('[data-np-notification-density="full"] [data-np-notification-id]');
   await rows.nth(status?46:49).waitFor({state:'attached'});
   assert.equal(await rows.count(),status?47:50);
   await page.getByRole('button',{name:'Mark all read',exact:true}).click();
   await page.locator('[data-np-notification-density="full"] .np-notification-unread').first().waitFor({state:'detached'});
   assert.equal(await rows.count(),status?0:50);
  });
  await run('late pagination cannot append into a new scope',async page=>{
   await fetch(new URL('/__reset?mode=pagination-slow',base),{method:'POST'});
   await page.goto(new URL('/activity?tab=inbox&subscription_id=41',base).href);
   await page.getByRole('button',{name:'Show more',exact:true}).click();
   await page.getByRole('link',{name:'Activity',exact:true}).click();
   await page.getByRole('link',{name:'Notifications',exact:true}).click();
   await page.waitForTimeout(2750);
   assert.equal(await page.locator('main').innerText().then(text=>text.includes('Old scope A')),false);
   assert.equal(await page.locator('[data-np-notification-density="full"] [data-np-notification-id]').count(),25);
  });
  await run('preview detail Escape restores the bell instead of a hidden row',async page=>{
   await fetch(new URL('/__reset?mode=default',base),{method:'POST'});
   await page.goto(new URL('/activity?tab=inbox',base).href);
   await page.getByRole('button',{name:'Notifications, 3 unread',exact:true}).click();
   await page.locator('#np-op-inbox [data-np-notification-open="18"]').click();
   await page.locator('#np-operation-detail').getByRole('button',{name:'Done',exact:true}).waitFor();
   await page.keyboard.press('Escape');
   await page.waitForFunction(()=>document.activeElement.matches('[data-np-op-toggle="inbox"]'),null,{timeout:1500});
   assert.equal(await page.evaluate(()=>document.activeElement.matches('[data-np-op-toggle="inbox"]')),true);
  });
  await run('cancelled inbox navigation preserves draft and reachable focus',async page=>{
   await page.goto(new URL('/service-plans/5',base).href);
   await page.getByRole('textbox',{name:'Plan name',exact:true}).fill('Keep this draft');
   await page.getByRole('button',{name:/Notifications/}).click();
   await page.getByRole('link',{name:'View all notifications',exact:true}).click();
   await page.locator('#np-confirmation-dialog').getByRole('button',{name:'Cancel',exact:true}).click();
   assert.equal(await page.getByRole('textbox',{name:'Plan name',exact:true}).inputValue(),'Keep this draft');
   assert.equal(await page.locator('#np-op-inbox').isVisible(),true);
   assert.equal(await page.evaluate(()=>document.activeElement.textContent.trim()),'View all notifications');
  });
  await run('standalone read error recovers without stale feedback or lost dialog focus',async page=>{
   await fetch(new URL('/__reset?mode=error',base),{method:'POST'});
   await page.goto(new URL('/activity?tab=inbox',base).href);
   await page.locator('[data-np-notification-density="full"] [data-np-notification-open="18"]').click();
   const dialog=page.locator('#np-operation-detail');await dialog.getByRole('button',{name:'Retry',exact:true}).waitFor();
   await fetch(new URL('/__reset?mode=default',base),{method:'POST'});await dialog.getByRole('button',{name:'Retry',exact:true}).click();
   await page.waitForTimeout(150);assert.equal(await dialog.locator('[data-np-op-detail-status]').isVisible(),false);
   assert.equal(await page.evaluate(()=>document.activeElement.hasAttribute('data-np-op-close')),true);
  });
  await run('SSR notification opening marks only its personal receipt read',async page=>{
   const posts=await fixture(page);await page.goto(new URL('/activity?tab=inbox',base).href);
   await page.locator('[data-np-notification-open="17"]').filter({visible:true}).first().click();await page.getByRole('button',{name:'Acknowledge',exact:true}).waitFor();
   await page.waitForTimeout(300);assert.deepEqual(posts,[new URL('/api/workspace/operations/notifications/17/read',base).href]);
  });
  await run('polled notification and quick inbox opening mark read',async page=>{
   const posts=await fixture(page,{poll:true});await page.goto(new URL('/activity?tab=inbox',base).href);
   await page.locator('[data-np-op-quick-inbox] button').first().waitFor({state:'attached'});
   await page.getByRole('button',{name:'Notifications',exact:false}).click();
   await page.locator('#np-op-inbox').locator('[data-np-notification-open="17"]').click();await page.getByRole('button',{name:'Acknowledge',exact:true}).waitFor();await page.waitForTimeout(100);
   assert.deepEqual(posts,[new URL('/api/workspace/operations/notifications/17/read',base).href]);
  });
  await run('task notification opening records read without issue mutations',async page=>{
   const posts=await fixture(page);await page.goto(new URL('/activity?tab=inbox&notification_task=1',base).href);
   await page.locator('[data-np-notification-open="17"]').filter({visible:true}).first().click();await page.getByRole('heading',{name:'Attempts',exact:true}).waitFor();await page.waitForTimeout(100);
   assert.deepEqual(posts,[new URL('/api/workspace/operations/notifications/17/read',base).href]);
  });
  await run('closing before details load does not mark a notification read',async page=>{
   const posts=await fixture(page);let release;const gate=new Promise(r=>release=r);
   await page.route('**/api/workspace/operations/issues/9',async r=>{await gate;await r.fulfill({json:issue}).catch(()=>{})});
   await page.goto(new URL('/activity?tab=inbox',base).href);await page.locator('[data-np-notification-open="17"]').filter({visible:true}).first().click();
   await page.getByRole('button',{name:'Close activity details',exact:true}).click();release();await page.waitForTimeout(150);assert.deepEqual(posts,[]);
  });
  await run('support header keeps search and the subscription selector usable',async page=>{
   await fixture(page)
   await page.goto(new URL('/support/customers/10/activity',base).href)
   const header=page.locator('.np-routed-top')
   const subscriptions=header.getByRole('combobox',{name:'Subscription'})
   await subscriptions.evaluate(select=>{select.options[0].text='Example Customer with a long subscription name'})
   for(const width of [1440,1024,768,390,320]){
    await page.setViewportSize({width,height:900})
    const search=header.getByRole('button',{name:'Search Nakpanel'})
    await search.click()
    const query=page.getByRole('combobox',{name:'Search Nakpanel'})
    await query.fill('studio')
    await query.press('Escape')
    await subscriptions.focus()
    assert.ok(await subscriptions.evaluate(el=>el===document.activeElement))
    const [field,selector]=await Promise.all([search.boundingBox(),subscriptions.boundingBox()])
    assert.ok(field.width>=100 && selector.width>=120, 'Search or subscription too narrow at '+width)
    assert.ok((field.y+field.height<=selector.y || field.x+field.width<=selector.x) && selector.x+selector.width<=width, 'Header collision at '+width)
    assert.ok(await header.evaluate(el=>el.scrollWidth<=el.clientWidth), 'Header overflow at '+width)
   }
  })
  await run('issue settings link preserves customer support context',async page=>{
   await fixture(page);await page.goto(new URL('/support/customers/10/activity',base).href);
   await page.getByRole('button',{name:'Scheduled backup failed',exact:true}).click();await page.getByRole('button',{name:'Acknowledge',exact:true}).waitFor();
   await page.getByText('More to check',{exact:true}).click();
   await page.getByText(/Check public A and AAAA/).waitFor();
   const link=page.getByRole('link',{name:'Open SSL/TLS settings',exact:true});assert.equal(await link.count(),1);assert.equal(await link.getAttribute('href'),'/support/customers/10/sites/51?tab=ssl');
  });
  await run('removed and denied issue details expose no stale settings action or read receipt',async page=>{
   const posts=await fixture(page,{denied:true});await page.goto(new URL('/activity?tab=inbox',base).href);await page.locator('[data-np-notification-open="17"]').filter({visible:true}).first().click();await page.locator('[data-np-op-detail-body]').getByText('This resource is no longer available in your scope.',{exact:true}).waitFor();
   assert.equal(await page.locator('#np-operation-detail a').count(),0);assert.deepEqual(posts,[]);
  });
  await run('removed resource has an explicit unavailable settings state',async page=>{
   await fixture(page,{detail:{...issue,resource_available:false,settings_url:'',settings_label:'',settings_unavailable:'This resource has been removed. Its settings are unavailable.'}});await page.goto(new URL('/activity',base).href);await page.getByRole('button',{name:'Scheduled backup failed',exact:true}).click();await page.getByRole('button',{name:'Acknowledge',exact:true}).waitFor();
   assert.equal(await page.locator('#np-operation-detail a').count(),0);assert.equal(await page.getByText('This resource has been removed. Its settings are unavailable.',{exact:true}).count(),1);
  });
  await run('failed read receipt keeps issue open and reports that read was not saved',async page=>{
   const posts=await fixture(page,{readFailure:true});await page.goto(new URL('/activity?tab=inbox',base).href);await page.locator('[data-np-notification-open="17"]').filter({visible:true}).first().click();await page.getByRole('button',{name:'Acknowledge',exact:true}).waitFor();
   await page.waitForTimeout(200);assert.equal(posts.length,1);assert.match(await page.locator('[data-np-op-detail-status]').textContent(),/could not mark.*read/i);
  });
  console.log(JSON.stringify(results,null,2));if(results.some(r=>!r.passed))process.exitCode=1;
 } finally {await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1});
