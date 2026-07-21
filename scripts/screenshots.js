#!/usr/bin/env node
/**
 * Captures product screenshots of the real console, in light and dark, at 2x.
 *
 *   CONSOLE=http://localhost:3000 \
 *   CDP_EMAIL=admin@cdp.local CDP_PASSWORD=admin \
 *   node scripts/screenshots.js
 *
 * Output: docs/assets/screenshots/<tab>-<theme>.png
 *
 * Why this exists: marketing and docs images drift from the product the moment
 * they are captured by hand. These are generated from the running console, so
 * re-running the script after a UI change refreshes every asset. It doubles as
 * a smoke test — it fails if a tab throws or never renders.
 */
const fs = require("node:fs");
const path = require("node:path");
const puppeteer = require("puppeteer-core");

const CONSOLE = process.env.CONSOLE || "http://localhost:3000";
const EMAIL = process.env.CDP_EMAIL || "admin@cdp.local";
const PASSWORD = process.env.CDP_PASSWORD || "admin";
const CHROME = process.env.CHROME || "/usr/bin/google-chrome";
// admin@cdp.local is an operator; set CDP_OPERATOR=0 for a workspace user.
const OPERATOR = process.env.CDP_OPERATOR !== "0";
const OUT = process.env.OUT || path.join(__dirname, "..", "docs", "assets", "screenshots");
// Tabs worth showing publicly. Audit/Settings are intentionally excluded —
// they carry account data that has no place in marketing assets.
const TABS = ["Overview", "Segments", "Campaigns", "Journeys", "Analytics", "Profiles"];

const wait = (ms) => new Promise((r) => setTimeout(r, ms));

(async () => {
  fs.mkdirSync(OUT, { recursive: true });
  const browser = await puppeteer.launch({
    executablePath: CHROME,
    headless: "new",
    args: ["--no-sandbox", "--force-color-profile=srgb"],
  });

  const results = [];
  let failures = 0;

  for (const theme of ["light", "dark"]) {
    const page = await browser.newPage();
    await page.setViewport({ width: 1440, height: 900, deviceScaleFactor: 2 });
    const errors = [];
    page.on("pageerror", (e) => errors.push(String(e)));

    // Pin the theme before first paint so we never capture a flash.
    await page.evaluateOnNewDocument((t) => {
      try {
        localStorage.setItem("cdp-theme", t);
      } catch {}
    }, theme);

    await page.goto(CONSOLE, { waitUntil: "domcontentloaded" });
    await wait(1200);

    // Log in if the login screen is showing. The form defaults to workspace
    // (tenant-user) mode; operator accounts need the mode toggle first.
    const needsLogin = await page.$('input[type="password"]');
    if (needsLogin) {
      if (OPERATOR) {
        await page.evaluate(() => {
          const t = [...document.querySelectorAll("button")].find(
            (b) => b.innerText.trim() === "Operator login",
          );
          if (t) t.click();
        });
        await wait(400);
      }
      await page.type('input[type="email"]', EMAIL);
      await page.type('input[type="password"]', PASSWORD);
      await Promise.all([page.click('button[type="submit"]'), wait(3000)]);
      const stillOut = await page.$('input[type="password"]');
      if (stillOut) {
        const msg = await page.evaluate(() => document.body.innerText.slice(0, 200));
        throw new Error(`login failed: ${msg.replace(/\n+/g, " | ")}`);
      }
    }

    // Operators must pick a workspace before panels render.
    const picked = await page.evaluate(() => {
      const b = document.querySelector("aside nav button");
      if (b) {
        b.click();
        return b.textContent.trim();
      }
      return null;
    });
    if (picked) await wait(1500);

    for (const tab of TABS) {
      const clicked = await page.evaluate((label) => {
        const btn = [...document.querySelectorAll("button")].find(
          (b) => b.innerText.trim().toLowerCase() === label.toLowerCase(),
        );
        if (btn) btn.click();
        return Boolean(btn);
      }, tab);
      if (!clicked) {
        console.log(`  MISS  ${tab} (${theme}) — tab not found`);
        failures++;
        continue;
      }
      await wait(1800); // let data land and motion settle
      const file = path.join(OUT, `${tab.toLowerCase().replace(/[^a-z0-9]+/g, "-")}-${theme}.png`);
      await page.screenshot({ path: file });
      results.push(path.basename(file));
      console.log(`  ok    ${path.basename(file)}`);
    }

    if (errors.length) {
      console.log(`  page errors (${theme}):`, errors.slice(0, 3));
      failures += errors.length;
    }
    await page.close();
  }

  await browser.close();
  console.log(`\n${results.length} screenshots -> ${OUT}`);
  if (failures) {
    console.log(`${failures} problem(s) encountered`);
    process.exit(1);
  }
})();
