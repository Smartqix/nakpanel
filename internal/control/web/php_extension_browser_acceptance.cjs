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
    const summary=p.locator('.np-extension-matrix summary');
    await summary.focus();
    await p.keyboard.press('Enter');
    await p.locator('.np-extension-matrix table').waitFor({state:'visible'});
    const row=p.locator('.np-extension-matrix tr').filter({hasText:'intl'});
    assert.deepEqual(await row.locator('td').allTextContents(),['Missing','Loaded','Unknown']);
    await p.locator('.np-php-runtime summary').first().click();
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
