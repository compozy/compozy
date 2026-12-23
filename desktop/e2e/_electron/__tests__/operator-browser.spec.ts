import { mkdir, readFile, readdir } from "node:fs/promises";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { chromium, type Locator, type Page } from "@playwright/test";

import {
  desktopRuntime,
  focusProduct,
  openAgentConversation,
  prepareBrowserAgents,
  waitForDesktopPages,
} from "../browser-agents";
import {
  choosePageMenuItem,
  clickPage,
  desktopPageOnScreen,
  openDesktopPage,
  popupWindowContents,
  pressCommand,
  primaryModifier,
  showDesktopPage,
  shownPageId,
} from "../browser-guest";
import { expect, test, type DesktopInstance } from "../fixtures";
import { completeOnboarding, ensureProjectWorkspaceID } from "../helpers";
import {
  browserPageOnScreen,
  browserRowPage,
  browserStripTab,
  clickBrowserRow,
  startBrowserTestSite,
  toolOutput,
  type BrowserAgent,
  type BrowserAgentRuntime,
  type BrowserTestResponse,
  type BrowserTestSite,
} from "../../../../web/e2e/fixtures/browser-agent";
import { appWindow } from "../../../../web/e2e/fixtures/os-navigation";
import { sessionWindowSelectors } from "../../../../web/e2e/fixtures/selectors";
import { provisionChromium } from "../../../../web/e2e/fixtures/runtime-chromium";

// The app hosts these pages itself, and the operator uses them with native input. The web suite
// has the same scenarios for a page that the daemon streams.
const shopper = "browser-shopper";
const reviewer = "browser-reviewer";
const blue = "#1d4ed8";
const green = "#15803d";
const purple = "#7e22ce";
const repositoryRoot = resolve(fileURLToPath(new URL(".", import.meta.url)), "../../../..");
const foreground = { COMPOZY_DESKTOP_E2E_FOREGROUND: "1" };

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

const stripTabs = (browser: Locator) => browser.locator('[data-slot="tab-strip-tab"]');
const activeTab = (browser: Locator) => browser.getByRole("tab", { selected: true });
const addressOf = (browser: Locator) => browser.getByRole("combobox", { name: "Address" });
const clipboardText = (desktop: DesktopInstance) =>
  desktop.app.evaluate(async ({ clipboard }) => (await clipboard.readText()).trim());

/** The pages of one workspace, in the Browser window of the app. */
async function openWorkspacePages(
  desktop: DesktopInstance,
  ...pathnames: string[]
): Promise<{
  browser: Locator;
  product: Page;
  runtime: BrowserAgentRuntime;
  workspaceId: string;
  pages: string[];
}> {
  const product = await desktop.product();
  await completeOnboarding(product);
  const workspaceId = await ensureProjectWorkspaceID(desktop, product);
  const runtime = desktopRuntime(desktop, product);
  await waitForDesktopPages(runtime);
  const pages: string[] = [];
  for (const pathname of pathnames)
    pages.push(await openDesktopPage(runtime, site, workspaceId, pathname));
  await product.goto(runtime.url(`/browser/${pages[0]}`), { waitUntil: "domcontentloaded" });
  await focusProduct(desktop, product);
  return { browser: appWindow(product, "browser"), product, runtime, workspaceId, pages };
}

/** A conversation whose Browser has one page of the operator, and the subagent that shares it. */
async function openSessionPage(
  launchDesktop: (options: {
    environment: NodeJS.ProcessEnv;
    prepare: (context: { home: string }) => Promise<void>;
  }) => Promise<DesktopInstance>,
  pathname: string
) {
  const desktop = await launchDesktop({
    environment: foreground,
    prepare: ({ home }) => prepareBrowserAgents(home, shopper, reviewer),
  });
  const opened = await openAgentConversation(desktop, shopper, reviewer);
  agents.push(opened.subagent);
  const { browser, conversation, product, runtime, sessionId, workspaceId } = opened;
  const tabId = await openDesktopPage(runtime, site, workspaceId, pathname, sessionId);
  await focusProduct(desktop, product);
  await conversation.getByRole("button", { name: /^Browser, 1 tab/ }).click();
  const page = await showDesktopPage(product, browser, tabId, pathname);
  return { ...opened, desktop, page, tabId };
}

