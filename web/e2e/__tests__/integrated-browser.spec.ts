import { appWindow } from "../fixtures/os-navigation";
import { settingsOperatorSelectors } from "../fixtures/selectors";
import { expect, test } from "../fixtures/test";
import { completeOnboardingIfPrompted, ensureProjectWorkspace } from "../fixtures/workspace";
import {
  browserTabFixture,
  browserTabPageFixture,
} from "@/systems/browser/mocks/browser-wire-fixtures";
import { createDeferred } from "@/test/event-recorder";

test("the Browser window opens its start screen and links to Browser settings", async ({
  appPage,
  runtime,
}) => {
  await ensureProjectWorkspace(appPage, runtime);
  await appPage.goto(runtime.url("/browser"), { waitUntil: "domcontentloaded" });
  await completeOnboardingIfPrompted(appPage);
  const browser = appWindow(appPage, "browser");
  await expect(browser).toBeVisible({ timeout: 20_000 });
  await expect(browser.getByRole("combobox", { name: "Address" })).toBeEditable();
  await expect(browser.getByRole("button", { name: "Journal" })).toBeVisible();
  await browser.getByRole("button", { name: "Browser settings" }).click();

  const settings = appWindow(appPage, "settings");
  const { shell } = settingsOperatorSelectors(settings);
  await expect(shell.sectionActive("browser")).toBeVisible({ timeout: 20_000 });
  await shell.sectionLink("general").click();
  await expect(shell.sectionActive("general")).toBeVisible();
  await shell.sectionLink("browser").click();
  await expect.poll(() => new URL(appPage.url()).pathname).toBe("/settings/browser");
  await expect(shell.sectionActive("browser")).toBeVisible();
  await expect(settings.getByText("Chromium", { exact: true })).toBeVisible();
});

test.describe("Browser start and Journal", () => {
  test("returns to the address field from the Journal", async ({ appPage, runtime }) => {
    await ensureProjectWorkspace(appPage, runtime);
    await appPage.goto(runtime.url("/browser"), { waitUntil: "domcontentloaded" });
    await completeOnboardingIfPrompted(appPage);
    const browser = appWindow(appPage, "browser");
    await browser.getByRole("button", { name: "Journal", exact: true }).click();
    const search = appPage.getByPlaceholder("Search the journal");
    await search.fill("checkout");
    await appPage.getByRole("button", { name: "Clear filters", exact: true }).first().click();
    await expect(search).toHaveValue("");
    await browser
      .getByRole("navigation", { name: "Window path" })
      .getByRole("button", { name: "Browser", exact: true })
      .click();
    await expect(appPage.getByPlaceholder("Search or enter an address")).toBeEditable();
  });
});

// S5 owns the tab window, keyboard routing and page recovery.
test.describe("Browser tab window", () => {
  test("keeps the address editable and routes Find to the focused tab", async ({
    appPage,
    runtime,
  }) => {
    await ensureProjectWorkspace(appPage, runtime);
    let closes = 0;
    await appPage.route(/\/browsers\/brw_window(?:\?.*)?$/, route => {
      if (route.request().method() === "DELETE") {
        closes += 1;
        return route.fulfill({ json: { closed: true, tab_id: "brw_window" } });
      }
      if (closes)
        return route.fulfill({
          status: 404,
          json: {
            error: {
              code: "browser_tab_not_found",
              message: "Tab closed",
              reason: "closed_by_user",
            },
          },
        });
      return route.fulfill({
        json: browserTabFixture({
          viewer: { can_drive: true, driving: true, can_close: true },
          origin: { creator_kind: "human", background: false },
          state: "ready",
          tab_id: "brw_window",
          title: "Checkout",
          url: "https://shop.example/checkout",
          control: {
            owner: "human:operator",
            epoch: 1,
            devtools: false,
            draining: false,
            annotating: false,
          },
          viewport: { mode: "fill", width: 900, height: 600 },
        }),
      });
    });
    await appPage.goto(runtime.url("/browser/brw_window"), { waitUntil: "domcontentloaded" });
    await completeOnboardingIfPrompted(appPage);
    const pane = appWindow(appPage, "browser");
    const address = pane.getByRole("combobox", { name: "Address" });
    await expect(address).toBeEditable({ timeout: 20000 });
    await address.click();
    await appPage.keyboard.press("Control+l");
    await expect(address).toBeFocused();
    await appPage.keyboard.type("example.org");
    await expect(address).toHaveValue("example.org");
    await appPage.keyboard.press("Escape");
    await expect(address).toHaveValue("https://shop.example/checkout");
    await appPage.keyboard.press("Control+f");
    await expect(pane.getByLabel("Find on page")).toBeFocused();
    await appPage.keyboard.press("Escape");
    await expect(pane.getByLabel("Find on page")).toHaveCount(0);
    await appPage.keyboard.press("Control+w");
    await expect(address).toHaveCount(0);
    expect(closes).toBe(1);
    await appPage.goto(runtime.url("/browser"), { waitUntil: "domcontentloaded" });
    const start = appWindow(appPage, "browser");
    await expect(start.getByRole("combobox", { name: "Address" })).toBeVisible();
    await expect(start.getByText("Checkout", { exact: true })).toHaveCount(0);
  });
});

