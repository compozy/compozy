import type { Page } from "@playwright/test";

import type { DesktopInstance } from "./fixtures";

export interface FocusEvent {
  readonly at: number;
  readonly source: "app" | "product";
  readonly event: string;
  readonly detail: string;
}

/** Records each focus change in the product page and in the native windows until `stop`. */
export async function recordFocus(
  desktop: DesktopInstance,
  product: Page
): Promise<{ stop(): Promise<readonly FocusEvent[]> }> {
  const native = await desktop.app.evaluateHandle(({ app, webContents }) => {
    const events: { at: number; source: "app"; event: string; detail: string }[] = [];
    const stops: (() => void)[] = [];
    const note = (event: string, detail: string) =>
      events.push({ at: Date.now(), source: "app", event, detail });
    const focused = (_event: Electron.Event, window: Electron.BrowserWindow) =>
      note("window-focus", String(window.id));
    const blurred = (_event: Electron.Event, window: Electron.BrowserWindow) =>
      note("window-blur", String(window.id));
    const created = (_event: Electron.Event, window: Electron.BrowserWindow) =>
      note("window-created", String(window.id));
    const watch = (contents: Electron.WebContents) => {
      const focus = () => note("contents-focus", contents.getType() + ":" + contents.id);
      contents.on("focus", focus);
      stops.push(() => {
        if (!contents.isDestroyed()) contents.off("focus", focus);
      });
    };
    const added = (_event: Electron.Event, contents: Electron.WebContents) => watch(contents);
    for (const contents of webContents.getAllWebContents()) watch(contents);
    app.on("browser-window-focus", focused);
    app.on("browser-window-blur", blurred);
    app.on("browser-window-created", created);
    app.on("web-contents-created", added);
    stops.push(() => {
      app.off("browser-window-focus", focused);
      app.off("browser-window-blur", blurred);
      app.off("browser-window-created", created);
      app.off("web-contents-created", added);
    });
    return {
      stop() {
        for (const stop of stops) stop();
        return events;
      },
    };
  });
  const page = await product.evaluateHandle(() => {
    const events: { at: number; source: "product"; event: string; detail: string }[] = [];
    const name = (target: EventTarget | null) =>
      target instanceof Element
        ? target.tagName.toLowerCase() + (target.id ? "#" + target.id : "")
        : "window";
    const listen = (event: Event) =>
      events.push({
        at: Date.now(),
        source: "product",
        event: event.type,
        detail: name(event.target),
      });
    const types = ["focusin", "focusout"];
    for (const type of types) document.addEventListener(type, listen, true);
    window.addEventListener("blur", listen);
    window.addEventListener("focus", listen);
    return {
      stop() {
        for (const type of types) document.removeEventListener(type, listen, true);
        window.removeEventListener("blur", listen);
        window.removeEventListener("focus", listen);
        return events;
      },
    };
  });
  return {
    async stop() {
      const events = [
        ...(await native.evaluate(recorder => recorder.stop())),
        ...(await page.evaluate(recorder => recorder.stop())),
      ];
      await Promise.all([native.dispose(), page.dispose()]);
      return events.toSorted((a, b) => a.at - b.at);
    },
  };
}

/**
 * Types each character into the web contents that has the native focus at that moment.
 * A page that takes the focus therefore also takes the characters, as with a real keyboard.
 */
export async function typeAtFocus(
  desktop: DesktopInstance,
  text: string,
  intervalMs = 20
): Promise<void> {
  await desktop.app.evaluate(
    async ({ webContents }, { text, intervalMs }) => {
      for (const keyCode of text) {
        const target = webContents.getFocusedWebContents();
        if (target) {
          target.sendInputEvent({ type: "keyDown", keyCode });
          target.sendInputEvent({ type: "char", keyCode });
          target.sendInputEvent({ type: "keyUp", keyCode });
        }
        await new Promise(resolveDelay => setTimeout(resolveDelay, intervalMs));
      }
    },
    { text, intervalMs }
  );
}

/** Covers the product window with an opaque native window. It does not take the focus. */
export async function coverProduct(
  desktop: DesktopInstance,
  product: Page
): Promise<{ remove(): Promise<void> }> {
  const window = await desktop.app.browserWindow(product);
  const bounds = await window.evaluate((target: Electron.BrowserWindow) => target.getBounds());
  const id = await desktop.app.evaluate(({ BrowserWindow }, area) => {
    const cover = new BrowserWindow({
      ...area,
      frame: false,
      focusable: false,
      hasShadow: false,
      roundedCorners: false,
      show: false,
      backgroundColor: "#445566",
    });
    cover.setAlwaysOnTop(true, "floating");
    cover.showInactive();
    return cover.id;
  }, bounds);
  return {
    remove: async () => {
      await desktop.app.evaluate(({ BrowserWindow }, cover) => {
        BrowserWindow.fromId(cover)?.destroy();
      }, id);
    },
  };
}