// E2E-007
test("returns an app page to the waiting agent after the operator stops", async ({
  launchDesktop,
}) => {
  const timeoutSeconds = 10;
  site.serve(
    "/checkout",
    browserRowPage(
      purple,
      `<button onclick="this.step = (this.step ?? 0) + 1; document.title = 'Step ' + this.step">Next</button>`
    )
  );
  const { browser, desktop, page, product, runtime, subagent, tabId } = await openSessionPage(
    launchDesktop,
    "/checkout"
  );
  const { config } = await runtime.requestJSON<{
    config: Record<string, unknown> & { browser: Record<string, unknown> };
  }>("/api/settings/general");
  await runtime.requestJSON("/api/settings/general", {
    method: "PATCH",
    body: JSON.stringify({
      config: {
        ...config,
        browser: { ...config.browser, human_control_timeout: `${timeoutSeconds}s` },
      },
    }),
  });
  const strip = browser.getByRole("status");
  const agentHasControl = strip.filter({ hasText: "Checkout reviewer uses this page." });
  const operatorHasControl = strip.filter({ hasText: "You have control." });
  const available = { tab_id: tabId, control_available: true, timeout_ms: 45_000 };

  toolOutput(await subagent.call("wait", available));
  toolOutput(await subagent.call("control", { tab_id: tabId, action: "take" }));
  await expect(agentHasControl).toBeVisible();
  await browser.getByRole("button", { name: "Take control", exact: true }).click();
  await expect(operatorHasControl).toBeVisible();

  const click = { tab_id: tabId, action: "click", selector: "button" };
  const refused = await subagent.call("act", click);
  expect(refused.isError).toBe(true);
  expect(refused.structuredContent).toMatchObject({ release_after_seconds: timeoutSeconds });
  const waiting = subagent.call("wait", available);
  await expect(operatorHasControl).toContainText("Checkout reviewer is waiting.");

  await desktopPageOnScreen(product, tabId, "/checkout");
  const lastInput = Date.now();
  await clickPage(desktop, page, "button");
  await expect(browserStripTab(browser, tabId)).toContainText("Step 1");
  expect(toolOutput(await waiting)).toMatchObject({
    matched: true,
    condition: "control_available",
  });
  // The app reports the native press, so the time starts there and not at the take.
  expect(Date.now() - lastInput).toBeGreaterThanOrEqual(timeoutSeconds * 1_000);
  await expect(operatorHasControl).toHaveCount(0);
  toolOutput(await subagent.call("act", click));
  await expect(agentHasControl).toBeVisible();
  await expect(browserStripTab(browser, tabId)).toContainText("Step 2");
});

// E2E-009
test("opens links of an app page in tabs, blocks a page without a click, and completes a sign-in pop-up", async ({
  launchDesktop,
}) => {
  let showAdvert: (body: BrowserTestResponse) => void = () => {};
  site.serve(
    "/home",
    browserRowPage(
      blue,
      `<a id="terms" href="/terms">Terms</a>`,
      `<a id="report" href="/report" target="_blank">Report</a>`,
      `<button onclick="window.open('/signin', 'signin', 'width=480,height=640')">Sign in</button>`,
      `<script>onmessage = ({ data }) => { document.title = data; }</script>`
    )
  );
  site.serve("/ad-ready", new Promise<BrowserTestResponse>(done => (showAdvert = done)));
  site.serve(
    "/news",
    browserRowPage(green, `<script>fetch("/ad-ready").then(() => window.open("/advert"))</script>`)
  );
  site.serve(
    "/signin",
    browserRowPage(
      purple,
      `<a href="/privacy" target="_blank">Privacy</a>`,
      `<button onclick="window.opener.postMessage('signed in', location.origin); window.close()">Continue</button>`
    )
  );
  const desktop = await launchDesktop({ environment: foreground });
  const { browser, product, pages } = await openWorkspacePages(desktop, "/home");
  const [home = ""] = pages;
  const homeTab = browserStripTab(browser, home).getByRole("tab");
  const address = addressOf(browser);
  const page = await showDesktopPage(product, browser, home, "/home");

  // A page behind the others has no guest until the operator selects it.
  await clickPage(desktop, page, "#terms", { modifiers: [primaryModifier] });
  await expect(stripTabs(browser)).toHaveCount(2);
  await expect(homeTab).toHaveAttribute("aria-selected", "true");
  await expect(product.locator("[data-browser-guest]")).toHaveCount(1);
  await stripTabs(browser).nth(1).getByRole("tab").click();
  await expect(address).toHaveValue(site.url("/terms"));
  await desktopPageOnScreen(product, await shownPageId(browser), "/terms");

  await homeTab.click();
  await clickPage(desktop, await desktopPageOnScreen(product, home, "/home"), "#report");
  await expect(address).toHaveValue(site.url("/report"));
  await expect(stripTabs(browser)).toHaveCount(3);
  const report = await shownPageId(browser);
  await desktopPageOnScreen(product, report, "/report");

  // Nobody clicks in this page, so its window stays blocked until the operator opens it.
  await address.fill(site.url("/news"));
  await address.press("Enter");
  await desktopPageOnScreen(product, report, "/news");
  showAdvert("");
  const blocked = browser.getByRole("button", { name: "1 pop-up blocked" });
  await expect(blocked).toBeVisible();
  await expect(stripTabs(browser)).toHaveCount(3);
  await expect(product.getByRole("button", { name: /^(?:Allow|Block)$/ })).toHaveCount(0);
  await blocked.click();
  await product.getByRole("menuitem", { name: /\/advert/ }).click();
  await expect(address).toHaveValue(site.url("/advert"));
  await expect(stripTabs(browser)).toHaveCount(4);

  // A sign-in window keeps the relation to its opener, so it is a native window and not a tab.
  await homeTab.click();
  await clickPage(desktop, await desktopPageOnScreen(product, home, "/home"), "button");
  const signIn = await popupWindowContents(desktop, "/signin");
  await expect(stripTabs(browser)).toHaveCount(4);
  await clickPage(desktop, signIn, "a");
  await expect(address).toHaveValue(site.url("/privacy"));
  await expect(stripTabs(browser)).toHaveCount(5);
  await clickPage(desktop, signIn, "button");
  await expect(homeTab).toHaveAccessibleName(/^signed in/);
  await expect
    .poll(() => desktop.app.evaluate(({ webContents }, id) => !webContents.fromId(id), signIn))
    .toBe(true);
  // The page that the pop-up opened stays.
  await expect(address).toHaveValue(site.url("/privacy"));
  await expect(stripTabs(browser)).toHaveCount(5);
});

