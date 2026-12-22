// Throwaway gate code. This branch never merges.
import { BaseWindow, WebContentsView, type BrowserWindow, type WebContents } from "electron";
import type { CdpRelay } from "./cdp-relay";
import type { AttachGrant } from "./webview-gate";

export const gate = {
  /** "window": a never-shown window is the parent while hidden. */
  view: process.env.COMPOZY_GATE_VIEW,
  direct: process.env.COMPOZY_GATE_DIRECT === "1",
  unthrottled: process.env.COMPOZY_GATE_UNTHROTTLED === "1",
  probe: process.env.COMPOZY_GATE_PROBE,
  /** The control for the first attach: the page starts in the visible area of the app window. */
  visible: process.env.COMPOZY_GATE_FIRST === "visible",
};

/** Mouse events from CDP reach `before-mouse-event`, where the turn lock drops them. */
export const directMethod = (method: string) =>
  method.startsWith("Input.") &&
  (gate.direct || (!!gate.view && method === "Input.dispatchMouseEvent"));

let sending = false;
export const gateSending = () => sending;

/** Delivers one Input command to the widget of the guest, without the host hit test. */
export async function directInput(
  guest: WebContents,
  method: string,
  params: Record<string, unknown>
): Promise<unknown> {
  const send = (event: Parameters<WebContents["sendInputEvent"]>[0]) => {
    sending = true;
    try {
      guest.sendInputEvent(event);
    } finally {
      sending = false;
    }
  };
  if (method === "Input.insertText") {
    await guest.insertText(String(params.text));
    return {};
  }
  if (method === "Input.dispatchKeyEvent") {
    if (Array.isArray(params.commands)) {
      await guest.debugger.sendCommand("Runtime.evaluate", {
        expression: 'document.execCommand("selectAll")',
      });
      return {};
    }
    if (!params.key) return {};
    const keyCode = String(params.key);
    if (params.type === "keyUp") send({ type: "keyUp", keyCode });
    else {
      send({ type: "keyDown", keyCode });
      if (params.text) send({ type: "char", keyCode });
    }
    return {};
  }
  const point = { x: Math.round(Number(params.x)), y: Math.round(Number(params.y)) };
  if (params.type === "mouseWheel") {
    send({
      type: "mouseWheel",
      ...point,
      deltaX: -Number(params.deltaX),
      deltaY: -Number(params.deltaY),
    });
    return {};
  }
  const type =
    params.type === "mousePressed"
      ? "mouseDown"
      : params.type === "mouseReleased"
        ? "mouseUp"
        : "mouseMove";
  send({ type, ...point, button: "left", clickCount: Number(params.clickCount ?? 0) });
  return {};
}

interface Page {
  view: WebContentsView;
  shown: boolean;
}
const pages = new Map<string, Page>();
let parking: BaseWindow | undefined;
const size = { x: 0, y: 0, width: 1280, height: 720 };

function park(window: BrowserWindow, page: Page) {
  if (!window.isDestroyed()) window.contentView.removeChildView(page.view);
  if (gate.view === "window") {
    parking ??= new BaseWindow({ show: false, width: 1280, height: 720, focusable: false });
    parking.contentView.addChildView(page.view);
  }
  page.view.setBounds(size);
  page.view.webContents.setBackgroundThrottling(false);
}

