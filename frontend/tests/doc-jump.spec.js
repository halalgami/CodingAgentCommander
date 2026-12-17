import { test, expect } from "@playwright/test";
import { docSrcdoc, DOC_SANDBOX } from "../src/lib/docs.js";

// Contents jump inside the reader's sandboxed srcdoc frame (Phase D Task 1).
// The reader frame is sandbox="" (no scripts, opaque origin) and its srcdoc
// inherits the APP's base URL, so a bare "#h-9" link resolves against the app
// and navigates the frame away (doc-viewer spec R2.1). These measure which
// script-free jump keeps the frame on the document, in both engines. Kept as a
// regression spec for the chosen mechanism (in-frame #h-n links under
// <base href="about:srcdoc">) and for the hazard it guards against.

const paras = Array.from({ length: 40 }, (_, i) => `<p>Paragraph ${i + 1} filler text that takes up some room.</p>`).join("");
const BODY = `${paras}<h2 id="h-9">Target</h2><p id-free class="x">SENTINEL-AFTER</p>${paras}`;
const BASE = '<base href="about:srcdoc">';

function withHead(srcdoc, extra) {
  return srcdoc.replace("<head>", `<head>${extra}`);
}

async function mount(page, srcdoc) {
  await page.goto("/");
  await page.evaluate(({ srcdoc, sandbox }) => {
    document.body.innerHTML = "";
    const f = document.createElement("iframe");
    f.setAttribute("sandbox", sandbox);
    f.style.cssText = "position:fixed;top:0;left:0;width:800px;height:400px;border:0";
    f.id = "docf";
    f.srcdoc = srcdoc;
    document.body.appendChild(f);
  }, { srcdoc, sandbox: DOC_SANDBOX });
  await page.waitForTimeout(300);
}

function docFrame(page) {
  return page.frames().find((f) => f !== page.mainFrame());
}

async function stillOnDoc(page) {
  const f = docFrame(page);
  if (!f) return false;
  try { return (await f.locator("text=SENTINEL-AFTER").count()) === 1; } catch { return false; }
}

async function headingAtTop(page) {
  const f = docFrame(page);
  const box = await f.locator("#h-9").boundingBox();
  return box !== null && Math.abs(box.y) <= 4;
}

// Measured and rejected (D-E11): <meta http-equiv="refresh" content="0;url=#h-9">
// under the same base stays on the document but never scrolls, in Chromium and
// WebKit alike (sandbox="" sets the sandboxed-automatic-features flag).

test("in-frame #h-n link with about:srcdoc base jumps without leaving the document", async ({ page }) => {
  const doc = withHead(docSrcdoc(`<nav><a id="go" href="#h-9">Target</a></nav>${BODY}`, "", {}), BASE);
  await mount(page, doc);
  await docFrame(page).locator("a").first().click();
  await page.waitForTimeout(500);
  const on = await stillOnDoc(page);
  const top = on && (await headingAtTop(page));
  test.info().annotations.push({ type: "result", description: `in-frame-nav: onDoc=${on} atTop=${top}` });
  expect(on).toBe(true);
  expect(top).toBe(true);
});

// Control: without the base, the same link DOES leave the document. This is
// what makes the base the thing that keeps the jump safe.
test("control: a #h-n link without the base navigates away from the document", async ({ page }) => {
  const doc = docSrcdoc(`<nav><a href="#h-9">Target</a></nav>${BODY}`, "", {});
  await mount(page, doc);
  await docFrame(page).locator("a").first().click();
  await page.waitForTimeout(500);
  const on = await stillOnDoc(page);
  test.info().annotations.push({ type: "result", description: `control(no base): onDoc=${on}` });
  expect(on).toBe(false);
});
