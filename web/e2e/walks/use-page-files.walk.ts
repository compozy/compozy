import type { Locator, Page } from "@playwright/test";

import {
  browserAgentRuntimeOptions,
  browserPageOnScreen,
  browserRowPage,
  browserStripTab,
  clickBrowserRow,
  sessionBrowser,
  startBrowserAgent,
  startBrowserTestSite,
  toolOutput,
  type BrowserTestSite,
} from "../fixtures/browser-agent";
import type { BrowserRuntime } from "../fixtures/runtime";
import {
  addressField,
  browserClient,
  openProject,
  selectPage,
  showPage,
  stripOrder,
  stripTab,
  stripTabs,
} from "./browser-steps";
import {
  arrives,
  onePagePdf,
  savedFile,
  startPdfSite,
  watchPageStreams,
} from "./use-page-files-steps";
import { expect, test } from "./walk";
import { createDeferred } from "@/test/event-recorder";

// Step 15 covers a lost connection only. After a reload of CompozyOS, a closed PDF can open again.
// This is intended: a web browser also shows a PDF address again after a reload.
const agentName = "checkout-reviewer";
const blue = "#1d4ed8";
const green = "#15803d";
const statement = "month,total\nJune,42\n";

test.use({ runtimeOptions: browserAgentRuntimeOptions(agentName) });

let site: BrowserTestSite;
test.beforeEach(async () => {
  site = await startBrowserTestSite();
});
test.afterEach(() => site.close());

const pdfPage = (browser: Locator) => browser.getByRole("region", { name: "receipt.pdf" });
const downloadsButton = (browser: Locator, count: number) =>
  browser.getByRole("button", { name: `Downloads (${count})` });

async function expectReceipt(browser: Locator): Promise<void> {
  const document = pdfPage(browser).getByRole("document", { name: "receipt.pdf" });
  await expect(document).toHaveAttribute("data-page-count", "1");
  await expect(document).toContainText("Receipt 42 EUR");
}

/** No message, no question and no alert came with the document. */
async function expectNoNotice(page: Page, browser: Locator): Promise<void> {
  await expect(page.locator("[data-sonner-toast]")).toHaveCount(0);
  await expect(page.getByRole("dialog").or(page.getByRole("alertdialog"))).toHaveCount(0);
  await expect(browser.getByRole("alert")).toHaveCount(0);
}