export async function openGateView(
  window: BrowserWindow,
  relay: CdpRelay,
  tab: string,
  preload: string,
  address: (grant: AttachGrant) => string
) {
  const time = (label: string) => console.error("gate:", tab, label, Date.now());
  time("open request");
  const grant = await relay.authorize(tab, window.webContents.id);
  time("authorized");
  const view = new WebContentsView({
    webPreferences: {
      partition: grant.partition,
      preload,
      sandbox: true,
      contextIsolation: true,
      nodeIntegration: false,
      webSecurity: true,
      webviewTag: false,
      disableHtmlFullscreenWindowResize: true,
    },
  });
  // Electron answers a page dialog with a native box on the owner window, which would show the
  // hidden window. CDP already reports the dialog and gives the answer.
  const events = view.webContents as unknown as NodeJS.EventEmitter;
  events.removeAllListeners("-run-dialog");
  const answers = new Set<(accept: boolean, text: string) => void>();
  events.on("-run-dialog", (_info: unknown, answer: (accept: boolean, text: string) => void) => {
    time("dialog");
    // Without CDP nobody can answer, and the page would stop.
    if (view.webContents.debugger.isAttached()) answers.add(answer);
    else answer(false, "");
  });
  events.on("-cancel-dialogs", () => answers.clear());
  view.webContents.debugger.on("detach", () => {
    for (const answer of answers) answer(false, "");
    answers.clear();
  });
  view.webContents.on("will-prevent-unload", () => time("prevented unload"));
  // After the view has a parent, this shows the widget without a visible window. A hidden widget
  // starts its renderer with a low priority, and the first load is slow on a busy computer.
  const wake = () => {
    if (!view.webContents.isDestroyed()) view.webContents.setBackgroundThrottling(false);
  };
  const page = { view, shown: false };
  pages.get(tab)?.view.webContents.close();
  pages.set(tab, page);
  if (gate.visible) {
    window.contentView.addChildView(view);
    view.setBounds({ x: 160, y: 120, width: 800, height: 480 });
  } else park(window, page);
  time("placed");
  view.webContents.on("did-navigate", () => {
    time("did-navigate");
    wake();
  });
  view.webContents.on("did-finish-load", () => time("did-finish-load"));
  view.webContents.once("destroyed", () => {
    if (!window.isDestroyed()) window.contentView.removeChildView(view);
    if (parking && !parking.isDestroyed()) parking.contentView.removeChildView(view);
    if (pages.get(tab) === page) pages.delete(tab);
  });
  view.webContents.on("did-start-navigation", event => {
    if (!event.isMainFrame) return;
    time("navigation");
    wake();
  });
  // A page in a hidden window draws no frame until the first capture makes it visible.
  view.webContents.on("dom-ready", () => {
    time("dom-ready");
    void view.webContents.capturePage({ x: 0, y: 0, width: 1, height: 1 }).then(
      () => time("first capture"),
      error => console.error("gate: capture failed", tab, error)
    );
  });
  time("created");
  void view.webContents.loadURL(address(grant)).catch(() => undefined);
  if (!relay.attach(window, view.webContents, grant)) {
    console.error("gate: attach failed", tab);
    view.webContents.close();
  } else time("attach reply");
}

/** Follows the slot of the shown page and carries the shell results to the probe server. */
export function followGateSlot(window: BrowserWindow, display: (tab: string) => Promise<void>) {
  if (!gate.probe && !gate.view) return;
  let busy = false;
  const timer = setInterval(async () => {
    if (busy || window.isDestroyed()) return;
    busy = true;
    try {
      const { items, slot } = (await window.webContents.executeJavaScript(
        "window.__gateDrain ? window.__gateDrain() : { items: [] }"
      )) as {
        items: unknown[];
        slot?: { id: string; x: number; y: number; width: number; height: number };
      };
      for (const item of items)
        await fetch(gate.probe + "/shell", { method: "POST", body: JSON.stringify(item) });
      if (!gate.view) return;
      for (const [id, page] of pages) {
        const shown = slot?.id === id;
        if (shown) {
          const { x, y, width, height } = slot;
          if (!page.shown) window.contentView.addChildView(page.view);
          page.view.setBounds({ x, y, width, height });
          if (!page.shown) void display(id).catch(() => undefined);
        } else if (page.shown) park(window, page);
        page.shown = shown;
      }
    } catch {
      // The shell can load again at any time.
    } finally {
      busy = false;
    }
  }, 50);
  window.once("closed", () => clearInterval(timer));
}
