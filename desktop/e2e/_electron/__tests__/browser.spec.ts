import { execFile } from "node:child_process";
import { X509Certificate } from "node:crypto";
import { once } from "node:events";
import { createServer, type IncomingMessage } from "node:http";
import type { AddressInfo } from "node:net";
import { mkdir, readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { promisify } from "node:util";

import type { Locator, Page, TestInfo } from "@playwright/test";

import {
  coverProduct,
  desktopRuntime,
  focusProduct,
  openAgentConversation,
  prepareBrowserAgents,
  typeAtFocus,
  waitForDesktopPages,
} from "../browser-agents";
import {
  choosePageMenuItem,
  clickPage,
  desktopPageOnScreen,
  expectPageColor,
  dragInShell,
  expectAbovePage,
  openDesktopPage,
  showDesktopPage,
} from "../browser-guest";
import {
  foreground,
  openSessionPage,
  openWorkspacePages,
  reviewer,
  shopper,
} from "../browser-pages";
import { expect, test, type DesktopInstance } from "../fixtures";
import { completeOnboarding, ensureProjectWorkspaceID } from "../helpers";
import { startPageServer } from "../page-server";
import {
  browserPageOnScreen,
  browserStripTab,
  startBrowserTestSite,
  toolOutput,
  type BrowserAgent,
  type BrowserTestSite,
} from "../../../../web/e2e/fixtures/browser-agent";
import {
  appWindow,
  closeAppWindow,
  openAppWindow,
  windowID,
} from "../../../../web/e2e/fixtures/os-navigation";

for (const scale of [1, 2])
  test(`a Browser page keeps its native guest and full title at DPR ${scale}`, async ({
    launchDesktop,
  }) => {
    const desktop = await launchDesktop({ argv: ["--force-device-scale-factor=" + scale] });
    const product = await desktop.product();
    await completeOnboarding(product);
    const workspace = await ensureProjectWorkspaceID(desktop, product);
    const title =
      "Orchard checkout for the Saturday delivery with a detailed receipt and order number 817";
    let finishDownload: (() => void) | undefined;
    const server = createServer((request, response) => {
      if (request.url === "/receipt.csv") {
        response.writeHead(200, {
          "Content-Type": "text/csv",
          "X-Content-Type-Options": "nosniff",
          "Content-Disposition": 'attachment; filename="receipt.csv"',
        });
        response.write("item,quantity\n");
        finishDownload = () => response.end("apple,1\n");
        return;
      }
      response.writeHead(200, { "Content-Type": "text/html" });
      response.end(`<title>${title}</title><h1>Checkout</h1>
        <a id="receipt" href="/receipt.csv" download>Receipt</a>`);
    });
    await new Promise<void>(resolveListen => server.listen(0, "127.0.0.1", resolveListen));
    try {
      const url = `http://127.0.0.1:${(server.address() as AddressInfo).port}/checkout`;
      await desktop.cli(["app", "open", "/browser?workspace=" + workspace]);
      const browser = appWindow(product, "browser");
      const address = browser.getByRole("combobox", { name: "Address", exact: true });
      await address.fill(url);
      await address.press("Enter");

      const windowTab = product
        .locator('[data-slot="os-tab-bar"]')
        .getByRole("tab", { name: "Browser", exact: true });
      const head = browser.locator('[data-slot="os-window-head"]');
      const pageTab = head.getByRole("tab", { name: title, exact: true });
      await expect(windowTab).toHaveAttribute("aria-selected", "true");
      await expect(pageTab).toHaveAttribute("aria-selected", "true");
      await expect(product.locator("[data-browser-guest] webview")).toBeVisible();
      const guest = product.locator("[data-browser-guest] webview");
      const metrics = () =>
        guest.evaluate(async node => {
          const page = node as Electron.WebviewTag;
          const values = await page.executeJavaScript(
            "({width:innerWidth,dpr:devicePixelRatio,start:performance.timeOrigin})"
          );
          return { width: node.clientWidth, dpr: window.devicePixelRatio, values };
        });
      await expect
        .poll(async () => {
          const { width, dpr, values } = await metrics();
          return [values.width === width, dpr, values.dpr];
        })
        .toEqual([true, scale, scale]);
      const initial = await metrics();
      const loops = product
        .locator('[data-slot="os-dock"]')
        .getByRole("button", { name: "Loops", exact: true });
      await loops.click({ button: "right" });
      await choosePageMenuItem(product.getByTestId("os-dock-app-menu-loops-tab"));
      await expect(windowTab).toHaveAttribute("aria-selected", "false");
      await expect(product.locator("[data-browser-guest]")).toHaveAttribute("inert", "");
      await windowTab.click();
      await expect(windowTab).toHaveAttribute("aria-selected", "true");
      await expect(pageTab).toHaveAttribute("aria-selected", "true");
      await expect(guest).toBeInViewport();
      expect((await metrics()).values.start).toEqual(initial.values.start);
      await expect(browser.getByRole("heading", { name: title })).toHaveCount(0);
      const toolbar = browser.locator('[data-slot="os-window-toolbar"]');
      const more = toolbar.getByRole("button", { name: "More", exact: true });
      const close = head.getByRole("button", { name: "Close window" });
      await expect(more).toBeVisible();
      await expect(close).toBeVisible();
      // Constrain the Browser to a narrow split without shrinking the native window.
      await browser.evaluate(node => {
        node.style.maxWidth = "566px";
      });
      await expect.poll(async () => (await toolbar.boundingBox())!.width).toBeLessThanOrEqual(566);
      // A trial click can scroll a clipped control into view. Measure first.
      for (const [row, control] of [
        [toolbar, more],
        [head, close],
      ] as const) {
        const rowBounds = await row.boundingBox();
        const bounds = await control.boundingBox();
        expect(rowBounds!.width).toBeLessThanOrEqual(566);
        expect(bounds!.x).toBeGreaterThanOrEqual(rowBounds!.x);
        expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(rowBounds!.x + rowBounds!.width);
      }
      // The strip gives way to the window controls and does not go under them.
      const pageBounds = await pageTab.boundingBox();
      expect(pageBounds!.x + pageBounds!.width).toBeLessThanOrEqual((await close.boundingBox())!.x);
      await more.click({ trial: true });
      await close.click({ trial: true });
      await browser.evaluate(node => {
        node.style.removeProperty("max-width");
      });
      await pageTab.hover();
      const tooltip = product
        .locator('[data-slot="tooltip-content"]')
        .getByText(title, { exact: true });
      await expect(tooltip).toBeVisible();
      expect(
        await tooltip.evaluate(
          el => el.scrollWidth <= el.clientWidth && el.scrollHeight <= el.clientHeight
        )
      ).toBe(true);
      const paused = browser.getByText(/DevTools.*paused/u);
      for (let cycle = 0; cycle < 2; cycle++) {
        await more.click();
        await product.getByRole("menuitem", { name: "Open DevTools", exact: true }).click();
        await expect(paused).toBeVisible();
        await product.bringToFront();
        await browser.getByRole("button", { name: "Close DevTools", exact: true }).click();
        await expect(paused).toHaveCount(0);
        await expect(guest).toBeInViewport();
        expect((await metrics()).values.start).toEqual(initial.values.start);
      }

      await browser.evaluate(node => {
        node.style.maxHeight = "640px";
      });
      const deviceAction = toolbar.getByRole("button", { name: "Device toolbar", exact: true });
      if (await deviceAction.isVisible()) {
        await deviceAction.click();
      } else {
        await more.click();
        await product.getByRole("menuitem", { name: "Device toolbar", exact: true }).click();
      }
      const device = browser.getByLabel("Device", { exact: true });
      await device.selectOption("ipad-pro");
      await expect
        .poll(() => guest.evaluate(node => [node.clientWidth, node.clientHeight]))
        .toEqual([1024, 1366]);
      const preview = await guest.boundingBox();
      expect(preview!.height).toBeLessThanOrEqual(640);
      expect(preview!.width / preview!.height).toBeCloseTo(1024 / 1366, 2);
      await expect(guest).toBeInViewport({ ratio: 0.99 });
      await device.selectOption("fill");
      await expect(device).toHaveValue("fill");
      await browser.getByRole("button", { name: "Close device toolbar" }).click();
      await browser.evaluate(node => {
        node.style.removeProperty("max-height");
      });
      await expect.poll(async () => (await metrics()).values.width).toBe(initial.values.width);
      expect((await metrics()).values.start).toEqual(initial.values.start);

      const downloads = join(desktop.home, "Downloads");
      await mkdir(downloads, { recursive: true });
      await desktop.app.evaluate(({ app }, folder) => app.setPath("downloads", folder), downloads);
      await writeFile(join(downloads, "receipt.csv"), "original");
      const pageId = await guest.evaluate(node => (node as Electron.WebviewTag).getWebContentsId());
      await clickPage(desktop, pageId, "#receipt");
      await product.getByRole("button", { name: "Downloads, in progress" }).click();
      await expect(
        product.getByRole("progressbar", { name: "Downloading receipt (1).csv" })
      ).toBeVisible();
      finishDownload!();
      await expect(
        product.getByRole("button", { name: "Show receipt (1).csv in its folder" })
      ).toBeVisible();
      await product.keyboard.press("Escape");
      expect(await readFile(join(downloads, "receipt.csv"), "utf8")).toBe("original");
      expect(await readFile(join(downloads, "receipt (1).csv"), "utf8")).toBe(
        "item,quantity\napple,1\n"
      );
      // A pinned page keeps its guest even after the last window closes.
      const item = head.locator('[data-slot="tab-strip-tab"]');
      await pageTab.click({ button: "right" });
      await choosePageMenuItem(product.getByRole("menuitem", { name: "Pin", exact: true }));
      await expect(item).toHaveAttribute("data-pinned", "");
      await close.click();
      await expect(windowTab).toHaveCount(0);
      await expect(browser).toHaveCount(0);
      await expect(product.locator("[data-browser-guest]")).toHaveAttribute("inert", "");
      await openAppWindow(product, "Browser", "browser");
      await pageTab.click();
      await expect(pageTab).toHaveAttribute("aria-selected", "true");
      await expect(guest).toBeInViewport();
      expect((await metrics()).values.start).toEqual(initial.values.start);
      await pageTab.click({ button: "right" });
      await choosePageMenuItem(product.getByRole("menuitem", { name: "Unpin", exact: true }));
      await expect(item).not.toHaveAttribute("data-pinned");
      // A download belongs to the app. It continues when its page stops, for a close or for sleep.
      await clickPage(desktop, pageId, "#receipt");
      await expect(product.getByRole("button", { name: "Downloads, in progress" })).toBeVisible();
      // The button of the last page releases its guest, and the same window shows Start.
      await head.getByRole("button", { name: "Close tab", exact: true }).click();
      await expect(guest).toHaveCount(0);
      await expect(pageTab).toHaveCount(0);
      finishDownload!();
      await expect(product.getByText("Saved receipt (2).csv to Downloads")).toBeVisible();
      expect(await readFile(join(downloads, "receipt (2).csv"), "utf8")).toBe(
        "item,quantity\napple,1\n"
      );
      await expect(windowTab).toHaveAttribute("aria-selected", "true");
      await expect(browser.getByText("Recent", { exact: true })).toBeVisible();
      await expect(address).toBeFocused();
    } finally {
      server.closeAllConnections();
      server.close();
    }
  });

// The pages of an agent run in the daemon's Chromium, and never in a guest of the app.
test.describe("Agent work beside the operator", () => {
  const blue = "#2563eb";
  const green = "#16a34a";
  /** This page asks for the keyboard all the time. Its button starts work that needs frames and timers. */
  const greedyPage = `<style>body{margin:0;background:${blue}}</style>
    <input autofocus oninput="document.title = this.value">
    <button onclick="order()">Order</button><p></p>
    <script>
      setInterval(() => { window.focus(); document.querySelector("input").focus(); }, 100);
      function order() {
        document.body.style.background = "${green}";
        let frames = 0;
        requestAnimationFrame(function frame() {
          if (++frames < 30) return requestAnimationFrame(frame);
          setTimeout(() => { document.querySelector("p").textContent = "Order sent"; }, 100);
        });
      }
    </script>`;
  let site: BrowserTestSite;
  let agents: BrowserAgent[] = [];

  // The first page of a run also starts Chromium.
  test.describe.configure({ timeout: 240_000 });
  test.beforeEach(async () => {
    agents = [];
    site = await startBrowserTestSite();
  });
  test.afterEach(async () => {
    await Promise.all(agents.map(agent => agent.close()));
    await site.close();
  });

  /** Opens a page, types and clicks in it, and reads its last frame. */
  async function orderOnPage(agent: BrowserAgent, product: Page, name: string) {
    site.serve(`/${name}`, greedyPage);
    const tab_id = await agent.open(site.url(`/${name}`));
    toolOutput(await agent.call("act", { tab_id, action: "type", selector: "input", text: name }));
    toolOutput(await agent.call("act", { tab_id, action: "click", selector: "button" }));
    const sent = await agent.call("wait", { tab_id, text: "Order sent" });
    expect(toolOutput(sent)).toMatchObject({ matched: true });
    const snapshot = await agent.call("snapshot", { tab_id, include_image: true });
    expect(toolOutput(snapshot)).toMatchObject({ title: name });
    const image = (snapshot.content as { type: string; data?: string }[]).find(
      ({ type }) => type === "image"
    );
    if (!image?.data) throw new Error("The snapshot has no image.");
    // The color changed with the click, so a frame from before it does not pass.
    await expectPageColor(product, image.data, green);
    return tab_id;
  }

  // E2E-001 and E2E-013
  test("keeps the operator's keyboard and screen while a subagent works on three pages", async ({
    launchDesktop,
  }) => {
    const desktop = await launchDesktop({
      environment: foreground,
      prepare: ({ home }) => prepareBrowserAgents(home, shopper, reviewer),
    });
    const { browser, composer, conversation, product, runtime, subagent, workspaceId } =
      await openAgentConversation(desktop, shopper, reviewer);
    agents.push(subagent);
    const osTabs = product.locator('[data-slot="os-tab"]');
    // The setup opened both conversations. The names tell which tab is new or missing.
    const conversations = [/Checkout reviewer/, /Review the checkout/];
    await expect(osTabs).toHaveText(conversations);
    await focusProduct(desktop, product);
    await composer.click();

    const names = ["cart", "receipt", "address"];
    let typed = "";
    let working = true;
    async function work() {
      try {
        for (const name of names) await orderOnPage(subagent, product, name);
      } finally {
        working = false;
      }
    }
    async function type() {
      while (working) {
        const text = "thetotaliswrong";
        await typeAtFocus(desktop, text);
        typed += text;
      }
    }
    await Promise.all([work(), type()]);

    await expect(composer).toHaveText(typed);
    await expect(composer).toBeFocused();
    await expect(osTabs).toHaveText(conversations);
    await expect(browser).toHaveCount(0);
    await expect(product.locator("[data-browser-guest]")).toHaveCount(0);
    const { tabs } = await runtime.requestJSON<{
      tabs: { title: string; runtime: string; browser_profile: string }[];
    }>(`/api/workspaces/${encodeURIComponent(workspaceId)}/browsers`);
    expect(
      tabs
        .map(({ title, runtime: kind, browser_profile }) => ({ title, kind, browser_profile }))
        .toSorted((a, b) => a.title.localeCompare(b.title))
    ).toEqual(
      names
        .toSorted()
        .map(title => ({ title, kind: "headless", browser_profile: "compozy_agents" }))
    );

    // One click shows the pages of the subagent, and one click closes a page.
    await conversation.getByRole("button", { name: /^Browser, 3 tabs/ }).click();
    await expect(browser.getByRole("button", { name: /^Checkout reviewer, 3 tabs/ })).toBeVisible();
    await expect(conversation).toBeVisible();
    await browser.getByRole("tab", { name: /^receipt/ }).click();
    await browserPageOnScreen(browser, green, { agentControl: true });
    const receipt = browser.locator('[data-slot="tab-strip-tab"]').filter({ hasText: "receipt" });
    await receipt.hover();
    await receipt.getByRole("button", { name: "Close tab" }).click();
    await expect(receipt).toHaveCount(0);
    await expect(browser.getByRole("tab")).toHaveCount(2);
    await expect(conversation.getByRole("button", { name: /^Browser, 2 tabs/ })).toBeVisible();
    await expect(product.getByRole("dialog").or(product.getByRole("alertdialog"))).toHaveCount(0);
  });

  // E2E-002
  test("lets a subagent work while other windows cover the app and while it is minimized", async ({
    launchDesktop,
  }) => {
    const desktop = await launchDesktop({
      prepare: ({ home }) => prepareBrowserAgents(home, shopper, reviewer),
    });
    const { browser, conversation, product, subagent } = await openAgentConversation(
      desktop,
      shopper,
      reviewer
    );
    agents.push(subagent);
    const cover = await coverProduct(desktop, product);
    await orderOnPage(subagent, product, "cart");
    await cover.remove();

    const window = await desktop.app.browserWindow(product);
    const minimized = () =>
      window.evaluate((target: Electron.BrowserWindow) => target.isMinimized());
    await window.evaluate((target: Electron.BrowserWindow) => target.minimize());
    await expect.poll(minimized).toBe(true);
    const receipt = await orderOnPage(subagent, product, "receipt");
    // The work of the agent does not bring the app back.
    expect(await minimized()).toBe(true);

    await window.evaluate((target: Electron.BrowserWindow) => target.restore());
    await conversation.getByRole("button", { name: /^Browser, 2 tabs/ }).click();
    await browserStripTab(browser, receipt).getByRole("tab").click();
    await browserPageOnScreen(browser, green, { agentControl: true });
  });
});

test.describe("A page that the app hosts", () => {
  let site: BrowserTestSite;
  let agents: BrowserAgent[] = [];

  test.describe.configure({ timeout: 240_000 });
  test.beforeEach(async () => {
    agents = [];
    site = await startBrowserTestSite();
  });
  test.afterEach(async () => {
    await Promise.all(agents.map(agent => agent.close()));
    await site.close();
  });

  /** Runs a script in the page and returns its result. */
  const inPage = <T>(desktop: DesktopInstance, contentsId: number, script: string): Promise<T> =>
    desktop.app.evaluate(
      ({ webContents }, page) =>
        webContents.fromId(page.contentsId)?.executeJavaScript(page.script),
      { contentsId, script }
    );

  test("hosts a User page in All projects without a split and releases it on close", async ({
    launchDesktop,
  }, testInfo) => {
    const desktop = await launchDesktop({ environment: foreground });
    const product = await desktop.product();
    await completeOnboarding(product);
    await waitForDesktopPages(desktopRuntime(desktop, product));
    await expect(product.locator('[data-slot="os-menubar-workspace"]')).toContainText(
      "All projects"
    );
    const launch = performance.now();
    const browser = await openAppWindow(product, "Browser", "browser");
    const original = await windowID(browser);
    const address = browser.getByRole("combobox", { name: "Address", exact: true });
    await expect(address).toBeEditable();
    const dockToAddressMs = Math.round(performance.now() - launch);
    await address.fill(site.url("/personal"));
    const submit = performance.now();
    await address.press("Enter");
    const item = browser.locator('[data-slot="tab-strip-tab"]');
    await expect(item).toHaveCount(1);
    const id = await item.getAttribute("data-tab-id");
    if (!id) throw new Error("The Browser tab has no ID.");
    const guest = await desktopPageOnScreen(product, id, "/personal");
    const enterToPageMs = Math.round(performance.now() - submit);
    expect(await windowID(browser)).toBe(original);
    await expect(
      product.locator('[data-slot="os-window-surface"][data-app="browser"]')
    ).toHaveCount(1);
    await expect(product.locator("[data-browser-guest] webview")).toHaveCount(1);
    // A burst of network events must keep the same guest and document.
    const start = await inPage<number>(desktop, guest, "performance.timeOrigin");
    const after = await inPage<number>(
      desktop,
      guest,
      `Promise.all(Array.from({ length: 50 }, (_, i) => fetch("/part" + i).then(r => r.text())))
        .then(() => performance.timeOrigin)`
    );
    expect(after).toBe(start);
    expect(await desktopPageOnScreen(product, id, "/personal")).toBe(guest);
    await product.screenshot({ path: testInfo.outputPath("browser-ui-desktop-user-page.png") });
    const close = performance.now();
    await closeAppWindow(product, browser);
    await expect(product.locator("[data-browser-guest] webview")).toHaveCount(0);
    const closeToReleaseMs = Math.round(performance.now() - close);
    const reopen = performance.now();
    await openAppWindow(product, "Browser", "browser");
    await expect(address).toBeEditable();
    await expect(item).toHaveCount(0);
    const reopenToStartMs = Math.round(performance.now() - reopen);
    const path = testInfo.outputPath("browser-window-timing.json");
    await writeFile(
      path,
      JSON.stringify({ dockToAddressMs, enterToPageMs, closeToReleaseMs, reopenToStartMs })
    );
    await testInfo.attach("browser-window-timing", { path, contentType: "application/json" });
  });

  // E2E-010 and the desktop part of UT-041
  test("has a white canvas, its own zoom and the identity of a browser", async ({
    launchDesktop,
  }) => {
    const desktop = await launchDesktop({ environment: foreground });
    const { browser, product, pages } = await openWorkspacePages(
      desktop,
      site,
      "/first",
      "/second"
    );
    const [firstTab = "", secondTab = ""] = pages;
    const first = await showDesktopPage(product, browser, firstTab, "/first");
    expect(await desktop.app.evaluate(({ nativeTheme }) => nativeTheme.shouldUseDarkColors)).toBe(
      true
    );
    await expect
      .poll(() =>
        desktop.app.evaluate(async ({ webContents }, id) => {
          const bitmap = (await webContents.fromId(id)?.capturePage())?.toBitmap();
          if (!bitmap?.length) return [];
          const middle = Math.floor(bitmap.length / 8) * 4;
          return Array.from(bitmap.subarray(middle, middle + 4));
        }, first)
      )
      .toEqual([255, 255, 255, 255]);

    const second = await showDesktopPage(product, browser, secondTab, "/second");
    const zooms = () =>
      desktop.app.evaluate(
        ({ webContents }, ids) =>
          ids.map(id => Number(webContents.fromId(id)?.getZoomFactor().toFixed(2))),
        [first, second]
      );
    const density = () => inPage<number>(desktop, second, "devicePixelRatio");
    const native = await density();
    await browser.getByRole("button", { name: "More", exact: true }).click();
    // The address field has a second Reset zoom while the zoom is not 100%.
    const more = product.getByRole("menu", { name: "More", exact: true });
    for (const level of ["110%", "125%", "150%"]) {
      await more.getByRole("button", { name: "Zoom in", exact: true }).click();
      await expect(more.getByRole("button", { name: "Reset zoom", exact: true })).toHaveText(level);
    }
    await product.keyboard.press("Escape");
    await expect.poll(zooms).toEqual([1, 1.5]);
    await expect.poll(density).toBeCloseTo(native * 1.5, 2);

    await desktop.app.evaluate(
      async ({ webContents }, ids) => {
        for (const id of ids) {
          const page = webContents.fromId(id);
          if (!page) throw new Error("The page has no contents.");
          const loaded = new Promise<void>(resolve =>
            page.once("did-finish-load", () => resolve())
          );
          page.reload();
          await loaded;
        }
      },
      [first, second]
    );
    await expect.poll(zooms).toEqual([1, 1.5]);

    const window = await desktop.app.browserWindow(product);
    await desktop.app.evaluate(({ Menu }) => {
      const view = Menu.getApplicationMenu()?.items.find(item => item.label === "View");
      const zoomIn = view?.submenu?.items.find(item => item.label === "Zoom In");
      if (!zoomIn) throw new Error("The Zoom In menu item is missing.");
      zoomIn.click();
    });
    await expect
      .poll(() =>
        window.evaluate((target: Electron.BrowserWindow) => target.webContents.getZoomLevel())
      )
      .toBe(1);
    await expect.poll(zooms).toEqual([1, 1.5]);
    await expect.poll(density).toBeCloseTo(native * 1.5, 2);

    const server = createServer((_request, response) => response.end());
    try {
      server.listen(0, "127.0.0.1");
      await once(server, "listening");
      const { port } = server.address() as AddressInfo;
      const received = once(server, "request") as Promise<[IncomingMessage]>;
      const identity = await inPage<{
        agent: string;
        brands: { brand: string; version: string }[];
      }>(
        desktop,
        second,
        `fetch("http://127.0.0.1:${port}/", { mode: "no-cors" }).then(() => ({
          agent: navigator.userAgent,
          brands: navigator.userAgentData.brands.map(({ brand, version }) => ({ brand, version })),
        }))`
      );
      const [{ headers }] = await received;
      const major = /Chrome\/(\d+)\./u.exec(identity.agent)?.[1];
      expect(headers["user-agent"]).toBe(identity.agent);
      expect(identity.brands).toContainEqual({ brand: "Chromium", version: major });
      expect(headers["sec-ch-ua"]).toContain(`"Chromium";v="${major}"`);
      expect(JSON.stringify([identity, headers["sec-ch-ua"]])).not.toMatch(/electron|compozy/iu);
    } finally {
      server.closeAllConnections();
      server.close();
    }
  });

  // The page covers half of the target of the line. Each half must move it.
  test("moves the line of a split from each side of the line beside a page", async ({
    launchDesktop,
  }) => {
    const desktop = await launchDesktop({ environment: foreground });
    const { browser, product, pages } = await openWorkspacePages(desktop, site, "/orders");
    const [tab = ""] = pages;
    await showDesktopPage(product, browser, tab, "/orders");
    await product
      .locator('[data-slot="os-dock"]')
      .getByRole("button", { name: "Loops", exact: true })
      .click({ button: "right" });
    await choosePageMenuItem(product.getByTestId("os-dock-app-menu-loops-split"));
    const seam = product.locator('[data-slot="os-split-seam"]:visible');
    await expect(seam).toHaveCount(1);
    const stage = product.locator(`[data-browser-guest="${tab}"]`);
    const box = async (part: Locator) => {
      const bounds = await part.boundingBox();
      if (!bounds) throw new Error("The element has no place on the screen.");
      return bounds;
    };
    // The page is beside the line, and it covers a part of the target.
    await expect
      .poll(async () => {
        const [line, page] = await Promise.all([box(seam), box(stage)]);
        return page.x < line.x + line.width && page.x + page.width > line.x;
      })
      .toBe(true);
    const drag = async (offset: number, distance: number, header = false) => {
      const line = await box(seam);
      const row = await box(header ? browser.getByRole("combobox", { name: "Address" }) : stage);
      const from = {
        x: Math.ceil(line.x + line.width / 2) + offset,
        y: Math.round(row.y + row.height / 2),
      };
      // Chromium sends the mouse to the page until the frame with the line is on the screen.
      await expect(async () => {
        await product.mouse.move(from.x, from.y - 4);
        await product.mouse.move(from.x, from.y);
        expect(await seam.evaluate(node => node.matches(":hover"))).toBe(true);
      }).toPass({ timeout: 10_000 });
      await dragInShell(desktop, product, from, distance);
      await expect
        .poll(async () => Math.abs((await box(seam)).x - line.x - distance))
        .toBeLessThanOrEqual(2);
    };
    // Exercise every CSS pixel beside the native page. Alternate directions to keep the panes wide.
    for (let offset = -6; offset < 6; offset += 2) {
      await drag(offset, 60);
      await drag(offset + 1, -60);
    }
    await drag(0, 60, true);
  });

  // E2E-011
  test("copies text after a click and leaves select mode on Escape", async ({ launchDesktop }) => {
    site.serve(
      "/invoice",
      `<button onclick="navigator.clipboard.writeText('Total 42 EUR')">Copy</button>
        <script>addEventListener("keydown", event => { document.title = event.key; });</script>`
    );
    const desktop = await launchDesktop({ environment: foreground });
    const { browser, product, pages } = await openWorkspacePages(desktop, site, "/invoice");
    const [tab = ""] = pages;
    const page = await showDesktopPage(product, browser, tab, "/invoice");
    await desktop.app.evaluate(({ clipboard }) => clipboard.clear());
    // A message box would hold the text until the operator answers it.
    await clickPage(desktop, page, "button");
    await expect
      .poll(() => desktop.app.evaluate(({ clipboard }) => clipboard.readText()))
      .toBe("Total 42 EUR");

    const annotate = browser.getByRole("button", { name: "Annotate", exact: true });
    const selecting = () =>
      inPage<boolean>(desktop, page, `document.querySelector(":popover-open") !== null`);
    await annotate.click();
    await expect(annotate).toHaveAttribute("aria-pressed", "true");
    await expect.poll(selecting).toBe(true);
    await product
      .locator(`[data-browser-guest="${tab}"] webview`)
      .evaluate(node => (node as Electron.WebviewTag).focus());
    await expect
      .poll(() =>
        desktop.app.evaluate(({ webContents }, id) => webContents.fromId(id)?.isFocused(), page)
      )
      .toBe(true);
    await desktop.app.evaluate(({ webContents }, id) => {
      for (const type of ["keyDown", "keyUp"] as const)
        webContents.fromId(id)?.sendInputEvent({ type, keyCode: "Escape" });
    }, page);
    await expect(annotate).toHaveAttribute("aria-pressed", "false");
    expect(await selecting()).toBe(false);
    // The page did not get the key.
    expect(await inPage(desktop, page, "document.title")).toBe("invoice");

    // The tools cover the page of a narrow window, so they are above it.
    await annotate.click();
    const tools = product.getByRole("complementary", { name: "Annotation tools" });
    const comment = tools.getByRole("textbox", { name: "Comment", exact: true });
    await comment.fill("Check the total");
    await browser.evaluate(node => {
      node.style.maxWidth = "566px";
    });
    await expectAbovePage(product, tab, tools);
    await expect(comment).toHaveValue("Check the total");
    await tools.getByRole("button", { name: "Cancel annotation", exact: true }).click();
    await expect(tools).toHaveCount(0);
  });

  // Q-3. An agent can type in a page of the app only while the page has the keyboard, because
  // Chromium sends the keys of the debugger to the frame that has the focus in the window. This
  // test uses the keyboard loan of the shell, because the shell takes the focus from an inert page
  // without one. It does not use the lease of the app (`InputLeases`). It proves that Chromium
  // permits one.
  test("gives the keyboard to a page for the agent and returns it with each key of the operator", async ({
    launchDesktop,
  }, testInfo) => {
    site.serve("/form", `<input>`);
    const { composer, desktop, page, product, subagent, tabId } = await openSessionPage(
      launchDesktop,
      { site, agents },
      "/form"
    );
    const available = { tab_id: tabId, control_available: true, timeout_ms: 45_000 };
    toolOutput(await subagent.call("wait", available));
    // The shell makes the page inert for the operator while the agent uses it.
    toolOutput(await subagent.call("act", { tab_id: tabId, action: "click", selector: "input" }));
    await expect(product.locator(`[data-browser-guest="${tabId}"]`)).toHaveAttribute("inert", "");
    await focusProduct(desktop, product);
    await composer.click();
    await expect(composer).toBeFocused();

    const result = await desktop.app.evaluate(
      async ({ webContents }, { contentsId, tab }) => {
        const guest = webContents.fromId(contentsId);
        const shell = guest?.hostWebContents;
        if (!guest || !shell) throw new Error("The page has no contents.");
        const pause = (ms: number) => new Promise(resolve => setTimeout(resolve, ms));
        // A page has a focused frame only when the keys of its window go to it. `isFocused()` is
        // also true while a field of the shell has the keyboard.
        const pageHasKeys = () => guest.focusedFrame !== null;
        const keysGoTo = async (target: "page" | "shell") => {
          const start = performance.now();
          while (pageHasKeys() !== (target === "page")) {
            if (performance.now() - start > 5000)
              throw new Error(`The keyboard did not go to the ${target}.`);
            await pause(1);
          }
          return performance.now() - start;
        };
        // The shell remembers the element that has the focus now, and returns the keyboard to it.
        const give = () => {
          shell.send("browser:keyboard", { tab_id: tab, page: true });
          return keysGoTo("page");
        };
        const giveBack = () => {
          shell.send("browser:keyboard", { tab_id: tab, page: false });
          return keysGoTo("shell");
        };
        const command = (method: string, params: object) =>
          guest.debugger.sendCommand(method, params);
        const insert = (text: string) => command("Input.insertText", { text });
        const field = (): Promise<string> =>
          guest.executeJavaScript("document.querySelector('input').value");
        // The keyboard gives one key as two events, and Chromium finds the target for each.
        const press = (key: string) => {
          for (const type of ["keyDown", "char", "keyUp"] as const)
            (pageHasKeys() ? guest : shell).sendInputEvent({ type, keyCode: key });
        };
        let typed = "";
        const type = async (count: number) => {
          for (let index = 0; index < count; index++) {
            const key = String.fromCharCode(97 + (typed.length % 26));
            typed += key;
            press(key);
            await pause(15);
          }
        };
        const times: number[] = [];
        const fields: string[] = [];

        // The app returns the keyboard while the last command of the agent is on its way.
        for (let round = 0; round < 10; round++) {
          times.push(await give());
          await command("Input.dispatchKeyEvent", { type: "rawKeyDown", commands: ["selectAll"] });
          await command("Input.dispatchKeyEvent", { type: "keyUp" });
          const last = insert(`${round}`);
          times.push((await Promise.all([giveBack(), last]))[0]);
          await type(3);
          fields.push(await field());
        }

        // The operator starts to type while the agent types.
        const late: string[] = [];
        for (let round = 0; round < 10; round++) {
          await give();
          const held: string[] = [];
          let returned: Promise<unknown> | undefined;
          let open = false;
          const stop = (event: Electron.Event, input: Electron.Input) => {
            if (open) return;
            event.preventDefault();
            if (input.type !== "keyDown") return;
            held.push(input.key);
            returned ??= giveBack().then(ms => {
              times.push(ms);
              open = true;
              for (const key of held)
                for (const type of ["keyDown", "char", "keyUp"] as const)
                  shell.sendInputEvent({ type, keyCode: key });
            });
          };
          // The shell can get the next key before its field has the focus again.
          const watch = (event: Electron.Event, input: Electron.Input) => {
            if (returned) stop(event, input);
          };
          guest.prependListener("before-input-event", stop);
          shell.prependListener("before-input-event", watch);
          try {
            const operator = pause(20 + round * 3).then(() => type(12));
            while (!returned) {
              await insert("1");
              if (returned) break;
              await command("Input.dispatchKeyEvent", { type: "keyDown", key: "2", text: "2" });
              await command("Input.dispatchKeyEvent", { type: "keyUp", key: "2" });
            }
            await returned;
            const before = await field();
            await operator;
            if ((await field()) !== before) late.push(`${before} ${await field()}`);
          } finally {
            guest.removeListener("before-input-event", stop);
            shell.removeListener("before-input-event", watch);
          }
        }
        const page = await field();
        const inert = await shell.executeJavaScript(
          `document.querySelector('[data-browser-guest="${tab}"]').inert`
        );
        return { fields, inert, late, page, slowest: Math.max(...times), typed };
      },
      { contentsId: page, tab: tabId }
    );
    const received = await composer.textContent();
    await testInfo.attach("keyboard-return.json", {
      body: JSON.stringify({ ...result, received }, null, 2),
      contentType: "application/json",
    });
    expect(result.inert).toBe(true);
    // The agent text of each round is complete, and no key of the operator is in the page.
    expect(result.fields).toEqual(Array.from({ length: 10 }, (_, round) => `${round}`));
    expect(result.page).toMatch(/^9[12]+$/u);
    expect(result.late).toEqual([]);
    expect(received).toBe(result.typed);
    expect(result.slowest).toBeLessThan(250);
  });

  /** Types in the frame that has the keyboard at each key, as the keyboard does. */
  const typeWithKeyboard = (desktop: DesktopInstance, contentsId: number, text: string) =>
    desktop.app.evaluate(
      async ({ webContents }, typing) => {
        const guest = webContents.fromId(typing.contentsId);
        const shell = guest?.hostWebContents;
        if (!guest || !shell) throw new Error("The page has no contents.");
        for (const keyCode of typing.text) {
          for (const type of ["keyDown", "char", "keyUp"] as const)
            (guest.focusedFrame ? guest : shell).sendInputEvent({ type, keyCode });
          await new Promise(resolve => setTimeout(resolve, 10));
        }
      },
      { contentsId, text }
    );

  // E2E-008
  test("keeps each key of the operator while an agent types in a page", async ({
    launchDesktop,
  }) => {
    // The page is busy after a press, so the operator can type before the agent sends its text.
    site.serve(
      "/form",
      `<input id="name"><input id="slow"><script>
        document.querySelector("#slow").addEventListener("mousedown", () => {
          const end = performance.now() + 300;
          while (performance.now() < end);
        });
      </script>`
    );
    const { composer, desktop, page, product, subagent, tabId } = await openSessionPage(
      launchDesktop,
      { site, agents },
      "/form"
    );
    const value = (id: string) =>
      inPage<string>(desktop, page, `document.querySelector("#${id}").value`);
    toolOutput(
      await subagent.call("wait", { tab_id: tabId, control_available: true, timeout_ms: 45_000 })
    );
    await focusProduct(desktop, product);
    await composer.click();
    await expect(composer).toBeFocused();

    const sentence = "thequickbrownfoxjumpsoverthelazydogatnoonagainand".padEnd(50, "z").repeat(10);
    expect(sentence).toHaveLength(500);
    const typing = typeWithKeyboard(desktop, page, sentence);
    await expect(composer).toHaveText(/^thequick/u);
    const fill = subagent.call("act", {
      tab_id: tabId,
      action: "fill",
      selector: "#name",
      text: "Ada Lovelace",
      timeout_ms: 45_000,
    });
    await typing;
    // The agent waits for the pause.
    expect(await value("name")).toBe("");
    toolOutput(await fill);
    expect(await value("name")).toBe("Ada Lovelace");
    await expect(composer).toHaveText(sentence);
    await expect(composer).toBeFocused();

    // The first key arrives while the press of the agent is on its way.
    const later = "alphabet";
    const slow = await inPage<{ x: number; y: number }>(
      desktop,
      page,
      `(() => {
        const box = document.querySelector("#slow").getBoundingClientRect();
        return { x: box.x + box.width / 2, y: box.y + box.height / 2 };
      })()`
    );
    await desktop.app.evaluate(
      ({ webContents }, { contentsId, text }) => {
        const guest = webContents.fromId(contentsId);
        const shell = guest?.hostWebContents;
        if (!guest || !shell) throw new Error("The page has no contents.");
        const typeText = async () => {
          for (const keyCode of text) {
            await new Promise(resolve => setTimeout(resolve, 10));
            for (const type of ["keyDown", "char", "keyUp"] as const)
              (guest.focusedFrame ? guest : shell).sendInputEvent({ type, keyCode });
          }
        };
        const start = (_event: Electron.Event, mouse: Electron.MouseInputEvent) => {
          if (mouse.type !== "mouseDown") return;
          guest.removeListener("before-mouse-event", start);
          void typeText();
        };
        guest.on("before-mouse-event", start);
      },
      { contentsId: page, text: later }
    );
    const stopped = await subagent.call("act", {
      tab_id: tabId,
      action: "type",
      ...slow,
      text: "Ada Lovelace",
      timeout_ms: 45_000,
    });
    expect(stopped.isError).toBe(true);
    expect(JSON.stringify(stopped.content)).toContain("browser_operator_typing");
    expect(stopped.structuredContent).toMatchObject({
      effect_may_have_committed: true,
      retryable: false,
    });
    await expect(composer).toHaveText(sentence + later);
    expect(await value("slow")).toBe("");

    // Another window has the focus. The agent types, and the app stays behind that window.
    const other = await desktop.app.evaluate(({ BrowserWindow }) => {
      const window = new BrowserWindow({ width: 320, height: 240 });
      return window.id;
    });
    const focused = () =>
      desktop.app.evaluate(({ BrowserWindow }, id) => {
        const window = BrowserWindow.fromId(id);
        return window?.isFocused() === true && BrowserWindow.getFocusedWindow()?.id === id;
      }, other);
    await expect
      .poll(async () => {
        await desktop.app.evaluate(({ BrowserWindow }, id) => {
          BrowserWindow.fromId(id)?.focus();
        }, other);
        return focused();
      })
      .toBe(true);
    toolOutput(
      await subagent.call("act", {
        tab_id: tabId,
        action: "fill",
        selector: "#name",
        text: "Grace Hopper",
        timeout_ms: 45_000,
      })
    );
    expect(await value("name")).toBe("Grace Hopper");
    expect(await focused()).toBe(true);
  });

  test("lets an agent use a frame of another site, also after DevTools closes", async ({
    launchDesktop,
  }) => {
    const frame = new URL(site.url("/pay"));
    frame.hostname = "localhost";
    site.serve(
      "/pay",
      `<button onclick="this.textContent = 'Paid ' + ++count">Pay now</button>
       <script>let count = 0;</script>`
    );
    site.serve("/shop", `<h1>Shop</h1><iframe src="${frame}"></iframe>`);
    const { desktop, page, subagent, tabId } = await openSessionPage(
      launchDesktop,
      { site, agents },
      "/shop"
    );
    toolOutput(
      await subagent.call("wait", { tab_id: tabId, control_available: true, timeout_ms: 45_000 })
    );
    /** The reference of a button in the frame. DevTools pauses the agent, so a call can fail first. */
    const button = async (name: string) => {
      let ref: string | undefined;
      await expect(async () => {
        const { tree } = toolOutput<{ tree: string }>(
          await subagent.call("snapshot", { tab_id: tabId })
        );
        ref = new RegExp(`button "${name}" \\[ref=([\\d:]+)\\]`, "u").exec(tree)?.[1];
        expect(ref, tree).toBeDefined();
      }).toPass({ timeout: 30_000 });
      return ref;
    };
    const click = async (ref: string | undefined) =>
      toolOutput(await subagent.call("act", { tab_id: tabId, action: "click", ref }));
    await click(await button("Pay now"));
    await button("Paid 1");

    // These events give the debugger to DevTools and back, without the window of DevTools.
    await desktop.app.evaluate(({ webContents }, id) => {
      const guest = webContents.fromId(id);
      if (!guest) throw new Error("The page has no contents.");
      guest.emit("devtools-opened");
      guest.emit("devtools-closed");
    }, page);
    await click(await button("Paid 1"));
    await button("Paid 2");
  });

  test("lets an agent work at full speed in a hidden page, and keeps the pointer of its frame", async ({
    launchDesktop,
  }, testInfo) => {
    const purple = "#7e22ce";
    const frame = new URL(site.url("/card"));
    frame.hostname = "localhost";
    site.serve(
      "/card",
      `<body style="margin:0;background:#fff">
       <script>addEventListener("mousedown", () => top.postMessage("press", "*"));</script></body>`
    );
    site.serve(
      "/work",
      `<body style="margin:0;background:${purple}">
       <button onclick="this.textContent = 'Clicked ' + ++clicks">Click</button>
       <iframe src="${frame}" style="display:block;width:240px;height:120px;border:0"></iframe>
       <script>
         let clicks = 0, frames = 0, presses = 0;
         onmessage = ({ data }) => { if (data === "press") presses++; };
         requestAnimationFrame(function count() { frames++; requestAnimationFrame(count); });
       </script></body>`
    );
    site.serve("/other", `<body style="margin:0;background:#16a34a"><p>Other</p></body>`);
    const { browser, desktop, page, product, runtime, sessionId, subagent, tabId, workspaceId } =
      await openSessionPage(launchDesktop, { site, agents }, "/work");
    // Playwright emulates focus in each guest, and Chromium then keeps a hidden guest drawing.
    await desktop.app.evaluate(async ({ webContents }, id) => {
      const guest = webContents.fromId(id);
      if (!guest) throw new Error("The page has no contents.");
      await guest.debugger.sendCommand("Emulation.setFocusEmulationEnabled", { enabled: false });
    }, page);
    const frameRate = async () => {
      const start = await inPage<number>(desktop, page, "frames");
      await new Promise(resolve => setTimeout(resolve, 2_000));
      return ((await inPage<number>(desktop, page, "frames")) - start) / 2;
    };
    const clicks = async (count: number) => {
      const times: number[] = [];
      for (let index = 0; index < count; index++) {
        const start = performance.now();
        toolOutput(
          await subagent.call("act", { tab_id: tabId, action: "click", selector: "button" })
        );
        times.push(Math.round(performance.now() - start));
      }
      return times;
    };
    const median = (values: number[]) => values.toSorted((a, b) => a - b)[values.length >> 1] ?? 0;

    const stage = product.locator(`[data-browser-guest="${tabId}"]`);
    /** The state that decides whether Chromium draws the hidden page. */
    const hiddenState = async () => ({
      frameRate: await frameRate(),
      visibilityState: await inPage<string>(desktop, page, "document.visibilityState"),
      stage: await stage.evaluate(node => {
        const css = getComputedStyle(node);
        return {
          display: css.display,
          visibility: css.visibility,
          opacity: css.opacity,
          clipPath: css.clipPath,
        };
      }),
    });
    const idleState = async () => {
      const end = Date.now() + 20_000;
      for (;;) {
        const state = await hiddenState();
        if (state.frameRate < 10 || Date.now() > end) return state;
      }
    };

    // A page that no agent used yet.
    const other = await openDesktopPage(runtime, site, workspaceId, "/other", sessionId);
    await showDesktopPage(product, browser, other, "/other");
    const neverUsed = await idleState();
    await showDesktopPage(product, browser, tabId, "/work");

    toolOutput(
      await subagent.call("wait", { tab_id: tabId, control_available: true, timeout_ms: 45_000 })
    );
    toolOutput(await subagent.call("control", { tab_id: tabId, action: "take" }));
    const visibleMs = await clicks(5);

    // The operator leaves the page for another tab. The agent keeps its control.
    await showDesktopPage(product, browser, other, "/other");
    const hiddenMs = await clicks(10);
    expect(
      await inPage<string>(desktop, page, "document.querySelector('button').textContent")
    ).toBe("Clicked 15");
    // Chromium waits for a frame before each input. A page that draws one frame each second makes
    // each click of the agent take seconds.
    await expect.poll(frameRate, { timeout: 20_000, intervals: [0] }).toBeGreaterThanOrEqual(20);
    const agentFrameRate = await frameRate();
    // Without an agent, the hidden page uses few resources. A screenshot must not change that.
    const idleFrameRate = async () => {
      toolOutput(await subagent.call("control", { tab_id: tabId, action: "release" }));
      return idleState();
    };
    const idleBeforeScreenshot = await idleFrameRate();
    toolOutput(await subagent.call("control", { tab_id: tabId, action: "take" }));
    const snapshot = await subagent.call("snapshot", { tab_id: tabId, include_image: true });
    toolOutput(snapshot);
    const image = (snapshot.content as { type: string; data?: string }[]).find(
      ({ type }) => type === "image"
    );
    if (!image?.data) throw new Error("The snapshot of the hidden page has no image.");
    const idleAfterScreenshot = await idleFrameRate();

    const timing = JSON.stringify({
      platform: process.platform,
      neverUsed,
      visibleMs,
      hiddenMs,
      agentFrameRate,
      idleBeforeScreenshot,
      idleAfterScreenshot,
    });
    // The CI log keeps the measurements of each platform.
    console.log(`hidden-page-timing ${timing}`);
    const path = testInfo.outputPath("hidden-page-timing.json");
    await writeFile(path, timing);
    await testInfo.attach("hidden-page-timing", { path, contentType: "application/json" });
    await expectPageColor(product, image.data, purple);
    expect(neverUsed.frameRate).toBeLessThan(10);
    expect(idleBeforeScreenshot.frameRate).toBeLessThan(10);
    expect(idleAfterScreenshot.frameRate).toBeLessThan(10);
    expect(median(hiddenMs)).toBeLessThan(median(visibleMs) * 2 + 250);

    // A frame of another site gets the pointer of the operator after its page comes back.
    await showDesktopPage(product, browser, tabId, "/work");
    const guest = product.locator(`[data-browser-guest="${tabId}"] webview`);
    const target = await inPage<{ x: number; y: number }>(
      desktop,
      page,
      `(() => {
        const box = document.querySelector("iframe").getBoundingClientRect();
        return { x: box.x + box.width / 2, y: box.y + box.height / 2 };
      })()`
    );
    await expect(async () => {
      const presses = await inPage<number>(desktop, page, "presses");
      await guest.click({ position: target });
      await expect
        .poll(() => inPage<number>(desktop, page, "presses"), { timeout: 1_000 })
        .toBeGreaterThan(presses);
    }).toPass({ timeout: 15_000 });
  });

  // E2E-009
  test("shows each dialog of a page once and leaves the page one time", async ({
    launchDesktop,
  }, testInfo) => {
    const requests: string[] = [];
    const server = await startPageServer(
      createServer((request, response) => {
        let body = "";
        request.on("data", part => {
          body += String(part);
        });
        request.on("end", () => {
          requests.push([request.method, request.url, body].join(" ").trim());
          response.writeHead(200, { "content-type": "text/html; charset=utf-8" });
          if (request.url === "/city") {
            response.end(`<!doctype html>
              <button style="position:fixed;inset:0;width:100%;height:100%"
                onclick="parent.document.title = prompt('Frame city?', 'Porto')">City</button>`);
            return;
          }
          response.end(
            request.url === "/notes"
              ? `<!doctype html><title>notes</title>
              <button id="alert" onclick="alert('Draft saved'); document.title = 'read'">Alert</button>
              <button id="confirm" onclick="document.title = confirm('Delete the draft?')">Confirm</button>
              <button id="prompt" onclick="document.title = prompt('Name the draft', 'Draft 1')">Prompt</button>
              <button id="frame-prompt" onclick="document.title = frames[0].ask()">Prompt of the frame</button>
              <iframe hidden srcdoc="<script>function ask() { return prompt('Name the list', 'List 1'); }</script>"></iframe>
              <script>
                // The frame then keeps the window of its empty document, without the preload script.
                frames[0].document;
              </script>
              <iframe id="city" src="/city" title="City"></iframe>
              <form method="post" action="/saved">
                <input name="note" value="Buy milk"><button id="save">Save</button>
              </form>
              <script>addEventListener("beforeunload", event => event.preventDefault());</script>`
              : `<!doctype html><title>${request.url}</title>`
          );
        });
      })
    );
    try {
      const desktop = await launchDesktop({ environment: foreground });
      // Playwright takes a webview for a page of its own. Without a listener, it answers the dialogs.
      desktop.app.context().on("dialog", () => undefined);
      // The app of an operator would show these boxes over CompozyOS.
      await desktop.app.evaluate(({ dialog }) => {
        const boxes: unknown[] = [];
        Object.assign(globalThis, { nativeBoxes: boxes });
        dialog.showMessageBox = (...args: unknown[]) => {
          boxes.push(args.at(-1));
          return Promise.resolve({ response: 0, checkboxChecked: false });
        };
      });
      const { browser, pages, product, runtime, workspaceId } = await openWorkspacePages(
        desktop,
        server,
        "/start",
        "/other"
      );
      const [tab = "", ...others] = pages;
      const page = await showDesktopPage(product, browser, tab, "/start");
      const address = browser.getByRole("combobox", { name: "Address", exact: true });
      const visit = async (pathname: string) => {
        await address.fill(server.url(pathname));
        await address.press("Enter");
      };
      const dialog = product.getByRole("dialog");
      const answer = async (text: string, button: string) => {
        await expect(dialog).toHaveCount(1);
        await expect(dialog).toContainText(text);
        await dialog.getByRole("button", { name: button, exact: true }).click();
        await expect(dialog).toHaveCount(0);
      };
      const title = () => inPage<string>(desktop, page, "document.title");
      const count = (request: string) => requests.filter(entry => entry === request).length;

      await browser.getByRole("button", { name: "More", exact: true }).click();
      await product.getByRole("menuitem", { name: /^Find on page/ }).click();
      const findField = product.getByRole("searchbox", { name: "Find on page" });
      await expectAbovePage(product, tab, findField);
      await product.getByRole("button", { name: "Close find bar" }).click();
      await expect(findField).toHaveCount(0);

      await visit("/notes");
      await desktopPageOnScreen(product, tab, "/notes");
      await clickPage(desktop, page, "#alert");
      await answer("Draft saved", "OK");
      await expect.poll(title).toBe("read");
      await clickPage(desktop, page, "#confirm");
      await expectAbovePage(product, tab, dialog);
      await browser.screenshot({ path: testInfo.outputPath("browser-ui-desktop-prompt.png") });
      await answer("Delete the draft?", "OK");
      await expect.poll(title).toBe("true");
      await clickPage(desktop, page, "#confirm");
      await answer("Delete the draft?", "Cancel");
      await expect.poll(title).toBe("false");
      await clickPage(desktop, page, "#prompt");
      const response = dialog.getByRole("textbox", { name: "Response" });
      await expect(response).toHaveValue("Draft 1");
      await response.fill("Groceries");
      await answer("Name the draft", "OK");
      await expect.poll(title).toBe("Groceries");
      await clickPage(desktop, page, "#frame-prompt");
      await expect(response).toHaveValue("List 1");
      await response.fill("Errands");
      await answer("Name the list", "OK");
      await expect.poll(title).toBe("Errands");
      // The button fills the frame. Native input at its center goes to the child document.
      await clickPage(desktop, page, "#city");
      await expect(response).toHaveValue("Porto");
      await response.fill("Lisbon");
      await answer("Frame city?", "OK");
      await expect.poll(title).toBe("Lisbon");

      const leaving = "Leave this page?";
      await browser.getByRole("button", { name: "Reload", exact: true }).click();
      await answer(leaving, "Stay");
      expect(count("GET /notes")).toBe(1);
      // Reload belongs to the page. The CompozyOS window keeps its document.
      const loadedAt = () => product.evaluate(() => performance.timeOrigin);
      const windowLoad = await loadedAt();
      await browser.getByRole("button", { name: "Reload", exact: true }).click();
      await answer(leaving, "Leave");
      await expect.poll(title).toBe("notes");
      expect(count("GET /notes")).toBe(2);
      await desktopPageOnScreen(product, tab, "/notes");

      // Chromium asks only for a page that the operator used.
      await clickPage(desktop, page, "input");
      await visit("/list");
      await answer(leaving, "Leave");
      await desktopPageOnScreen(product, tab, "/list");
      expect(count("GET /list")).toBe(1);

      await visit("/notes");
      await desktopPageOnScreen(product, tab, "/notes");
      const position = () =>
        desktop.app.evaluate(
          ({ webContents }, id) => webContents.fromId(id)?.navigationHistory.getActiveIndex(),
          page
        );
      const before = await position();
      await clickPage(desktop, page, "input");
      await browser.getByRole("button", { name: "Back", exact: true }).click();
      await answer(leaving, "Leave");
      await desktopPageOnScreen(product, tab, "/list");
      expect(await position()).toBe((before ?? 0) - 1);

      await visit("/notes");
      await desktopPageOnScreen(product, tab, "/notes");
      await clickPage(desktop, page, "#save");
      await answer(leaving, "Leave");
      await expectAbovePage(
        product,
        tab,
        product.getByText("You can leave now. Repeat your last action on the page.")
      );
      const saved = () => requests.filter(entry => entry.includes("/saved"));
      expect(saved()).toEqual([]);
      await clickPage(desktop, page, "#save");
      await desktopPageOnScreen(product, tab, "/saved");
      expect(saved()).toEqual(["POST /saved note=Buy+milk"]);
      // Reload gets the address and does not send the form again.
      await browser.getByRole("button", { name: "Reload", exact: true }).click();
      await expect.poll(saved).toEqual(["POST /saved note=Buy+milk", "GET /saved"]);
      await desktopPageOnScreen(product, tab, "/saved");
      expect(await loadedAt()).toBe(windowLoad);
      await expect(dialog).toHaveCount(0);

      // The operator closes the tab. The page is ready, so it can ask.
      const [asks = ""] = others;
      const asking = await showDesktopPage(product, browser, asks, "/other");
      await visit("/notes");
      await desktopPageOnScreen(product, asks, "/notes");
      await clickPage(desktop, asking, "input");
      await inPage<string>(desktop, asking, "document.title = 'kept'");
      const closing = browserStripTab(browser, asks);
      const close = async () => {
        await closing.hover();
        await closing.getByRole("button", { name: "Close tab" }).click();
      };
      await close();
      await answer(leaving, "Stay");
      await desktopPageOnScreen(product, asks, "/notes");
      expect(await inPage<string>(desktop, asking, "document.title")).toBe("kept");
      await close();
      await answer(leaving, "Leave");
      await expect(product.locator(`[data-browser-guest="${asks}"]`)).toHaveCount(0);
      await expect(closing).toHaveCount(0);

      await showDesktopPage(product, browser, tab, "/saved");
      await visit("/notes");
      await desktopPageOnScreen(product, tab, "/notes");
      await clickPage(desktop, page, "#alert");
      await expect(dialog).toContainText("Draft saved");
      const pagePath = `/api/workspaces/${encodeURIComponent(workspaceId)}/browsers/${tab}`;
      await runtime.requestJSON(pagePath, { method: "DELETE" });
      await expect(product.locator(`[data-browser-guest="${tab}"]`)).toHaveCount(0);
      await expect(dialog).toHaveCount(0);
      await expect
        .poll(() =>
          desktop.app.evaluate(({ webContents }, id) => webContents.fromId(id) === undefined, page)
        )
        .toBe(true);
      expect(
        await desktop.app.evaluate(
          () => (globalThis as unknown as { nativeBoxes: unknown[] }).nativeBoxes
        )
      ).toEqual([]);
    } finally {
      await server.close();
    }
  });

  // The desktop part of UT-063
  test("keeps the history of a page after the app and the daemon restart", async ({
    launchDesktop,
  }) => {
    const desktop = await launchDesktop({ environment: foreground });
    const opened = await openWorkspacePages(desktop, site, "/first");
    const [tab = ""] = opened.pages;
    await showDesktopPage(opened.product, opened.browser, tab, "/first");
    // The document of the attach is not a page of the operator.
    await expect(opened.browser.getByRole("button", { name: "Back", exact: true })).toBeDisabled();
    const address = opened.browser.getByRole("combobox", { name: "Address", exact: true });
    for (const pathname of ["/second", "/third"]) {
      await address.fill(site.url(pathname));
      await address.press("Enter");
      await desktopPageOnScreen(opened.product, tab, pathname);
    }
    await opened.browser.getByRole("button", { name: "Back", exact: true }).click();
    await desktopPageOnScreen(opened.product, tab, "/second");
    await expect(
      opened.browser.getByRole("button", { name: "Forward", exact: true })
    ).toBeEnabled();
    await desktop.closeShell();
    await desktop.cli(["daemon", "stop"]);

    const restarted = await launchDesktop({ home: desktop.home, environment: foreground });
    const product = await restarted.product();
    const runtime = desktopRuntime(restarted, product);
    await waitForDesktopPages(runtime);
    await product.goto(runtime.url(`/browser/${tab}`), { waitUntil: "domcontentloaded" });
    await focusProduct(restarted, product);
    const browser = appWindow(product, "browser");
    const page = await showDesktopPage(product, browser, tab, "/second");
    expect(
      await restarted.app.evaluate(({ webContents }, id) => {
        const history = webContents.fromId(id)?.navigationHistory;
        return [history?.getActiveIndex(), history?.getAllEntries().map(({ url }) => url)];
      }, page)
    ).toEqual([1, ["/first", "/second", "/third"].map(pathname => site.url(pathname))]);
    await browser.getByRole("button", { name: "Forward", exact: true }).click();
    await desktopPageOnScreen(product, tab, "/third");
  });

  async function startUntrustedSite(testInfo: TestInfo) {
    const keyFile = testInfo.outputPath("site.key");
    const certFile = testInfo.outputPath("site.crt");
    await promisify(execFile)("openssl", [
      "req",
      "-x509",
      "-newkey",
      "rsa:2048",
      "-nodes",
      "-days",
      "2",
      "-subj",
      "/CN=127.0.0.1",
      "-addext",
      "subjectAltName=IP:127.0.0.1",
      "-keyout",
      keyFile,
      "-out",
      certFile,
    ]);
    const cert = await readFile(certFile, "utf8");
    const secure = await startBrowserTestSite({ key: await readFile(keyFile, "utf8"), cert });
    return { secure, cert };
  }

  test("reports the same certificate failure on native agent navigation and tab inspection", async ({
    launchDesktop,
  }, testInfo) => {
    const { secure } = await startUntrustedSite(testInfo);
    try {
      const { subagent, tabId } = await openSessionPage(launchDesktop, { site, agents }, "/home");
      const tab = { tab_id: tabId };
      toolOutput(
        await subagent.call("wait", { ...tab, control_available: true, timeout_ms: 45_000 })
      );
      toolOutput(await subagent.call("control", { ...tab, action: "take" }));
      const url = secure.url("/secure");
      const code = "net::ERR_CERT_AUTHORITY_INVALID";
      const navigation = toolOutput(await subagent.call("navigate", { ...tab, url }));
      expect(navigation).toMatchObject({ ...tab, url, load_error: code, http_status: 0 });
      expect(toolOutput(await subagent.call("get", tab))).toMatchObject({
        ...tab,
        runtime: "desktop",
        load_error: { code, url },
      });
      expect(secure.requests()).toEqual([]);
    } finally {
      await secure.close();
    }
  });

  // E2E-013
  test("opens a self-signed local site after Trust and open, and does not ask again", async ({
    launchDesktop,
  }, testInfo) => {
    const { secure, cert } = await startUntrustedSite(testInfo);
    try {
      const desktop = await launchDesktop({ environment: foreground });
      const { browser, pages, product } = await openWorkspacePages(desktop, site, "/home");
      const [tab = ""] = pages;
      await showDesktopPage(product, browser, tab, "/home");
      const address = browser.getByRole("combobox", { name: "Address", exact: true });
      const visit = async (url: string) => {
        await address.fill(url);
        await address.press("Enter");
      };

      await visit(secure.url("/secure"));
      const refused = browser.getByRole("heading", { name: "This certificate is not trusted" });
      await expect(refused).toBeVisible();
      await expect(
        browser.getByText(new X509Certificate(cert).fingerprint256, { exact: true })
      ).toBeVisible();
      const stage = product.locator(`[data-browser-guest="${tab}"]`);
      await expect(stage).toHaveCSS("visibility", "hidden");
      await browser.screenshot({ path: testInfo.outputPath("browser-ui-desktop-certificate.png") });
      expect(secure.requests()).toEqual([]);
      await browser.getByRole("button", { name: "Trust and open", exact: true }).click();
      const page = await desktopPageOnScreen(product, tab, "/secure");
      await expect(stage).toHaveCSS("visibility", "visible");
      // The exception also covers what the page loads from its own site.
      const loadsData = "fetch('/data', { cache: 'no-store' }).then(({ ok }) => ok)";
      expect(await inPage<boolean>(desktop, page, loadsData)).toBe(true);

      await visit(site.url("/home"));
      await desktopPageOnScreen(product, tab, "/home");
      await visit(secure.url("/secure"));
      await desktopPageOnScreen(product, tab, "/secure");
      await expect(refused).toHaveCount(0);
    } finally {
      await secure.close();
    }
  });

  test("loads a page with a service worker and a shared worker, also on the next visit", async ({
    launchDesktop,
  }) => {
    const scripts: Record<string, string> = {
      "/service.js": `addEventListener("install", () => skipWaiting());
        addEventListener("activate", event => event.waitUntil(clients.claim()));
        addEventListener("fetch", event => event.respondWith(fetch(event.request)));`,
      "/shared.js": `addEventListener("connect", ({ ports: [port] }) =>
        fetch("/data").then(answer => answer.text()).then(text => port.postMessage(text)));`,
    };
    const server = await startPageServer(
      createServer((request, response) => {
        const script = scripts[request.url ?? ""];
        response.writeHead(200, {
          "cache-control": "no-store",
          "content-type": script ? "text/javascript" : "text/html; charset=utf-8",
        });
        if (script) response.end(script);
        else if (request.url === "/data") response.end("Order 817");
        else
          response.end(`<!doctype html><title>workers</title><p>Loading</p><script type="module">
            await navigator.serviceWorker.register("/service.js");
            await navigator.serviceWorker.ready;
            new SharedWorker("/shared.js").port.onmessage = ({ data }) => {
              document.querySelector("p").textContent = data;
            };
          </script>`);
      })
    );
    try {
      const desktop = await launchDesktop({ environment: foreground });
      const { browser, pages, product } = await openWorkspacePages(desktop, server, "/workers");
      const [tab = ""] = pages;
      const page = await showDesktopPage(product, browser, tab, "/workers");
      const workers = () =>
        inPage<[string, boolean]>(
          desktop,
          page,
          `[document.querySelector("p").textContent, navigator.serviceWorker.controller !== null]`
        );
      await expect.poll(workers).toEqual(["Order 817", true]);

      // Now the service worker loads the document, while the tab still shows another site.
      const address = browser.getByRole("combobox", { name: "Address", exact: true });
      await address.fill(site.url("/home"));
      await address.press("Enter");
      await desktopPageOnScreen(product, tab, "/home");
      await address.fill(server.url("/workers"));
      await address.press("Enter");
      await desktopPageOnScreen(product, tab, "/workers");
      await expect.poll(workers).toEqual(["Order 817", true]);
    } finally {
      await server.close();
    }
  });

  // E2E-012
  test("signs in to a site with HTTP authentication", async ({ launchDesktop }) => {
    const answers: string[] = [];
    const server = await startPageServer(
      createServer((request, response) => {
        const [, given = ""] = request.headers.authorization?.split(" ") ?? [];
        const credentials = Buffer.from(given, "base64").toString();
        if (request.url === "/orders") answers.push(credentials);
        const known = credentials === "ada:correct horse";
        response.writeHead(known ? 200 : 401, {
          "content-type": "text/html; charset=utf-8",
          ...(known ? {} : { "www-authenticate": 'Basic realm="Orders"' }),
        });
        response.end(`<!doctype html><title>orders</title><p>${known ? "Order 817" : "No access"}`);
      })
    );
    try {
      const desktop = await launchDesktop({ environment: foreground });
      const { browser, pages, product } = await openWorkspacePages(desktop, server, "/orders");
      const [tab = ""] = pages;
      const prompt = { name: `Sign in to ${new URL(server.url("/")).host}` };
      const dialog = product.getByRole("dialog", prompt);
      const signIn = async (secret: string, shown = dialog) => {
        const username = shown.getByRole("textbox", { name: "Username" });
        await expect(username).toHaveValue("");
        await username.fill("ada");
        await shown.getByLabel("Password", { exact: true }).fill(secret);
        await shown.getByRole("button", { name: "Sign in", exact: true }).click();
      };

      await dialog.getByRole("button", { name: "Cancel", exact: true }).click();
      const page = await showDesktopPage(product, browser, tab, "/orders");
      const text = () => inPage<string>(desktop, page, "document.body.textContent");
      expect(await text()).toBe("No access");
      await expect(dialog).toHaveCount(0);

      await browser.getByRole("button", { name: "Reload", exact: true }).click();
      await signIn("wrong horse");
      await expect.poll(() => answers.at(-1)).toBe("ada:wrong horse");
      await signIn("correct horse");
      await expect.poll(text).toBe("Order 817");
      await expect(dialog).toHaveCount(0);
      expect(answers.filter(Boolean)).toEqual(["ada:wrong horse", "ada:correct horse"]);

      // The app forgets the credentials, so the saved page asks for them before it has a document.
      await desktop.closeShell();
      await desktop.cli(["daemon", "stop"]);
      const restarted = await launchDesktop({ home: desktop.home, environment: foreground });
      const shell = await restarted.product();
      const runtime = desktopRuntime(restarted, shell);
      await waitForDesktopPages(runtime);
      await shell.goto(runtime.url(`/browser/${tab}`), { waitUntil: "domcontentloaded" });
      await focusProduct(restarted, shell);
      await signIn("correct horse", shell.getByRole("dialog", prompt));
      const restored = await showDesktopPage(shell, appWindow(shell, "browser"), tab, "/orders");
      expect(await inPage<string>(restarted, restored, "document.body.textContent")).toBe(
        "Order 817"
      );
    } finally {
      await server.close();
    }
  });
});
