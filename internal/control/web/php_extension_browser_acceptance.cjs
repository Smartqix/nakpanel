'use strict';
const assert = require('node:assert/strict');
const {chromium}=require('playwright');
(async()=>{
 const root=new URL(process.env.NP_DOMAIN_PREVIEW_URL);
 assert.equal(root.hostname,'127.0.0.1');
 const browser=await chromium.launch({executablePath:process.env.NP_CHROME_BINARY,headless:true});
 try{
  for(const theme of ['light','dark']){
   const p=await browser.newPage();
   await p.addInitScript(t=>localStorage.setItem('np-theme',t),theme);
   p.setDefaultTimeout(4000);
   for(const width of [1440,1024,390,320]){
    await p.setViewportSize({width,height:820});
    await p.goto(new URL('/tools-settings/php?role=admin',root).href);
    assert.equal(await p.locator('html').getAttribute('data-np-theme'),theme);
    await p.getByText('FPM 8.6.1',{exact:true}).waitFor();
    assert.equal(await p.locator('.np-php-runtime-title').getByText('Default',{exact:true}).count(),0);
    await p.locator('a[href="/tools-settings/updates"]').first().waitFor();
    const summary=p.locator('.np-extension-matrix summary');
    await summary.focus();
    await p.keyboard.press('Enter');
    await p.locator('.np-extension-matrix table').first().waitFor({state:'visible'});
    const row=p.locator('.np-extension-matrix table').first().locator('tr').filter({hasText:'intl'});
    assert.deepEqual(await row.locator('td').allTextContents(),['Loaded','Missing','Loaded','Unknown']);
    await p.locator('.np-php-runtime > summary').first().click();
    const toggle=p.getByRole('button',{name:'Disable APCu for PHP 8.6'});
    await toggle.focus();
    assert.equal(await toggle.getAttribute('value'),'disable_apcu');
    assert.equal(await p.locator('.np-extension-control button').count(),1);
    let action;
    await p.route('**/tools-settings/services/action',async route=>{
      action=new URLSearchParams(route.request().postData());
      await route.fulfill({json:{ok:true,result:{operation_id:'op_fixture',task_id:52}}});
    });
    await p.keyboard.press('Enter');
    await p.locator('[data-np-confirmation-cancel]').click();
    assert.equal(action,undefined);
    await toggle.click();
    await p.locator('[data-np-confirmation-accept]').click();
    await p.locator('[data-np-extension-status] a').waitFor({state:'visible'});
    assert.equal(action.get('action'),'disable_apcu');
    assert.equal(action.get('service_id'),'php-8.6');
    await p.unroute('**/tools-settings/services/action');
    const fpm=p.locator('.np-extension-matrix table').last().locator('tr').filter({hasText:'intl'});
    assert.deepEqual(await fpm.locator('td').allTextContents(),['Loaded','Unknown','Unknown','Unknown']);
    await p.locator('.np-php-runtime > summary').nth(1).click();
    const repair=p.locator('.np-extension-repair');
    await repair.waitFor({state:'visible'});
    assert.deepEqual(await repair.locator('code').allTextContents(),['php8.5-intl','php8.5-redis']);
    assert.equal(await repair.locator('a').getAttribute('href'),'/tools-settings/services#service-php-8.5');
    assert.equal(await p.evaluate(()=>document.documentElement.scrollWidth>innerWidth ||
      [...document.querySelectorAll('.np-extension-matrix td,.np-extension-repair')].some(el=>el.scrollWidth>el.clientWidth+1)),false);
    console.log(theme,width,'OK');
   }
   await p.close();
  }
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1;});
