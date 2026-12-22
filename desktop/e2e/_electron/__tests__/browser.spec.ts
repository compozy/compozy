import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { mkdir, readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";

import { expect, test } from "../fixtures";
import { completeOnboarding, ensureProjectWorkspaceID } from "../helpers";
import { appWindow, openAppWindow } from "../../../../web/e2e/fixtures/os-navigation";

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
