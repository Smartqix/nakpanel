// Run with DOMAIN_PREVIEW_URL from TestDomainWorkspaceBrowserPreview.
const assert = require('node:assert/strict');
const {chromium} = require(process.env.NP_PLAYWRIGHT_MODULE || 'playwright');
const base = new URL(process.env.DOMAIN_PREVIEW_URL);
assert.equal(base.hostname, '127.0.0.1');

(async () => {
  const browser = await chromium.launch({executablePath: process.env.NP_CHROME_BINARY});
  try {
    for (const width of [320, 768, 1440]) for (const colorScheme of ['dark', 'light']) {
      const page = await browser.newPage({viewport: {width, height: 720}, colorScheme, reducedMotion: 'reduce'});
      page.setDefaultTimeout(4000);
      const errors = [], keys = [];
      page.on('pageerror', error => errors.push(error.message));
      await page.route('**/databases/status', route => route.fulfill({json: {databases: [{id: 61, status: 'active'}]}}));
      await page.route('**/databases/61/connection', route => route.fulfill({json: {
        database_id: 61, database: 'sample_app', username: 'sample_login', host: 'localhost',
        port: 5447, engine: 'pgsql', laravel: 'DB_CONNECTION=pgsql', pdo: 'pgsql:host=localhost'
      }}));
      await page.route('**/databases/61/storage', route => route.fulfill({status: 503, json: {ok: false}}));
      await page.route('**/databases', route => {
        const data = new URLSearchParams(route.request().postData());
        keys.push(data.get('idempotency_key'));
        return route.fulfill({status: 422, json: {ok: false, error: 'Database name already in use.'}});
      });
      await page.goto(new URL('/sites/1?tab=databases&pgsql=1', base).href);
      const details = page.locator('#database-connection-dialog');
      await page.locator('[data-np-db-connection="61"]').click();
      const select = details.locator('select'), output = details.locator('pre');
      await select.selectOption('laravel');
      assert.match(await output.innerText(), /pgsql/);
      assert.ok(await select.locator('[value=wordpress]').isDisabled());
      await select.selectOption('storage');
      await details.getByText(/Storage unavailable/).waitFor();
      assert.ok(await details.locator('[data-np-db-copy-example]').isDisabled());
      await select.selectOption('pdo');
      assert.ok(await details.locator('[data-np-db-copy-example]').isEnabled());
      await page.keyboard.press('Escape');
      for (const id of ['database-password-61', 'database-create-dialog-1']) {
        const trigger = page.locator('[data-np-dialog-open="'+id+'"]'), dialog = page.locator('#'+id);
        await trigger.click();
        assert.ok(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth));
        const password = dialog.locator('[data-np-db-password]'), confirm = dialog.locator('[name=confirm]');
        await dialog.locator('[data-np-db-copy]').click();
        assert.ok(await password.evaluate(el => el === document.activeElement));
        await dialog.locator('[data-np-db-generate]').click();
        await dialog.locator('[data-np-db-reveal]').click();
        assert.equal(await password.getAttribute('type'), 'text');
        assert.equal(await dialog.locator('[data-np-db-reveal]').getAttribute('title'), 'Hide password');
        if (await confirm.count()) {
          await confirm.check();
        } else {
          const name = dialog.locator('[name=db_name]'), user = dialog.locator('[name=db_user]');
          await name.fill('app_db');
          assert.equal(await user.inputValue(), 'app_db');
          await user.fill('custom_login');
          for (const value of ['app_db', 'app_db', 'other_db']) {
            if (value !== await name.inputValue()) await name.fill(value);
            const count = keys.length;
            await dialog.locator('[type=submit]').click();
            await page.waitForFunction(() => document.activeElement.matches('[data-np-db-form-error]'));
            assert.equal(keys.length, count+1);
            assert.equal(await user.inputValue(), 'custom_login');
          }
          assert.ok(keys[0]);
          assert.equal(keys[0], keys[1]);
          assert.notEqual(keys[1], keys[2]);
        }
        await page.keyboard.press('Escape');
        await dialog.waitFor({state: 'hidden'});
        assert.ok(await trigger.evaluate(el => el === document.activeElement));
        await trigger.click();
        assert.ok(await password.evaluate(el => el.type === 'password' && !el.value));
        if (await confirm.count()) assert.equal(await confirm.isChecked(), false);
        assert.ok(await dialog.locator('[data-np-db-form-error]').isHidden());
        await dialog.getByRole('button', {name:'Cancel'}).click();
      }
      // A delayed response from the last draft must never erase a new draft.
      const dialog = page.locator('#database-create-dialog-1');
      const open = page.locator('[data-np-dialog-open="database-create-dialog-1"]');
      const name = dialog.locator('[name=db_name]');
      let release;
      const delayed = new Promise(resolve => { release = resolve; });
      await page.route('**/databases', async route => {
        await delayed;
        await route.fulfill({json:{ok:true,notice:'Previous change accepted.'}});
      });
      await open.click();
      await name.fill('old_draft');
      await dialog.locator('[data-np-db-generate]').click();
      await Promise.all([
        page.waitForRequest(r => r.method() === 'POST' && r.url().endsWith('/databases')),
        dialog.locator('[type=submit]').click()
      ]);
      await page.keyboard.press('Escape');
      await open.click();
      await name.fill('new_draft');
      release();
      await page.locator('[data-np-db-feedback]').filter({hasText:'Previous change accepted.'}).waitFor();
      assert.ok(await dialog.isVisible());
      assert.equal(await name.inputValue(), 'new_draft');
      await page.keyboard.press('Escape');
      await page.unroute('**/databases');
      await page.goto(new URL('/databases',base).href);
      const list = page.locator('.np-database-list');
      assert.ok(await list.evaluate(w=>w.scrollWidth<=w.clientWidth+1));
      await page.getByLabel('Filter by engine').selectOption('MariaDB');
      assert.equal(await list.locator('[data-np-list-row]:visible').count(),1);
      assert.equal(await list.getByRole('link',{name:'Manage sample_blog'}).getAttribute('href'),'/sites/7?tab=databases');
      await page.getByLabel('Search databases').fill('sample_app');
      await page.getByText('No databases match these filters.').waitFor();
      await page.getByRole('button',{name:'Clear filters'}).click();
      assert.equal(await list.locator('[data-np-list-row]:visible').count(),2);
      assert.deepEqual(errors, []);
      await page.close();
      console.log('Database dialogs passed', width, colorScheme);
    }
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exitCode = 1; });
