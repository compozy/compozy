import { writeFile } from "node:fs/promises";

import type { Page, TestInfo } from "@playwright/test";

import type { DesktopInstance } from "./fixtures";

const prefix = "[input] ";

/** Runs in the shell and in each page of the app. It only listens. */
function watchDocument(prefix: string): void {
  if (Reflect.has(window, "inputLog")) return;
  Reflect.set(window, "inputLog", true);
  const log = (text: string) => console.debug(prefix + text);
  const name = (target: unknown) =>
    target instanceof Element
      ? [
          target.localName,
          ...["role", "aria-label", "data-slot"].map(at => target.getAttribute(at)),
        ]
          .filter(Boolean)
          .join(" ")
      : "window";
  const types = "keydown keyup mousedown mouseup click contextmenu focus blur".split(" ");
  for (const type of types)
    window.addEventListener(
      type,
      event => {
        const { target, isTrusted } = event;
        const at = event instanceof MouseEvent ? ` ${event.clientX},${event.clientY}` : "";
        const key = event instanceof KeyboardEvent ? ` ${event.code}` : "";
        log(`${type}${key}${at} ${name(target)}${isTrusted ? "" : " (script)"}`);
      },
      { capture: true, passive: true }
    );
  for (const method of ["focus", "blur"] as const) {
    const original = HTMLElement.prototype[method];
    HTMLElement.prototype[method] = function (this: HTMLElement, ...options: [FocusOptions?]) {
      const stack = new Error().stack?.split("\n").slice(2, 7).join(" <") ?? "";
      const before = name(document.activeElement);
      original.apply(this, options);
      const inert = this.closest("[inert]") ? " in an inert area" : "";
      log(`${method}() ${name(this)}${inert}, active ${before} => ${name(document.activeElement)} ${stack}`);
    };
  }
  let shown = "window";
  new MutationObserver(() => {
    const menu = document.querySelector('[role="menu"], [data-testid="os-command-palette"]');
    if (name(menu) === shown) return;
    shown = name(menu);
    log(menu ? `opened ${shown}` : "closed the menu or the palette");
  }).observe(document, { childList: true, subtree: true });
}

/**
 * Records the native input, the focus and the menus of the shell and of its pages. A test that
 * fails on a CI system alone needs the order of these events, because its image shows only the end.
 */
export async function recordInput({ app }: DesktopInstance): Promise<void> {
  await app.evaluate(
    ({ app, webContents }, { prefix, script }) => {
      if (Reflect.has(globalThis, "inputLog")) return;
      const lines: string[] = [];
      Reflect.set(globalThis, "inputLog", lines);
      const watch = (contents: Electron.WebContents) => {
        const add = (text: string) => {
          const line = `${Date.now()} ${contents.getType()} ${contents.id} ${text}`;
          return lines.length < 20_000 ? lines.push(line) - 1 : -1;
        };
        // The app can stop the event in a later listener.
        const native = (event: Electron.Event, text: string) => {
          const index = add(`native ${text}`);
          setImmediate(() => {
            if (event.defaultPrevented && index >= 0) lines[index] = `${lines[index]} (stopped)`;
          });
        };
        contents.on("before-input-event", (event, { type, code, control, meta, shift }) =>
          native(event, `${type} ${code} ${JSON.stringify({ control, meta, shift })}`)
        );
        contents.on("before-mouse-event", (event, { type, button, x, y }) => {
          if (["mouseDown", "mouseUp"].includes(type)) native(event, `${type} ${button} ${x},${y}`);
        });
        contents.on("context-menu", (_event, { x, y }) => add(`context-menu ${x},${y}`));
        contents.on("focus", () => add("contents focus"));
        contents.on("blur", () => add("contents blur"));
        contents.on("console-message", ({ message }) => {
          if (message.startsWith(prefix)) add(message.slice(prefix.length));
        });
        const listen = () => {
          contents.executeJavaScript(script).catch((error: unknown) => add(String(error)));
        };
        contents.on("dom-ready", listen);
        if (contents.getURL() && !contents.isLoadingMainFrame()) listen();
      };
      for (const contents of webContents.getAllWebContents()) watch(contents);
      app.on("web-contents-created", (_event, contents) => watch(contents));
    },
    { prefix, script: `(${watchDocument.toString()})(${JSON.stringify(prefix)})` }
  );
}

/** Writes the record next to the images of a failed test, with the state at the end. */
export async function saveInputLog(
  desktop: DesktopInstance,
  product: Page,
  testInfo: TestInfo
): Promise<void> {
  const shell = await product.evaluate(() => ({
    active: document.activeElement?.outerHTML.slice(0, 300),
    focused: document.hasFocus(),
    pages: Array.from(document.querySelectorAll<HTMLElement>("[data-browser-guest]"), stage => ({
      id: stage.dataset.browserGuest,
      inert: stage.inert,
      style: stage.style.cssText,
    })),
  }));
  const native = await desktop.app.evaluate(({ BrowserWindow, webContents }) => ({
    lines: Reflect.get(globalThis, "inputLog") as string[],
    focused: webContents.getFocusedWebContents()?.id,
    windows: BrowserWindow.getAllWindows().map(window => ({
      focused: window.isFocused(),
      zoom: window.webContents.getZoomFactor(),
      bounds: window.getContentBounds(),
    })),
  }));
  const { lines, ...state } = native;
  await writeFile(
    testInfo.outputPath("input.log"),
    [...lines, JSON.stringify({ ...state, shell }, null, 2), ""].join("\n")
  );
}