// TEMPORARY: records which layer drops the pointer of a page that comes back. Removed before review.
test("pointer diagnostics", async ({ launchDesktop }) => {
  const report = `<script>
    let inner = 0;
    addEventListener("mousemove", () => inner++, true);
  </script>`;
  const target = new URL(site.url("/inner"));
  target.hostname = "localhost";
  site.serve("/inner", browserRowPage(green, `<p>Inner</p>`, report));
  site.serve("/plain", browserRowPage(blue, `<p>Plain</p>`, report));
  site.serve(
    "/outer",
    `<script>const tags = []; addEventListener("mousemove", event => tags.push(event.target.tagName), true);</script>
    <iframe src="${target}" style="position:fixed;inset:0;width:100%;height:100%;border:0"></iframe>`
  );
  const busy = `<canvas width="640" height="360"></canvas><video muted autoplay playsinline></video>
    <div style="width:200px;height:200px;background:red;animation:turn 1s linear infinite"></div>
    <style>@keyframes turn { to { transform: rotate(1turn); } }</style>
    <script>
      const work = { frames: 0, video: 0, turns: 0 };
      const canvas = document.querySelector("canvas"), video = document.querySelector("video");
      const paint = canvas.getContext("2d");
      const tick = () => {
        paint.fillStyle = "hsl(" + (work.frames++ % 360) + " 90% 50%)";
        paint.fillRect(0, 0, 640, 360);
        requestAnimationFrame(tick);
      };
      tick();
      video.srcObject = canvas.captureStream(30);
      const shown = () => { work.video++; video.requestVideoFrameCallback(shown); };
      video.requestVideoFrameCallback(shown);
      addEventListener("animationiteration", () => work.turns++);
    </script>`;
  const busyTarget = new URL(site.url("/busy-inner"));
  busyTarget.hostname = "localhost";
  site.serve("/busy-inner", busy);
  site.serve("/busy", `<iframe src="${busyTarget}" width="300" height="200"></iframe>` + busy);
  const desktop = await launchDesktop({ environment: foreground });
  const { browser, product, pages } = await openWorkspacePages(
    desktop,
    "/outer",
    "/plain",
    "/busy"
  );
  const [outer = "", plain = "", busyPage = ""] = pages;
  const guestFor = (id: string) => product.locator(`[data-browser-guest="${id}"] webview`);
  const say = (...entry: unknown[]) => console.log("POINTERDIAG", JSON.stringify(entry));
  const emulate = (contents: number, enabled: boolean) =>
    desktop.app.evaluate(
      async ({ webContents }, options) => {
        await webContents
          .fromId(options.contents)
          ?.debugger.sendCommand("Emulation.setFocusEmulationEnabled", {
            enabled: options.enabled,
          });
      },
      { contents, enabled }
    );
  const listen = (contents: number) =>
    desktop.app.evaluate(({ webContents }, id) => {
      const log: unknown[] = [];
      Reflect.set(globalThis, `pointer${id}`, log);
      webContents
        .fromId(id)
        ?.on("before-mouse-event", (event, mouse) =>
          log.push([mouse.type, Math.round(mouse.x), Math.round(mouse.y), event.defaultPrevented])
        );
    }, contents);
  const inspect = (contents: number) =>
    desktop.app.evaluate(async ({ webContents }, id) => {
      const page = webContents.fromId(id);
      if (!page) return "gone";
      const log = Reflect.get(globalThis, `pointer${id}`) as unknown[];
      const read = `new Promise(done => {
        let frames = 0, tick = () => { frames++; requestAnimationFrame(tick); };
        requestAnimationFrame(tick);
        setTimeout(() => done({
          host: location.hostname, visible: document.visibilityState, focus: document.hasFocus(), frames,
          size: [innerWidth, innerHeight],
          inner: typeof inner === "number" ? inner : null,
          tags: typeof tags === "object" ? tags.splice(0) : null,
        }), 300);
      })`;
      const state = await Promise.all(
        page.mainFrame.framesInSubtree.map(frame =>
          Promise.race([
            frame.executeJavaScript(read),
            new Promise(done => setTimeout(done, 1500, "no answer")),
          ])
        )
      );
      return { mouse: log.splice(0), state };
    }, contents);
  const probe = async (id: string, contents: number, name: string) => {
    const guest = guestFor(id);
    await guest.hover({ position: { x: 12, y: 12 } });
    await guest.hover();
    await product.waitForTimeout(400);
    const host = await product.evaluate(tab => {
      const stage = document.querySelector<HTMLElement>(`[data-browser-guest="${tab}"]`);
      const box = stage?.getBoundingClientRect();
      const hit = box && document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2);
      return [stage?.style.cssText, stage?.inert, hit?.localName, document.hasFocus()];
    }, id);
    say(name, await inspect(contents), host);
  };
  const outerContents = await showDesktopPage(product, browser, outer, "/outer");
  await emulate(outerContents, false);
  await listen(outerContents);
  await product.waitForTimeout(1_500);
  await probe(outer, outerContents, "first show");
  const plainContents = await showDesktopPage(product, browser, plain, "/plain");
  await emulate(plainContents, false);
  await listen(plainContents);
  await product.waitForTimeout(1_000);
  await probe(plain, plainContents, "plain first show");

  const styles = {
    "this change": "",
    before: `[data-browser-guest][style*="visibility: hidden"] { left: -100000px !important; top: 0 !important; opacity: 0 !important; }`,
  };
  const count = () =>
    desktop.app.evaluate(async ({ webContents }, id) => {
      const frames = webContents.fromId(id)?.mainFrame.framesInSubtree ?? [];
      return [
        await frames[0]?.executeJavaScript("tags.splice(0).length"),
        await frames[1]?.executeJavaScript("inner"),
      ] as number[];
    }, outerContents);
  await product.evaluate(() => {
    const sheet = document.createElement("style");
    sheet.id = "pointer-diagnostics";
    document.head.append(sheet);
  });
  const useStyle = (css: string) =>
    product.evaluate(text => {
      const sheet = document.getElementById("pointer-diagnostics");
      if (sheet) sheet.textContent = text;
    }, css);
  const busyContents = await showDesktopPage(product, browser, busyPage, "/busy");
  await emulate(busyContents, false);
  const measure = () =>
    desktop.app.evaluate(async ({ app, webContents }, id) => {
      const frames = webContents.fromId(id)?.mainFrame.framesInSubtree ?? [];
      const pids = new Set(frames.map(frame => frame.osProcessId));
      const read = async () => ({
        at: performance.now(),
        cpu: app
          .getAppMetrics()
          .filter(({ pid, type }) => pids.has(pid) || type === "GPU")
          .map(({ pid, type, cpu }) => ({ pid, type, seconds: cpu.cumulativeCPUUsage ?? 0 })),
        work: await Promise.all(
          frames.map(
            frame =>
              frame.executeJavaScript(
                "({ ...work, visible: document.visibilityState })"
              ) as Promise<{
                frames: number;
                video: number;
                turns: number;
                visible: string;
              }>
          )
        ),
      });
      const first = await read();
      await new Promise(done => setTimeout(done, 3_000));
      const last = await read();
      const seconds = (last.at - first.at) / 1_000;
      const rate = (value: number) => Math.round((value / seconds) * 10) / 10;
      return {
        frames: last.work.map((now, index) => ({
          visible: now.visible,
          frames: rate(now.frames - (first.work[index]?.frames ?? 0)),
          video: rate(now.video - (first.work[index]?.video ?? 0)),
          turns: rate(now.turns - (first.work[index]?.turns ?? 0)),
        })),
        cpuPercent: last.cpu.map(({ pid, type, seconds: used }) => [
          type,
          rate((used - (first.cpu.find(entry => entry.pid === pid)?.seconds ?? 0)) * 100),
        ]),
      };
    }, busyContents);
  // The commands of an agent on the page, in milliseconds, and the frames of a remote viewer.
  const agentWork = () =>
    desktop.app.evaluate(async ({ webContents }, id) => {
      const page = webContents.fromId(id);
      if (!page) return "gone";
      const send = (method: string, params = {}) => page.debugger.sendCommand(method, params);
      const time = async (run: () => Promise<unknown>) => {
        const all: number[] = [];
        for (let turn = 0; turn < 4; turn++) {
          const start = performance.now();
          await Promise.race([run(), new Promise(done => setTimeout(done, 4_000))]);
          all.push(Math.round(performance.now() - start));
        }
        return all;
      };
      let x = 100;
      const move = await time(() =>
        send("Input.dispatchMouseEvent", { type: "mouseMoved", x: x++, y: 300 })
      );
      const frame = await time(() =>
        page.executeJavaScript("new Promise(done => requestAnimationFrame(() => done(true)))")
      );
      const screenshot = await time(() => send("Page.captureScreenshot", { format: "jpeg" }));
      let cast = 0;
      const count = (_event: unknown, method: string, params: { sessionId?: number }) => {
        if (method !== "Page.screencastFrame") return;
        cast++;
        void send("Page.screencastFrameAck", { sessionId: params.sessionId }).catch(() => {});
      };
      page.debugger.on("message", count);
      await send("Page.startScreencast", { format: "jpeg", quality: 92 });
      await new Promise(done => setTimeout(done, 3_000));
      await send("Page.stopScreencast");
      page.debugger.off("message", count);
      return { move, frame, screenshot, castPerSecond: Math.round(cast / 3) };
    }, busyContents);
  for (let round = 0; round < 2; round++)
    for (const [name, css] of Object.entries({ shown: undefined, ...styles })) {
      await useStyle(css ?? "");
      await showDesktopPage(product, browser, busyPage, "/busy");
      await product.waitForTimeout(500);
      if (css !== undefined) await showDesktopPage(product, browser, plain, "/plain");
      await product.waitForTimeout(1_000);
      say("work", round, name, await measure());
      say("agent", round, name, await agentWork());
    }

  for (let round = 0; round < 2; round++)
    for (const [name, css] of Object.entries(styles)) {
      await useStyle(css);
      const results: string[] = [];
      for (let turn = 0; turn < 5; turn++) {
        await showDesktopPage(product, browser, plain, "/plain");
        await product.waitForTimeout(400);
        await showDesktopPage(product, browser, outer, "/outer");
        await product.waitForTimeout(300);
        const [, before = 0] = await count();
        const guest = guestFor(outer);
        await guest.hover({ position: { x: 12, y: 12 } });
        await guest.hover();
        await product.waitForTimeout(300);
        const [document = 0, after = 0] = await count();
        results.push(`${document}/${after - before}`);
      }
      say("moves in the document / in the frame", round, name, results);
    }
});

