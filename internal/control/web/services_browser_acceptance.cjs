// Use TestServicesBrowserPreview only. It records actions without touching services.
const assert = require('node:assert/strict');
const {chromium} = require(process.env.NP_PLAYWRIGHT_MODULE || 'playwright');
const base = new URL(process.env.SERVICES_PREVIEW_URL);
assert.equal(base.hostname, '127.0.0.1');
const url = path => new URL(path, base).href;

(async () => {
  const browser = await chromium.launch({executablePath: process.env.NP_CHROME_BINARY});
  try {
    for (const width of [390, 1440]) for (const colorScheme of ['dark', 'light']) {
      const page = await browser.newPage({viewport: {width, height:850}, colorScheme});
      page.setDefaultTimeout(5000);
      const errors = [];
      page.on('pageerror', e => errors.push(e.message));
      await page.addInitScript(t => localStorage.setItem('np-theme', t), colorScheme);
      await page.request.post(url('/__fixture'), {data:{reset:true, reauth:true, mode:'fast'}});
      const count = async () => (await (await page.request.get(url('/__state'))).json()).accepted;
      await page.goto(url('/tools-settings/services'));
      const service = page.locator('[data-np-service-id="web"]');
      const restart = async accept => {
        if (!await service.locator('details').evaluate(el => el.open)) await service.locator('summary').press('Enter');
        await service.locator('button[value=restart]').press('Enter');
        await page.locator(accept ? '[data-np-confirmation-accept]' : '[data-np-confirmation-cancel]').press('Enter');
      };
      await restart(false);
      assert.equal(await count(), 0);
      await restart(true);
      const password = page.locator('[data-np-reauth-form] input[name=password]');
      await page.waitForFunction(() => document.activeElement.matches('[data-np-reauth-form] input[name=password]'));
      for (const [value, match] of [['wrong', /verification failed/i], ['fixture-password', /Authentication refreshed/i]]) {
        await password.fill(value);
        await password.press('Enter');
        await page.locator('[data-np-reauth-status]').filter({hasText:match}).waitFor();
        assert.equal(await password.inputValue(), '');
        assert.equal(await count(), 0, 'authentication must never replay the protected action');
      }
      await Promise.all([
        page.waitForResponse(r => r.url().endsWith('/services/action') && r.status() === 202),
        restart(true)
      ]);
      assert.equal(await count(), 1);
      assert.deepEqual(errors, []);
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
      await page.close();
      console.log('Service confirmation and reauthentication passed', width, colorScheme);
    }
  } finally { await browser.close(); }
})().catch(error => {console.error(error); process.exitCode = 1;});