test("PDF in the page area", async ({ appPage, runtime, walk }) => {
  const pdf = onePagePdf("Receipt 42 EUR");
  const documents = await startPdfSite(pdf);
  try {
    const orders = browserRowPage(
      blue,
      `<a href="${documents.url("/receipt.pdf")}">Receipt</a>`,
      `<a href="/statement.csv">Statement</a>`
    );
    site.serve("/orders", orders);
    site.serve("/statement.csv", { file: statement });
    site.serve("/shipping", browserRowPage(green, `<p>Shipping</p>`));
    const workspaceId = await openProject(appPage, runtime);
    const streams = await watchPageStreams(appPage);
    const tabId = await browserClient(runtime, workspaceId).open(site.url("/orders"));
    const browser = await showPage(appPage, runtime, tabId);
    const receipt = pdfPage(browser);

    const canvas = await browserPageOnScreen(browser, blue);
    const area = await canvas.locator("..").boundingBox();
    await clickBrowserRow(canvas, 0);
    await walk.observe(
      "14 open a PDF link",
      "The document fills the page area, and no notice appears",
      appPage,
      async () => {
        await expectReceipt(browser);
        const box = await receipt.boundingBox();
        for (const side of ["x", "y", "width", "height"] as const) {
          expect(Math.abs((box?.[side] ?? 0) - (area?.[side] ?? 0)), side).toBeLessThan(2);
        }
        await expectNoNotice(appPage, browser);
      }
    );

    const sheetWidth = async () =>
      (await receipt.locator('[data-slot="file-pdf-preview-page"]').boundingBox())?.width ?? 0;
    const fitted = await sheetWidth();
    await receipt.getByRole("button", { name: "Zoom in" }).click();
    await walk.observe(
      "10 change the zoom",
      "The bar shows 125%, and the sheet is wider by one quarter",
      appPage,
      async () => {
        await expect(receipt.locator("output")).toHaveText("125%");
        await expect
          .poll(async () => Math.abs((await sheetWidth()) / fitted - 1.25))
          .toBeLessThan(0.05);
      }
    );

    await walk.observe(
      "10 select Download",
      "receipt.pdf saves with the bytes of the site",
      appPage,
      async () => {
        const [download] = await Promise.all([
          appPage.waitForEvent("download"),
          receipt.getByRole("button", { name: "Download", exact: true }).click(),
        ]);
        expect(download.suggestedFilename()).toBe("receipt.pdf");
        expect((await savedFile(download)).equals(pdf)).toBe(true);
      }
    );

    await receipt.getByRole("button", { name: "Close PDF" }).click();
    await walk.observe(
      "10 and 15 select Close PDF",
      "The document closes, and the page that opened it is visible",
      appPage,
      async () => {
        await expect(receipt).toHaveCount(0);
        await browserPageOnScreen(browser, blue);
        await expect(addressField(browser)).toHaveValue(site.url("/orders"));
      }
    );

    await walk.observe(
      "10 download a separate attachment",
      "statement.csv saves with its bytes, and no document opens",
      appPage,
      async () => {
        const page = await browserPageOnScreen(browser, blue);
        const [download] = await Promise.all([
          appPage.waitForEvent("download"),
          clickBrowserRow(page, 1),
        ]);
        expect(download.suggestedFilename()).toBe("statement.csv");
        expect((await savedFile(download)).toString()).toBe(statement);
        await expect(receipt).toHaveCount(0);
      }
    );

    const connection = await streams.reconnect(tabId);
    await walk.observe(
      "15 reconnect the tab",
      "The daemon names the closed document again, and the page stays visible",
      appPage,
      async () => {
        await browserPageOnScreen(browser, blue);
        await arrives(connection.documentNamed, "The name of the closed document");
        await expect(receipt).toHaveCount(0);
      }
    );

    await clickBrowserRow(await browserPageOnScreen(browser, blue), 0);
    await walk.observe("16 open the PDF again", "The document opens again", appPage, () =>
      expectReceipt(browser)
    );
    await addressField(browser).fill(site.url("/shipping"));
    await addressField(browser).press("Enter");
    await walk.observe(
      "16 navigate",
      "The document closes with its page, and the new page is visible",
      appPage,
      async () => {
        await browserPageOnScreen(browser, green);
        await expect(receipt).toHaveCount(0);
        await expect(addressField(browser)).toHaveValue(site.url("/shipping"));
        await expect(stripTabs(browser)).toContainText(["shipping"]);
      }
    );
  } finally {
    await documents.close();
  }
});

