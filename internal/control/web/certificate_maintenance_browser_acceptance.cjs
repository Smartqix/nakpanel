// Run only against TestDomainWorkspaceBrowserPreview. Package changes are never submitted.
const assert = require('node:assert/strict');
const {chromium} = require('playwright');
const base = new URL(process.env.NP_DOMAIN_PREVIEW_URL);
assert.equal(base.hostname, '127.0.0.1');

(async () => {
 const browser = await chromium.launch({ executablePath: process.env.NP_CHROME_BINARY, headless: true });
 try {
  for (const width of [320, 390, 768, 1024, 1440]) for (const theme of ['dark', 'light']) {
   const page = await browser.newPage({viewport:{width,height:900}, colorScheme:theme});
   page.setDefaultTimeout(5000);
   const errors = [];
   const posts = [];
   page.on('pageerror', error => errors.push(error.message));
   page.on('request', r => {if (r.method() === 'POST') posts.push(r.url());});
   await page.addInitScript(t => localStorage.setItem('np-theme', t), theme);
   const go = path => page.goto(new URL(path,base).href);
   const fits = async () => {
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
    assert.ok(overflow <= 1, page.url() + ' overflow by ' + overflow + 'px at ' + width);
   };
   await go('/certificates');
   await page.locator('a[href="/sites/7?tab=ssl"]').first().waitFor();
   assert.equal(await page.locator('select[name="issuer"]').inputValue(), '');
   assert.equal(await page.locator('select[name="domain"]').inputValue(), '');
   await fits();
   const inventory = page.getByRole('region', {name:'Website certificates'});
   const geometry = await page.locator('.np-service-tls').evaluate(panel => {
    const card = panel.getBoundingClientRect(), heading = panel.querySelector('h2').getBoundingClientRect();
    return [heading.left-card.left, heading.top-card.top, card.top-panel.previousElementSibling.getBoundingClientRect().bottom];
   });
   assert.ok(geometry.every(px=>px>=8), 'Certificate panels need insets and separation at ' + width + 'px ' + geometry);
   assert.equal(await page.locator('.np-service-tls li').count(),4);
   assert.ok(await inventory.locator('.np-table-wrap').evaluate(w=>w.scrollWidth<=w.clientWidth+1));
   const rows = inventory.locator('[data-np-list-row]:visible');
   assert.match(await rows.last().innerText(), /Website suspended/);
   await inventory.getByLabel('Filter by status').selectOption('Suspended');
   assert.equal(await rows.count(),1);
   await inventory.getByRole('searchbox').fill('missing');
   await inventory.getByText('No domains match these filters.').waitFor();
   await inventory.getByRole('button',{name:'Clear filters'}).click();
   assert.equal(await rows.count(),4);
   const openIssue = page.locator('[data-np-dialog-open="issue-certificate"]');
   await openIssue.press('Enter');
   const issue = page.getByRole('dialog',{name:'Issue certificate'});
   const submit = issue.getByRole('button',{name:'Issue certificate'});
   await submit.click();
   assert.equal(await page.locator('[data-np-confirmation-copy]').isVisible(),false);
   assert.equal(await issue.locator('[value="paused.example.test"]').count(),0);
   await issue.locator('[name=domain]').selectOption('example.test');
   await issue.locator('[name=issuer]').selectOption('local-self-signed');
   await submit.click();
   const copy = page.locator('[data-np-confirmation-copy]');
   await copy.waitFor();
   assert.match(await copy.innerText(),/self-signed.*example\.test/);
   await page.locator('[data-np-confirmation-cancel]').press('Enter');
   await issue.getByRole('button',{name:'Cancel'}).click();
   await openIssue.press('Enter');
   assert.equal(await issue.locator('[name=domain]').inputValue(),'');
   assert.equal(await issue.locator('[name=issuer]').inputValue(),'');
   await page.keyboard.press('Escape');
   await page.locator('a[href="/sites/7?tab=ssl"]').first().press('Enter');
   const tls = page.locator('[data-np-tls-workspace]');
   await tls.getByText('Request failed', {exact:true}).waitFor();
   assert.equal(await tls.getByRole('link', {name:'Check public DNS'}).getAttribute('href'), '/sites/7?tab=dns&verify=public');
   await fits();
   await tls.getByRole('button',{name:'Upload certificate'}).press('Enter');
   const upload = page.getByRole('dialog', {name:'Install custom certificate'});
   const key = upload.locator('[name=private_key]');
   await key.setInputFiles({name:'example.key',mimeType:'text/plain',buffer:Buffer.from('fixture')});
   await page.keyboard.press('Escape');
   await tls.getByRole('button',{name:'Upload certificate'}).press('Enter');
   assert.equal(await key.evaluate(input => input.files.length), 0);
   await upload.getByRole('button',{name:'Cancel'}).click();
   await tls.getByRole('button',{name:'Get free SSL certificate'}).press('Enter');
   await page.locator('[data-np-confirmation-cancel]').press('Enter');
   await go('/sites/1?tab=ssl');
   await tls.getByText('Secured', {exact:true}).waitFor();
   assert.equal(await tls.locator('[data-np-tls-auto-renew-value]').innerText(), 'Yes');
   await go('/sites/1?tab=access');
   const protect = page.locator('[data-np-dialog-open="protected-directory-dialog-1"]');
   const password = page.locator('#protected-directory-dialog-1 [name=password]');
   await protect.click();
   await password.fill('fixture');
   await page.keyboard.press('Escape');
   await protect.click();
   assert.equal(await password.inputValue(), '');
   await page.keyboard.press('Escape');
   await go('/tools-settings/components');
   await page.locator('[data-np-component-maintenance] a').press('Enter');
   const summary = page.locator('[data-np-component-maintenance]');
   await summary.getByText(/2 security/).waitFor();
   await summary.getByText('Restart options').waitFor();
   await fits();
   await page.route('**/tools-settings/updates/inventory',route=>route.fulfill({json:{ok:true,inventory_id:"reviewed",updates:{
     last_refresh_at:new Date().toISOString(),security_count:2,normal_count:1,
     packages:[{name:'curl',security:true},{name:'nginx'},{name:'openssl',security:true},{name:'held',held:true},{name:'php8.5-fpm',held:true,maintenance:'PHP runtime'}]
   }}}));
   await summary.getByText('System Updates').press('Enter');
   const names=page.locator('input[name="package_names"]');
   await names.nth(1).check();
   const security=page.locator('input[name="security_only"]');
   await security.check();
   assert.ok(!(await names.nth(1).isChecked()));
   const values=await page.locator('[data-np-update-install-form]').evaluate(form=>new FormData(form).getAll('package_names'));
   assert.deepEqual(values,['curl','openssl']);
   assert.equal(await page.locator('[data-np-update-review]').innerText(),'curl, openssl');
   assert.match(await page.locator('[data-np-update-selected-count]').innerText(), /2 packages/);
   await security.uncheck();
   assert.ok(await names.nth(1).isEnabled());
   assert.ok(await names.nth(3).isDisabled());
   assert.ok(await names.nth(4).isDisabled());
   assert.equal(await page.locator('[name="inventory_id"]').inputValue(),'reviewed');
   await page.locator('[data-np-update-php] a').waitFor();
   assert.equal(await page.locator('[data-np-php-update-count]').innerText(),'1 PHP package requires review');
   assert.ok(await page.locator('[data-np-update-approval]').isVisible());
   await page.locator('[data-np-update-filter]').selectOption('runtime');
   assert.equal(await page.locator('[data-update-name]:visible').count(),1);
   await page.route('**/tools-settings/updates/inventory',route=>route.fulfill({json:{ok:true,inventory_id:'runtime',updates:{
    last_refresh_at:new Date().toISOString(),packages:[{name:'php8.5-cli',maintenance:'PHP runtime'},{name:'php8.4-cli',maintenance:'PHP runtime'}]
   }}}));
   await page.locator('[data-np-update-refresh]').click();
   await page.getByText('2 PHP packages require review',{exact:true}).waitFor();
   assert.ok(await page.locator('[data-np-update-approval]').isHidden());
   assert.equal(await page.locator('input[name="package_names"]:enabled').count(),0);
   assert.ok(await page.locator('[data-np-update-dry-run]').isDisabled());
   await page.route('**/tools-settings/updates/inventory',route=>route.fulfill({json:{ok:true,updates:{
    checked_at:new Date().toISOString(),last_refresh_at:new Date(Date.now()-3600000).toISOString(),packages:[]
   }}}),{times:1});
   await page.locator('[data-np-update-refresh]').click();
   await page.getByText('No package updates available.',{exact:true}).waitFor();
   assert.match(await page.locator('[data-np-update-checked]').innerText(), /Inventory checked .*Repository data from /);
   assert.ok(await page.locator('[data-np-update-filter]').isHidden());
   assert.ok(await page.locator('[data-np-update-php]').isHidden());
   await page.locator('[data-np-update-refresh]').click();
   await page.locator('[data-np-update-filter]').waitFor();
   await page.route('**/tools-settings/updates/inventory',route=>route.fulfill({status:503,json:{ok:false,error:'Inventory unavailable'}}));
   await page.locator('[data-np-update-refresh]').click();
   await page.getByText('Inventory unavailable',{exact:true}).waitFor();
   assert.ok(await page.locator('[data-np-update-php]').isHidden());
   assert.equal(await page.locator('[data-np-update-security]').innerText(),'—');
   await fits();
   assert.deepEqual(errors,[]);
   assert.deepEqual(posts,[]);
   console.log('SSL and package maintenance passed',width,theme);
   await page.close();
  }
 } finally {await browser.close();}
})().catch(error=>{console.error(error);process.exitCode=1;});
