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
        await button("New tunnel").waitFor();
        await picture("empty");
        await button("New tunnel").click();
        await input("name").fill("wg0");
        await input("addresses").fill("10.77.0.2/32");
        await input("mtu").fill("1392");
        assert.equal(await input("port").inputValue(),"");
        assert.equal(await input("port").getAttribute("required"),null);
        await picture("create");
        await button("Save profile").click();
        await page.getByText("NAS public key",{exact:true}).waitFor();
        assert.ok(await boot.isDisabled());
        await button("Copy").nth(1).click();
        const snippet = await page.evaluate(() => navigator.clipboard.readText());
        const key = snippet.match(/PublicKey = ([A-Za-z0-9+/]{43}=)/)?.[1];
        assert.ok(key && snippet.includes("AllowedIPs = 10.77.0.2/32"));
        assert.equal(await exchange("pair "+key),"OK");
        await button("Add peer").click();
        await input("public").fill(serverKey);
        await input("allowed").fill("10.77.0.1/32, 10.77.0.3/32");
        assert.equal(await input("endpoint").getAttribute("required"),null);
        assert.equal(await input("endpoint").inputValue(),"");
        await input("endpoint").fill("server.test:51820");
        assert.equal(await input("keepalive").inputValue(),"25");
        await input("endpoint").clear();
        assert.equal(await input("keepalive").inputValue(),"");
        await button("Save profile").click();
        await page.getByText("Dynamic",{exact:true}).waitFor();
        await button("Connect now").click();
        assert.equal(await input("target").count(),0);
        await dialog.getByText("route 10.77.0.3/32",{exact:false}).waitFor();
        await button("Connect now",dialog).click();
        await page.waitForFunction(() => state.interfaces[0].up);
        await readyUI();
        const passive = latest.interfaces[0];
        assert.ok(passive.up && passive.listenPort > 0 && !passive.config.listenPort);
        assert.equal(passive.config.peers[0].endpoint,undefined);
        assert.equal(passive.peers[0].state,"never");
        assert.equal(await page.locator("#udp-port").innerText(),"UDP "+passive.listenPort);
        assert.equal(await page.locator("#last").innerText(),"No handshake");
        assert.equal(await button("Confirm changes").count(),0);
        assert.ok(!("pending" in passive) && !("canRollback" in passive));
        assert.ok(await boot.isDisabled());
        await button("Auto port change · Off").click();
        assert.equal(await input("minutes").inputValue(),"0");
        await input("minutes").fill("-1");
        assert.ok(!await input("minutes").evaluate(el => el.checkValidity()));
        await button("5 min",dialog).click();
        await button("Save",dialog).click();
        await button("Auto port change · 5 min").waitFor();
        assert.equal(latest.interfaces[0].listenPort,passive.listenPort);
        assert.equal(await exchange("inbound "+passive.listenPort),"OK");
        await page.waitForFunction(() => state.interfaces[0].verified);
        assert.ok(!await boot.isDisabled());
        assert.equal(latest.interfaces[0].config.target,undefined);
        assert.equal(latest.interfaces[0].service.at,0);
        await button("Test service").click();
        assert.equal(await input("target").inputValue(),"10.77.0.1");
        await button("Test service",dialog).click();
        await page.getByText("Reachable",{exact:true}).waitFor();
        assert.ok(latest.interfaces[0].peers[0].rx && latest.interfaces[0].peers[0].tx);
        await button("Edit").click();
        assert.equal(await input("port").inputValue(),"");
        assert.equal(await input("endpoint").inputValue(),"");
        assert.equal(await input("target").count(),0);
        console.log("SynoWG GUI verified a blank Endpoint and ListenPort, inbound handshake, transfer and editable auto port");
        await input("endpoint").fill("server.test:51820");
        await input("keepalive").fill("25");
        await picture("peer-editor");
        await button("Save profile").click();
        await button("Apply changes").click();
        await button("Connect now",dialog).click();
        await page.getByText("server.test:51820",{exact:true}).waitFor();
        await page.waitForFunction(() => state.interfaces[0].verified);
        await boot.check();
        await readyUI();
        await page.waitForFunction(() => state.interfaces[0].enabled);
        const tunnel = latest.interfaces[0];
        assert.ok(tunnel.type==="wireguard" && tunnel.up && tunnel.enabled && tunnel.verified);
        assert.equal(tunnel.service.at,0);
        assert.equal(tunnel.watchdogMinutes,5);
        assert.ok(tunnel.peers[0].handshake && tunnel.peers[0].rx && tunnel.peers[0].tx);
        await button("Backups").click();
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
        await button("Backups").click();
        await button("Restore").click();
        await page.locator("#notice").getByText(/sign back in/i).waitFor();
        who = "a";
        await button("Restore").click();
        await page.waitForFunction(() => !state.interfaces[0].draft);
        assert.equal(latest.interfaces[0].config.mtu,1392);
        assert.ok(latest.interfaces[0].enabled && latest.interfaces[0].up);

        // Files exist only in browser memory. The first contains a forbidden hook.
        const profile = ["[Interface]", "Address = 10.78.0.2/32", "PrivateKey = "+secrets[0],
          "DNS = 10.78.0.1", "Table = off", "ListenPort =", "[Peer]", "PublicKey = "+serverKey, "PresharedKey = "+secrets[1],
          "AllowedIPs = 10.78.0.1/32", "Endpoint = # learn", "PersistentKeepalive = 25"].join("\n");
        const upload = async raw => {
          await input("file").setInputFiles({name:"wg2.conf",mimeType:"text/plain",buffer:Buffer.from(raw)});
          await button("Save profile").click();
        };
        await button("Import .conf").click();
        assert.equal(await input("target").count(),0);
        await upload(profile.replace("[Interface]","[Interface]\nPostUp = false"));
        await dialog.locator(".feedback").getByText(/unsupported interface field or hook/i).waitFor();
        await readyUI();
        assert.equal(latest.interfaces.length,1);
        await upload(profile);
        await page.getByRole("heading",{name:"wg2",exact:true}).waitFor();
        assert.equal(latest.interfaces.length,2);
        assert.ok(await boot.isDisabled());
        await button("Backups").click();
        const downloading = page.waitForEvent("download");
        await button("Export without secrets").click();
        const saved = fs.readFileSync(await (await downloading).path(),"utf8");
        assert.ok(saved.includes("PublicKey = "+serverKey) && saved.includes("DNS = 10.78.0.1"));
        assert.ok(saved.includes("Table = off"));
        assert.ok(!/Endpoint|ListenPort/.test(saved));
        assert.ok(!/PrivateKey|PresharedKey/i.test(saved) && !secrets.some(key => saved.includes(key)));
        await readyUI();
        await button("Edit").click();
        assert.equal(await input("psk").inputValue(),"");
        assert.equal(await input("port").inputValue(),"");
        assert.equal(await input("endpoint").inputValue(),"");
        await input("port").fill("51821");
        await input("endpoint").fill("server.test:51820");
        const automatic = dialog.getByRole("checkbox",{name:"Add split routes for AllowedIPs"});
        assert.equal(await automatic.isChecked(),false);
        await automatic.check();
        await button("Add peer",dialog).click();
        await input("public").last().fill(key);
        await input("allowed").last().fill("10.78.0.3/32");
        await button("Save profile").click();
        await page.waitForFunction(() => state.interfaces[1]?.config.peers.length === 2);
        assert.equal(latest.interfaces[1].config.noRoutes,false);
        assert.equal(latest.interfaces[1].config.listenPort,51821);
        assert.equal(latest.interfaces[1].config.peers[0].endpoint,"server.test:51820");
        assert.equal(latest.interfaces[1].config.peers[1].endpoint,undefined);
        await button("Edit").click();
        await input("port").clear();
        await input("endpoint").first().clear();
        await dialog.locator(".peer-edit summary").last().click();
        await button("Remove peer").last().click();
        await button("Save profile").click();
        await page.waitForFunction(() => state.interfaces[1]?.config.peers.length === 1);
        assert.equal(latest.interfaces[1].config.listenPort,0);
        assert.equal(latest.interfaces[1].config.peers[0].endpoint,undefined);
        const beforeClear = latest.interfaces[1].revision;
        await page.locator(".peer-row").click();
        await button("Clear PSK").click();
        await readyUI();
        assert.notEqual(latest.interfaces[1].revision,beforeClear);
        assert.ok(!latest.interfaces[1].draft);
        assert.equal(latest.interfaces[1].config.noRoutes,false);
        assert.equal(latest.interfaces[1].watchdogMinutes,0);
        assert.equal(await button("Restore last working profile").count(),0);
        await button("Backups").click();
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
        await button("Test service",dialog).click();
        await readyUI();
        await page.getByText("Reachable",{exact:true}).waitFor();
        console.log("Verified encrypted restore, .conf import, secret redaction, multiple tunnels, peer changes and deletion");
        await language.selectOption("zh-Hant");
        await picture("connected");
        await button("自動換埠 · 5 分鐘").click();
        await picture("watchdog");
        await button("取消",dialog).click();
        await page.setViewportSize({width:390,height:844});
        await picture("mobile");
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
        await language.selectOption("en");
        await sessionExpired();
        console.log("Verified three locales, boot restriction, live peer data, reauthentication and session expiry");
      } else if (phase === "gui2") {
        await language.selectOption("en");
        assert.ok(await boot.isChecked());
        await button("Auto port change · 5 min").click();
        await button("Off",dialog).click();
        await button("Save",dialog).click();
        await button("Auto port change · Off").waitFor();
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
