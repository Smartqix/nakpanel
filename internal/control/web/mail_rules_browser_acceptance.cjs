// Start TestMailWorkspaceBrowserPreview with NAKPANEL_MAIL_UI_PREVIEW=1 first.
const assert = require('node:assert/strict');
const {chromium}=require('playwright');
(async()=>{
 const url=new URL(process.env.MAIL_PREVIEW_URL);
 assert.equal(url.hostname,'127.0.0.1');
 const browser=await chromium.launch({headless:true,executablePath:process.env.NP_CHROME_BINARY||undefined});
 try{
  const page=await browser.newPage();
  page.setDefaultTimeout(4500);
  const issues=[];
  page.on('pageerror',e=>issues.push(e.message));
  async function check(){
   const pageWidth=await page.evaluate(()=>document.documentElement.scrollWidth);
   assert.ok(pageWidth<=page.viewportSize().width+1, page.url()+' exceeds viewport '+pageWidth);
  }
  for(const theme of ['light','dark']){
   await page.addInitScript(t=>localStorage.setItem('np-theme',t),theme);
   for(const width of [1440,1024,390,320]){
    await page.setViewportSize({width,height:900});
    await page.goto(url+'sites/1?tab=mail');
    assert.equal(await page.locator('html').getAttribute('data-np-theme'),theme);
    // A burst of concurrent jobs must leave mailbox controls accessible.
    const inFlow=await page.evaluate(()=>{
     const progress=window.NakpanelToasts.createTaskDock({window,document});
     progress.render(Array.from({length:5},(_,i)=>({
      id:i+1,state:'running',title:'Create backup',target:'mail.example.test',stage:'Saving mail'
     })));
     const dock=document.querySelector('.np-task-dock:not([hidden])');
     return dock && dock.getBoundingClientRect().top>=document.getElementById('main-content').getBoundingClientRect().bottom;
    });
    assert.equal(inFlow,true);
    await check();
    const create=page.locator('[data-np-dialog-open="mail-mailbox-20-41"]:visible');
    const editor=page.locator('dialog[open]');
    await create.click();
    await editor.locator('[name=local_part]').fill('discarded');
    await editor.locator('[data-np-generate-password]').click();
    assert.ok((await editor.locator('[name=password]').inputValue()).length>0);
    await page.keyboard.press('Escape');
    await create.click();
    assert.equal(await editor.locator('[name=password]').inputValue(),'');
    assert.equal(await editor.locator('[name=local_part]').inputValue(),'');
    await page.keyboard.press('Escape');
    await page.locator('[data-np-mail-connect]').first().click();
    await editor.locator('[data-np-mail-protocol=imap]').press('ArrowRight');
    assert.ok(await editor.locator('[data-np-mail-protocol-panel=pop]').isVisible());
    await page.keyboard.press('Escape');
    await page.getByLabel('More actions for admin@example.test').first().click();
    const link=page.getByRole('link',{name:'Replies and forwarding'}).first();
    await link.focus();
    await page.keyboard.press('Enter');
    await page.getByLabel('Automatic reply').waitFor();
    assert.equal(await page.getByLabel('Automatic reply').inputValue(),'Back on Monday.');
    await page.getByLabel('Forward a copy').fill('target@example.test');
    await page.getByLabel('I authorize').check();
    await page.getByLabel('Forward a copy').fill('changed@example.test');
    assert.equal(await page.getByLabel('I authorize').isChecked(),false);
    await page.getByLabel('Current mailbox password').fill('local fixture');
    await check();
    await page.goto(url+'sites/1?tab=dns&verify=public');
    await page.getByText(/Resolver validated DS/).first().waitFor();
    await check();
    await page.goto(url+'sites/1?tab=ssl');
    await page.getByText('Check served certificate').first().click();
    await page.getByText(/Trusted here until/).first().waitFor();
    await check();
    console.log(theme,width,'passed');
   }
  }
  assert.deepEqual(issues,[]);
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1});
