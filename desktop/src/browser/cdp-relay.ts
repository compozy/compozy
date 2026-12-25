import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_dialog";
import type { Duplex } from "node:stream";
import { dialog, type BrowserWindow, type WebContents } from "electron";

import { partitionHash } from "./browser-session";
import { readChromeFiles } from "./chrome-files";
import { GuestEffects } from "./guest-effects";
import { webviewCrashRecovery } from "./compositor-nudge";
import { browserKeymap } from "./browser-keymap";
import { GuestDriver } from "./guest-driver";
import { GuestMenu } from "./guest-menu";
import type { GuestMenuAction } from "./menu-event";
import { InputLeases } from "./input-lease";
import { modifierKeys } from "./modifier-keys";
import { saveBrowserDownload } from "./native-download";
import { NavigationGuard } from "./navigation";
import { PageCertificates } from "./page-certificates";
import { PageLease } from "./page-lease";
import { connectEmptyPage, dropAttachEntry, validPagePosition } from "./page-restore";
import { ownSignIn, signInLimit } from "./page-sign-in";
import { partitionSession, purgePartition } from "./partitions";
import { drained, type Envelope } from "./relay-envelope";
import { RelayRequests } from "./relay-requests";
import { browserOpenRequest } from "./renderer-bridge";
import type { DesktopCapability } from "./uds-transport";
import type { AttachGrant } from "./webview-gate";
import { windowMoves } from "./window-moves";

