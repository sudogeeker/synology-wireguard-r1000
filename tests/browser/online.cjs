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
        const button = (name, scope = page) => scope.getByRole("button", {name, exact: true});
        const input = name => page.locator('dialog [name="' + name + '"]');
        const boot = page.getByRole("checkbox", {name: "Start at boot"});
        if (stage === "fresh") {
            assert.equal((await context.request.get(app)).status(), 403);
            await login("test-user");
            assert.equal((await context.request.get(app)).status(), 403);
            await login("test-denied");
            assert.equal((await context.request.get(app)).status(), 403);
        }
        await login("test-admin-a");
        const response = await page.goto(app);
        assert.equal(response.status(), 200);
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
            await button("Edit").click();
            await button("Add peer").click();
            await input("public").fill(fs.readFileSync(file("server.pub"), "utf8").trim());
            await input("allowed").fill("10.77.0.1/32, 10.77.0.3/32");
            await input("endpoint").fill("server.test:51820");
            await input("target").fill("10.77.0.1");
            await button("Save profile").click();
            await button("Connect now").click();
            await button("Connect now", page.locator("dialog")).click();
            await button("Test service").click();
            await page.getByText("Reachable", {exact:true}).waitFor();
            assert.ok(await boot.isDisabled());
            await button("Confirm changes").click();
            await boot.check();
            await page.waitForFunction(() => state.interfaces[0].enabled);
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
            console.log("SYNOWG TEST HTTPS GUI created, tested, confirmed, enabled and logged out");
        } else if (stage === "enable" || stage === "disable") {
            await boot.waitFor();
            const enabled = stage === "enable";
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
