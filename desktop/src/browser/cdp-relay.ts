import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_dialog";
import { randomUUID } from "node:crypto";
import type { Duplex } from "node:stream";
import { app, dialog, session, type BrowserWindow, type WebContents } from "electron";

import { BrowserSession, PartitionGrants, partitionHash } from "./browser-session";
import { GuestEffects } from "./guest-effects";
import { webviewCrashRecovery } from "./compositor-nudge";
import { browserKeymap } from "./browser-keymap";
import { GuestDriver, type Command } from "./guest-driver";
import { GuestMenu } from "./guest-menu";
import type { GuestMenuAction } from "./menu-event";
import { modifierKeys } from "./modifier-keys";
import { saveBrowserDownload } from "./native-download";
import { NavigationGuard, type NavigationPolicy } from "./navigation";
import { browserOpenRequest } from "./renderer-bridge";
import type { DesktopCapability } from "./uds-transport";
import type { AttachGrant } from "./webview-gate";

interface Envelope extends Command, NavigationPolicy {
  product_wc_id: number;
  workspace_id?: string;
  attach_nonce: string;
  partition: string;
  allow?: boolean;
  active?: boolean;
  human?: boolean;
  muted?: boolean;
  desktop_input_seq?: number;
  purges?: { purge_id: string; partition: string }[];
}

interface Guest {
  grant: AttachGrant;
  driver: GuestDriver;
  menu: GuestMenu;
  effects: GuestEffects;
  contents: WebContents;
  window: BrowserWindow;
}

interface Pending {
  resolve: (reply: Envelope) => void;
  reject: (error: Error) => void;
}

const sessions = new WeakMap<Electron.Session, BrowserSession>();
// Relay replacement retains the Electron session. A delayed frame must not clear its successor.
interface PurgeHistory {
  running: Map<string, Promise<void>>;
  completed: Set<string>;
}
const purgeHistory = new WeakMap<BrowserSession, PurgeHistory>();
const recentPurgeLimit = 256;

function historyFor(session: BrowserSession): PurgeHistory {
  let history = purgeHistory.get(session);
  if (!history) {
    history = { running: new Map(), completed: new Set() };
    purgeHistory.set(session, history);
  }
  return history;
}

async function clearPartition(target: BrowserSession, history: PurgeHistory, id: string) {
  try {
    await target.purge(true);
    history.completed.add(id);
    if (history.completed.size > recentPurgeLimit) {
      const oldest = history.completed.values().next().value;
      if (oldest !== undefined) history.completed.delete(oldest);
    }
  } finally {
    history.running.delete(id);
  }
}

function partitionSession(partition: string): BrowserSession {
  partitionHash(partition);
  const target = session.fromPartition(partition);
  let current = sessions.get(target);
  if (!current) {
    current = new BrowserSession(target, new PartitionGrants(app.getPath("userData"), partition));
    sessions.set(target, current);
  }
  return current;
}

const maxFrame = 64 * 1024 * 1024;

// The main process supplies the authenticated, ticket-bound UDS stream.
// No renderer sees the socket, desktop ticket or raw debugger messages.
export class CdpRelay {
  readonly #product: WebContents;
  readonly #capabilities: ReadonlySet<DesktopCapability>;
  readonly #origin: string;
  readonly #opens = new Map<string, number>();
  readonly #stream: Duplex;
  readonly #guard: NavigationGuard;
  readonly #pending = new Map<string, Pending>();
  readonly #grants = new Map<string, AttachGrant>();
  readonly #guests = new Map<string, Guest>();
  readonly #purges = new Map<string, string>();
  readonly #crashes = new Map<string, ReturnType<typeof webviewCrashRecovery>>();
  #closed = false;
  #line = "";