interface Guest {
  grant: AttachGrant;
  driver: GuestDriver;
  menu: GuestMenu;
  effects: GuestEffects;
  lease: PageLease | undefined;
  certificates: PageCertificates | undefined;
  contents: WebContents;
  window: BrowserWindow;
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
  readonly #requests = new RelayRequests<Envelope>(frame => this.#send(frame));
  readonly #leases: InputLeases | undefined;
  readonly #workspaces = new Map<string, string>();
  readonly #grants = new Map<string, AttachGrant>();
  readonly #guests = new Map<string, Guest>();
  readonly #purges = new Map<string, string>();
  readonly #crashes = new Map<string, ReturnType<typeof webviewCrashRecovery>>();
  #chromeAnswers = Promise.resolve();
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
    if (this.#capabilities.has("input_lease")) this.#leases = new InputLeases(product);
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

  async checkpoint(): Promise<void> {
    if (!this.#guests.size || !this.#capabilities.has("cookie_checkpoint")) return;
    for (let attempt = 0; attempt < 2; attempt++)
      if ((await this.#requests.sendShared("cookie_checkpoint_req", 5000)).ok) return;
    throw new Error("Browser checkpoint failed.");
  }

  async authorize(tab: string, product: number): Promise<AttachGrant> {
    const generation = this.#opens.get(tab);
    const reply = await this.#requests.send(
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
    if (reply.workspace_id) this.#workspaces.set(tab, reply.workspace_id);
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

  #tellProduct(channel: string, data: Record<string, unknown>) {
    if (!this.#product.isDestroyed() && this.#product.mainFrame.origin === this.#origin)
      this.#product.send(channel, data);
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
      if (type === "detached") {
        lease?.cancel();
        life.abort();
        this.#guests.delete(tab_id);
      }
      if (type === "devtools" && !window.isDestroyed()) {
        window.webContents.send("browser:devtools", { tab_id, open: data?.open });
      }
      this.#send({ type, ...identity, ...data });
    };
    const life = new AbortController();
    const lease = this.#leases && new PageLease(this.#leases, contents.id, emit);
    const certificates = this.#capabilities.has("certificate_trust")
      ? new PageCertificates(contents, emit)
      : undefined;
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
      // Before the debugger and each listener, because the daemon must not see this navigation.
      if (grant.restores) connectEmptyPage(contents);
      partitionSession(partition).attach(
        contents,
        {
          window,
          guard: this.#guard,
          workspace: () => this.#workspaces.get(tab_id),
          check: async (url, resource_type, top_level, policy) => {
            const reply = await this.#requests.send(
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
          operatorActed: pressedAt => effects.gestures.operatorActed(pressedAt),
          untrusted: certificates && (certificate => certificates.report(certificate)),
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
        lease: lease && (() => lease.lease),
        ownsDialogs: this.#capabilities.has("page_dialogs"),
      });
      windowMoves(window).watch(contents, driver);
      this.#leases?.add({
        contents,
        releaseInput: () => driver.interruptInput(),
        moveKeyboard: page => this.#tellProduct("browser:keyboard", { tab_id, page }),
      });
      if (this.#capabilities.has("http_auth"))
        ownSignIn(contents, async (request, unneeded) => {
          const frame = { type: "http_auth_req", ...identity, ...request };
          const signal = unneeded ? AbortSignal.any([life.signal, unneeded]) : life.signal;
          const reply = await this.#requests.send(frame, signInLimit, signal, request_id => {
            // The end of the page also ends its sign-in in the daemon.
            if (!life.signal.aborted) emit("http_auth_end", { request_id });
          });
          const valid = reply.tab_id === tab_id && reply.driver_gen === driver_gen;
          return valid && reply.type === "http_auth_res" ? reply : {};
        });
      dropAttachEntry(contents);
      const menu = new GuestMenu(contents, data => {
        // Electron gives the point in the product window, and that window has its own zoom.
        const zoom = this.#product.getZoomFactor();
        const point = { x: Number(data.x) / zoom, y: Number(data.y) / zoom };
        tellShell("context_menu", { ...data, ...point });
      });
      this.#guests.set(tab_id, {
        driver,
        menu,
        effects,
        lease,
        certificates,
        grant,
        contents,
        window,
      });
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
        const { tab_id, driver_gen, workspace_id } = request;
        if (workspace_id && driver_gen >= (this.#opens.get(tab_id) ?? 0))
          this.#workspaces.set(tab_id, workspace_id);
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
      case "http_auth_res":
      case "cookie_checkpoint_res":
      case "authorize_tab_res":
        this.#requests.answer(frame.request_id, frame);
        return;
      case "chrome_files_req":
        if (
          this.#capabilities.has(
            frame.chrome_files?.source === "dia" ? "dia_files" : "chrome_files"
          )
        )
          this.#answerChrome(frame);
        return;
      case "pending_partition_purges":
        for (const row of frame.purges ?? []) void this.#purge(row.purge_id, row.partition);
        return;
      case "release":
        if (this.#opens.get(frame.tab_id) === frame.driver_gen) {
          this.#opens.delete(frame.tab_id);
          this.#workspaces.delete(frame.tab_id);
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
      case "restore_page":
        // The page is still empty, so without a history it has nothing to show.
        if (validPagePosition(frame.position)) guest.driver.restore(frame.position);
        else guest.driver.close("crashed");
        break;
      case "close_devtools":
        void guest.driver.closeDevTools();
        break;
      case "close_page":
        void guest.driver.closePage();
        break;
      case "input_lease_req":
        if (frame.request_id) void guest.lease?.request(frame.request_id, frame.timeout_ms ?? 0);
        break;
      case "input_lease_end":
        guest.lease?.end(frame.request_id);
        break;
      case "certificate_trust_req":
        // Without a relay, the operator cannot learn the result, so nothing changes.
        if (!this.#stream.destroyed) guest.certificates?.decide(frame);
        break;
      case "fence_drain":
        guest.lease?.cancel();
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

  /** Two answers together can exceed the frame limit, so each one waits until the stream is free. */
  #answerChrome({ request_id, chrome_files }: Envelope): void {
    this.#chromeAnswers = this.#chromeAnswers.then(async () => {
      if (this.#closed) return;
      const answer = await readChromeFiles(chrome_files);
      while (this.#stream.writableNeedDrain) await drained(this.#stream);
      this.#send({ type: "chrome_files_res", request_id, chrome_files: answer });
    });
  }

  async #purge(purge_id: string, partition: string): Promise<void> {
    try {
      await purgePartition(partition, purge_id, () => {
        this.#purges.set(partition, purge_id);
        for (const [id, grant] of this.#grants) {
          if (grant.partition === partition) this.#grants.delete(id);
        }
      });
      if (this.#purges.get(partition) === purge_id) this.#purges.delete(partition);
      this.#send({ type: "purge_ack", purge_id, ok: true });
    } catch {
      this.#send({ type: "purge_ack", purge_id, ok: false });
    }
  }

  close(disconnected = false): void {
    if (this.#closed) return;
    this.#closed = true;
    this.#requests.close();
    this.#grants.clear();
    if (disconnected)
      for (const tab_id of this.#opens.keys())
        this.#tellProduct("browser:disconnected", { tab_id });
    this.#opens.clear();
    for (const guest of this.#guests.values()) guest.driver.close("disconnected");
    this.#guests.clear();
    this.#leases?.close();
    this.#stream.destroy();
  }
}
