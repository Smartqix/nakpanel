// Run against the local TestDomainWorkspaceBrowserPreview fixture.
const assert = require('node:assert/strict');
const { chromium } = require(process.env.NP_PLAYWRIGHT_MODULE || 'playwright');
const base = new URL(process.env.DOMAIN_PREVIEW_URL);
if (!['localhost', '127.0.0.1', '[::1]'].includes(base.hostname)) throw Error('Loopback fixture required');

(async () => {
  const browser = await chromium.launch({ executablePath: process.env.NP_CHROME_BINARY });
  try {
    for (const viewport of [{width: 1440, height: 900}, {width: 1440, height: 540}, {width: 1024, height: 900}, {width: 390, height: 844}]) {
      const mobile = viewport.width === 390;
      const page = await browser.newPage({ viewport, hasTouch: mobile, isMobile: mobile });
      const errors = [];
      page.on('pageerror', error => errors.push(error.message));
      await page.goto(new URL('/sites/9/files', base).href);
      await page.evaluate(() => document.fonts.ready);
      const trigger = page.getByLabel('Actions for index.html');
      if (viewport.width === 1024) {
        const wrap = page.locator('.np-file-table-wrap');
        assert.ok(await wrap.evaluate(w => w.scrollWidth === w.clientWidth));
        assert.ok(await trigger.evaluate(t => t.getBoundingClientRect().right <= innerWidth));
      }
      const menu = page.locator('.np-file-menu:popover-open');
      for (const colorScheme of ['light', 'dark']) {
        await page.emulateMedia({ colorScheme });
        if (mobile) await trigger.tap();
        else await trigger.click();
        // Clipped items still have bounding boxes. Hit-test before any action can scroll them into view.
        const reachable = await menu.locator('a, button').evaluateAll(items => items.filter(item => {
          const r = item.getBoundingClientRect();
          return item.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2));
        }).map(item => item.textContent.trim()));
        assert.deepEqual(reachable, ['Edit', 'Download', 'Rename', 'Permissions', 'Delete']);
        const box = await menu.boundingBox();
        const button = await trigger.boundingBox();
        if (mobile) {
          assert.equal(box.y + box.height, viewport.height - 12);
          assert.ok(await menu.locator('a, button').evaluateAll(items => items.every(item => item.offsetHeight >= 44)));
        } else {
          assert.ok(Math.abs(box.x + box.width - button.x - button.width) < 1);
          if (viewport.height === 540) assert.ok(box.y + box.height < button.y);
          else assert.ok(box.y > button.y + button.height);
        }
        assert.ok(await page.locator('.np-file-table-wrap').evaluate(w => w.scrollHeight === w.clientHeight));
        await page.keyboard.press('Escape');
        assert.equal(await menu.count(), 0);
        await trigger.focus();
        await page.keyboard.press('Enter');
        await page.keyboard.press('Tab');
        assert.equal(await page.evaluate(() => document.activeElement.textContent.trim()), 'Edit');
        await page.keyboard.press('Escape');
        assert.ok(await trigger.evaluate(button => button === document.activeElement));
      }
      assert.deepEqual(errors, []);
      await page.close();
    }
    console.log('PASS: File actions on desktop, short desktop and touch mobile in light and dark themes.');
  } finally {
    await browser.close();
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
