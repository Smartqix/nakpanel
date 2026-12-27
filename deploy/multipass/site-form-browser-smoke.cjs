// Runs only invalid-domain probes; never provisions a website.
const assert = require('node:assert/strict');
const { chromium } = require(process.env.NAKPANEL_PLAYWRIGHT_MODULE || 'playwright');
(async () => {
  const base = process.env.NAKPANEL_PANEL_URL;
  const subscription = process.env.NAKPANEL_SUBSCRIPTION_ID;
  assert(base && subscription && process.env.NAKPANEL_TEST_PASSWORD, 'Set panel URL, subscription ID and test credentials');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  try {
    const context = await browser.newContext({ ignoreHTTPSErrors: true });
    const page = await context.newPage();
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    await page.goto(base + '/login');
    await page.locator('[name=email]').fill(process.env.NAKPANEL_TEST_EMAIL);
    await page.locator('[name=password]').fill(process.env.NAKPANEL_TEST_PASSWORD);
    await page.locator('button[type=submit]').click();
    await page.waitForURL('**/dashboard');
    for (const width of [1440, 390]) {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(base + '/sites/new?type=php&subscription_id=' + subscription);
      const form = page.locator('form[data-np-v2-create-site-form]');
      assert.equal(await form.locator('[name=subscription_id]').inputValue(), subscription);
      // The browser catches a mistyped name before the review.
      await form.locator('[name=domain]').fill('invalid/domain');
      await form.locator('[data-np-v2-create-submit]').click();
      assert.equal(await form.locator('[name=domain]').getAttribute('aria-invalid'), 'true');
      assert.equal(await page.locator('#np-confirmation-dialog[open]').count(), 0);
      // The server refuses a name that only looks right. Nothing is created.
      await form.locator('[name=domain]').fill('-invalid-.test');
      await form.locator('[data-np-v2-create-submit]').click();
      const responsePromise = page.waitForResponse(r => r.url() === base + '/websites' && r.request().method() === 'POST');
      await page.locator('#np-confirmation-dialog [data-np-confirmation-accept]').click();
      const response = await responsePromise;
      assert(response.status() >= 400 && response.status() < 500, 'refused with ' + response.status());
      const refusal = await response.json();
      assert.match(refusal.error, /domain/i);
      assert.equal(refusal.field, 'domain');
      await page.waitForFunction(() => !document.querySelector('[data-np-v2-create-submit]').disabled);
      assert.equal(await form.locator('[name=domain]').getAttribute('aria-invalid'), 'true');
      assert.equal(await form.locator('[name=subscription_id]').inputValue(), subscription);
      assert.equal(await form.locator('[name=domain]').inputValue(), '-invalid-.test');
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
      await page.screenshot({ path: '/tmp/nakpanel-site-form-' + width + '.png', fullPage: true });
      console.log('PASS', width, 'subscription preserved; domain validation reached; inline recovery works');
    }
    assert.deepEqual(errors, []);
  } finally { await browser.close(); }
})().catch(error => { console.error(error.message); process.exitCode = 1; });
