import { dirname, join } from "node:path";
import type { Duplex } from "node:stream";
import type { BrowserWindow, WebContents, WebPreferences } from "electron";

import { attachDesktopApps } from "../native-apps/relay";
import { isProductMainFrame } from "../product/product-bridge-controller";
import { desktopClientID, openBrowserTransport, type DesktopCapability } from "./uds-transport";
import { isGuestMenuAction } from "./menu-event";
import { setBrowserKeymap, validBrowserKeymap } from "./browser-keymap";
import { validBrowserID, validBrowserLength, validBrowserZoom } from "./renderer-bridge";
import { CdpRelay } from "./cdp-relay";
import { cancelBrowserDownload, saveKeptDownload, showBrowserDownload } from "./native-download";
import { partitionHash } from "./browser-session";
import { windowMoves } from "./window-moves";

export interface AttachGrant {
  tab_id: string;
  partition: string;
  driver_gen: number;
  attach_nonce: string;
  product_wc_id: number;
  /** The page has a saved position, and `restore_page` follows. It needs `page_position`. */
  restores?: boolean;
}

interface PendingAttach {
  grant: AttachGrant;
  expires: number;
}

export function attachURL(grant: AttachGrant): string {
  return (
    "about:blank#" +
    new URLSearchParams({
      tab: grant.tab_id,
      gen: String(grant.driver_gen),
      nonce: grant.attach_nonce,
    }).toString()
  );
}

export function validateWebviewAttach(
  pending: Map<string, PendingAttach>,
  sender: number,
  params: Record<string, string>,
  preferences: WebPreferences,
  preload: string,
  now = Date.now()
): AttachGrant | null {
  if (!params.src?.startsWith("about:blank#")) return null;
  const nonce = new URLSearchParams(params.src.slice(12)).get("nonce");
  if (!nonce) return null;
  const entry = pending.get(nonce);
  pending.delete(nonce);
  if (!entry || now >= entry.expires) return null;
  const grant = entry.grant;
  if (
    grant.product_wc_id !== sender ||
    grant.partition !== params.partition ||
    grant.attach_nonce !== nonce ||
    params.src !== attachURL(grant) ||
    !grant.tab_id ||
    !Number.isSafeInteger(grant.driver_gen) ||
    grant.driver_gen < 1
  )
    return null;
  try {
    partitionHash(grant.partition);
  } catch {
    return null;
  }
  for (const key of Object.keys(preferences)) {
    if (key !== "guestInstanceId") Reflect.deleteProperty(preferences, key);
  }
  Object.assign(preferences, {
    partition: grant.partition,
    preload,
    sandbox: true,
    contextIsolation: true,
    nodeIntegration: false,
    // With the sandbox and context isolation, this loads the guest preload in each frame and gives
    // the page no Node API. A key can go to a frame, so each frame must report it.
    nodeIntegrationInSubFrames: true,
    nodeIntegrationInWorker: false,
    webSecurity: true,
    webviewTag: false,
    allowRunningInsecureContent: false,
    plugins: false,
    // A page without a background is white, as in other browsers, and not the color of the app.
    transparent: false,
    // Two tabs of one host keep their own zoom, and a navigation keeps it too.
    zoomMode: "isolated",
    disableHtmlFullscreenWindowResize: true,
  });
  // Chromium restores a history only in a page that loaded nothing before.
  const kept = grant.restores ? ["partition"] : ["src", "partition"];
  for (const key of Object.keys(params)) {
    if (!kept.includes(key)) Reflect.deleteProperty(params, key);
  }
  return grant;
}

const relays = new WeakMap<WebContents, CdpRelay>();

// The authenticated main-process transport owns this binding. Guest IPC cannot
// register a relay or select the profile, partition or driver generation.
export function bindBrowserRelay(
  product: WebContents,
  stream: Duplex,
  origins: readonly string[],
  capabilities: readonly DesktopCapability[] = []
): CdpRelay {
  const relay = new CdpRelay(stream, product, origins, capabilities);
  relays.get(product)?.close();
  relays.set(product, relay);
  stream.once("close", () => {
    if (relays.get(product) === relay) relays.delete(product);
  });
  return relay;
}

/** Chromium gives each guest the new zoom of the product window. Each page keeps its own. */
export function keepPageZoom(product: WebContents): void {
  relays.get(product)?.keepPageZoom();
}

