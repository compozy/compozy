import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_dialog";
import { randomUUID, X509Certificate } from "node:crypto";
import { mkdirSync, readFileSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import type { BrowserWindow, DownloadItem, Session, WebContents } from "electron";

import {
  parseURL,
  type NavigationGuard,
  type NavigationPolicy,
  type RequestingPage,
} from "./navigation";
import type { UntrustedCertificate } from "./page-certificates";

export function partitionHash(partition: string): string | null {
  if (/^incognito-[A-Za-z0-9_-]{16,80}$/u.test(partition)) return null;
  const hash = /^persist:browser-([a-f0-9]{20})$/u.exec(partition)?.[1];
  if (!hash) throw new Error("Invalid browser partition.");
  return hash;
}

function site(raw: string): string | null {
  const url = parseURL(raw);
  return url && ["http:", "https:"].includes(url.protocol) ? url.origin : null;
}

const permissionActions = new Map([
  ["media", m.desktop_dialog_allow_media],
  ["geolocation", m.desktop_dialog_allow_location],
  ["clipboard-read", m.desktop_dialog_allow_read_clipboard],
]);

// The click or the key of the operator is the consent, so there is no question and no stored grant.
const gesturePermissions = new Set(["clipboard-sanitized-write", "fullscreen", "pointerLock"]);

function guestPermissionAction(
  permission: string,
  requesting: string,
  embedding: string,
  main: boolean
) {
  const origin = site(requesting);
  if (!main || !origin || origin !== site(embedding)) return undefined;
  return permissionActions.get(permission);
}

export class PartitionGrants {
  readonly #path: string | null;
  #keys = new Set<string>();
  #generation = 0;

  constructor(root: string, partition: string) {
    const hash = partitionHash(partition);
    this.#path = hash && join(root, "browser-partitions", hash + ".json");
    if (!this.#path) return;
    try {
      const keys: unknown = JSON.parse(readFileSync(this.#path, "utf8"));
      if (Array.isArray(keys) && keys.every(k => typeof k === "string")) this.#keys = new Set(keys);
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error;
    }
  }

  permits(key: string): boolean {
    return this.#keys.has(key);
  }

  async request(key: string, ask: () => Promise<boolean>): Promise<boolean> {
    if (this.permits(key)) return true;
    const generation = this.#generation;
    if (!(await ask()) || generation !== this.#generation) return false;
    this.allow(key);
    return true;
  }

  /** The replacement of the partition file is the commit point. An error leaves the old grants. */
  allow(key: string): void {
    const next = new Set(this.#keys).add(key);
    if (this.#path) {
      mkdirSync(dirname(this.#path), { recursive: true, mode: 0o700 });
      const temp = this.#path + "." + randomUUID();
      try {
        writeFileSync(temp, JSON.stringify([...next]), { mode: 0o600, flag: "wx" });
        renameSync(temp, this.#path);
      } finally {
        rmSync(temp, { force: true });
      }
    }
    this.#keys = next;
  }

  clear(): void {
    this.#generation++;
    this.#keys.clear();
    if (this.#path) rmSync(this.#path, { force: true });
  }
}

// The daemon refuses a name of more than 4,096 bytes, and a character has at most four.
const maxName = 1024;

export function tlsKey(url: string, fingerprint: string, error: string): string {
  const origin = site(url);
  if (!origin?.startsWith("https://") || !fingerprint || !error)
    throw new Error("Invalid certificate exception.");
  return JSON.stringify(["tls", origin, fingerprint, error]);
}

export interface GuestPolicy {
  window: BrowserWindow;
  guard: NavigationGuard;
  /** The workspace of the tab, after the daemon named it. */
  workspace: () => string | undefined;
  check: (
    url: string,
    resource: string,
    top: boolean,
    policy: NavigationPolicy
  ) => Promise<boolean>;
  /** Opens an independent page. */
  open: (url: string, foreground: boolean) => void;
  /** Whether the page can open a window that keeps the relation to it. */
  dependent: (url: string, replayable: boolean) => boolean;
  /** The number of open windows that depend on the page. */
  dependents: (count: number) => void;
  /** The operator pressed a key or a button in a dependent window. */
  pressed: () => void;
  /**
   * The operator pressed in the page a moment ago, and the agent did nothing after it. A dependent
   * window gives the time of its own last press.
   */
  operatorActed: (pressedAt?: number) => boolean;
  download: (item: DownloadItem) => boolean;
  prompt: (message: string) => Promise<boolean>;
  /**
   * Shows the certificate in CompozyOS, or returns true when the operator already accepted it for
   * this load. Without it, an app message box asks the operator, because an older daemon and a
   * dependent window have no card. Remove the case of the daemon in v0.10.0.
   */
  untrusted?: ((certificate: UntrustedCertificate) => boolean) | undefined;
}

/**
 * A dependent window has no control of its own, so its input goes to it at once. Returns the time of
 * the last press in its current document.
 */
function watchPresses(wc: WebContents, report: () => void): () => number {
  let pressedAt = 0;
  const pressed = () => {
    pressedAt = Date.now();
    report();
  };
  wc.on("before-input-event", (_event, input) => {
    const modifier = ["Meta", "Control", "Alt", "Shift"].includes(input.key);
    if (input.type === "keyDown" && !input.isAutoRepeat && !modifier) pressed();
  });
  wc.on("before-mouse-event", (_event, mouse) => {
    if (mouse.type === "mouseDown") pressed();
  });
  wc.on("did-navigate", () => {
    pressedAt = 0;
  });
  return () => pressedAt;
}

/**
 * Electron adds the name of the app and its own name to the identity. The other tokens are true, and
 * Chromium gives the same version in the client hints.
 */
export function browserUserAgent(raw: string): string {
  return raw.replace(/(\(KHTML, like Gecko\)).*?( Chrome\/\S+).*?( Safari\/\S+)$/u, "$1$2$3");
}

// Install exactly one set of request and permission handlers per Electron session.
export class BrowserSession {
  readonly #guests = new Map<number, GuestPolicy>();
  readonly #pages = new Map<number, RequestingPage>();
  readonly #closeGuest = new Map<number, () => Promise<void>>();
  readonly #session: Session;
  readonly #grants: PartitionGrants;
  #purging = false;

  constructor(session: Session, grants: PartitionGrants) {
    this.#session = session;
    this.#grants = grants;
    // Only a page that starts later gets this identity, and the first guest comes after it.
    session.setUserAgent(browserUserAgent(session.getUserAgent()));
    session.on("will-download", (event, item, wc) => {
      const policy = wc && this.#guests.get(wc.id);
      if (!policy || this.#purging || policy.window.isDestroyed() || !policy.download(item))
        event.preventDefault();
    });
    session.setDevicePermissionHandler(() => false);
    session.setPermissionCheckHandler((wc, permission, origin, details) => {
      if (!wc || this.#purging) return false;
      const guest = this.#guests.get(wc.id);
      if (!guest || guest.window.isDestroyed() || !guest.window.isVisible()) return false;
      const top = wc.getURL();
      if (details.embeddingOrigin && site(details.embeddingOrigin) !== site(top)) return false;
      if (details.securityOrigin && site(details.securityOrigin) !== site(origin)) return false;
      if (gesturePermissions.has(permission))
        return site(origin) !== null && wc.isFocused() && guest.operatorActed();
      const action = guestPermissionAction(permission, origin, top, details.isMainFrame);
      return action !== undefined && grants.permits(JSON.stringify([site(top), permission]));
    });
    session.setPermissionRequestHandler((wc, permission, reply, details) => {
      const guest = this.#guests.get(wc.id);
      if (!guest || this.#purging || guest.window.isDestroyed() || !guest.window.isVisible())
        return reply(false);
      if (gesturePermissions.has(permission))
        return reply(
          site(details.requestingUrl) !== null && wc.isFocused() && guest.operatorActed()
        );
      const top = wc.getURL();
      const action = guestPermissionAction(
        permission,
        details.requestingUrl,
        top,
        details.isMainFrame
      );
      if (!action) return reply(false);
      const origin = site(top);
      if (!origin) return reply(false);
      const key = JSON.stringify([origin, permission]);
      void grants
        .request(key, () => guest.prompt(action({ site: origin }, { locale: getLocale() })))
        .then(
          ok =>
            reply(
              ok &&
                !wc.isDestroyed() &&
                site(wc.getURL()) === origin &&
                this.#guests.get(wc.id) === guest
            ),
          () => reply(false)
        );
    });
    session.webRequest.onBeforeRequest((details, reply) => {
      const id = details.webContentsId;
      if (id === undefined) return reply({ cancel: true });
      const guest = this.#guests.get(id);
      if (this.#purging) return reply({ cancel: true });
      if (!guest) {
        // Electron loads the inspector in a separate WebContents before devtools-opened.
        const inspector =
          this.#guests.size > 0 &&
          (details.url.startsWith("devtools://devtools/bundled/") ||
            details.url.split("?", 1)[0] === "devtools://theme/colors.css") &&
          details.webContents?.getType() === "remote" &&
          details.webContents.session === this.#session;
        return reply({ cancel: !inspector });
      }
      const top = details.resourceType === "mainFrame";
      void guest.guard
        .allows(
          details.url,
          top,
          policy => guest.check(details.url, details.resourceType, top, policy),
          this.#pages.get(id)
        )
        .then(
          ok => reply({ cancel: !ok || this.#purging || this.#guests.get(id) !== guest }),
          () => reply({ cancel: true })
        );
    });
  }

  attach(wc: WebContents, policy: GuestPolicy, close = () => wc.close()): void {
    if (this.#purging || wc.session !== this.#session)
      throw new Error("Browser partition unavailable.");
    const id = wc.id;
    this.#guests.set(id, policy);
    this.#pages.set(id, { workspace: policy.workspace, permittedBy: undefined });
    this.#closeGuest.set(id, () => {
      if (wc.isDestroyed()) return Promise.resolve();
      return new Promise<void>((resolve, reject) => {
        const destroyed = () => {
          clearTimeout(timeout);
          resolve();
        };
        const timeout = setTimeout(() => {
          wc.removeListener("destroyed", destroyed);
          reject(new Error("Guest close timeout."));
        }, 5_000);
        wc.once("destroyed", destroyed);
        close();
      });
    });
    wc.once("destroyed", () => {
      this.#guests.delete(id);
      this.#pages.delete(id);
      this.#closeGuest.delete(id);
    });
    wc.on("will-navigate", event => {
      if (!policy.guard.staticAllowed(event.url, true)) event.preventDefault();
    });
    let dependents = 0;
    wc.on("did-create-window", child => {
      if (
        this.#purging ||
        child.webContents.session !== this.#session ||
        this.#guests.get(id) !== policy
      ) {
        child.destroy();
        return;
      }
      const pressedAt = watchPresses(child.webContents, policy.pressed);
      this.attach(child.webContents, {
        ...policy,
        window: child,
        untrusted: undefined,
        operatorActed: () => policy.operatorActed(pressedAt()),
      });
      policy.dependents(++dependents);
      child.once("closed", () => policy.dependents(--dependents));
      child.webContents.setWindowOpenHandler(({ url, disposition, postBody }) => {
        // A dependent window cannot have one of its own, or replay a form.
        if (disposition !== "new-window" && !postBody && policy.guard.staticAllowed(url, true))
          policy.open(url, disposition !== "background-tab");
        return { action: "deny" };
      });
      child.show();
    });
    wc.setWindowOpenHandler(({ url, disposition, postBody }) => {
      if (
        !policy.guard.staticAllowed(url, true) ||
        this.#purging ||
        policy.window.isDestroyed() ||
        !policy.window.isVisible()
      )
        return { action: "deny" };
      if (disposition === "new-window" || postBody || url === "about:blank") {
        if (!policy.dependent(url, !postBody) || !wc.isFocused()) return { action: "deny" };
        return {
          action: "allow",
          outlivesOpener: false,
          overrideBrowserWindowOptions: {
            parent: policy.window,
            show: false,
            autoHideMenuBar: true,
            fullscreenable: false,
            webPreferences: {
              session: this.#session,
              sandbox: true,
              contextIsolation: true,
              nodeIntegration: false,
              webSecurity: true,
              webviewTag: false,
              disableHtmlFullscreenWindowResize: true,
            },
          },
        };
      }
      policy.open(url, disposition !== "background-tab");
      return { action: "deny" };
    });
    wc.on("certificate-error", (event, url, error, cert, answer, main) => {
      event.preventDefault();
      // Electron emits this event again on the app, with the same address. The answer deletes that
      // address, so an answer during the event makes the main process read freed memory.
      const reply = (trusted: boolean) => {
        setImmediate(answer, trusted);
      };
      if (this.#purging || policy.window.isDestroyed()) return reply(false);
      try {
        const origin = site(url);
        if (!origin) return reply(false);
        const fingerprint = new X509Certificate(cert.data).fingerprint256;
        const key = tlsKey(url, fingerprint, error);
        if (this.#grants.permits(key)) return reply(true);
        if (!main) return reply(false);
        if (policy.untrusted) {
          const accepted = policy.untrusted({
            failure: {
              url,
              origin,
              error_code: error,
              fingerprint,
              subject: cert.subjectName.slice(0, maxName),
              issuer: cert.issuerName.slice(0, maxName),
              expires_at: new Date(cert.validExpiry * 1000).toISOString(),
            },
            trust: () => {
              if (this.#purging || this.#guests.get(id) !== policy) return false;
              this.#grants.allow(key);
              return true;
            },
          });
          return reply(accepted);
        }
        if (!policy.window.isVisible()) return reply(false);
        void this.#grants
          .request(key, () =>
            policy.prompt(
              m.desktop_dialog_trust_site(
                { site: origin, error, fingerprint },
                { locale: getLocale() }
              )
            )
          )
          .then(
            ok => reply(ok && this.#guests.get(id) === policy && !this.#purging),
            () => reply(false)
          );
      } catch {
        reply(false);
      }
    });
  }

  async purge(closeGuests = false): Promise<void> {
    if ((!closeGuests && this.#guests.size) || this.#purging)
      throw new Error("Browser partition is in use.");
    this.#purging = true;
    try {
      if (closeGuests) await Promise.all([...this.#closeGuest.values()].map(close => close()));
      this.#grants.clear();
      await this.#session.clearStorageData();
      await this.#session.clearCache();
      await this.#session.clearAuthCache();
      await this.#session.closeAllConnections();
    } finally {
      this.#purging = false;
    }
  }
}
