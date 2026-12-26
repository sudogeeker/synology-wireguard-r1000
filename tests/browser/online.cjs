"use strict";

// Uses the isolated HTTPS server, the actual packaged CGI and synthetic DSM logins.
const {chromium} = require("playwright-core");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const {setTimeout: delay} = require("node:timers/promises");

const [stage, directory] = process.argv.slice(2);
const origin = "https://192.0.2.1:5001";
const app = origin + "/webman/3rdparty/SynoWG/index.cgi";
const file = name => path.join(directory, name);

async function waitFile(name) {
    for (let i = 0; i < 180; i++) {
        if (fs.existsSync(file(name))) return;
        await delay(500);
    }
    throw new Error("Missing lab stage " + name);
}

async function exercise() {
    assert.ok(fs.existsSync("/run/synowg-e2e"), "private network namespace required");
    const browser = await chromium.launch({
        executablePath: process.env.CHROMIUM,
        args: ["--disable-background-networking", "--no-first-run", "--disable-dev-shm-usage"]
    });
    try {
        const context = await browser.newContext({
            locale: "en-US", permissions: ["clipboard-write", "clipboard-read"],
            ignoreHTTPSErrors: true, serviceWorkers: "block"
        });
        const login = value => context.addCookies([{name: "id", value, url: origin, secure: true, httpOnly: true}]);
        const page = await context.newPage();
        page.setDefaultTimeout(40000);
        const errors = [];
        page.on("pageerror", error => errors.push(error.message));
        let logins = 0;
        let bootstraps = 0;
        let posts = 0;
        page.on("request", request => {
            const url = new URL(request.url());
            const headers = request.headers();
            if (url.href.includes("synthetic-token") || /synotoken=/i.test(url.search)) errors.push("token in URL");
            if (url.pathname === "/webman/login.cgi") {
                logins++;
                if (url.search !== "?enable_syno_token=yes" || headers["x-syno-token"]) errors.push("login request");
                return;
            }
            if (url.pathname !== new URL(app).pathname) return;
            if (url.search === "?bootstrap=1") bootstraps++;
            else if (request.method() === "POST") posts++;
            else return;
            if (headers["x-synowg"] !== "1" || !headers["x-syno-token"]) errors.push("missing DSM header");
        });
        const button = (name, scope = page) => scope.getByRole("button", {name, exact: true});
        const input = name => page.locator('dialog [name="' + name + '"]');
        const boot = page.getByRole("checkbox", {name: "Start at boot"});
        if (stage === "fresh") {
            assert.equal((await context.request.get(app)).status(), 403);
            for (const identity of ["test-user", "test-denied"]) {
                await login(identity);
                await page.goto(app);
                await page.getByText(/Sign in again with a DSM administrator/).waitFor();
                assert.equal(await page.locator("main button, nav button, main pre").count(), 0);
            }
            await login("test-admin-a");
            await page.route("**/webman/login.cgi?*", route =>
                route.fulfill({contentType:"application/json", body:'{"success":false}'}), {times:1});
            await page.goto(app);
            await page.getByText(/DSM session verification failed/).waitFor();
            assert.equal(posts, 0);
            assert.equal(bootstraps, 2);
            console.log("SYNOWG TEST anonymous, non-admin, denied ACL and absent DSM token rejected before any status call");
        }
        logins = bootstraps = 0;
        await login("test-admin-a");
        const response = await page.goto(app);
        assert.equal(response.status(), 200);
        const shell = await response.text();
        assert.ok(!shell.includes("sudo /bin/sh") && !shell.includes("synthetic-token") && !shell.includes("master.key"));
        await page.waitForSelector('main[aria-busy="false"]');
        assert.equal(logins, 1);
        assert.equal(bootstraps, 1);
        assert.ok(posts > 0);
        assert.ok(await page.evaluate(() => ![document.documentElement.outerHTML, JSON.stringify(localStorage),
            JSON.stringify(sessionStorage), document.cookie].some(s => s.includes("synthetic-token"))));
        console.log("SYNOWG TEST HTTPS DSM challenge, token-bearing home and status succeeded");
        if (stage === "fresh") {
            await page.getByRole("heading", {name: "Initialize WireGuard"}).waitFor();
            assert.equal(await page.locator(".setup pre").nth(1).innerText(),
                fs.readFileSync("artifacts/authorize.sh","utf8").trim());
            fs.writeFileSync(file("initialize"), "");
            await waitFile("closed");
            await button("New tunnel").click();
            await input("name").fill("wg0");
            await input("addresses").fill("10.77.0.2/32");
            await input("mtu").fill("1392");
            await button("Save profile").click();
            await button("Copy").nth(1).click();
            const snippet = await page.evaluate(() => navigator.clipboard.readText());
            const publicKey = snippet.match(/PublicKey = ([A-Za-z0-9+/]{43}=)/)?.[1];
            assert.ok(publicKey && snippet.includes("10.77.0.2/32"));
            fs.writeFileSync(file("nas.pub"), publicKey);
            await waitFile("paired");
            await button("Add peer").click();
            await input("public").fill(fs.readFileSync(file("server.pub"), "utf8").trim());
            await input("allowed").fill("10.77.0.1/32, 10.77.0.3/32");
            assert.equal(await input("port").inputValue(), "");
            assert.equal(await input("endpoint").inputValue(), "");
            await input("endpoint").fill("server.test:51820");
            assert.equal(await input("keepalive").inputValue(), "25");
            assert.equal(await input("target").count(), 0);
            await button("Save profile").click();
            await button("Connect now").click();
            await button("Connect now", page.locator("dialog")).click();
            await page.waitForFunction(() => state.interfaces[0].peers?.[0]?.state === "recent");
            assert.equal(await button("Confirm changes").count(), 0);
            assert.ok(await page.evaluate(() => !state.interfaces[0].service.at && !state.interfaces[0].config.target));
            await button("Auto port change · Off").click();
            await input("minutes").fill("7");
            await button("Save",page.locator("dialog")).click();
            await page.waitForFunction(() => state.interfaces[0].watchdogMinutes === 7);
            await boot.check();
            await page.waitForFunction(() => state.interfaces[0].enabled);
            assert.ok(await page.evaluate(() => {
                const s = state.interfaces[0];
                return s.config.listenPort === 0 && s.listenPort > 0 &&
                    document.querySelector("#udp-port").textContent === "UDP " + s.listenPort;
            }));
            // Send a full-sized but untrusted upload. It must traverse the same
            // HTTPS CGI path as a real update without disturbing the live tunnel.
            const version = await page.evaluate(() => state.version);
            await button("Helper").click();
            const invalid = Buffer.alloc(fs.statSync("artifacts/synowg").size);
            invalid.write("invalid update\n");
            await input("update").setInputFiles({name:"invalid.swu", mimeType:"application/octet-stream", buffer:invalid});
            const submit = page.locator("dialog button[type=submit]");
            await submit.click();
            await page.locator("dialog .feedback").getByText(/sign back in/i).waitFor();
            await login("test-admin-b");
            await submit.click();
            await page.locator("dialog .feedback").getByText(/untrusted, incompatible or outdated update/i).waitFor();
            await button("Close",page.locator("dialog")).click();
            assert.ok(await page.evaluate(v => state.version === v && state.interfaces[0].up,version));
            console.log("SYNOWG TEST HTTPS GUI required a second login and rejected an untrusted update");
            await context.clearCookies();
            await page.getByText(/Sign in again with a DSM administrator/).waitFor();
            console.log("SYNOWG TEST HTTPS GUI created, observed handshake, set watchdog, enabled boot and logged out without service test");
        } else if (stage === "enable" || stage === "disable") {
            await boot.waitFor();
            const enabled = stage === "enable";
            assert.ok(await page.evaluate(() => state.interfaces[0].watchdogMinutes === 7));
            assert.equal(await boot.isChecked(), !enabled);
            await boot.setChecked(enabled);
            await page.waitForFunction(value => state.interfaces[0].enabled === value,enabled);
            console.log("SYNOWG TEST HTTPS GUI " + stage + "d boot");
        } else {
            assert.equal(stage, "revoke");
            await button("Helper").click();
            await page.locator("dialog").getByRole("button", {name:/erase all/i}).click();
            await input("word").fill("PURGE");
            const submit = page.locator("dialog button[type=submit]");
            await submit.click();
            await page.locator("dialog .feedback").getByText(/sign back in/i).waitFor();
            await login("test-admin-b");
            await submit.click();
            await page.getByRole("heading", {name: "Initialize WireGuard"}).waitFor();
            await page.waitForFunction(() => state.code === "INITIALIZE");
            console.log("SYNOWG TEST HTTPS GUI reauthenticated and revoked");
        }
        assert.deepEqual(errors, []);
        await context.close();
    } finally {
        await browser.close();
    }
}

exercise().catch(error => {
    console.error(error);
    process.exitCode = 1;
});