export async function checkpointBrowser(product: WebContents): Promise<void> {
  await relays.get(product)?.checkpoint();
}

export function installWebviewGate(
  window: BrowserWindow,
  origin: string,
  productPreload: string,
  closeRequested: () => boolean = () => false
): void {
  const product = window.webContents;
  // A close from the title bar can destroy all guests before the app receives window-all-closed.
  let saving = false;
  let resuming = false;
  window.on("close", event => {
    if (resuming || closeRequested() || !relays.has(product)) return;
    event.preventDefault();
    if (saving) return;
    saving = true;
    const resume = () => {
      saving = false;
      if (window.isDestroyed() || closeRequested()) return;
      resuming = true;
      try {
        window.close();
      } finally {
        resuming = false;
      }
    };
    void checkpointBrowser(product).then(resume, resume);
  });
  const preload = join(dirname(productPreload), "pick-preload.cjs");
  const pending = new Map<string, PendingAttach>();
  let attaching: { grant: AttachGrant; relay: CdpRelay } | undefined;
  let generation = 0;
  const lifetime = new AbortController();
  let connecting: Promise<CdpRelay> | undefined;
  let retry: ReturnType<typeof setTimeout> | undefined;
  let delay = 250;
  function reconnect() {
    if (
      retry ||
      lifetime.signal.aborted ||
      product.isDestroyed() ||
      product.mainFrame.origin !== new URL(origin).origin
    )
      return;
    retry = setTimeout(() => {
      retry = undefined;
      if (
        !lifetime.signal.aborted &&
        !product.isDestroyed() &&
        product.mainFrame.origin === new URL(origin).origin
      )
        void connect().catch(reconnect);
    }, delay);
    delay = Math.min(10000, delay * 2);
  }
  async function connect(): Promise<CdpRelay> {
    const existing = relays.get(product);
    if (existing) return existing;
    if (connecting) return connecting;
    connecting = openBrowserTransport(product.id, lifetime.signal)
      .then(({ stream, origins, capabilities }) => {
        try {
          if (
            stream.destroyed ||
            product.isDestroyed() ||
            product.mainFrame.origin !== new URL(origin).origin
          ) {
            throw new Error("The product window is unavailable.");
          }
          const relay = bindBrowserRelay(product, stream, origins, capabilities);
          attachDesktopApps(product.id, stream);
          clearTimeout(retry);
          retry = undefined;
          const stable = setTimeout(() => {
            delay = 250;
          }, 10000);
          stream.once("close", () => {
            clearTimeout(stable);
            if (relays.has(product)) return;
            pending.clear();
            attaching = undefined;
            reconnect();
          });
          return relay;
        } catch (error) {
          stream.destroy();
          throw error;
        }
      })
      .finally(() => {
        connecting = undefined;
      });
    return connecting;
  }
  // Connect on product load so pending purges do not require opening a tab.
  // The browser may be disabled. An explicit open retries and reports failure.
  product.on("did-finish-load", () => {
    if (product.mainFrame.origin === new URL(origin).origin) {
      void connect().catch(reconnect);
    }
  });
  product.ipc.handle("browser:client-id", event => {
    if (!isProductMainFrame(event, { window, origin }))
      throw new Error("Browser client access denied.");
    return desktopClientID;
  });
  product.ipc.handle("browser:authorize", async (event, tab: unknown) => {
    if (!isProductMainFrame(event, { window, origin }) || !validBrowserID(tab))
      throw new Error("Browser attach denied.");
    const start = generation;
    const relay = await connect();
    if (start !== generation || !isProductMainFrame(event, { window, origin })) {
      throw new Error("Browser authorization expired.");
    }
    const expires = Date.now() + 30_000;
    const grant = await relay.authorize(tab, product.id);
    if (
      start !== generation ||
      relays.get(product) !== relay ||
      !isProductMainFrame(event, { window, origin })
    ) {
      throw new Error("Browser authorization expired.");
    }
    for (const [nonce, entry] of pending) {
      if (entry.expires <= Date.now() || entry.grant.tab_id === tab) pending.delete(nonce);
    }
    pending.set(grant.attach_nonce, { grant, expires });
    return { src: attachURL(grant), partition: grant.partition };
  });
  product.ipc.handle(
    "browser:display",
    async (event, tab: unknown, fill: unknown, zoom: unknown) => {
      if (
        !isProductMainFrame(event, { window, origin }) ||
        !validBrowserID(tab) ||
        typeof fill !== "boolean" ||
        !validBrowserZoom(zoom)
      )
        throw new Error("Browser resize denied.");
      const relay = relays.get(product);
      if (!relay) throw new Error("Browser guest unavailable.");
      await relay.setDisplay(window, tab, fill, zoom);
    }
  );
  product.ipc.handle("browser:place", (event, tab: unknown, width: unknown, height: unknown) => {
    if (
      !isProductMainFrame(event, { window, origin }) ||
      !validBrowserID(tab) ||
      !validBrowserLength(width) ||
      !validBrowserLength(height)
    )
      throw new Error("Browser place denied.");
    const guest = relays.get(product)?.guestForWindow(window, tab);
    if (!guest) throw new Error("Browser guest unavailable.");
    // The shell has its own zoom, and the page does not.
    const zoom = product.getZoomFactor();
    const size = { width: Math.round(width * zoom), height: Math.round(height * zoom) };
    windowMoves(window).place(guest, size);
  });
  product.ipc.handle("browser:release-focus", (event, tab: unknown) => {
    if (!isProductMainFrame(event, { window, origin }) || !validBrowserID(tab))
      throw new Error("Browser focus change denied.");
    const guest = relays.get(product)?.guestForWindow(window, tab);
    if (guest?.isFocused() && window.isFocused()) product.focus();
  });
  product.ipc.handle("browser:keymap", (event, keymap: unknown) => {
    if (!isProductMainFrame(event, { window, origin }) || !validBrowserKeymap(keymap))
      throw new Error("Browser keymap denied.");
    setBrowserKeymap(product, keymap);
  });
  product.ipc.handle("browser:menu-action", (event, tab: unknown, id: unknown, action: unknown) => {
    if (
      !isProductMainFrame(event, { window, origin }) ||
      !validBrowserID(tab) ||
      !validBrowserID(id) ||
      !isGuestMenuAction(action)
    )
      throw new Error("Browser menu action denied.");
    if (!relays.get(product)?.menuAction(window, tab, id, action))
      throw new Error("The page no longer accepts this menu action.");
  });
  product.ipc.handle("browser:show-download", (event, id: unknown) => {
    if (!isProductMainFrame(event, { window, origin }) || !validBrowserID(id))
      throw new Error("Browser download access denied.");
    showBrowserDownload(product, id);
  });
  product.ipc.handle("browser:save-download", (event, id: unknown) => {
    if (!isProductMainFrame(event, { window, origin }) || !validBrowserID(id))
      throw new Error("Browser download access denied.");
    return saveKeptDownload(product, id);
  });
  product.ipc.handle("browser:cancel-download", (event, id: unknown) => {
    if (!isProductMainFrame(event, { window, origin }) || !validBrowserID(id))
      throw new Error("Browser download access denied.");
    cancelBrowserDownload(product, id);
  });
  product.ipc.handle("browser:toggle-devtools", (event, tab: unknown) => {
    if (!isProductMainFrame(event, { window, origin }) || !validBrowserID(tab)) {
      throw new Error("Browser DevTools access denied.");
    }
    const guest = relays.get(product)?.guestForWindow(window, tab);
    if (!guest) throw new Error("Browser guest unavailable.");
    if (guest.isDevToolsOpened()) {
      guest.closeDevTools();
    } else {
      guest.openDevTools({ mode: "detach" });
    }
  });
  const picks = new Map<string, () => void>();
  product.ipc.handle("browser:pick-mode", (event, tab: unknown, annotation: unknown) => {
    if (
      !isProductMainFrame(event, { window, origin }) ||
      !validBrowserID(tab) ||
      (annotation !== null && !validBrowserID(annotation))
    )
      throw new Error("Browser pick denied.");
    const guest = relays.get(product)?.guestForWindow(window, tab);
    if (!guest) throw new Error("Browser guest unavailable.");
    picks.get(tab)?.();
    if (annotation === null) return;
    const report = (channel: string, point?: { x: number; y: number }) => {
      cancel();
      if (!product.isDestroyed() && product.mainFrame.origin === new URL(origin).origin)
        product.send(channel, { tab_id: tab, annotation_session_id: annotation, ...point });
    };
    const stop = startGuestPick(guest, tab, annotation, point => {
      if (picks.get(tab) !== cancel || relays.get(product)?.guestForWindow(window, tab) !== guest)
        return;
      if (point) report("browser:pick", point);
      else report("browser:pick_cancelled");
    });
    const cancel = () => {
      clearTimeout(timer);
      picks.delete(tab);
      guest.removeListener("destroyed", cancel);
      guest.removeListener("did-start-navigation", onNavigation);
      stop();
    };
    const onNavigation = (event: Electron.WebContentsDidStartNavigationEventParams) => {
      if (event.isMainFrame && !event.isSameDocument) report("browser:pick_cancelled");
    };
    const timer = setTimeout(cancel, 15 * 60_000);
    picks.set(tab, cancel);
    guest.once("destroyed", cancel);
    guest.on("did-start-navigation", onNavigation);
  });
  product.on("will-attach-webview", (event, preferences, params) => {
    const relay = relays.get(product);
    // The listener belongs to this product WebContents. Also reject an
    // inconsistent sender on Electron versions that provide it on the event.
    const sender = "sender" in event && event.sender !== product ? -1 : product.id;
    const grant = validateWebviewAttach(pending, sender, params, preferences, preload);
    if (
      !grant ||
      !relay ||
      attaching ||
      product.mainFrame.origin !== new URL(origin).origin ||
      !relay.permits(grant)
    ) {
      event.preventDefault();
      return;
    }
    attaching = { grant, relay };
  });
  product.on("did-attach-webview", (_event, guest) => {
    const candidate = attaching;
    attaching = undefined;
    if (
      !candidate ||
      guest.hostWebContents !== product ||
      relays.get(product) !== candidate.relay ||
      !candidate.relay.attach(window, guest, candidate.grant)
    ) {
      if (!guest.isDestroyed()) guest.close();
    }
  });
  product.on("did-start-navigation", event => {
    if (event.isMainFrame && !event.isSameDocument) {
      for (const cancel of picks.values()) cancel();
      setBrowserKeymap(product, null);
      generation++;
      pending.clear();
      attaching = undefined;
    }
  });
  product.once("destroyed", () => {
    lifetime.abort();
    clearTimeout(retry);
    for (const cancel of picks.values()) cancel();
    relays.get(product)?.close();
    relays.delete(product);
  });
}

