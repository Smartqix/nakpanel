// Run only against TestDomainWorkspaceBrowserPreview and TestOperationsBrowserPreview.
const assert = require('node:assert/strict');
const {chromium} = require('playwright');
const domains = new URL(process.env.NP_DOMAIN_PREVIEW_URL);
const operations = new URL(process.env.NP_OPERATIONS_PREVIEW_URL);
for (const base of [domains,operations]) assert.equal(base.hostname,'127.0.0.1');

(async () => {
  const browser = await chromium.launch({executablePath:process.env.NP_CHROME_BINARY,headless:true});
  try {
    for (const width of [390,1440]) for (const theme of ['dark','light']) {
      const page = await browser.newPage({viewport:{width,height:900},colorScheme:theme});
      page.setDefaultTimeout(5000);
      const errors=[];
      page.on('pageerror',e=>errors.push(e.message));
      page.on('request',request=>{
        if(![domains.origin,operations.origin].includes(new URL(request.url()).origin))errors.push('Unexpected external request');
        if(request.method()!=='GET')errors.push('Unexpected mutation');
      });
      await page.addInitScript(theme=>{
        localStorage.setItem('np-theme',theme);
        const calls=window.calls={checks:0,created:0,destroyed:0,prompts:[],mode:'available'};
        Object.defineProperty(window,'LanguageModel',{configurable:true,value:{
          availability:async()=>{calls.checks++;return calls.mode==='downloadable'?'downloadable':'available'},
          create:async()=>{
            calls.created++;
            return {
              prompt:async(text,{signal})=>{
                calls.prompts.push(text);
                if(calls.mode==='pending')return new Promise(resolve=>signal.addEventListener('abort',()=>resolve('late result')));
                if(calls.mode==='offline')throw new Error('private failure');
                return 'Sample explanation <img src=x onerror=alert(1)>.';
              },
              destroy:()=>{calls.destroyed++}
            };
          }
        }});
      },theme);
      await page.route('**/sites/9/logs/data?*',route=>route.fulfill({json:{
        lines:['PHP Fatal error: secret=fictional', 'permission denied key=sample'],truncated:false
      }}));
      await page.goto(new URL('/sites/9/logs',domains).href);
      const box=page.locator('.np-local-help');
      const choice=box.getByRole('checkbox');
      const ask=box.getByRole('button',{name:'Explain with AI'});
      const status=box.getByRole('status');
      const mode=value=>page.evaluate(value=>window.calls.mode=value,value);
      const calls=()=>page.evaluate(()=>window.calls);
      const checkLayout=async()=>{
        assert.equal(await page.evaluate(()=>document.documentElement.dataset.npTheme),theme);
        assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
        assert.ok(await box.evaluate(node=>node.scrollWidth<=node.clientWidth+1));
      };
      await page.getByText('Explain log errors').press('Enter');
      assert.ok(await ask.isDisabled());
      assert.equal((await calls()).checks,0);
      await choice.check();
      assert.equal((await calls()).checks,0);
      await box.getByRole('combobox').selectOption({index:1});
      await ask.click();
      await status.getByText(/Sample explanation/).waitFor();
      assert.equal(await box.locator('img').count(),0);
      const prompt=(await calls()).prompts[0];
      assert.ok(prompt.endsWith('Access was denied'));
      assert.doesNotMatch(prompt,/fictional|sample|example|secret=|PHP Fatal|permission denied|Line 2/i);
      await checkLayout();
      await mode('downloadable');
      await ask.click();
      await status.getByText(/will not download/).waitFor();
      assert.equal((await calls()).created,1);
      await mode('offline');
      await ask.click();
      await status.getByText(/could not explain/).waitFor();
      await mode('pending');
      await ask.click();
      await box.getByRole('button',{name:'Cancel'}).click();
      await status.getByText(/Cancelled/).waitFor();
      assert.equal((await calls()).destroyed,3);
      await ask.click();
      await page.locator('[data-np-site-log-filter] button').click();
      await page.getByText('Explain log errors').click();
      assert.equal((await calls()).destroyed,4);
      assert.ok(await ask.isDisabled());
      assert.doesNotMatch(await box.innerText(),/late result|private failure/);
      await page.evaluate(()=>delete window.LanguageModel);
      await choice.check();
      await ask.click();
      await status.getByText(/does not support/).waitFor();
      for (const query of ['issue=9','task=41']) {
        await page.goto(new URL('/activity?'+query,operations).href);
        await page.getByText('Explain failure',{exact:true}).click();
        assert.ok(await ask.isDisabled());
        await choice.check();
        await ask.click();
        await status.getByText(/Sample explanation/).waitFor();
        assert.doesNotMatch((await calls()).prompts[0],/studio.example|backup failed|Existing archives/);
        await checkLayout();
        await mode('pending');
        await ask.click();
        await page.keyboard.press('Escape');
        await page.waitForFunction(()=>window.calls.destroyed===2);
      }
      assert.deepEqual(errors,[]);
      console.log('Passed log, issue and task explanations',width,theme);
      await page.close();
    }
  } finally {await browser.close()}
})().catch(err=>{console.error(err);process.exitCode=1});
