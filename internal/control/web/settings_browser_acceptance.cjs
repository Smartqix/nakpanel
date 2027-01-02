// Opt-in, loopback-only TestDomainWorkspaceBrowserPreview. No settings are submitted.
const assert = require('node:assert/strict');
const {chromium} = require(process.env.NP_PLAYWRIGHT_MODULE || 'playwright');
const base = new URL(process.env.NP_DOMAIN_PREVIEW_URL);
assert.equal(base.hostname, '127.0.0.1');

(async () => {
  const browser = await chromium.launch({executablePath: process.env.NP_CHROME_BINARY});
  try {
    for (const theme of ['light', 'dark']) {
      const page = await browser.newPage({colorScheme: theme, reducedMotion: 'reduce'});
      page.setDefaultTimeout(4000);
      const errors = [];
      page.on('pageerror', e => errors.push(e.message));
      await page.addInitScript(t => localStorage.setItem('np-theme', t), theme);
      await page.route('**/tools-settings/backups/status', r => r.fulfill({json: {ok: true, key_present: true}}));
      await page.route('**/tools-settings/updates/inventory', r => r.fulfill({json: {
        ok: true, inventory_id: 'fixture', updates: {packages: [{name: 'curl', security: true}]}
      }}));
      const go = name => page.goto(new URL('/tools-settings/' + name, base).href);
      const checkLabel = async input => {
        const box = await input.boundingBox();
        assert.equal(box.width, 18);
        assert.equal(box.height, 18);
        const label = await input.evaluate(el => el.labels[0].getBoundingClientRect().width);
        assert.ok(label - box.width >= 120, 'Checkbox crowds its label');
      };
      for (const width of [320, 390, 768, 1024, 1440]) {
        await page.setViewportSize({width, height: 850});
        await go('readiness');
        assert.equal(await page.locator('html').getAttribute('data-np-theme'), theme);
        await page.evaluate(() => document.fonts.ready);
        const title = page.locator('#plans .np-panel-title');
        const bounds = await title.boundingBox();
        const copy = await title.locator('p').boundingBox();
        assert.ok(copy.width >= 200, 'Plan checks text collapsed at ' + width);
        assert.equal(await title.getByRole('link').count(), 2);
        for (const link of await title.getByRole('link').all()) {
          const box = await link.boundingBox();
          assert.ok(box.x >= bounds.x + 10 && box.x + box.width <= bounds.x + bounds.width - 10, 'Plan link clipped at ' + width);
        }
        await go('dns');
        await page.locator('#dns-tab-sync').press('Enter');
        await checkLabel(page.locator('[name=adopt_matching]'));
        await go('updates');
        const badge = page.locator('[data-np-update-state]').filter({hasText: 'updates available'});
        await badge.waitFor();
        const button = await page.locator('[data-np-update-refresh]').boundingBox();
        assert.ok((await badge.boundingBox()).height < button.height, 'Update badge stretched at ' + width);
        await checkLabel(page.locator('[name=security_only]'));
        await go('backups');
        await page.locator('.np-storage-setup summary').press('Enter');
        await checkLabel(page.locator('[name=include_mail_data]'));
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
      }
      assert.deepEqual(errors, []);
      await page.close();
    }
  } finally {
    await browser.close();
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