// S5 owns the tab strip and its groups. The daemon suites own what a close and a reopen store.
test.describe("Browser tab groups", () => {
  // E2E-004
  test("collapses a subagent's group, closes one, and returns its last page with the keyboard", async ({
    appPage,
    runtime,
  }) => {
    await ensureProjectWorkspace(appPage, runtime);
    const page = (id: string, title: string, label: string, order: number) =>
      browserTabFixture({
        tab_id: "brw_" + id,
        title,
        url: "https://shop.example/" + id,
        group: { key: "agent:" + label, label, color: order, order },
        origin: { creator_kind: "agent", background: true },
        viewer: { can_drive: true, driving: false, can_close: true },
        state: "ready",
      });
    let open = [
      page("cart", "Cart", "Checkout reviewer", 1),
      page("receipt", "Receipt", "Checkout reviewer", 1),
      page("contrast", "Contrast", "Accessibility reviewer", 2),
      page("focus", "Focus order", "Accessibility reviewer", 2),
    ];
    let closed: typeof open = [];
    const closeRequests: unknown[] = [];
    await appPage.route(/\/browsers(?:\?.*)?$/, route => {
      const wantsClosed = new URL(route.request().url()).searchParams.get("closed") === "true";
      return route.fulfill({ json: browserTabPageFixture(wantsClosed ? closed : open) });
    });
    await appPage.route(/\/browsers\/brw_[a-z]+(?:\?.*)?$/, route => {
      const tab = open.find(({ tab_id }) => route.request().url().includes(tab_id));
      return tab ? route.fulfill({ json: tab }) : route.fallback();
    });
    await appPage.route(/\/browser-close(?:\?.*)?$/, route => {
      const body = route.request().postDataJSON() as { tabs: { tab_id: string }[] };
      closeRequests.push(body);
      const ids = new Set(body.tabs.map(({ tab_id }) => tab_id));
      const closed_at = new Date().toISOString();
      closed = open.filter(({ tab_id }) => ids.has(tab_id)).map(tab => ({ ...tab, closed_at }));
      open = open.filter(({ tab_id }) => !ids.has(tab_id));
      return route.fulfill({ json: { closed: [...ids], failed: [] } });
    });
    await appPage.route(/\/browser-reopen(?:\?.*)?$/, route => {
      const last = closed.pop();
      if (!last) throw new Error("The strip asked for a tab that is not closed.");
      const tab = { ...last, life: last.life + 1, closed_at: undefined };
      open = [...open, tab];
      return route.fulfill({ json: tab });
    });
    await appPage.goto(runtime.url("/browser"), { waitUntil: "domcontentloaded" });
    await completeOnboardingIfPrompted(appPage);
    const browser = appWindow(appPage, "browser");
    const strip = browser.locator('[data-slot="tab-strip"]');
    const groups = strip.getByRole("group");
    await expect(groups).toHaveCount(2, { timeout: 20_000 });

    const reviewer = strip.getByRole("button", { name: "Checkout reviewer, 2 tabs" });
    await reviewer.click();
    await expect(reviewer).toHaveAttribute("aria-expanded", "false");
    await expect(strip.getByRole("tab")).toHaveCount(2);

    await strip
      .getByRole("button", { name: "Accessibility reviewer, 2 tabs" })
      .click({ button: "right" });
    await appPage.getByRole("menuitem", { name: "Close group" }).click();
    await expect(groups).toHaveCount(1);
    await expect(appPage.getByRole("dialog")).toHaveCount(0);
    expect(closeRequests).toEqual([
      {
        tabs: [
          { tab_id: "brw_contrast", life: 1 },
          { tab_id: "brw_focus", life: 1 },
        ],
      },
    ]);

    await appPage.keyboard.press("ControlOrMeta+Shift+T");
    await expect(
      strip.getByRole("button", { name: "Accessibility reviewer, 1 tab", exact: true })
    ).toBeVisible();
    await expect(strip.getByRole("tab", { name: /^Focus order/ })).toHaveAttribute(
      "aria-selected",
      "true"
    );
    await expect(reviewer).toHaveAttribute("aria-expanded", "false");
  });
});