// E2E-010, the page of the app
test("gives a page and a frame of another site their keys before CompozyOS", async ({
  launchDesktop,
}) => {
  const reportInput = `<script>
    addEventListener("mousemove", () => top.postMessage({ moved: true }, "*"));
    for (const type of ["mousedown", "mouseup", "click"])
      addEventListener(type, () => top.postMessage({ mouse: type }, "*"));
    addEventListener("keydown", event => {
      if (event.key.length === 1 && !event.ctrlKey && !event.metaKey)
        top.postMessage({ typed: event.key }, "*");
    });
  </script>`;
  const observeInput = `<script>
    let moves = 0, typed = "";
    const received = [];
    for (const type of ["mousedown", "mouseup", "click"])
      addEventListener(type, event => {
        if (event.target instanceof HTMLIFrameElement) received.push("iframe element: " + type);
      });
    onmessage = ({ data }) => {
      if (data.moved) moves++;
      if (data.mouse) received.push(data.mouse);
      if (data.typed) typed += data.typed;
      if (data === "Own search") document.title = data;
    };
  </script>`;
  const ownSearch = `<script>
    addEventListener("keydown", event => {
      if (event.code !== "KeyK" || !(event.metaKey || event.ctrlKey)) return;
      event.preventDefault();
      top.postMessage("Own search", "*");
    });
  </script>`;
  const frame = (pathname: string) => {
    const address = new URL(site.url(pathname));
    address.hostname = "localhost";
    return `<iframe src="${address}" style="position:fixed;inset:0;width:100%;height:100%;border:0"></iframe>`;
  };
  site.serve("/orders", browserRowPage(blue, `<p>Orders</p>`, observeInput, reportInput));
  site.serve(
    "/search",
    browserRowPage(green, `<p>Search</p>`, observeInput, reportInput, ownSearch)
  );
  site.serve("/orders-frame", frame("/orders") + observeInput);
  site.serve("/search-frame", frame("/search") + observeInput);
  const desktop = await launchDesktop({ environment: foreground });
  const { browser, product, pages } = await openWorkspacePages(
    desktop,
    "/orders",
    "/orders-frame",
    "/search-frame",
    "/search"
  );
  const [orders = "", ordersFrame = "", searchFrame = "", search = ""] = pages;
  const palette = product.getByTestId("os-command-palette");
  const osTabs = product.locator('[data-slot="os-tab"]');
  const target = { desktop, product };
  const guestFor = (id: string) => product.locator(`[data-browser-guest="${id}"] webview`);
  const clickIn = async (id: string) => {
    const guest = guestFor(id);
    const read = (expression: string) =>
      guest.evaluate(
        (node, code) => (node as Electron.WebviewTag).executeJavaScript(code),
        expression
      );
    const contentsId = await guest.evaluate(node =>
      (node as Electron.WebviewTag).getWebContentsId()
    );
    // Playwright emulates focus in each guest, and `document.hasFocus()` is then always true.
    await desktop.app.evaluate(async ({ webContents }, id) => {
      const page = webContents.fromId(id);
      if (!page) throw new Error("The page has no contents.");
      await page.debugger.sendCommand("Emulation.setFocusEmulationEnabled", { enabled: false });
    }, contentsId);
    // The document can finish loading before Chromium routes the pointer to its child frame.
    // Wait for a move in the target document. Only the click can request control.
    const moves: number = await read("moves");
    await expect(async () => {
      await guest.hover({ position: { x: 12, y: 12 } });
      await guest.hover();
      await expect.poll(() => read("moves"), { timeout: 500 }).toBeGreaterThan(moves);
    }).toPass({ timeout: 10_000 });
    const before: number = await read("received.length");
    await guest.click();
    await expect
      .poll(() => read(`received.slice(${before})`))
      .toEqual(["mousedown", "mouseup", "click"]);
    await expect.poll(() => read("document.hasFocus()")).toBe(true);
  };

  for (const [id, pathname] of [
    [orders, "/orders"],
    [ordersFrame, "/orders-frame"],
  ] as const) {
    await showDesktopPage(product, browser, id, pathname);
    await clickIn(id);
    await pressCommand(target, "K");
    await expect(palette).toBeVisible();
    await product.keyboard.press("Escape");
    await expect(palette).toHaveCount(0);
  }

  const osTabCount = await osTabs.count();
  await clickIn(ordersFrame);
  await pressCommand(target, "T");
  await expect(addressOf(browser)).toBeFocused();
  // Chromium routes the keys to the focused frame. Electron can report both host and guest as focused.
  await product.keyboard.type("orders");
  await expect(addressOf(browser)).toHaveValue("orders");
  await expect(addressOf(browser)).toBeFocused();
  const previous = await guestFor(ordersFrame).evaluate(node =>
    (node as Electron.WebviewTag).executeJavaScript("[document.hasFocus(), typed]")
  );
  expect(previous).toEqual([false, ""]);
  await expect(activeTab(browser)).toHaveCount(0);
  await expect(stripTabs(browser)).toHaveCount(4);
  await expect(osTabs).toHaveCount(osTabCount);

  for (const [id, pathname] of [
    [searchFrame, "/search-frame"],
    [search, "/search"],
  ] as const) {
    await showDesktopPage(product, browser, id, pathname);
    await clickIn(id);
    await pressCommand(target, "K");
    await expect(browserStripTab(browser, id)).toContainText("Own search");
    await expect(palette).toHaveCount(0);
  }

  await pressCommand(target, "W");
  await expect(browserStripTab(browser, search)).toHaveCount(0);
  await expect(browserStripTab(browser, searchFrame).getByRole("tab")).toHaveAttribute(
    "aria-selected",
    "true"
  );
  await desktopPageOnScreen(product, searchFrame, "/search-frame");
  await clickIn(searchFrame);
  await pressCommand(target, "T", { shift: true });
  await expect(browserStripTab(browser, search).getByRole("tab")).toHaveAttribute(
    "aria-selected",
    "true"
  );
});