test("Downloads of the operator and of an agent", async ({ appPage, runtime, walk }) => {
  const invoice = "item,total\nshirt,42\n";
  const report = "r".repeat(2048);
  const prepared = createDeferred<{ file: string }>();
  site.serve("/statement.csv", prepared.promise);
  site.serve("/invoice.csv", { file: invoice });
  site.serve("/report.csv", { file: report });
  site.serve("/account", browserRowPage(blue, `<a href="/statement.csv">Statement</a>`));
  site.serve(
    "/exports",
    browserRowPage(green, `<a href="/invoice.csv">Invoice</a>`, `<a href="/report.csv">Report</a>`)
  );
  const saved: string[] = [];
  appPage.on("download", download => saved.push(download.suggestedFilename()));
  const workspaceId = await openProject(appPage, runtime);
  const streams = await watchPageStreams(appPage);
  const agent = await startBrowserAgent(appPage, runtime, workspaceId, agentName);
  try {
    const exports = await agent.open(site.url("/exports"), { reveal: true });
    const account = await browserClient(runtime, workspaceId).open(site.url("/account"), {
      session_id: agent.sessionId,
    });
    const browser = sessionBrowser(appPage, workspaceId, agent.sessionId);
    const loadingIcon = browserStripTab(browser, account).locator('svg[role="status"]');
    const list = appPage.getByRole("dialog", { name: "Downloads" });
    await selectPage(browser, account);

    const page = await browserPageOnScreen(browser, blue);
    await expect(loadingIcon).toHaveCount(0);
    await clickBrowserRow(page, 0);
    await walk.observe(
      "47 click a download link",
      "The tab shows the loading icon while the site prepares the file",
      appPage,
      () => expect(loadingIcon).toBeVisible()
    );
    const arrival = appPage.waitForEvent("download");
    prepared.resolve({ file: statement });
    const own = await arrival;
    await walk.observe(
      "47 the download starts",
      "The loading icon stops, and the original page stays visible",
      appPage,
      async () => {
        await expect(loadingIcon).toHaveCount(0);
        await browserPageOnScreen(browser, blue);
        await expect(addressField(browser)).toHaveValue(site.url("/account"));
      }
    );

    await downloadsButton(browser, 1).click();
    await walk.observe(
      "17 the download of the operator",
      "statement.csv saves once with its bytes, and Downloads shows it",
      appPage,
      async () => {
        expect((await savedFile(own)).toString()).toBe(statement);
        expect(saved).toEqual(["statement.csv"]);
        await expect(list.getByRole("listitem")).toHaveCount(1);
        await expect(list.getByRole("listitem")).toContainText(["statement.csv"]);
        await expect(list.getByRole("button", { name: "Save statement.csv" })).toHaveCount(0);
      }
    );
    await appPage.keyboard.press("Escape");
    await expect(list).toHaveCount(0);

    await streams.reconnect(account);
    await walk.observe(
      "17 reconnect the tab",
      "The file does not save again, and Downloads still has one file",
      appPage,
      async () => {
        await browserPageOnScreen(browser, blue);
        await expect(downloadsButton(browser, 1)).toBeVisible();
        expect(saved).toEqual(["statement.csv"]);
      }
    );

    await selectPage(browser, exports);
    const download = async (pathname: string) =>
      toolOutput(
        await agent.call("act", {
          tab_id: exports,
          action: "click",
          selector: `a[href="${pathname}"]`,
        })
      );
    await download("/invoice.csv");
    // A second navigation ends the first one, so each file arrives before the next click.
    await expect(downloadsButton(browser, 1)).toBeVisible();
    await download("/report.csv");
    await downloadsButton(browser, 2).click();
    const invoiceRow = list.getByRole("listitem").filter({ hasText: "invoice.csv" });
    const reportRow = list.getByRole("listitem").filter({ hasText: "report.csv" });
    await walk.observe(
      "17 an agent downloads two files",
      "The count is 2, each row has its name and size, and nothing saves",
      appPage,
      async () => {
        await expect(list.getByRole("listitem")).toHaveCount(2);
        await expect(invoiceRow).toContainText(`${invoice.length} B · Not saved yet`);
        await expect(reportRow).toContainText("2 KB · Not saved yet");
        expect(saved).toEqual(["statement.csv"]);
      }
    );

    await walk.observe(
      "17 save one file",
      "report.csv saves with its bytes, and invoice.csv still waits",
      appPage,
      async () => {
        const [file] = await Promise.all([
          appPage.waitForEvent("download"),
          reportRow.getByRole("button", { name: "Save report.csv" }).click(),
        ]);
        expect((await savedFile(file)).toString()).toBe(report);
        await expect(reportRow.getByRole("button")).toHaveCount(0);
        await expect(invoiceRow).toContainText("Not saved yet");
        await expect(invoiceRow.getByRole("button", { name: "Save invoice.csv" })).toBeEnabled();
        expect(saved).toEqual(["statement.csv", "report.csv"]);
      }
    );

    await list.getByRole("button", { name: "Clear list" }).click();
    await walk.observe(
      "17 select Clear list",
      "Downloads leaves the toolbar, and the file that waited does not save",
      appPage,
      async () => {
        await expect(browser.getByRole("button", { name: /^Downloads/ })).toHaveCount(0);
        await expect(list).toHaveCount(0);
        expect(saved).toEqual(["statement.csv", "report.csv"]);
      }
    );
  } finally {
    await agent.close();
  }
});