  constructor(
    stream: Duplex,
    product: WebContents,
    protectedOrigins: readonly string[],
    capabilities: readonly DesktopCapability[] = []
  ) {
    this.#product = product;
    this.#capabilities = new Set(capabilities);
    this.#origin = product.mainFrame.origin;
    this.#guard = new NavigationGuard([this.#origin, ...protectedOrigins]);
    this.#stream = stream;
    stream.setEncoding("utf8");
    stream.on("data", (chunk: string) => {
      try {
        const lines = (this.#line + chunk).split("\n");
        this.#line = lines.pop() ?? "";
        if (Buffer.byteLength(this.#line) > maxFrame) return this.close(true);
        for (const line of lines) {
          if (Buffer.byteLength(line) > maxFrame) return this.close(true);
          this.#receive(JSON.parse(line));
        }
      } catch {
        this.close(true);
      }
    });
    stream.once("error", () => this.close(true));
    stream.once("end", () => this.close(true));
    stream.once("close", () => this.close(true));
  }

  #send(frame: Record<string, unknown>): void {
    if (this.#closed) return;
    const line = JSON.stringify(frame) + "\n";
    if (Buffer.byteLength(line) + this.#stream.writableLength > maxFrame) return this.close(true);
    this.#stream.write(line);
  }

  #request(frame: Record<string, unknown>, ms: number): Promise<Envelope> {
    const request_id = randomUUID();
    return new Promise((resolve, reject) => {
      if (this.#closed) return reject(new Error("Browser relay disconnected."));
      const timer = setTimeout(() => {
        this.#pending.delete(request_id);
        reject(new Error("Browser relay timeout."));
      }, ms);
      this.#pending.set(request_id, {
        resolve: reply => {
          clearTimeout(timer);
          resolve(reply);
        },
        reject: error => {
          clearTimeout(timer);
          reject(error);
        },
      });
      this.#send({ ...frame, request_id });
    });
  }

  async authorize(tab: string, product: number): Promise<AttachGrant> {
    const generation = this.#opens.get(tab);
    const reply = await this.#request(
      { type: "authorize_tab_req", tab_id: tab, product_wc_id: product, driver_gen: generation },
      30_000
    );
    if (
      reply.type !== "authorize_tab_res" ||
      reply.tab_id !== tab ||
      reply.product_wc_id !== product ||
      this.#opens.get(tab) !== generation ||
      (generation !== undefined && reply.driver_gen !== generation) ||
      !reply.attach_nonce ||
      this.#purges.has(reply.partition) ||
      this.#guests.has(tab)
    ) {
      throw new Error("Browser attach denied.");
    }
    partitionSession(reply.partition);
    // A restored renderer can authorize a live binding before it receives open_tab.
    this.#opens.set(tab, reply.driver_gen);
    this.#grants.set(tab, reply);
    return reply;
  }

  guestForWindow(window: BrowserWindow, tab: string): WebContents | undefined {
    const guest = this.#guests.get(tab);
    if (!guest || guest.window !== window || guest.contents.isDestroyed()) return undefined;
    return guest.contents;
  }

  menuAction(window: BrowserWindow, tab: string, id: string, action: GuestMenuAction): boolean {
    const guest = this.#guests.get(tab);
    if (!guest || !this.guestForWindow(window, tab)) return false;
    const done = guest.menu.run(id, action);
    if (done && action === "save_image") guest.effects.gestures.approveDownload();
    return done;
  }

  async setDisplay(window: BrowserWindow, tab: string, fill: boolean, zoom: number) {
    const guest = this.#guests.get(tab);
    if (!guest || guest.window !== window || guest.contents.isDestroyed())
      throw new Error("Browser guest unavailable.");
    await guest.driver.setDisplay(fill, zoom);
  }

  keepPageZoom(): void {
    for (const { contents, driver } of this.#guests.values())
      if (!contents.isDestroyed()) driver.keepZoom();
  }

  permits(grant: AttachGrant): boolean {
    return (
      !this.#closed &&
      !this.#purges.has(grant.partition) &&
      this.#grants.get(grant.tab_id) === grant
    );
  }

  attach(window: BrowserWindow, contents: WebContents, grant: AttachGrant): boolean {
    if (!this.permits(grant) || window.webContents.id !== grant.product_wc_id) return false;
    const { tab_id, driver_gen, partition, attach_nonce, product_wc_id } = grant;
    this.#grants.delete(tab_id);
    const identity = { tab_id, driver_gen, guest_wc_id: contents.id };
    // The operator's key or right-click counts only while this page has the keyboard.
    const tellShell = (name: string, data?: Record<string, unknown>) => {
      if (
        this.guestForWindow(window, tab_id) === contents &&
        !window.isDestroyed() &&
        this.#product.mainFrame.origin === this.#origin &&
        contents.isFocused()
      )
        this.#product.send("browser:" + name, { ...data, tab_id });
    };
    const emit = (type: string, data?: Record<string, unknown>) => {
      if (type === "shortcut") return tellShell(type, data);
      if (type === "detached") this.#guests.delete(tab_id);
      if (type === "devtools" && !window.isDestroyed()) {
        window.webContents.send("browser:devtools", { tab_id, open: data?.open });
      }
      this.#send({ type, ...identity, ...data });
    };
    const isPrivate = partitionHash(partition) === null;
    const effects = new GuestEffects(contents, {
      capabilities: this.#capabilities,
      emit,
      isPrivate,
      ask: url => {
        if (!window.isDestroyed()) window.webContents.send("browser:popup", { tab_id, url });
      },
    });
    try {
      partitionSession(partition).attach(
        contents,
        {
          window,
          guard: this.#guard,
          check: async (url, resource_type, top_level, policy) => {
            const reply = await this.#request(
              {
                type: "nav_guard_req",
                ...identity,
                url,
                resource_type,
                top_level,
                policy_version: policy.policy_version,
              },
              policy.chain_timeout_ms
            );
            return (
              reply.type === "nav_guard_res" &&
              reply.tab_id === tab_id &&
              reply.driver_gen === driver_gen &&
              reply.policy_version === policy.policy_version &&
              reply.allow === true
            );
          },
          download: item =>
            saveBrowserDownload(item, {
              product: this.#product,
              origin: this.#origin,
              tabId: tab_id,
              keep: effects.keepsDownload(),
              privatePage: isPrivate ? contents : undefined,
            }),
          open: effects.open,
          dependent: effects.dependent,
          dependents: effects.dependents,
          pressed: effects.pressed,
          operatorActed: () => effects.gestures.operatorActed,
          prompt: async message => {
            if (window.isDestroyed() || !window.isVisible()) return false;
            const answer = await dialog.showMessageBox(window, {
              type: "warning",
              message,
              buttons: [
                m.desktop_dialog_deny({}, { locale: getLocale() }),
                m.desktop_dialog_allow({}, { locale: getLocale() }),
              ],
              defaultId: 0,
              cancelId: 0,
            });
            return answer.response === 1 && !window.isDestroyed() && !contents.isDestroyed();
          },
        },
        () => {
          const guest = this.#guests.get(tab_id);
          if (guest?.contents === contents) guest.driver.close();
          else contents.close();
        }
      );
      const keys = modifierKeys(window);
      keys.watch(contents);
      const driver = new GuestDriver(contents, emit, {
        reportsInput: this.#capabilities.has("input_activity"),
        keymap: () => browserKeymap(this.#product),
        modifiers: () => keys.held(),
        gestures: effects.gestures,
      });
      const menu = new GuestMenu(contents, data => {
        // Electron gives the point in the product window, and that window has its own zoom.
        const zoom = this.#product.getZoomFactor();
        const point = { x: Number(data.x) / zoom, y: Number(data.y) / zoom };
        tellShell("context_menu", { ...data, ...point });
      });
      this.#guests.set(tab_id, { driver, menu, effects, grant, contents, window });
      contents.once("destroyed", () => driver.close("crashed"));
      contents.once("render-process-gone", () => {
        if (this.#guests.get(tab_id)?.driver !== driver) return;
        driver.close("crashed");
        const recover = this.#crashes.get(tab_id) ?? webviewCrashRecovery();
        this.#crashes.set(tab_id, recover);
        const decision = recover(Date.now());
        if (!window.isDestroyed())
          window.webContents.send("browser:crash", { tab_id, ...decision });
      });
      emit("attached", { partition, attach_nonce, product_wc_id });
      return true;
    } catch {
      return false;
    }
  }

  #receive(frame: Envelope): void {
    if (this.#closed) return;
    switch (frame.type) {
      case "open_tab": {
        const request = browserOpenRequest(frame);
        if (
          !request ||
          this.#product.isDestroyed() ||
          request.product_wc_id !== this.#product.id ||
          this.#product.mainFrame.origin !== this.#origin
        )
          return;
        const { tab_id, driver_gen } = request;
        const previous = this.#guests.get(tab_id);
        const last = Math.max(
          this.#opens.get(tab_id) ?? 0,
          previous?.grant.driver_gen ?? 0,
          this.#grants.get(tab_id)?.driver_gen ?? 0
        );
        if (driver_gen <= last) return;
        this.#opens.set(tab_id, driver_gen);
        this.#grants.delete(tab_id);
        previous?.driver.close();
        this.#product.send("browser:open_tab", request);
        return;
      }
      case "nav_guard_policy":
        this.#guard.update(frame);
        return;
      case "nav_guard_res":
      case "authorize_tab_res": {
        if (!frame.request_id) return;
        const pending = this.#pending.get(frame.request_id);
        this.#pending.delete(frame.request_id);
        pending?.resolve(frame);
        return;
      }
      case "pending_partition_purges":
        for (const row of frame.purges ?? []) void this.#purge(row.purge_id, row.partition);
        return;
      case "release":
        if (this.#opens.get(frame.tab_id) === frame.driver_gen) {
          this.#opens.delete(frame.tab_id);
          this.#crashes.delete(frame.tab_id);
          if (!this.#product.isDestroyed())
            this.#product.send("browser:release", { tab_id: frame.tab_id });
        }
        if (this.#grants.get(frame.tab_id)?.driver_gen === frame.driver_gen)
          this.#grants.delete(frame.tab_id);
        break;
    }
    const guest = this.#guests.get(frame.tab_id);
    if (!guest || guest.grant.driver_gen !== frame.driver_gen) return;
    // An agent has the page now. The operator's menu must not change it.
    if (frame.active) guest.menu.cancel();
    switch (frame.type) {
      case "cdp_call":
        void guest.driver.call(frame);
        break;
      case "fence_drain":
        void guest.driver.drain(frame.epoch ?? 0, frame);
        break;
      case "prepare_unload":
        guest.driver.prepareUnload(frame.request_id);
        break;
      case "human_input_rejected":
        guest.driver.rejectInput(frame.desktop_input_seq);
        break;
      case "release":
        guest.driver.close();
        break;
      case "set_muted":
        guest.contents.setAudioMuted(frame.muted === true);
        break;
      case "reload_tainted_guest":
        guest.contents.reloadIgnoringCache();
        break;
      case "pointer":
      case "turn":
        if (frame.type === "turn")
          guest.driver.setAgentActive(frame.active === true, frame.human === true);
        if (!guest.window.isDestroyed())
          guest.window.webContents.send("browser:" + frame.type, {
            tab_id: frame.tab_id,
            params: frame.params,
            active: frame.active,
          });
        break;
    }
  }

  async #purge(purge_id: string, partition: string): Promise<void> {
    try {
      const target = partitionSession(partition);
      const history = historyFor(target);
      if (!history.completed.has(purge_id)) {
        this.#purges.set(partition, purge_id);
        for (const [id, grant] of this.#grants) {
          if (grant.partition === partition) this.#grants.delete(id);
        }
        let pending = history.running.get(purge_id);
        if (!pending) {
          pending = clearPartition(target, history, purge_id);
          history.running.set(purge_id, pending);
        }
        await pending;
      }
      if (this.#purges.get(partition) === purge_id) this.#purges.delete(partition);
      this.#send({ type: "purge_ack", purge_id, ok: true });
    } catch {
      this.#send({ type: "purge_ack", purge_id, ok: false });
    }
  }

  close(disconnected = false): void {
    if (this.#closed) return;
    this.#closed = true;
    for (const pending of this.#pending.values())
      pending.reject(new Error("Browser relay disconnected."));
    this.#pending.clear();
    this.#grants.clear();
    if (
      disconnected &&
      !this.#product.isDestroyed() &&
      this.#product.mainFrame.origin === this.#origin
    ) {
      for (const tab_id of this.#opens.keys())
        this.#product.send("browser:disconnected", { tab_id });
    }
    this.#opens.clear();
    for (const guest of this.#guests.values()) guest.driver.close("disconnected");
    this.#guests.clear();
    this.#stream.destroy();
  }
}
