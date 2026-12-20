// Run against the role-scoped TestDomainWorkspaceBrowserPreview.
const {chromium} = require('playwright');
const assert = require('node:assert/strict');
const origin = new URL(process.env.NP_DOMAIN_PREVIEW_URL);
assert.equal(origin.hostname,'127.0.0.1');
(async()=>{
 const browser = await chromium.launch({executablePath:process.env.NP_CHROME_BINARY,headless:true});
 try {
  for (const width of [320,390,1024,1440]) for (const theme of ['light','dark']) {
   const page = await browser.newPage({viewport:{width,height:860},colorScheme:theme});
   page.setDefaultTimeout(5500);
   const errors=[];
   page.on('pageerror',e=>errors.push(e.message));
   const posts=[],reviews=[];
   await page.route('**/*',async route=>{
    const req=route.request();
    if(req.method()!=='POST') return route.continue();
    if(req.headers()['content-type']?.startsWith('multipart/') && /name="action"\s+review/.test(req.postDataBuffer().toString())){
     reviews.push(req.postDataBuffer().toString());
     return route.fulfill({json:{review:'ZIP checked. 2 direct dependencies declared.'}});
    }
    posts.push([new URL(req.url()).pathname,req.headers()['content-type']?.startsWith('multipart/') ? req.postDataBuffer().toString() : Object.fromEntries(new URLSearchParams(req.postData()))]);
    await route.fulfill({status:303,headers:{Location:'/sites/7/applications?native=yes&role=admin&published='+posts.length},body:''});
   });
   // Expanding an editor can update the URL fragment. Only the paired POST
   // and its uniquely marked redirect establish a completed publication.
   async function acceptPublication(sequence) {
    const [response]=await Promise.all([
     page.waitForResponse(res=>res.request().method()==='POST' && new URL(res.url()).pathname==='/sites/7/native-app'),
     page.waitForURL(url=>url.searchParams.get('published')===String(sequence),{waitUntil:'domcontentloaded'}),
     page.locator('[data-np-confirmation-accept]').click(),
    ]);
    assert.equal(response.status(),303);
   }
   await page.addInitScript(t=>localStorage.setItem('np-theme',t),theme);
   const visit=role=>page.goto(new URL('/sites/7/applications?native=yes&role='+role,origin).href);
   for(const role of ['client','reseller','support']){
    await visit(role);
    assert.equal(await page.locator('.np-native-source, .np-native-package').count(),0);
   }
   await page.goto(new URL('/sites/7/applications?native=yes&limited=yes&role=admin',origin).href);
   const limits=page.locator('.np-native-limits');
   await limits.waitFor();
   assert.equal(await limits.locator('li').count(),1);
   assert.match(await limits.innerText(),/32 MB/);
   assert.equal(await limits.locator('a[href="/service-plans/5"]').count(),1);
   assert.equal(await limits.locator('a[href="/subscriptions/20?tab=resources"]').count(),1);
   assert.equal(await page.locator('.np-native-source, .np-native-package, #native-app input[value="rollback"], #native-app input[value="start"]').count(),0);
   assert.equal(await page.locator('#native-app input[value="remove"]').count(),1);
   assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
   await visit('admin');
   const form=page.locator('.np-native-source');
   await page.getByText('Deploy a single-file application',{exact:true}).press('Enter');
   const insert=form.getByRole('button',{name:'Insert example'});
   const source=form.getByLabel('Source code');
   await insert.press('Enter');
   assert.match(await source.inputValue(),/node:http/);
   assert.ok(await insert.isDisabled());
   await source.fill('');
   await form.locator('select').selectOption('python');
   await insert.click();
   assert.match(await source.inputValue(),/import socket/);
   assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
   assert.equal(await page.evaluate(()=>document.documentElement.dataset.npTheme),theme);
   await source.fill('ü'.repeat(33000));
   assert.ok(!await source.evaluate(e=>e.validity.valid));
   await source.fill('print(1)');
   assert.ok(await source.evaluate(e=>e.validity.valid));
   await form.getByRole('button',{name:'Deploy application'}).click();
   await page.locator('[data-np-confirmation-accept]').waitFor();
   await page.keyboard.press('Escape');
   assert.equal(await source.inputValue(),'print(1)');
   assert.equal(posts.length,0);
   await form.getByRole('button',{name:'Deploy application'}).click();
   await acceptPublication(1);
   assert.equal(posts.length,1);
   const [path,body]=posts[0];
   assert.equal(path,'/sites/7/native-app');
   assert.equal(body.action,'deploy');
   assert.equal(body.runtime,'python');
   assert.equal(body.source,'print(1)');
   await visit('admin');
   await page.getByText('Deploy from a ZIP archive',{exact:true}).press('Enter');
   const pkg=page.locator('.np-native-package');
   const upload=pkg.getByLabel('Application ZIP');
   await upload.setInputFiles({name:'large.zip',mimeType:'application/zip',buffer:Buffer.alloc(524289)});
   assert.equal(await upload.evaluate(e=>e.validity.valid),false);
   assert.match(await pkg.locator('#native-zip-error').innerText(),/512 KiB/);
   await upload.setInputFiles({name:'demo.zip',mimeType:'application/zip',buffer:Buffer.from('placeholder')});
   assert.ok(await upload.evaluate(e=>e.validity.valid));
   const deps=pkg.getByLabel('Dependency ZIP (optional)');
   await deps.setInputFiles({name:'deps.zip',mimeType:'application/zip',buffer:Buffer.alloc(524288)});
   assert.equal(await upload.evaluate(e=>e.validity.valid),false);
   await deps.setInputFiles({name:'deps.zip',mimeType:'application/zip',buffer:Buffer.from('dependencies')});
   assert.ok(await upload.evaluate(e=>e.validity.valid));
   await pkg.getByRole('button',{name:'Check ZIP and dependencies'}).press('Enter');
   await pkg.getByText('ZIP checked. 2 direct dependencies declared.',{exact:true}).waitFor();
   assert.equal(reviews.length,1);
   assert.match(reviews[0],/name="dependencies"; filename="deps.zip"/);
   assert.match(reviews[0],/name="archive"; filename="demo.zip"/);
   assert.equal(posts.length,1);
   await pkg.locator('select').selectOption('python');
   assert.match(await pkg.locator('[data-np-dependency-report]').innerText(),/Check this selection/);
   await pkg.locator('select').selectOption('node');
   assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
   await pkg.getByRole('button',{name:'Deploy ZIP'}).click();
   await acceptPublication(2);
   assert.equal(posts.length,2);
   assert.equal(posts[1][0],path);
   assert.match(posts[1][1],/name="dependencies"; filename="deps.zip"/);
   assert.match(posts[1][1],/name="archive"; filename="demo.zip"/);
   assert.match(posts[1][1],/name="runtime"\s+node/);
   assert.doesNotMatch(posts[1][1],/name="source"/);
   assert.deepEqual(errors,[]);
   console.log('Native editor passed',theme,width);
   await page.close();
  }
 } finally { await browser.close() }
})().catch(e=>{console.error(e);process.exitCode=1;});