test("Links in the background", async ({ appPage, runtime, walk }) => {
  const frame = `<style>body{margin:0;background:${blue}}a{display:block;height:100vh;font:32px/2 sans-serif;text-align:center}</style>`;
  site.serve("/framed", `${frame}<a href="/returns">Returns</a>`);
  site.serve(
    "/home",
    browserRowPage(
      blue,
      `<a href="/terms">Terms</a>`,
      `<a href="/report" target="_blank" rel="noopener">Report</a>`,
      `<iframe src="/framed" style="display:block;width:100%;height:20vh;border:0"></iframe>`
    )
  );
  const workspaceId = await openProject(appPage, runtime);
  const client = browserClient(runtime, workspaceId);
  const home = await client.open(site.url("/home"));
  const orders = await client.open(site.url("/orders"));
  const browser = await showPage(appPage, runtime, home);
  await expect(stripTabs(browser)).toHaveCount(2);

  const links = [
    { name: "a normal link", pathname: "/terms" },
    { name: "a link with _blank and noopener", pathname: "/report" },
    { name: "a link in an iframe", pathname: "/returns" },
  ];
  async function openInBackground(
    step: string,
    row: number,
    options: Parameters<typeof clickBrowserRow>[2]
  ): Promise<void> {
    const { name, pathname } = links[row]!;
    await clickBrowserRow(await browserPageOnScreen(browser, blue), row, options);
    await walk.observe(
      `${step} ${name}`,
      `One new tab at ${pathname} is between the source and the second tab, and the source stays selected`,
      appPage,
      async () => {
        await expect(stripTabs(browser)).toHaveCount(3);
        const order = await stripOrder(browser);
        expect([order[0], order[2]]).toEqual([home, orders]);
        const opened = order[1] ?? "";
        await expect.poll(async () => (await client.find(opened))?.url).toBe(site.url(pathname));
        await expect(stripTab(browser, opened)).toHaveAccessibleName(
          new RegExp(`^${pathname.slice(1)}`)
        );
        await expect(stripTab(browser, home)).toHaveAttribute("aria-selected", "true");
        await expect(stripTabs(browser)).toHaveCount(3);
      }
    );
    // The next click starts with the same two tabs, also after a failed observation.
    const extra = (await client.list()).filter(({ tab_id: id }) => id !== home && id !== orders);
    await Promise.all(extra.map(tab => client.close(tab.tab_id)));
    await expect(stripTabs(browser)).toHaveCount(2);
    await selectPage(browser, home);
  }

  // E2E-009 proves the Control-click on a normal link.
  await openInBackground("41 Control-click", 1, { modifiers: ["Control"] });
  await openInBackground("41 Control-click", 2, { modifiers: ["Control"] });
  await openInBackground("42 middle click", 0, { button: "middle" });
  await openInBackground("42 middle click", 1, { button: "middle" });
  await openInBackground("42 middle click", 2, { button: "middle" });
});

// The line fills its row, so a click in the middle of the row is on the middle word.
const orderLine = `<p style="line-height:20vh">Order confirmed today</p>`;

const field = `<input aria-label="Quantity" style="display:block;box-sizing:border-box;width:100%;height:20vh;border:0;font:32px sans-serif">`;

/**
 * The clipboard proves the text of the page. The operator sees only a picture, so this waits for
 * the picture of the text in the first row. The caret of an empty field is left of the area.
 */
const expectFieldText = (browser: Locator) =>
  expect
    .poll(() =>
      browser.getByLabel("Browser page", { exact: true }).evaluate(element => {
        if (!(element instanceof HTMLCanvasElement)) return 0;
        const scale = element.width / element.getBoundingClientRect().width;
        const row = element.height / 5;
        const area = element
          .getContext("2d")
          ?.getImageData(8 * scale, row / 4, 64 * scale, row / 2).data;
        let ink = 0;
        for (let i = 0; area && i < area.length; i += 4) if ((area[i] ?? 255) < 128) ink++;
        return ink;
      })
    )
    .toBeGreaterThan(100);

const allowClipboard = (page: Page, runtime: BrowserRuntime) =>
  page.context().grantPermissions(["clipboard-read", "clipboard-write"], {
    origin: new URL(runtime.url("/")).origin,
  });