// E2E-012
test("adds the image and the address of an app page to the conversation", async ({
  launchDesktop,
}) => {
  site.serve("/cart", browserRowPage(blue, `<p>Total 42 EUR</p>`));
  const { browser, conversation, product } = await openSessionPage(launchDesktop, "/cart");
  const { composerTextarea, composerAttachmentTile } = sessionWindowSelectors(
    conversation,
    product
  );
  await composerTextarea.fill("Why is the total wrong?");
  await browser.getByRole("button", { name: "More", exact: true }).click();
  await product.getByRole("menuitem", { name: "Add screenshot to conversation" }).click();

  await expect(composerAttachmentTile).toHaveAttribute("data-state", "ready");
  await expect(
    conversation.getByRole("button", { name: "Remove cart.png", exact: true })
  ).toBeAttached();
  await expect(composerTextarea).toContainText("Why is the total wrong?");
  await expect(composerTextarea).toContainText(site.url("/cart"));
  await expect(composerTextarea).toBeFocused();
});

// E2E-014
test("saves the operator's download from an app page, holds the agent's, and copies a selection", async ({
  launchDesktop,
}) => {
  const invoice = "item,total\nshirt,42\n";
  site.serve("/invoice.csv", { file: invoice });
  site.serve(
    "/files",
    browserRowPage(
      blue,
      `<a href="/invoice.csv">Invoice</a>`,
      `<p>Total 42 EUR</p>`,
      `<textarea></textarea>`
    )
  );
  const { desktop, page, product, subagent, tabId } = await openSessionPage(
    launchDesktop,
    "/files"
  );
  const folder = join(desktop.home, "Downloads");
  await mkdir(folder, { recursive: true });
  await desktop.app.evaluate(({ app }, path) => app.setPath("downloads", path), folder);
  const list = product.getByRole("dialog", { name: "Downloads" });
  const save = list.getByRole("button", { name: "Save invoice.csv" });

  await clickPage(desktop, page, "a");
  await product.getByRole("button", { name: "Downloads (1)" }).click();
  await expect(list.getByRole("button", { name: "Show invoice.csv in its folder" })).toBeVisible();
  await expect(save).toHaveCount(0);
  expect(await readFile(join(folder, "invoice.csv"), "utf8")).toBe(invoice);
  await product.keyboard.press("Escape");
  await expect(list).toHaveCount(0);

  // The three clicks select the paragraph, so the text also has the line ends of the paragraph.
  // The menu copies on each system. A synthetic key does not reach the Edit menu of macOS.
  await clickPage(desktop, page, "p", { clickCount: 3 });
  await clickPage(desktop, page, "p", { button: "right" });
  await choosePageMenuItem(product.getByRole("menuitem", { name: /^Copy/ }));
  await expect.poll(() => clipboardText(desktop)).toBe("Total 42 EUR");

  // The daemon must know this text, or the page can sleep and lose it.
  await desktop.app.evaluate(({ webContents }, id) => {
    const reported = new Promise<boolean>(done => {
      webContents.fromId(id)?.ipc.once("browser:paste", () => done(true));
    });
    Reflect.set(globalThis, "pasteReported", reported);
  }, page);
  await clickPage(desktop, page, "textarea", { button: "right" });
  await choosePageMenuItem(product.getByRole("menuitem", { name: /^Paste/ }));
  expect(await desktop.app.evaluate(() => Reflect.get(globalThis, "pasteReported"))).toBe(true);
  await expect
    .poll(() =>
      desktop.app.evaluate(
        ({ webContents }, id) =>
          webContents
            .fromId(id)
            ?.executeJavaScript("document.querySelector('textarea').value.trim()"),
        page
      )
    )
    .toBe("Total 42 EUR");

  toolOutput(
    await subagent.call("wait", { tab_id: tabId, control_available: true, timeout_ms: 60_000 })
  );
  toolOutput(await subagent.call("act", { tab_id: tabId, action: "click", selector: "a" }));
  await product.getByRole("button", { name: "Downloads (2)" }).click();
  await expect(list).toContainText("Not saved yet");
  expect(await readdir(folder)).toEqual(["invoice.csv"]);
  await save.click();
  await expect(
    list.getByRole("button", { name: "Show invoice (1).csv in its folder" })
  ).toBeVisible();
  await expect(save).toHaveCount(0);
  expect(await readFile(join(folder, "invoice (1).csv"), "utf8")).toBe(invoice);
});

