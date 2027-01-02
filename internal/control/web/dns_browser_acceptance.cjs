// Run against TestDomainWorkspaceBrowserPreview. No records are submitted.
const assert = require('node:assert/strict');
const {chromium} = require(process.env.NP_PLAYWRIGHT_MODULE || 'playwright');
const base = new URL(process.env.DOMAIN_PREVIEW_URL);
assert.equal(base.hostname, '127.0.0.1');

(async () => {
  const browser = await chromium.launch({executablePath:process.env.NP_CHROME_BINARY});
  try {
    for (const width of [320, 1440]) for (const colorScheme of ['light', 'dark']) {
      const page = await browser.newPage({viewport:{width, height:780}, colorScheme});
      page.setDefaultTimeout(4000);
      const errors = [];
      page.on('pageerror', e => errors.push(e.message));
      page.on('request', r => { if (r.method() === 'POST') errors.push('Unexpected POST'); });
      await page.goto(new URL('/sites/1?tab=dns',base).href);
      if (width === 320) {
        const meta = page.locator('.np-dns-record-mobile-meta:visible');
        assert.ok(await meta.count());
        assert.ok(await meta.evaluateAll(rows => rows.every(row =>
          row.scrollWidth <= row.clientWidth && row.clientWidth > row.parentElement.clientWidth / 2)));
      }
      const search = page.locator('[data-np-dns-search]');
      await search.fill('nothing.test');
      assert.ok(await page.locator('[data-np-dns-filter-empty]').isVisible());
      await search.fill('blog');
      for (const id of ['dns-record-edit-0', 'dns-record-dialog-1']) {
        const trigger = page.locator('[data-np-dialog-open="'+id+'"]');
        const dialog = page.locator('#'+id);
        await trigger.click();
        const type = dialog.locator('select[name=record_type]'), value = dialog.locator('input[name=value]');
        const original = await value.inputValue();
        for (const t of ['A', 'MX', 'SRV']) {
          await type.selectOption(t);
          for (const field of ['priority', 'weight', 'port']) {
            assert.equal(await dialog.locator('[name="'+field+'"]').isEnabled(), t==='SRV' || (t==='MX' && field==='priority'));
          }
        }
        await value.fill('edited');
        await dialog.getByRole('button',{name:'Cancel'}).click();
        await trigger.click();
        assert.equal(await value.inputValue(), original);
        assert.equal(await type.inputValue(), 'A');
        assert.ok(await dialog.locator('[name=priority]').isDisabled());
        await page.keyboard.press('Escape');
      }
      assert.deepEqual(errors, []);
      await page.close();
      console.log('DNS filters and dialog cancellation passed', width, colorScheme);
    }
  } finally { await browser.close(); }
})().catch(error => {console.error(error); process.exitCode = 1;});