// S1 owns the stream handshake, canvas density and page coordinates.
test.describe("Streamed browser scale", () => {
  test("paints at the display density and sends corner clicks in CSS pixels", async ({
    appPage,
    runtime,
  }, testInfo) => {
    await ensureProjectWorkspace(appPage, runtime);
    const dpr = testInfo.project.use.deviceScaleFactor ?? 1;
    const viewport = { mode: "freeform", width: 640, height: 320 };
    const control = {
      owner: "human:operator",
      epoch: 1,
      devtools: false,
      draining: false,
      annotating: false,
    };
    const data = await appPage.evaluate(
      ({ viewport, dpr }) => {
        const frame = document.createElement("canvas");
        frame.width = viewport.width * dpr;
        frame.height = viewport.height * dpr;
        const ctx = frame.getContext("2d");
        if (!ctx) throw new Error("Cannot create the browser fixture.");
        ctx.fillStyle = "white";
        ctx.fillRect(0, 0, frame.width, frame.height);
        return frame.toDataURL("image/jpeg").split(",")[1] ?? "";
      },
      { viewport, dpr }
    );
    const jpeg = Buffer.from(data, "base64");
    const clicks: { x: number; y: number }[] = [];
    const fourthClick = createDeferred<void>();
    const firstDisplay = createDeferred<{ dpr: number; theme?: string }>();
    await appPage.route(/\/browsers\/brw_stream(?:\?.*)?$/, route =>
      route.fulfill({
        json: browserTabFixture({
          tab_id: "brw_stream",
          title: "Stream",
          url: "https://shop.example/",
          control,
          viewport,
          scale: dpr,
        }),
      })
    );
    await appPage.route(/\/browsers\/brw_stream\/attach-ticket(?:\?.*)?$/, route =>
      route.fulfill({
        json: {
          ticket: "stream",
          mode: "operate",
          expires_at: new Date(Date.now() + 60000).toISOString(),
        },
      })
    );
    await appPage.routeWebSocket(/\/browsers\/brw_stream\/stream\?/, socket => {
      const frame = () => {
        socket.send(JSON.stringify({ type: "frame_meta", revision: 1, generation: 1, scale: dpr }));
        socket.send(jpeg);
      };
      socket.onMessage(raw => {
        const message = JSON.parse(raw.toString()) as {
          type: string;
          action?: string;
          dpr: number;
          theme?: string;
          x: number;
          y: number;
        };
        if (message.type === "display") {
          firstDisplay.resolve(message);
          frame();
        }
        if (message.type === "resume") frame();
        if (message.type === "mouse" && message.action === "mousePressed") {
          clicks.push({ x: message.x, y: message.y });
          if (clicks.length === 4) fourthClick.resolve();
        }
      });
      socket.send(
        JSON.stringify({ type: "control", ...control, features: ["display", "frame_meta"] })
      );
      socket.send(JSON.stringify({ type: "viewport", viewport, revision: 1, scale: dpr }));
    });
    await appPage.goto(runtime.url("/browser/brw_stream"), { waitUntil: "domcontentloaded" });
    await completeOnboardingIfPrompted(appPage);
    const canvas = appWindow(appPage, "browser").getByLabel("Browser page", { exact: true });
    await expect(canvas).toHaveAttribute("tabindex", "0");
    const display = await firstDisplay.promise;
    expect(display.dpr).toBe(dpr);
    expect(display.theme).toBe(await appPage.locator("html").getAttribute("data-theme"));
    await expect
      .poll(() =>
        canvas.evaluate(element => {
          if (!(element instanceof HTMLCanvasElement)) return false;
          const { width, height } = element.getBoundingClientRect();
          return (
            element.width === Math.round(width * window.devicePixelRatio) &&
            element.height === Math.round(height * window.devicePixelRatio)
          );
        })
      )
      .toBe(true);
    const box = await canvas.boundingBox();
    if (!box) throw new Error("The browser canvas has no bounds.");
    for (const [x, y] of [
      [0, 0],
      [1, 0],
      [1, 1],
      [0, 1],
    ] as const) {
      await canvas.click({ position: { x: x ? box.width - 2 : 2, y: y ? box.height - 2 : 2 } });
    }
    await fourthClick.promise;
    expect(
      clicks.map(({ x, y }) => [Math.round(x / viewport.width), Math.round(y / viewport.height)])
    ).toEqual([
      [0, 0],
      [1, 0],
      [1, 1],
      [0, 1],
    ]);
    for (const { x, y } of clicks) {
      expect(Math.min(x, viewport.width - 1 - x)).toBeLessThan(12);
      expect(Math.min(y, viewport.height - 1 - y)).toBeLessThan(12);
    }
  });
});