// E2E-015
test("opens a link and copies its address from the menu of an app page", async ({
  launchDesktop,
}) => {
  site.serve("/home", browserRowPage(blue, `<a href="/report">Report</a>`));
  const desktop = await launchDesktop({ environment: foreground });
  const { browser, product, pages } = await openWorkspacePages(desktop, "/home");
  const [home = ""] = pages;
  const page = await showDesktopPage(product, browser, home, "/home");
  // The system bar of the shell has menu items too.
  const menu = product.locator('[data-slot="context-menu-content"]');
  const menuItems = menu.getByRole("menuitem");
  // On macOS, a right-click also selects the text of the link.
  const selection = process.platform === "darwin" ? ["Copy", "Search DuckDuckGo"] : [];
  const linkMenu = ["Open in new tab", "Copy link address", ...selection, "Inspect"];

  const guest = product.locator(`[data-browser-guest="${home}"] webview`);
  const window = await desktop.app.browserWindow(product);

  // The shell draws the menu at the point of the right-click, also when the product has a zoom.
  for (const level of [1, 0]) {
    const zoom = await window.evaluate((target: Electron.BrowserWindow, next) => {
      target.webContents.setZoomLevel(next);
      return target.webContents.getZoomFactor();
    }, level);
    expect(zoom > 1).toBe(level === 1);
    // The page has the size of its area again.
    await expect
      .poll(() =>
        guest.evaluate(async (node, zoom) => {
          const view = node as Electron.WebviewTag;
          const width: number = await view.executeJavaScript("innerWidth");
          return Math.abs(width * view.getZoomFactor() - view.clientWidth * zoom);
        }, zoom)
      )
      .toBeLessThan(2);
    // Chromium reports the point with the position of the area on the screen. It can have the
    // position before the zoom until the next frame, so the click repeats.
    await expect(async () => {
      if (await menuItems.count()) await product.keyboard.press("Escape");
      await expect(menuItems).toHaveCount(0);
      const point = await clickPage(desktop, page, "a", { button: "right" });
      await expect(menuItems).toHaveText(linkMenu, { timeout: 5_000 });
      const expected = await guest.evaluate(
        (node, at) => {
          const area = node.getBoundingClientRect();
          return { x: area.x + at.x, y: area.y + at.y };
        },
        { x: point.x / zoom, y: point.y / zoom }
      );
      const box = await menu.evaluate(node => node.getBoundingClientRect().toJSON());
      const distance = Math.max(Math.abs(box.x - expected.x), Math.abs(box.y - expected.y));
      expect(distance).toBeLessThanOrEqual(12);
    }).toPass({ timeout: 20_000 });
    if (level === 0) break;
    await product.keyboard.press("Escape");
    await expect(menuItems).toHaveCount(0);
  }
  await choosePageMenuItem(menuItems.filter({ hasText: "Open in new tab" }));
  await expect(stripTabs(browser)).toHaveCount(2);
  await expect(browserStripTab(browser, home).getByRole("tab")).toHaveAttribute(
    "aria-selected",
    "true"
  );

  await clickPage(desktop, page, "a", { button: "right" });
  await choosePageMenuItem(menuItems.filter({ hasText: "Copy link address" }));
  await expect.poll(() => clipboardText(desktop)).toBe(site.url("/report"));

  await stripTabs(browser).nth(1).getByRole("tab").click();
  await expect(addressOf(browser)).toHaveValue(site.url("/report"));
  await desktopPageOnScreen(product, await shownPageId(browser), "/report");
});

