// Run against TestDomainWorkspaceBrowserPreview only.
const assert = require('node:assert/strict');
const {chromium} = require('playwright');
const base = new URL(process.env.NP_DOMAIN_PREVIEW_URL);
assert.equal(base.hostname, '127.0.0.1');

(async () => {
 const browser = await chromium.launch({executablePath:process.env.NP_CHROME_BINARY, headless:true});
 try {
  for (const width of [390,1440]) for (const theme of ['dark','light']) {
   const page = await browser.newPage({viewport:{width,height:900},colorScheme:theme});
   page.setDefaultTimeout(5000);
   const errors=[];
   page.on('pageerror', e => errors.push(e.message));
   await page.addInitScript(t=>localStorage.setItem('np-theme', t),theme);
   const go = path => page.goto(new URL(path,base).href);
   await go('/tools-settings/components');
   await page.locator('#database-manager summary').press('Enter');
   await page.getByText(/Check the bridge key/).waitFor();
   await go('/sites/9');
   await page.locator('.np-guide-options summary').press('Enter');
   await page.getByRole('link',{name:'ZIP upload',exact:true}).click();
   await page.locator('.np-launch-steps a[href*="/files"]').click();
   await page.locator('[data-np-guide-return="zip"] a').click();
   await page.getByText(/Upload and extract ZIP/).waitFor();
   await go('/sites/9?guide=laravel');
   await page.locator('.np-launch-steps a[href*="/git"]').click();
   await page.locator('[data-np-guide-return="laravel"]').waitFor();
   await page.route('**/sites/9/logs/data?*',r=>r.fulfill({json:{lines:['OK','PHP Fatal error: secret=fictional'],truncated:false}}));
   await go('/sites/9/logs');
   await page.getByText('Explain log errors').press('Enter');
   await page.locator('[data-np-log-guidance]').getByText(/Line 2/).waitFor();
   assert.doesNotMatch(await page.locator('[data-np-log-guidance]').innerText(),/fictional/);
   assert.equal(await page.evaluate(()=>document.documentElement.dataset.npTheme),theme);
   assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
   assert.deepEqual(errors,[]);
   console.log('Passed',width,theme);
   await page.close();
  }
 } finally {await browser.close()}
})().catch(err=>{console.error(err);process.exitCode=1});
