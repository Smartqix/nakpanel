// Exercise an installed Toolkit without submitting changes. Use a test site
// with a managed database. Read login credentials from operator configuration.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const {chromium} = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const config = require('./qualification-browser-config.cjs')(process.env);

(async () => {
  const env = process.env;
  const base = new URL(env.NAKPANEL_TEST_BASE_URL);
  const site = env.NAKPANEL_TEST_SITE_ID;
  assert.equal(base.protocol, 'https:');
  assert.match(site, /^[1-9][0-9]*$/);
  if (config.context.ignoreHTTPSErrors) assert.equal(base.hostname, env.NAKPANEL_QA_GUEST_IP);
  const browser = await chromium.launch(config.launch);
  try {
    const page = await browser.newPage({...config.context, baseURL: base.origin});
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    page.on('response', r => {
      if (r.status() >= 400) errors.push([new URL(r.url()).pathname, r.status()]);
    });
    await page.goto('/login');
    assert.equal(new URL(page.url()).origin, base.origin);
    await page.fill('[name=email]', env.NAKPANEL_TEST_EMAIL);
    await page.fill('[name=password]', fs.readFileSync(env.NAKPANEL_TEST_PASSWORD_FILE, 'utf8').trim());
    await page.click('button[type=submit]');
    await page.waitForURL('**/dashboard');

    const path = '/sites/' + site + '/wordpress';
    const toolkit = page.locator('.np-toolkit');
    const tabs = {overview: 'Installation', plugins: 'Plugins', themes: 'Themes',
      updates: 'Available updates', security: 'Security status', activity: 'Operation history'};
    for (const [width, theme] of [[1440, 'light'], [1024, 'dark'], [768, 'light'], [390, 'dark'], [320, 'light']]) {
      await page.setViewportSize({width, height: 900});
      await page.evaluate(t => localStorage.setItem('np-theme', t), theme);
      await page.goto(path);
      assert.equal(await page.locator('html').getAttribute('data-np-theme'), theme);
      for (const [tab, heading] of Object.entries(tabs)) {
        const link = toolkit.locator('.np-tabs a[href$="wp_tab=' + tab + '"]');
        await link.click();
        await page.waitForURL('**/wordpress?wp_tab=' + tab);
        await toolkit.getByRole('heading', {name: heading, exact: true}).waitFor();
        assert.equal(await link.getAttribute('aria-current'), 'page');
        await page.evaluate(() => document.fonts.ready);
        if (tab === 'overview') {
          await toolkit.locator('[data-np-dialog-open="wordpress-password-dialog"]').focus();
          await page.keyboard.press('Enter');
          await page.locator('#wordpress-password-dialog[open]').waitFor();
          await page.keyboard.press('Escape');
          await toolkit.locator('.np-wp-danger summary').click();
          await toolkit.getByText('Review uninstall', {exact: true}).click();
          const dialog = page.locator('#wordpress-uninstall-dialog[open]');
          const database = dialog.locator('[name=delete_database]');
          await database.check();
          await dialog.locator('[name=create_backup]').uncheck();
          assert(await database.isDisabled());
          assert(!await database.isChecked());
          await page.keyboard.press('Escape');
        }
        const overflow = await toolkit.evaluate(root => {
          const nodes = [document.documentElement, ...root.querySelectorAll('.np-table-wrap, section, .np-wp-actions, .np-wordpress-commandbar')];
          return nodes.filter(n => n.clientWidth && n.scrollWidth > n.clientWidth + 1).map(n => n.className);
        });
        assert.deepEqual(overflow, [], tab + ' overflow at ' + width + 'px');
      }
    }
    assert.deepEqual(errors, []);
    console.log('WordPress Toolkit passed at five widths in light and dark themes.');
  } finally {
    await browser.close();
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
