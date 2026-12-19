// Run against the local TestDomainWorkspaceBrowserPreview fixture.
const {chromium} = require("playwright");
const assert = require("node:assert/strict");

async function main() {
  const base = new URL(process.env.DOMAIN_PREVIEW_URL);
  assert.equal(base.hostname, "127.0.0.1");
  const browser = await chromium.launch({executablePath: process.env.NP_CHROME_BINARY || undefined});
  try {
    for (const width of [390, 1024, 1440]) for (const theme of ["light", "dark"]) {
      const page = await browser.newPage({viewport: {width, height: 860}, colorScheme: theme});
      page.setDefaultTimeout(4000);
      const errors = [];
      page.on("pageerror", e => errors.push(e.message));
      const item = {site_id: 42, domain: "example.test", storage: "sftp", frequency_hours: 24,
        enabled: false, revision: 1, max_source_mb: 512, max_snapshots: 10, used_snapshots: 0, status: "waiting"};
      const actions = [];
      await page.route("**/tools-settings/backups/status", route =>
        route.fulfill({json: {ok: true, key_present: true, smtp_configured: true, incremental: [item]}}));
      await page.route("**/tools-settings/backups/incremental", route => {
        const data = route.request().postDataJSON();
        actions.push(data);
        if (actions.length === 4) return route.fulfill({status: 428, json: {ok: false}});
        item.enabled = data.action !== "pause";
        item.frequency_hours = data.frequency_hours;
        item.next_at = data.action === "run" ? "2000-01-01T12:00:00Z" : "2099-01-01T12:00:00Z";
        item.revision++;
        return route.fulfill({json: {ok: true}});
      });
      await page.goto(new URL("/tools-settings/backups#incremental", base).href);
      const panel = page.locator("#incremental");
      const option = panel.getByRole("combobox", {name: "Frequency for example.test"});
      const button = action => panel.getByRole("button", {name: action+" for example.test"});
      const layout = async () => {
        assert.equal(await page.locator("html").getAttribute("data-np-theme"), theme);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
      };
      await option.selectOption("6");
      await layout();
      await button("Enable").press("Enter");
      await button("Run now").click();
      await panel.getByText(/Due since/).waitFor();
      await layout();
      await button("Pause").click();
      await option.waitFor();
      assert.deepEqual(actions, ["enable","run","pause"].map((action, i) =>
        ({action, revision: i+1, site_id: 42, frequency_hours: 6})));
      await button("Enable").click();
      await page.locator("[data-np-backup-auth] input[type=password]:focus").waitFor();
      assert.deepEqual(errors, []);
      await page.close();
      console.log("Incremental backup controls passed", width, theme);
    }
  } finally { await browser.close(); }
}
main().catch(error => { console.error(error); process.exitCode = 1; });