test("shares an app page with a web client and keeps the size of the app", async ({
  launchDesktop,
}, testInfo) => {
  site.serve(
    "/shared",
    browserRowPage(
      blue,
      `<button onclick="clicks.push('First')">First</button>`,
      `<button onclick="clicks.push('Second')">Second</button>`,
      `<script>var clicks = [];</script>`
    )
  );
  const desktop = await launchDesktop({ environment: foreground });
  const { browser, product, pages, runtime, workspaceId } = await openWorkspacePages(
    desktop,
    "/shared"
  );
  const [shared = ""] = pages;
  await showDesktopPage(product, browser, shared, "/shared");
  const guest = product.locator(`[data-browser-guest="${shared}"] webview`);
  const size = () =>
    guest.evaluate(async node => {
      const page = node as Electron.WebviewTag;
      return [
        page.clientWidth,
        page.clientHeight,
        ...(await page.executeJavaScript("[innerWidth, innerHeight]")),
      ];
    });
  const before = await size();
  expect(before.slice(2)).toEqual(before.slice(0, 2));

  const web = await chromium.launch({ executablePath: await provisionChromium(repositoryRoot) });
  const client = await web.newPage({ viewport: { width: 1000, height: 640 } });
  try {
    // A new client shows All projects, so the link names the project of the page.
    const link = `/browser/${shared}?workspace=${encodeURIComponent(workspaceId)}`;
    await client.goto(runtime.url(link), { waitUntil: "domcontentloaded" });
    const picture = await browserPageOnScreen(appWindow(client, "browser"), blue, {
      sharedDesktop: true,
    });
    // The picture keeps the shape of the page in the app, also in a window of another shape. Its
    // bitmap has that shape only after a frame of the correct size, and then it accepts a click.
    const [width = 0, height = 0] = before;
    await expect
      .poll(() =>
        picture.evaluate((element, shape) => {
          if (!(element instanceof HTMLCanvasElement) || element.tabIndex !== 0) return false;
          const box = element.getBoundingClientRect();
          return [box.width / box.height, element.width / element.height].every(
            ratio => Math.abs(ratio - shape) < 0.03
          );
        }, width / height)
      )
      .toBe(true);
    // A wrong size moves the click to another row, so one click must be sufficient.
    await clickBrowserRow(picture, 1);
    const clicks = () =>
      guest.evaluate(node => (node as Electron.WebviewTag).executeJavaScript("clicks"));
    await expect.poll(clicks).toEqual(["Second"]);
    expect(await size()).toEqual(before);
  } catch (error) {
    // The images of a failed test show only the windows of the app.
    await client.screenshot({ path: testInfo.outputPath("web-client.png") }).catch(() => undefined);
    throw error;
  } finally {
    await web.close();
  }
});
