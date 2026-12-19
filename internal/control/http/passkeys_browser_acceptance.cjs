// Private, loopback-only fixture started by TestPasskeyVirtualBrowserPostgres.
const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const fixture = new URLSearchParams(require("node:fs").readFileSync(0,"utf8"));
const base = new URL(fixture.get("url"));
assert.equal(base.hostname,"localhost");
assert.equal(base.protocol,"https:");

(async () => {
 const browser = await chromium.launch({ headless:true, executablePath:process.env.NP_CHROME_BINARY });
 try {
  const context = await browser.newContext({ ignoreHTTPSErrors:true, viewport:{width:1440,height:900} });
  const page=await context.newPage();
  page.setDefaultTimeout(5000);
  const errors=[];
  page.on("pageerror",err=>errors.push(err.message));
  page.on("response",res=>{if(res.url().includes("/passkey"))console.log(res.status(),new URL(res.url()).pathname)});
  const cdp=await context.newCDPSession(page);
  await cdp.send("WebAuthn.enable");
  await cdp.send("WebAuthn.addVirtualAuthenticator",{options:{
   protocol:"ctap2",transport:"internal",hasResidentKey:true,hasUserVerification:true,
   isUserVerified:true,automaticPresenceSimulation:true
  }});
  await context.addCookies([{name:"nakpanel_session",value:fixture.get("session"),url:base.href,secure:true,httpOnly:true}]);
  const go=path=>page.goto(new URL(path,base).href);
  const click=name=>page.getByRole("button",{name,exact:true}).click();
  const authorize=async()=>{
   await page.locator("[data-np-reauth-form] input[name=password]").fill("demo-passkey-test");
   await click("Authorize for 10 minutes");
   await page.locator("[data-np-create-passkey]").waitFor();
  };
  const geometry=async()=>{
   for(const width of [1440,390])for(const theme of ["dark","light"]){
    await page.setViewportSize({width,height:width===390?844:900});
    await page.emulateMedia({colorScheme:theme});
    await page.evaluate(t=>document.documentElement.dataset.npTheme=t,theme);
    const fits=await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth);
    assert.ok(fits,"Overflow "+width+" "+theme);
   }
  };
  await go("/account/2fa");
  await geometry();
  await authorize();
  await page.getByLabel("Passkey name").fill("Virtual laptop");
  await click("Add passkey");
  await page.getByText("Virtual laptop",{exact:true}).waitFor();
  await geometry();
  await page.getByText("Rename", {exact:true}).click();
  await page.getByLabel("New passkey name").fill("Work laptop");
  await click("Save name");
  await page.getByText("Work laptop",{exact:true}).waitFor();
  await page.getByText(/Last active/).first().waitFor();
  await click("Sign out all other sessions");
  await page.locator("[data-np-confirmation-accept]").click();
  await page.getByRole("button",{name:"Sign out all other sessions"}).waitFor({state:"hidden"});
  await context.clearCookies();
  await go("/login");
  await geometry();
  let previous;
  page.on("request",request=>{
   if (request.url().endsWith("/login/passkey/finish")) previous=request.postData();
  });
  await click("Sign in with a passkey");
  const session=async()=>(await context.cookies()).some(c=>c.name==="nakpanel_session");
  if (fixture.has("totp")) {
  await page.waitForURL("**/login/2fa");
  assert.equal(await session(),false,"passkey bypassed 2FA");
  await page.locator("input[name=code]").fill(fixture.get("totp"));
  await click("Verify");
  }
  await page.waitForURL("**/account/2fa");
  assert.ok(await session());
  await authorize();
  await click("Remove Work laptop");
  await page.locator("[data-np-confirmation-accept]").click();
  await page.getByText("Work laptop",{exact:true}).waitFor({state:"hidden"});
  await context.clearCookies();
  await go("/login");
  assert.ok(previous);
  const replay=await page.evaluate(async body=>{
   const response=await fetch("/login/passkey/finish",{method:"POST",headers:{
    "Content-Type":"application/json","Accept":"application/json",
    "X-Nakpanel-CSRF":document.querySelector("[data-np-passkey]").dataset.npPasskey
   },body});
   return response.status;
  },previous);
  assert.equal(replay,401);
  await click("Sign in with a passkey");
  await page.getByText(/Could not verify this passkey/).waitFor();
  assert.equal(await session(),false);
  assert.deepEqual(errors,[]);
  console.log("Passkey enrollment, session revocation, sign-in, TOTP, removal and rejected replay passed");
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1});
