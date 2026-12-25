"use strict";

// Chromium's only application origin is intercepted here. The CGI runs inside the
// QEMU guest and receives requests over a private Unix socket attached to its UART.
const assert = require("node:assert/strict");
const {randomBytes} = require("node:crypto");
const fs = require("node:fs");
const net = require("node:net");
const path = require("node:path");
const readline = require("node:readline");
const {chromium} = require("playwright-core");

const [phase, directory] = process.argv.slice(2);
const origin = "https://nas.test:5001";
const script = "/webman/3rdparty/SynoWG/index.cgi";
const socketPath = path.join(directory,"browser.sock");
const server = net.createServer();
const timeout = setTimeout(() => {
  console.error("Browser guest timeout");
  process.exit(1);
}, 260000);

async function exercise(conn) {
  const lines = readline.createInterface({input:conn,crlfDelay:Infinity})[Symbol.asyncIterator]();
  let chain = Promise.resolve();
  let who = "a";
  let latest;
  const errors = [];
  const secrets = [randomBytes(32).toString("base64"), randomBytes(32).toString("base64")];
  async function read() {
    const item = await lines.next();
    if (item.done) throw new Error("Guest closed the test UART");
    // DSM's MCU driver uses ttyS1 for '-' control bytes on this kernel.
    // The CGI byte stream uses standard Base64, whose alphabet excludes '-'.
    return item.value.replaceAll("-","");
  }
  function exchange(message, nextStage) {
    chain = chain.then(async () => {
      conn.write(message + "\n");
      const value = await read();
      if (!nextStage) return value;
      assert.equal(value,"OK");
      return await ready(nextStage);
    });
    return chain;
  }
  async function ready(expected) {
    // The R1000 kernel can write an MCU reset byte to the second UART at boot.
    const [kind, stage, key] = (await read()).replace(/^.*?READY /,"READY ").trim().split(" ");
    assert.equal(kind,"READY");
    assert.equal(stage,expected);
    console.log("Stage",stage);
    return key;
  }
  async function cgi(route) {
    const req = route.request();
    const url = new URL(req.url());
    if (url.origin !== origin) return route.abort();
    if (url.pathname === "/webman/3rdparty/SynoWG/images/icon_64.png") {
      return route.fulfill({path:path.join(directory,"root/fixture/target/ui/images/icon_64.png"),contentType:"image/png"});
    }
    if (url.pathname !== script) return route.abort();
    const asset = url.searchParams.get("asset") || "-";
    const payload = req.postDataBuffer();
    if (req.method() === "POST") {
      assert.equal(req.headers()["x-synowg"],"1");
      assert.equal(req.headers()["origin"],origin);
    }
    const data = await exchange(["http",who,req.method(),asset,payload?.toString("base64")||"-"].join(" "));
    assert.ok(data.startsWith("CGI "),"Bad UART framing, prefix "+JSON.stringify(data.slice(0,10)));
    const response = Buffer.from(data.slice(4),"base64").toString("utf8");
    const end = response.indexOf("\r\n\r\n");
    assert.ok(end > 0,"Missing CGI response headers in "+response.length+" characters");
    const headers = {};
    for (const item of response.slice(0,end).split("\r\n")) {
      const i = item.indexOf(":");
      headers[item.substring(0,i).toLowerCase()] = item.slice(i+1).trim();
    }
    const status = Number.parseInt(headers.status || "200",10);
    delete headers.status;
    const body = response.slice(end+4);
    assert.equal(headers["cache-control"],"no-store");
    if (req.method() === "POST" && status === 200) {
      const action = req.postDataJSON().action;
      const reply = JSON.parse(body);
      assert.ok(!/PrivateKey|PresharedKey/i.test(body));
      assert.ok(!secrets.some(key => body.includes(key)), "secret in CGI response");
      if (action === "status") latest = reply;
      else console.log("Operation",action,reply.ok ? "OK" : reply.code || "rejected");
    }
    await route.fulfill({status,headers,body});
  }
  await ready({gui:"setup",gui2:"disable",guirevoke:"revoke"}[phase]);
  const browser = await chromium.launch({
    executablePath:process.env.CHROMIUM || "/usr/bin/chromium",
    args:["--disable-background-networking","--no-first-run","--disable-dev-shm-usage"]
  });
  try {
    const context = await browser.newContext({
      viewport:{width:1280,height:920}, locale:"zh-TW", serviceWorkers:"block",
      permissions:["clipboard-read","clipboard-write"]
    });
    const page = await context.newPage();
    page.setDefaultTimeout(18000);
    await page.route("**/*",route => cgi(route).catch(async err => {
      errors.push(err.message);
      await route.abort().catch(() => {});
    }));
    page.on("pageerror",error => errors.push(error.message));
    const button = (name,scope=page) => scope.getByRole("button",{name,exact:true});
    const input = name => page.locator('dialog [name="' + name + '"]');
    const dialog = page.locator("dialog");
    const boot = page.getByRole("checkbox",{name:"Start at boot"});
    const language = page.locator("#language");
    const picture = file => page.screenshot({path:path.join(directory,file+".png"),fullPage:true});
    const entered = async () => {
      await page.goto(origin + script, {waitUntil:"domcontentloaded"});
      await page.waitForFunction(() => document.querySelector(".brand img")?.naturalWidth === 64);
      await page.waitForSelector('main[aria-busy="false"]');
    };
    const readyUI = async () => {
      await page.waitForFunction(() => document.body.getAttribute("aria-busy") !== "true");
    };
    const sessionExpired = async () => {
      who = "expired";
      await page.getByText("Sign in again with a DSM administrator account", {exact:false}).waitFor();
      assert.equal(await page.locator("main code, main button, dialog input").count(),0);
    };
    try {
      await entered();
      if (phase === "gui") {
        await page.getByRole("heading",{name:"初始化 WireGuard"}).waitFor();
        await page.getByText("DS723+ · r1000 · DSM 7.4.1-90080-2 x86_64 4.4.302+").waitFor();
        assert.equal(await page.locator("nav button").count(),0);
        assert.equal(await page.locator(".setup pre").nth(1).innerText(),
            fs.readFileSync("artifacts/authorize.sh","utf8").trim());
        await picture("initialize");
        await language.selectOption("zh-Hans");
        await page.getByText("核对发布版本与摘要").waitFor();
        await language.selectOption("en");
        await page.getByText("Check the release and digest").waitFor();
        const serverKey = await exchange("done","configure");
        assert.match(serverKey,/^[A-Za-z0-9+/]{43}=$/);
        await button("New tunnel").click();
        await input("name").fill("wg0");
        await input("addresses").fill("10.77.0.2/32");
        await input("mtu").fill("1392");
        await button("Save profile").click();
        await page.getByText("NAS public key",{exact:true}).waitFor();
        assert.ok(await boot.isDisabled());
        await button("Copy").nth(1).click();
        const snippet = await page.evaluate(() => navigator.clipboard.readText());
        const key = snippet.match(/PublicKey = ([A-Za-z0-9+/]{43}=)/)?.[1];
        assert.ok(key && snippet.includes("AllowedIPs = 10.77.0.2/32"));
        assert.equal(await exchange("pair "+key),"OK");
        await button("Edit").click();
        await button("Add peer").click();
        await input("public").fill(serverKey);
        await input("allowed").fill("10.77.0.1/32, 10.77.0.3/32");
        await input("endpoint").fill("server.test:51820");
        assert.equal(await input("keepalive").inputValue(),"25");
        await input("target").fill("10.77.0.1");
        await picture("peer-editor");
        await button("Save profile").click();
        await page.getByText("server.test:51820",{exact:true}).waitFor();
        await button("Connect now").click();
        await dialog.getByText("route 10.77.0.3/32",{exact:false}).waitFor();
        await button("Connect now",dialog).click();
        await button("Test service").click();
        await page.getByText("Reachable",{exact:true}).waitFor();
        assert.ok(await boot.isDisabled());
        await button("Confirm changes").click();
        await boot.check();
        await readyUI();
        await page.waitForFunction(() => state.interfaces[0].enabled);
        const tunnel = latest.interfaces[0];
        assert.ok(tunnel.type==="wireguard" && tunnel.up && tunnel.enabled && tunnel.verified);
        assert.equal(tunnel.service.result,"reachable");
        assert.ok(tunnel.peers[0].handshake && tunnel.peers[0].rx && tunnel.peers[0].tx);
        await button("Encrypted backup").click();
        await page.locator("#notice").getByText(/sign back in/i).waitFor();
        who = "b";
        await button("Encrypted backup").click();
        await button("Restore").waitFor();
        await button("Edit").click();
        await input("mtu").fill("1388");
        await button("Save profile").click();
        await page.waitForFunction(() => state.interfaces[0].draft);
        assert.equal(latest.interfaces[0].live.mtu,1392);
        assert.equal(latest.interfaces[0].config.mtu,1388);
        await button("Restore").click();
        await page.locator("#notice").getByText(/sign back in/i).waitFor();
        who = "a";
        await button("Restore").click();
        await page.waitForFunction(() => !state.interfaces[0].draft);
        assert.equal(latest.interfaces[0].config.mtu,1392);
        assert.ok(latest.interfaces[0].enabled && latest.interfaces[0].up);

        // Files exist only in browser memory. The first contains a forbidden hook.
        const profile = ["[Interface]", "Address = 10.78.0.2/32", "PrivateKey = "+secrets[0],
          "DNS = 10.78.0.1", "Table = off", "[Peer]", "PublicKey = "+serverKey, "PresharedKey = "+secrets[1],
          "AllowedIPs = 10.78.0.1/32", "Endpoint = server.test:51820", "PersistentKeepalive = 25"].join("\n");
        const upload = async raw => {
          await input("file").setInputFiles({name:"wg2.conf",mimeType:"text/plain",buffer:Buffer.from(raw)});
          await button("Save profile").click();
        };
        await button("Import .conf").click();
        await input("name").fill("wg2");
        await input("target").fill("10.78.0.1");
        await upload(profile.replace("[Interface]","[Interface]\nPostUp = false"));
        await dialog.locator(".feedback").getByText(/unsupported interface field or hook/i).waitFor();
        await readyUI();
        assert.equal(latest.interfaces.length,1);
        await upload(profile);
        await page.getByRole("heading",{name:"wg2",exact:true}).waitFor();
        assert.equal(latest.interfaces.length,2);
        assert.ok(await boot.isDisabled());
        const downloading = page.waitForEvent("download");
        await button("Export without secrets").click();
        const saved = fs.readFileSync(await (await downloading).path(),"utf8");
        assert.ok(saved.includes("PublicKey = "+serverKey) && saved.includes("DNS = 10.78.0.1"));
        assert.ok(saved.includes("Table = off"));
        assert.ok(!/PrivateKey|PresharedKey/i.test(saved) && !secrets.some(key => saved.includes(key)));
        await readyUI();
        await button("Edit").click();
        assert.equal(await input("psk").inputValue(),"");
        const automatic = dialog.getByRole("checkbox",{name:"Add split routes for AllowedIPs"});
        assert.equal(await automatic.isChecked(),false);
        await automatic.check();
        await button("Add peer").click();
        await input("public").last().fill(key);
        await input("allowed").last().fill("10.78.0.3/32");
        await button("Save profile").click();
        await page.waitForFunction(() => state.interfaces[1]?.config.peers.length === 2);
        assert.equal(latest.interfaces[1].config.noRoutes,false);
        await button("Edit").click();
        await button("Remove peer").last().click();
        await button("Save profile").click();
        await page.waitForFunction(() => state.interfaces[1]?.config.peers.length === 1);
        const beforeClear = latest.interfaces[1].revision;
        await button("Clear PSK").click();
        await readyUI();
        assert.notEqual(latest.interfaces[1].revision,beforeClear);
        assert.ok(latest.interfaces[1].draft);
        await button("Restore last working profile").click();
        await page.waitForFunction(() => !state.interfaces[1]?.draft);
        assert.equal(latest.interfaces[1].config.noRoutes,true);
        await button("Delete tunnel permanently").click();
        await input("word").fill("PURGE");
        await dialog.locator("button[type=submit]").click();
        await dialog.locator(".feedback").getByText(/sign back in/i).waitFor();
        who = "b";
        await dialog.locator("button[type=submit]").click();
        await page.waitForFunction(() => state.interfaces.length === 1);
        await button("Diagnostics").click();
        await dialog.getByText(/wireguard\.ko 1\.0\.20220627/).waitFor();
        await button("Close",dialog).click();
        await button("Event log").click();
        await dialog.getByText(/wg2 remove ok/).waitFor();
        await button("Close",dialog).click();
        await button("Test service").click();
        await readyUI();
        await page.getByText("Reachable",{exact:true}).waitFor();
        console.log("Verified encrypted restore, .conf import, secret redaction, multiple tunnels, peer changes and deletion");
        await language.selectOption("zh-Hant");
        await picture("connected");
        await page.setViewportSize({width:390,height:844});
        await picture("mobile");
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
        await language.selectOption("en");
        await sessionExpired();
        console.log("Verified three locales, boot restriction, live peer data, reauthentication and session expiry");
      } else if (phase === "gui2") {
        await language.selectOption("en");
        assert.ok(await boot.isChecked());
        await boot.uncheck();
        await page.waitForFunction(() => !state.interfaces[0].enabled);
        assert.ok(latest.interfaces[0].up);
        console.log("Disabled boot without disconnecting the current tunnel");
      } else {
        await language.selectOption("en");
        await button("Helper").click();
        const purge = dialog.getByRole("button",{name:/purge|erase|delete all/i}).last();
        await purge.click();
        await input("word").fill("PURGE");
        await dialog.locator("button[type=submit]").click();
        await dialog.locator(".feedback").getByText(/sign back in/i).waitFor();
        who = "b";
        await dialog.locator("button[type=submit]").click();
        await page.getByRole("heading",{name:"Initialize WireGuard"}).waitFor();
        await page.waitForFunction(() => state.code === "INITIALIZE");
        console.log("Verified explicit deletion and removal of the privileged service");
      }
      assert.deepEqual(errors,[]);
    } catch (error) {
      await picture(phase+"-failure").catch(()=>{});
      console.error(errors.join("\n"));
      throw error;
    }
    await context.close();
    assert.equal(await exchange("done"),"OK");
    console.log("Browser",browser.version(),phase,"PASS");
  } finally {
    await browser.close();
  }
}

server.once("connection",conn => {
  server.close();
  exercise(conn).catch(error=>{
    if (!conn.destroyed) conn.write("abort\n");
    console.error(error);
    process.exitCode=1;
  }).finally(()=>{
    clearTimeout(timeout);
    conn.end();
  });
});
server.listen(socketPath);
