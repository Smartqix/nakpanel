// Run with DOMAIN_PREVIEW_URL from TestDomainWorkspaceBrowserPreview.
const assert = require('node:assert/strict');
const { chromium } = require(process.env.NP_PLAYWRIGHT_MODULE || 'playwright');
const base = new URL(process.env.DOMAIN_PREVIEW_URL);
if (!['localhost', '127.0.0.1', '[::1]'].includes(base.hostname)) throw Error('Loopback fixture required');

(async () => {
  const browser = await chromium.launch({ executablePath: process.env.NP_CHROME_BINARY });
  try {
    for (const width of [1440, 1024, 390, 320]) {
      const mobile = width <= 390;
      const page = await browser.newPage({ viewport: { width, height: mobile ? 844 : 900 }, hasTouch: mobile, isMobile: mobile });
      page.setDefaultTimeout(4000);
      const errors = [];
      page.on('pageerror', error => errors.push(error.message));
      page.on('request', request => {
        if (request.method() === 'POST') errors.push('Unexpected POST ' + request.url());
      });
      const visit = query => page.goto(new URL('/backups' + query, base).href);
      const rows = page.locator('[data-np-list-row]:visible');
      const activate = button => mobile ? button.tap() : button.click();
      const close = async dialog => {
        await page.keyboard.press('Escape');
        await dialog.waitFor({ state: 'hidden' });
      };
      for (const colorScheme of ['light', 'dark']) {
        await page.emulateMedia({ colorScheme });
        await visit('');
        await page.evaluate(() => document.fonts.ready);
        assert.equal(await rows.count(), 5);
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
        assert.ok(await page.locator('.np-backup-inventory .np-table-wrap').evaluate(w => w.scrollWidth <= w.clientWidth));
        const actions = page.locator('.np-recovery-actions');
        assert.equal(await actions.count(), 4);
        assert.ok(await actions.evaluateAll(groups => groups.every(group => {
          const [download, restore] = group.querySelectorAll('a, button');
          const a = download.getBoundingClientRect(), b = restore.getBoundingClientRect();
          return a.right < b.left && a.top === b.top && a.height === b.height && a.height >= (innerWidth <= 760 ? 44 : 36);
        })));

        const filter = page.getByLabel('Filter by website'), search = page.getByLabel('Search backups');
        await filter.selectOption('example.test');
        assert.equal(await rows.count(), 2);
        await search.fill('failed');
        assert.equal(await rows.count(), 1);
        assert.equal(await rows.locator('a,button').count(), 0);
        await search.fill('not-found');
        assert.equal(await rows.count(), 0);
        assert.ok(await page.locator('[data-np-list-empty]').isVisible());
        await search.clear();
        await filter.selectOption('');

        const info = page.getByRole('button', {name: 'Restore info'});
        await activate(info);
        const guidance = page.locator('#restore-backup-2');
        assert.match(await guidance.innerText(), /add old\.example\.test again/i);
        assert.equal(await guidance.locator('form').count(), 0);
        await close(guidance);
        assert.ok(await info.evaluate(el => el === document.activeElement));

        const confirm = page.locator('#np-confirmation-dialog');
        for (const [row, id, domain, site] of [[0,1,'example.test','1'],[2,3,'example.net','9']]) {
          const trigger = rows.nth(row).getByRole('button', {name:'Restore',exact:true});
          await activate(trigger);
          const dialog = page.locator('#restore-backup-'+id);
          await dialog.waitFor();
          assert.ok((await dialog.innerText()).includes(domain));
          assert.equal(await dialog.locator('[name=backup_id]').inputValue(),String(id));
          assert.equal(await dialog.locator('[name=target_site_id]').inputValue(),site);
          assert.ok(await dialog.getByRole('button',{name:'Cancel'}).evaluate(el=>el===document.activeElement));
          const safety = dialog.locator('[name=backup_first]');
          assert.ok(await safety.isChecked());
          await safety.uncheck();
          await close(dialog);
          await activate(trigger);
          assert.ok(await safety.isChecked(), 'Each new restore should start with a safety copy');
          await close(dialog);
        }
        await activate(page.getByRole('button', {name: 'Create backup'}));
        const create = page.locator('#website-backup-create');
        assert.ok(await create.locator('[name=domain]').isVisible());
        assert.equal(await create.locator('[name=subscription_id]').inputValue(), '');
        await create.locator('[name=domain]').selectOption('example.test');
        assert.equal(await create.locator('[name=subscription_id]').inputValue(), '20');
        await close(create);
        await activate(page.getByRole('button', {name: 'Create backup'}));
        assert.equal(await create.locator('[name=domain]').inputValue(), '');
        assert.equal(await create.locator('[name=subscription_id]').inputValue(), '');
        await close(create);
        await activate(rows.first().getByRole('link', {name: /Browse files/}));
        const files = page.locator('.np-backup-files li');
        await files.first().waitFor();
        assert.equal(await files.count(), 2);
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
        assert.equal(await files.last().locator('a, button').count(), 0);
        const fileSearch = page.getByRole('searchbox', {name: 'Search file paths'});
        await fileSearch.fill('index.php');
        await fileSearch.press('Enter');
        await page.waitForURL('**/files?q=index.php');
        assert.equal(await files.count(), 1);
        assert.equal(await files.first().getByRole('link').getAttribute('href'), '/backups/1/files?download=public%2Findex.php');
        await activate(files.first().getByRole('button', {name: 'Restore public/index.php'}));
        await confirm.waitFor();
        assert.match(await confirm.innerText(), /Existing files will be kept/);
        await close(confirm);
        const back = page.getByRole('link', {name: 'All backups'});
        assert.equal(await back.getAttribute('href'), '/backups');
        await activate(back);
        await page.waitForURL('**/backups');
        await page.goto(new URL('/subscriptions/20?tab=backups',base).href);
        const manager = page.locator('[data-np-backup-manager]');
        await activate(manager.getByRole('button',{name:'Back Up Now'}));
        await page.locator('#np-backup-create-dialog[open]').waitFor();
        await page.keyboard.press('Escape');
        const inset = await manager.evaluate(m => m.querySelector('a[href$="#incremental"]').getBoundingClientRect().left-m.getBoundingClientRect().left);
        assert.ok(inset>=10);
        await activate(page.locator('[data-backup-id="1"] .np-backup-browse'));
        await fileSearch.fill('index.php');
        await fileSearch.press('Enter');
        await page.waitForURL('**/files?from=subscription&q=index.php');
        await activate(page.getByRole('link', {name:'Clear',exact:true}));
        await page.waitForURL('**/files?from=subscription');
        await activate(page.getByRole('link', {name:'Subscription backups'}));
        await page.locator('[data-np-backup-manager]').waitFor();
      }
      await visit('?empty=1&readonly=1');
      assert.ok(await page.getByText('No backups yet').isVisible());
      assert.equal(await page.locator('#website-backup-create').count(), 0);
      assert.deepEqual(errors, []);
      await page.close();
    }
    console.log('PASS: backup actions, filters, recovery dialogs, cancellation and empty state at desktop, tablet and mobile sizes.');
  } finally {
    await browser.close();
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