/** `done` gets the point of the click, or nothing when the operator pressed Escape in the page. */
export function startGuestPick(
  guest: WebContents,
  tab: string,
  session: string,
  done: (point?: { x: number; y: number }) => void
): () => void {
  const frame = guest.mainFrame;
  const ipc = guest.ipc;
  const cancel = () => {
    ipc.removeListener("browser:pick", listener);
    ipc.removeListener("browser:pick-cancel", escaped);
    if (!guest.isDestroyed()) guest.send("browser:pick-mode", null);
  };
  // Only the document that started this session can end it.
  const answer = (event: Electron.IpcMainEvent, data: unknown) => {
    if (
      event.sender !== guest ||
      event.senderFrame !== frame ||
      guest.mainFrame !== frame ||
      !data ||
      typeof data !== "object"
    )
      return undefined;
    const value = data as Record<string, unknown>;
    return value.isTrusted === true &&
      value.tab_id === tab &&
      value.annotation_session_id === session
      ? value
      : undefined;
  };
  const escaped = (event: Electron.IpcMainEvent, data: unknown) => {
    if (answer(event, data)) done();
  };
  const listener = (event: Electron.IpcMainEvent, data: unknown) => {
    const point = answer(event, data);
    if (
      !point ||
      typeof point.x !== "number" ||
      typeof point.y !== "number" ||
      !Number.isFinite(point.x) ||
      !Number.isFinite(point.y) ||
      point.x < 0 ||
      point.y < 0
    )
      return;
    done({ x: point.x, y: point.y });
  };
  ipc.on("browser:pick", listener);
  ipc.on("browser:pick-cancel", escaped);
  guest.send("browser:pick-mode", { tab_id: tab, annotation_session_id: session });
  return cancel;
}
