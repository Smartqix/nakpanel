// Run with DOMAIN_PREVIEW_URL from TestDomainWorkspaceBrowserPreview.
const assert = require('node:assert/strict');
const { chromium } = require(process.env.NP_PLAYWRIGHT_MODULE || 'playwright');
const base = new URL(process.env.DOMAIN_PREVIEW_URL);
if (!['localhost', '127.0.0.1', '[::1]'].includes(base.hostname)) throw Error('Loopback fixture required');

(async () => {
  const browser = await chromium.launch({ executablePath: process.env.NP_CHROME_BINARY });
  try {
    for (const width of [1440, 1024, 390]) {
      const mobile = width === 390;
      const page = await browser.newPage({ viewport: { width, height: mobile ? 844 : 900 }, hasTouch: mobile, isMobile: mobile });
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
        const guidance = page.locator('#retained-backup-2');
        assert.match(await guidance.innerText(), /recreate old\.example\.test/i);
        assert.equal(await guidance.locator('form').count(), 0);
        await close(guidance);
        assert.ok(await info.evaluate(el => el === document.activeElement));

        const confirm = page.locator('#np-confirmation-dialog');
        await activate(rows.first().getByRole('button', {name: 'Restore', exact: true}));
        await confirm.waitFor();
        assert.match(await confirm.innerText(), /example\.test/);
        await close(confirm);
        await activate(rows.nth(2).getByRole('button', {name: 'Restore', exact: true}));
        const replacement = page.locator('#retained-backup-3');
        const target = replacement.locator('select[name=target_site_id]');
        assert.ok(await target.evaluate(el => el.required && !el.value));
        await target.selectOption('9');
        await activate(replacement.getByRole('button', {name: 'Restore to replacement'}));
        await confirm.waitFor();
        assert.match(await confirm.innerText(), /example\.net/);
        await close(confirm);
        await close(replacement);
        await activate(page.getByRole('button', {name: 'Create backup'}));
        const create = page.locator('#website-backup-create');
        assert.ok(await create.locator('[name=domain]').isVisible());
        assert.equal(await create.locator('[name=subscription_id]').inputValue(), '20');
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
