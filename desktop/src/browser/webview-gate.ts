import { dirname, join } from "node:path";
import type { Duplex } from "node:stream";
import type { BrowserWindow, WebContents, WebPreferences } from "electron";

import { isProductMainFrame } from "../product/product-bridge-controller";
import { CdpRelay } from "./cdp-relay";
import { partitionHash } from "./browser-session";

export interface AttachGrant {
  tab_id: string;
  partition: string;
  driver_gen: number;
  attach_nonce: string;
  product_wc_id: number;
}

interface PendingAttach {
  grant: AttachGrant;
  expires: number;
}

export function attachURL(grant: AttachGrant): string {
  return "about:blank#" + new URLSearchParams({
    tab: grant.tab_id, gen: String(grant.driver_gen), nonce: grant.attach_nonce,
  }).toString();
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
  if (grant.product_wc_id !== sender || grant.partition !== params.partition ||
      grant.attach_nonce !== nonce || params.src !== attachURL(grant) ||
      !grant.tab_id || !Number.isSafeInteger(grant.driver_gen) || grant.driver_gen < 1) return null;
  try {
    partitionHash(grant.partition);
  } catch {
    return null;
  }
  for (const key of Object.keys(preferences)) {
    if (key !== "guestInstanceId") Reflect.deleteProperty(preferences, key);
  }
  Object.assign(preferences, {
    partition: grant.partition, preload, sandbox: true, contextIsolation: true,
    nodeIntegration: false, nodeIntegrationInSubFrames: false, nodeIntegrationInWorker: false,
    webSecurity: true, webviewTag: false, allowRunningInsecureContent: false, plugins: false,
  });
  for (const key of Object.keys(params)) {
    if (key !== "src" && key !== "partition") Reflect.deleteProperty(params, key);
  }
  return grant;
}

const relays = new WeakMap<WebContents, CdpRelay>();

// The authenticated main-process transport owns this binding. Guest IPC cannot
// register a relay or select the profile, partition or driver generation.
export function bindBrowserRelay(product: WebContents, stream: Duplex, origins: readonly string[]): CdpRelay {
  const relay = new CdpRelay(stream, [product.mainFrame.origin, ...origins]);
  relays.get(product)?.close();
  relays.set(product, relay);
  return relay;
}

export function installWebviewGate(window: BrowserWindow, origin: string, productPreload: string): void {
  const product = window.webContents;
  const preload = join(dirname(productPreload), "pick-preload.cjs");
  const pending = new Map<string, PendingAttach>();
  let attaching: { grant: AttachGrant; relay: CdpRelay } | undefined;
  let generation = 0;
  product.ipc.handle("browser:authorize", async (event, tab: unknown) => {
    const relay = relays.get(product);
    if (!relay || !isProductMainFrame(event, { window, origin }) ||
        typeof tab !== "string" || !tab || tab.length > 256) throw new Error("Browser attach denied.");
    const start = generation;
    const expires = Date.now() + 30_000;
    const grant = await relay.authorize(tab, product.id);
    if (start !== generation || relays.get(product) !== relay || !isProductMainFrame(event, { window, origin })) {
      throw new Error("Browser authorization expired.");
    }
    for (const [nonce, entry] of pending) {
      if (entry.expires <= Date.now() || entry.grant.tab_id === tab) pending.delete(nonce);
    }
    pending.set(grant.attach_nonce, { grant, expires });
    return { src: attachURL(grant), partition: grant.partition };
  });
  product.on("will-attach-webview", (event, preferences, params) => {
    const relay = relays.get(product);
    // The listener belongs to this product WebContents. Also reject an
    // inconsistent sender on Electron versions that provide it on the event.
    const sender = "sender" in event && event.sender !== product ? -1 : product.id;
    const grant = validateWebviewAttach(pending, sender, params, preferences, preload);
    if (!grant || !relay || attaching || product.mainFrame.origin !== new URL(origin).origin ||
        !relay.permits(grant)) {
      event.preventDefault();
      return;
    }
    attaching = { grant, relay };
  });
  product.on("did-attach-webview", (_event, guest) => {
    const candidate = attaching;
    attaching = undefined;
    if (!candidate || guest.hostWebContents !== product || relays.get(product) !== candidate.relay ||
        !candidate.relay.attach(window, guest, candidate.grant)) {
      if (!guest.isDestroyed()) guest.close();
    }
  });
  product.on("did-start-navigation", event => {
    if (event.isMainFrame && !event.isSameDocument) {
      generation++;
      pending.clear();
      attaching = undefined;
    }
  });
  product.once("destroyed", () => {
    relays.get(product)?.close();
    relays.delete(product);
  });
}

export function startGuestPick(guest: WebContents, tab: string, session: string, picked: (x: number, y: number) => void): () => void {
  const frame = guest.mainFrame;
  const ipc = guest.ipc;
  const cancel = () => {
    ipc.removeListener("browser:pick", listener);
    guest.removeListener("did-start-navigation", cancel);
    guest.removeListener("destroyed", cancel);
    if (!guest.isDestroyed()) guest.send("browser:pick-mode", null);
  };
  const listener = (event: Electron.IpcMainEvent, data: unknown) => {
    if (event.sender !== guest || event.senderFrame !== frame || guest.mainFrame !== frame ||
        !data || typeof data !== "object") return;
    const point = data as Record<string, unknown>;
    if (point.isTrusted !== true || point.tab_id !== tab || point.annotation_session_id !== session ||
        typeof point.x !== "number" || typeof point.y !== "number" || !Number.isFinite(point.x) ||
        !Number.isFinite(point.y) || point.x < 0 || point.y < 0) return;
    cancel();
    picked(point.x, point.y);
  };
  ipc.on("browser:pick", listener);
  guest.once("did-start-navigation", cancel);
  guest.once("destroyed", cancel);
  guest.send("browser:pick-mode", { tab_id: tab, annotation_session_id: session });
  return cancel;
}
