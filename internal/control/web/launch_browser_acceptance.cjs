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
   await go('/sites/1');
   for (const size of [320, width]) {
    await page.setViewportSize({width:size,height:620});
    await page.locator('[data-np-dialog-open="subdomain-dialog-1"]').click();
    const dialog = page.locator('#subdomain-dialog-1[open]');
    await dialog.waitFor();
    const buttons = dialog.locator('form[data-np-create-subdomain-form] > .np-dialog-actions button');
    assert.equal(await buttons.count(), 2);
    assert.ok(await buttons.evaluateAll(items => items.every(button => {
     const box = button.getBoundingClientRect();
     return box.left >= 0 && box.right <= innerWidth && box.bottom <= innerHeight &&
       button.contains(document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2));
    })), 'subdomain form actions must stay reachable at '+size);
    assert.ok(await buttons.last().evaluate(button => {
     const label = button.querySelector('span');
     return button.offsetWidth > button.previousElementSibling.offsetWidth &&
       label.offsetHeight <= 2 * parseFloat(getComputedStyle(label).lineHeight) + 1;
    }), 'Create subdomain should have enough space for two lines');
    await page.keyboard.press('Escape');
    await dialog.waitFor({state:'hidden'});
   }
   await page.setViewportSize({width,height:900});
   await go('/customers/88');
   const usage = page.locator('.np-detail-grid .np-usage-list a');
   await usage.waitFor();
   await page.evaluate(()=>document.fonts.ready);
   for (const size of [800, 1024, width]) {
    await page.setViewportSize({width:size,height:900});
    assert.ok(await usage.evaluate(link=>{
     const [name, count, meter] = link.children;
     const bounds = link.closest('.np-panel').getBoundingClientRect();
     const boxes = [name, count, meter].map(el=>el.getBoundingClientRect());
     return boxes.every((box,i)=>box.width>0 && box.left>=bounds.left && box.right<=bounds.right &&
       link.children[i].scrollWidth<=link.children[i].clientWidth+1 &&
       boxes.slice(i+1).every(other=>box.right<=other.left || box.bottom<=other.top));
    }), 'subscription name, domain count and meter must fit at '+size);
   }
   await go('/tools-settings/components');
   await page.locator('#unit-time_sync').getByText('Chrony',{exact:true}).waitFor();
   // Reproduce an installed build even when the preview was compiled as dev.
   const panel = page.locator('#unit-panel > div').first();
   await panel.evaluate(el => el.append(document.createTextNode(' 29.0.0+' + 'a'.repeat(40))));
   assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
   assert.ok(await panel.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
   await page.locator('#database-manager summary').press('Enter');
   await page.getByText(/Check the bridge key/).waitFor();
   await go('/sites/9');
   await page.locator('.np-guide-options summary').press('Enter');
   await page.getByRole('link',{name:'ZIP upload',exact:true}).click();
   await page.locator('.np-launch-steps a[href*="/files"]').click();
   await page.locator('[data-np-guide-return="zip"] a').waitFor();
   for(const selector of ['[data-np-file-upload-form]','#file-extract-dialog form[method=post]','#file-delete-dialog form[method=post]']){
    const action=await page.locator(selector).getAttribute('action');
    assert.equal(new URL(action,base).searchParams.get('guide'),'zip');
   }
   const search=page.locator('.np-file-search input[name=q]');
   await search.fill('index.html');
   await search.press('Enter');
   await page.waitForURL(url=>url.searchParams.get('q')==='index.html');
   assert.equal(new URL(page.url()).searchParams.get('guide'),'zip');
   await page.locator('[data-np-guide-return="zip"] a').click();
   await page.getByText(/Upload and extract ZIP/).waitFor();
   await go('/sites/9?guide=laravel');
   await page.locator('.np-launch-steps a[href*="/git"]').click();
   await page.locator('[data-np-guide-return="laravel"]').waitFor();
   const apps=await page.locator('.np-git .np-notice a[href*="/applications"]').first().getAttribute('href');
   assert.equal(new URL(apps,base).searchParams.get('guide'),'laravel');
   await go('/sites/7/applications?guide=laravel');
   await page.locator('[data-np-php-app-tab="releases"]').click();
   await page.waitForURL(url=>url.searchParams.get('app_tab')==='releases');
   assert.equal(new URL(page.url()).searchParams.get('guide'),'laravel');
   await page.locator('[data-np-guide-return="laravel"] a').click();
   await page.locator('.np-launch-steps').waitFor();
   assert.equal(new URL(page.url()).pathname,'/sites/7');
   await page.getByRole('link',{name:'Close checklist'}).evaluate(link=>link.scrollIntoView({block:'center'}));
   await page.getByRole('link',{name:'Close checklist'}).click();
   await page.locator('.np-guide-options summary').waitFor();
   assert.equal(new URL(page.url()).searchParams.has('guide'),false);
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
