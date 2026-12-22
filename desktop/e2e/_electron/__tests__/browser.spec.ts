import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { mkdir, readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";

import type { Page } from "@playwright/test";

import {
  coverProduct,
  desktopRuntime,
  focusProduct,
  prepareBrowserAgents,
  typeAtFocus,
} from "../browser-agents";
import { expect, test, type DesktopInstance } from "../fixtures";
import { completeOnboarding, ensureProjectWorkspaceID } from "../helpers";
import {
  browserPageOnScreen,
  browserStripTab,
  sessionBrowser,
  startBrowserAgent,
  startBrowserTestSite,
  toolOutput,
  type BrowserAgent,
  type BrowserAgentSession,
  type BrowserTestSite,
} from "../../../../web/e2e/fixtures/browser-agent";
import {
  appWindow,
  openAppWindow,
  sessionWindow,
} from "../../../../web/e2e/fixtures/os-navigation";
import { sessionWindowSelectors } from "../../../../web/e2e/fixtures/selectors";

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
      await product.getByTestId("os-dock-app-menu-loops-tab").click();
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
      await guest.evaluate(node =>
        (node as Electron.WebviewTag).executeJavaScript(
          "document.getElementById('receipt').click()",
          true
        )
      );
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
      // A closed window keeps its pages. The same guest is there when the Browser opens again.
      await close.click();
      await expect(windowTab).toHaveCount(0);
      await expect(browser).toHaveCount(0);
      await expect(product.locator("[data-browser-guest]")).toHaveAttribute("inert", "");
      await openAppWindow(product, "Browser", "browser");
      await pageTab.click();
      await expect(pageTab).toHaveAttribute("aria-selected", "true");
      await expect(guest).toBeInViewport();
      expect((await metrics()).values.start).toEqual(initial.values.start);
      // The button of the last page releases its guest, and the same window shows Start.
      await head.getByRole("button", { name: "Close tab", exact: true }).click();
      await expect(guest).toHaveCount(0);
      await expect(pageTab).toHaveCount(0);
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
  const shopper = "browser-shopper";
  const reviewer = "browser-reviewer";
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

  /** A quiet conversation on screen, and the agent that works for it. */
  async function openConversation(launchDesktop: () => Promise<DesktopInstance>) {
    const desktop = await launchDesktop();
    const product = await desktop.product();
    await completeOnboarding(product);
    const workspaceId = await ensureProjectWorkspaceID(desktop, product);
    const runtime = desktopRuntime(desktop, product);
    const { session: parent } = await runtime.requestJSON<{ session: { id: string } }>(
      "/api/sessions",
      {
        method: "POST",
        body: JSON.stringify({
          agent_name: shopper,
          name: "Review the checkout",
          workspace: workspaceId,
        }),
      }
    );
    const child: BrowserAgentSession = { name: "Checkout reviewer", parentSessionId: parent.id };
    const subagent = await startBrowserAgent(product, runtime, workspaceId, reviewer, child);
    agents.push(subagent);
    await product.goto(runtime.url(`/agents/${shopper}/sessions/${parent.id}`), {
      waitUntil: "domcontentloaded",
    });
    const conversation = sessionWindow(product, parent.id);
    await expect(conversation).toBeVisible();
    // Without the app, an agent page has another browser profile.
    await expect
      .poll(
        async () =>
          (await runtime.requestJSON<{ desktop_bridge: boolean }>("/api/browser/engine"))
            .desktop_bridge
      )
      .toBe(true);
    return {
      browser: sessionBrowser(product, workspaceId, parent.id),
      composer: sessionWindowSelectors(conversation, product).composerTextarea,
      conversation,
      desktop,
      product,
      runtime,
      subagent,
      workspaceId,
    };
  }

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
    const color = await product.evaluate(async data => {
      const bytes = Uint8Array.from(atob(data), character => character.charCodeAt(0));
      const frame = await createImageBitmap(new Blob([bytes], { type: "image/png" }));
      const context = new OffscreenCanvas(frame.width, frame.height).getContext("2d");
      context?.drawImage(frame, 0, 0);
      return Array.from(
        context?.getImageData(frame.width - 4, frame.height - 4, 1, 1).data.slice(0, 3) ?? []
      );
    }, image.data);
    // The color changed with the click, so a frame from before it does not pass.
    const expected = [1, 3, 5].map(index => Number.parseInt(green.slice(index, index + 2), 16));
    expect(color).toHaveLength(3);
    for (const [index, part] of expected.entries())
      expect(Math.abs(part - (color[index] ?? 0))).toBeLessThan(12);
    return tab_id;
  }

  // E2E-001 and E2E-013
  test("keeps the operator's keyboard and screen while a subagent works on three pages", async ({
    launchDesktop,
  }) => {
    const { browser, composer, conversation, desktop, product, runtime, subagent, workspaceId } =
      await openConversation(() =>
        launchDesktop({
          environment: { COMPOZY_DESKTOP_E2E_FOREGROUND: "1" },
          prepare: ({ home }) => prepareBrowserAgents(home, shopper, reviewer),
        })
      );
    const osTabs = product.locator('[data-slot="os-tab"]');
    const osTabCount = await osTabs.count();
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
    await expect(osTabs).toHaveCount(osTabCount);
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
    await browserPageOnScreen(browser, green);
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
    const { browser, conversation, desktop, product, subagent } = await openConversation(() =>
      launchDesktop({
        prepare: ({ home }) => prepareBrowserAgents(home, shopper, reviewer),
      })
    );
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
    await browserPageOnScreen(browser, green);
  });
});