/** Shows a page with one row that nobody controls, in an app that can read the clipboard. */
async function showFreePage(appPage: Page, runtime: BrowserRuntime, row: string) {
  site.serve("/order", browserRowPage(blue, row));
  const workspaceId = await openProject(appPage, runtime);
  const tabId = await browserClient(runtime, workspaceId).open(site.url("/order"));
  const browser = await showPage(appPage, runtime, tabId);
  await allowClipboard(appPage, runtime);
  return browser;
}

const expectClipboard = (page: Page, text: string) =>
  expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(text);

test("Copy of one word", async ({ appPage, runtime, walk }) => {
  const browser = await showFreePage(appPage, runtime, orderLine);
  await clickBrowserRow(await browserPageOnScreen(browser, blue), 0, { clickCount: 2 });
  await appPage.keyboard.press("ControlOrMeta+c");
  await walk.observe(
    "45 double-click a word and copy",
    "The page selects one word, and the clipboard has only that word",
    appPage,
    () => expectClipboard(appPage, "confirmed")
  );
});

test("Keys straight after the first click", async ({ appPage, runtime, walk }) => {
  const browser = await showFreePage(appPage, runtime, field);
  // This click takes control. No wait comes between it and the keys.
  await clickBrowserRow(await browserPageOnScreen(browser, blue), 0);
  await appPage.keyboard.type("42 boxes");
  await appPage.keyboard.press("ControlOrMeta+a");
  await appPage.keyboard.press("ControlOrMeta+c");
  await walk.observe(
    "45 type straight after the first click on a free page",
    "The field has all the characters in order, and the clipboard has the same text",
    appPage,
    async () => {
      await expectClipboard(appPage, "42 boxes");
      await expectFieldText(browser);
    }
  );
});

test("Keys on a page that an agent used", async ({ appPage, runtime, walk }) => {
  site.serve("/order", browserRowPage(blue, field));
  const workspaceId = await openProject(appPage, runtime);
  const agent = await startBrowserAgent(appPage, runtime, workspaceId, agentName);
  try {
    const tabId = await agent.open(site.url("/order"), { reveal: true });
    for (const action of ["take", "release"]) {
      toolOutput(await agent.call("control", { tab_id: tabId, action }));
    }
    await allowClipboard(appPage, runtime);
    const browser = sessionBrowser(appPage, workspaceId, agent.sessionId);
    await clickBrowserRow(await browserPageOnScreen(browser, blue), 0);
    // The control strip appears and makes the page smaller while these keys arrive.
    const text = "42 boxes for the north warehouse";
    await appPage.keyboard.type(text, { delay: 25 });
    await appPage.keyboard.press("ControlOrMeta+a");
    await appPage.keyboard.press("ControlOrMeta+c");
    await walk.observe(
      "45 type straight after the first click on a page that an agent used",
      "The strip shows Return to agent, and the clipboard has all the characters in order",
      appPage,
      async () => {
        await expect(browser.getByRole("button", { name: "Return to agent" })).toBeVisible();
        await expectClipboard(appPage, text);
        await expectFieldText(browser);
      }
    );
  } finally {
    await agent.close();
  }
});

test("First drag on a free page", async ({ appPage, runtime, walk }) => {
  const browser = await showFreePage(appPage, runtime, orderLine);
  const canvas = await browserPageOnScreen(browser, blue);
  const box = await canvas.boundingBox();
  if (!box) throw new Error("The Browser page has no bounds.");
  // The press takes control. The drag starts and ends beside the text of the first row.
  const y = box.y + box.height / 10;
  await appPage.mouse.move(box.x + box.width * 0.02, y);
  await appPage.mouse.down();
  await appPage.mouse.move(box.x + box.width * 0.98, y, { steps: 12 });
  await appPage.mouse.up();
  await appPage.keyboard.press("ControlOrMeta+c");
  await walk.observe(
    "45 drag over a line as the first action on a free page",
    "The page selects the whole line, and the clipboard has the line",
    appPage,
    () => expectClipboard(appPage, "Order confirmed today")
  );
});
