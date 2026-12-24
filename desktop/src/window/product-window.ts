import * as bootMessages from "@compozy/i18n/messages/desktop_boot";
import { DesktopBootError } from "../boot/desktop-failure";
import { BrowserWindow, clipboard, dialog, Menu } from "electron";

import { productDeepLink, productNavigationURL, type DeepLinkQueue } from "../deep-links/deep-link";
import { writeWindowState, readWindowState, type StoredWindowState } from "./window-state-store";
import { showCrashLoopDialog } from "./crash-loop-dialog";
import { CrashRecoveryBudget } from "./crash-recovery-policy";
import { checkpointBrowser, installWebviewGate, keepPageZoom } from "../browser/webview-gate";
import { guardWindowNavigation } from "./security";
import { linuxWindowIcon, productWindowChrome } from "./product-window-chrome";
import { ShellRoutes } from "./shell-routes";
import { presentWindow, type WindowPresentation } from "./window-presentation";
import type { WindowTheme } from "./window-theme";
import { WindowPlacement } from "./window-placement";
import { isProductMainFrame } from "../product/product-bridge-controller";
import {
  nextZoomLevel,
  PRODUCT_ZOOM_CHANNEL,
  zoomDirectionForInput,
  type ZoomDirection,
} from "./zoom-policy";

import { productContextMenu, type SpellcheckSettings } from "./context-menu";
import { askUpdateUnload, askUnload, resolveBlockedUnload } from "./unload-prompt";

const REVEAL_DEADLINE_MS = 10_000;
const SAVE_DEBOUNCE_MS = 250;
/**
 * How long a requested close waits for the page to unload or to ask. A renderer that cannot run
 * its `beforeunload` must not block a quit, so the close then counts as answered.
 */
const CLOSE_ANSWER_DEADLINE_MS = 2_000;
// The runtime serves the shell. A cached copy from before a runtime update would boot the
// previous release's bundle, so every shell load skips the HTTP cache (#742).
const SHELL_LOAD_OPTIONS = { extraHeaders: "pragma: no-cache\n" };

function asError(value: unknown): Error {
  return value instanceof Error ? value : new Error(String(value));
}

export class ProductWindow {
  readonly #origin: string;
  readonly #windowStatePath: string;
  readonly #preloadPath: string;
  readonly #iconPath: string | undefined;
  readonly #presentation: WindowPresentation;
  readonly #links: DeepLinkQueue;
  readonly #theme: Pick<WindowTheme, "backgroundColor" | "dark" | "track">;
  readonly #onReady: () => Promise<void>;
  readonly #onLoadFailure: (error: Error) => Promise<void>;
  readonly #onError: (error: Error) => void;
  readonly #crashes = new CrashRecoveryBudget();
  #window: BrowserWindow | null = null;
  #placement?: WindowPlacement;
  #routes: ShellRoutes | null = null;
  #ready = false;
  /** The last main-frame load failed, so the window shows an error page instead of the product. */
  #loadFailed = false;
  #navigating = false;
  #zoomLevel = 0;
  #spellcheck: SpellcheckSettings | undefined;
  #saveTimer: NodeJS.Timeout | null = null;
  /** The operator chose Stay on the unload prompt while a shell load was in flight. */
  #unloadDeclined = false;
  #shellLoadsInFlight = 0;
  /** Settles a pending `requestClose()`: the prompt answer, or `true` once the window closed. */
  #closeAnswer: ((leave: boolean) => void) | null = null;
  #updateVeto: (() => void) | null = null;
  /** A state save that failed before a requested close. `close()` reports it. */
  #closeFailure: unknown = undefined;

  constructor(options: {
    origin: string;
    windowStatePath: string;
    preloadPath: string;
    iconPath?: string | undefined;
    presentation: WindowPresentation;
    links: DeepLinkQueue;
    theme: Pick<WindowTheme, "backgroundColor" | "dark" | "track">;
    onReady: () => Promise<void>;
    onLoadFailure: (error: Error) => Promise<void>;
    onError: (error: Error) => void;
  }) {
    this.#origin = options.origin;
    this.#windowStatePath = options.windowStatePath;
    this.#preloadPath = options.preloadPath;
    this.#iconPath = options.iconPath;
    this.#presentation = options.presentation;
    this.#theme = options.theme;
    this.#links = options.links;
    this.#onReady = options.onReady;
    this.#onLoadFailure = options.onLoadFailure;
    this.#onError = options.onError;
  }

  async create(initialURL = this.#origin): Promise<BrowserWindow> {
    if (this.#window && !this.#window.isDestroyed()) return this.#window;
    const saved = await readWindowState(this.#windowStatePath);
    const placement = new WindowPlacement(saved);
    this.#placement = placement;
    this.#ready = false;
    this.#zoomLevel = saved?.zoom_level ?? 0;
    this.#spellcheck = saved?.spellcheck;
    const window = new BrowserWindow({
      ...placement.options,
      ...productWindowChrome(process.platform, this.#theme.dark),
      ...linuxWindowIcon(process.platform, this.#iconPath),
      show: false,
      title: "CompozyOS",
      backgroundColor: this.#theme.backgroundColor("chrome"),
      autoHideMenuBar: true,
      webPreferences: {
        preload: this.#preloadPath,
        contextIsolation: true,
        sandbox: true,
        nodeIntegration: false,
        webviewTag: true,
        devTools: true,
        // A hidden or occluded window must not burn renderer CPU. Nothing in the
        // renderer needs full-rate timers in the background: live session streams
        // close while the document is hidden, SSE delivery is not timer-driven,
        // and the bell's hidden 30s poll tolerates throttled wake-ups.
        backgroundThrottling: true,
      },
    });
    installWebviewGate(window, this.#origin, this.#preloadPath, () => this.#closeAnswer !== null);
    this.#window = window;
    if (this.#spellcheck) {
      const session = window.webContents.session;
      if (process.platform !== "darwin") {
        const languages = this.#spellcheck.languages.filter(language =>
          session.availableSpellCheckerLanguages.includes(language)
        );
        if (languages.length) session.setSpellCheckerLanguages(languages);
      }
      // Setting languages enables spellchecking on Windows and Linux.
      session.setSpellCheckerEnabled(this.#spellcheck.enabled);
    }
    this.#theme.track(window, "chrome");
    placement.track(window, () => this.#scheduleSave());
    guardWindowNavigation(window, this.#origin, this.#onError);
    this.#wireLifecycle(window);
    const deadline = setTimeout(() => {
      if (!window.isDestroyed() && !window.isVisible()) {
        window.destroy();
        void this.#onLoadFailure(new DesktopBootError(bootMessages.desktop_boot_window_timeout));
      }
    }, REVEAL_DEADLINE_MS);
    deadline.unref();
    window.webContents.once("did-finish-load", () => clearTimeout(deadline));
    await window.loadURL(initialURL, SHELL_LOAD_OPTIONS);
    return window;
  }

  /** The live product window and the origin it serves, or `null` before creation or after close. */
  current(): { window: BrowserWindow; origin: string } | null {
    const window = this.#window;
    if (!window || window.isDestroyed()) return null;
    return { window, origin: this.#origin };
  }

  focus(): void {
    const window = this.#window;
    if (!window || window.isDestroyed()) return;
    if (window.isMinimized()) {
      window.once("restore", () => presentWindow(window, this.#presentation));
      window.restore();
    } else {
      presentWindow(window, this.#presentation);
    }
    this.#navigatePending();
  }

  send(event: "shell:summon", payload: { command_id: string }): void {
    const window = this.#window;
    if (!window || window.isDestroyed()) return;
    window.webContents.send(event, payload);
  }

  navigate(path: string): void {
    this.#links.push(productDeepLink(path));
    this.focus();
  }

  adjustZoom(direction: ZoomDirection): void {
    const window = this.#window;
    if (!window || window.isDestroyed()) return;
    this.#zoomLevel = nextZoomLevel(this.#zoomLevel, direction);
    window.webContents.setZoomLevel(this.#zoomLevel);
    keepPageZoom(window.webContents);
    this.#scheduleSave();
  }

  toggleDevTools(): void {
    const window = this.#window;
    if (!window || window.isDestroyed()) return;
    if (window.webContents.isDevToolsOpened()) {
      window.webContents.closeDevTools();
      return;
    }
    window.webContents.openDevTools({ mode: "detach" });
  }

  /** True while the window shows a loaded page of its runtime, not a failed or pending load. */
  isLoaded(): boolean {
    const window = this.#window;
    if (!window || window.isDestroyed()) return false;
    return this.#ready && !this.#loadFailed;
  }

  /** Reloads the current route from the runtime, bypassing the HTTP cache like every shell load. */
  async reload(): Promise<void> {
    const window = this.#window;
    if (!window || window.isDestroyed()) return;
    await this.#loadOver(window, window.webContents.getURL() || this.#origin);
  }

  async flushState(): Promise<void> {
    if (this.#saveTimer) clearTimeout(this.#saveTimer);
    this.#saveTimer = null;
    await this.#save();
  }

  /** The current product path with its query, or `null` before load or on the default view. */
  route(): string | null {
    const window = this.#window;
    if (!window || window.isDestroyed()) return null;
    try {
      const url = new URL(window.webContents.getURL());
      if (url.origin !== new URL(this.#origin).origin || url.pathname === "/") return null;
      return `${url.pathname}${url.search}`;
    } catch {
      return null;
    }
  }

  /**
   * Destroys the window even when its state cannot be saved, so a runtime recovery never leaves
   * a stale window beside its replacement. The save failure still rejects. It never asks about
   * unsaved edits: the recovery reopens the same route, and the operator did not ask to leave.
   */
  async discard(): Promise<void> {
    try {
      await this.flushState();
    } finally {
      const window = this.#window;
      if (window && !window.isDestroyed()) window.destroy();
      this.#window = null;
    }
  }

  /**
   * Closes the window as its close button does, for an operator Quit. A page that holds unsaved
   * edits shows the unload prompt first. Resolves `false` when the operator chose Stay: the
   * window and its edits remain. Resolves `true` when the window closed, the operator chose
   * Leave, or a Quit reached its deadline. Updates defer if the page does not answer.
   */
  async requestClose(reason: "quit" | "update" = "quit"): Promise<boolean> {
    const target = this.current();
    if (!target) return true;
    await checkpointBrowser(target.window.webContents).catch(this.#onError);
    let saveFailure: unknown;
    try {
      await this.flushState();
    } catch (error) {
      saveFailure = error;
    }
    // A runtime recovery can discard or replace the window during the save. A discarded window
    // has nothing left to ask; a replaced one asks through its current window.
    const current = this.current();
    if (!current) {
      if (saveFailure !== undefined) this.#closeFailure = saveFailure;
      return true;
    }
    const leave = await this.#askToClose(current.window, reason);
    if (!leave) {
      if (saveFailure !== undefined) this.#onError(asError(saveFailure));
      return false;
    }
    if (saveFailure !== undefined) this.#closeFailure = saveFailure;
    return true;
  }

  /**
   * Destroys the window after it saves its state. It never asks about unsaved edits: a quit asks
   * first through `requestClose()`. A save that failed during that request still rejects here,
   * so the shutdown is not marked clean.
   */
  async close(): Promise<void> {
    const target = this.current();
    if (target) await checkpointBrowser(target.window.webContents).catch(this.#onError);
    const earlierFailure = this.#closeFailure;
    this.#closeFailure = undefined;
    await this.flushState();
    const window = this.#window;
    if (window && !window.isDestroyed()) window.destroy();
    this.#window = null;
    if (earlierFailure !== undefined) throw earlierFailure;
  }

  #wireLifecycle(window: BrowserWindow): void {
    this.#routes = new ShellRoutes(window.webContents, event =>
      isProductMainFrame(event, this.current())
    );
    window.webContents.on("context-menu", (_event, params) => {
      const template = productContextMenu(
        params,
        window.webContents,
        url => {
          void clipboard.writeText(url);
        },
        settings => {
          this.#spellcheck = settings;
          this.#scheduleSave();
        },
        process.platform
      );
      if (template.length) Menu.buildFromTemplate(template).popup({ window });
    });
    window.webContents.on("did-fail-load", (_event, code, _description, _url, isMainFrame) => {
      // -3 is a navigation the shell or the page replaced, not a page that failed to load.
      if (isMainFrame && code !== -3) this.#loadFailed = true;
    });
    window.webContents.on("did-finish-load", () => {
      this.#loadFailed = false;
      window.webContents.setZoomLevel(this.#zoomLevel);
      this.#scheduleSave();
      if (!this.#ready) {
        this.#ready = true;
        presentWindow(window, this.#presentation);
        void this.#onReady().catch(this.#onError);
      }
      this.#navigatePending();
    });
    window.webContents.ipc.on(PRODUCT_ZOOM_CHANNEL, (event, direction: unknown) => {
      if (!isProductMainFrame(event, this.current())) return;
      if (direction === "in" || direction === "out" || direction === "reset")
        this.adjustZoom(direction);
    });
    let zoomKey = false;
    window.webContents.on("before-input-event", (event, input) => {
      // Keep the View menu accelerators from claiming a key before the
      // preload can distinguish a terminal from the rest of the page.
      const zoom = zoomDirectionForInput(input, process.platform) !== null;
      if (zoomKey !== zoom) window.webContents.setIgnoreMenuShortcuts(zoom);
      zoomKey = zoom;
      if (
        input.type === "keyDown" &&
        input.alt &&
        (input.control || input.meta) &&
        input.key.toLowerCase() === "i"
      ) {
        event.preventDefault();
        this.toggleDevTools();
      }
    });
    window.webContents.on("will-prevent-unload", event => {
      // A reconnect reload can ask while the window is hidden or minimized. The prompt blocks
      // the main process until it is answered, so the operator must be able to see it.
      if (window.isMinimized()) window.restore();
      if (!window.isVisible() || !window.isFocused()) presentWindow(window, this.#presentation);
      if (this.#updateVeto) {
        // Let the page cancel this close. The asynchronous sheet keeps lease renewal active.
        this.#updateVeto();
        return;
      }
      const leave = resolveBlockedUnload(event, options => askUnload(window, dialog, options));
      if (!leave) this.#unloadDeclined = true;
      this.#closeAnswer?.(leave);
    });

    window.webContents.on("render-process-gone", (_event, details) => {
      this.#onError(new Error(`Product renderer exited: ${details.reason}.`));
      const decision = this.#crashes.record(Date.now());
      const observer = Reflect.get(globalThis, "__compozyCrashDecisionObserver");
      if (process.env.COMPOZY_DESKTOP_E2E === "1" && typeof observer === "function") {
        observer(decision);
      }
      if (decision === "reload") void this.#recoverRenderer(window).catch(this.#onError);
      else void showCrashLoopDialog(window).catch(this.#onError);
    });
    window.on("unresponsive", () =>
      this.#onError(new Error("Product renderer became unresponsive."))
    );
    window.on("closed", () => {
      if (this.#window !== window) return;
      this.#links.reset();
      this.#window = null;
    });
  }

  async #askToClose(window: BrowserWindow, reason: "quit" | "update"): Promise<boolean> {
    return await new Promise<boolean>(resolve => {
      const settle = (leave: boolean) => {
        clearTimeout(deadline);
        window.off("closed", onClosed);
        if (this.#closeAnswer === settle) {
          this.#closeAnswer = null;
          this.#updateVeto = null;
        }
        resolve(leave);
      };
      const onClosed = () => settle(true);
      const deadline = setTimeout(() => settle(reason === "quit"), CLOSE_ANSWER_DEADLINE_MS);
      deadline.unref();
      this.#closeAnswer = settle;
      if (reason === "update") {
        let asking = false;
        this.#updateVeto = () => {
          if (asking) return;
          asking = true;
          clearTimeout(deadline);
          void askUpdateUnload(window, dialog)
            .then(leave => {
              if (leave && !window.isDestroyed()) window.destroy();
              settle(leave);
            })
            .catch(error => {
              this.#onError(asError(error));
              settle(false);
            });
        };
      }
      window.once("closed", onClosed);
      window.close();
    });
  }

  async #recoverRenderer(window: BrowserWindow): Promise<void> {
    if (this.#window !== window || window.isDestroyed()) return;
    const recoveryURL = window.webContents.getURL() || this.#origin;
    this.#window = null;
    await this.create(recoveryURL);
    if (!window.isDestroyed()) window.destroy();
  }

  /**
   * Loads `url` over the page the window shows. A load the operator cancels with Stay on the
   * unload prompt resolves: the page keeps its edits, and a caller such as the runtime reconnect
   * must not retry it and ask again. Any other load failure still rejects. A declined unload
   * never commits a navigation, so a main-frame `did-fail-load` marks a real failure even when
   * a prompt for another close or reload was declined during this load.
   */
  async #loadOver(window: BrowserWindow, url: string): Promise<void> {
    if (this.#shellLoadsInFlight === 0) this.#unloadDeclined = false;
    this.#shellLoadsInFlight += 1;
    try {
      await window.loadURL(url, SHELL_LOAD_OPTIONS);
    } catch (error) {
      if (!this.#unloadDeclined || this.#loadFailed) throw error;
    } finally {
      this.#shellLoadsInFlight -= 1;
      if (this.#shellLoadsInFlight === 0) this.#unloadDeclined = false;
    }
  }

  #navigatePending(): void {
    const window = this.#window;
    if (!window || window.isDestroyed() || !this.#ready || this.#navigating) return;
    const path = this.#links.setReady();
    if (!path) return;
    const target = productNavigationURL(this.#origin, path);
    if (window.webContents.getURL() === target) return;
    // A shell that listens changes its own route, so its pages and unsaved edits stay.
    if (this.#routes?.open(target)) return;
    this.#navigating = true;
    void this.#loadOver(window, target)
      .catch(this.#onError)
      .finally(() => {
        this.#navigating = false;
        this.#navigatePending();
      });
  }

  #scheduleSave(): void {
    if (this.#saveTimer) clearTimeout(this.#saveTimer);
    this.#saveTimer = setTimeout(() => {
      this.#saveTimer = null;
      void this.#save().catch(this.#onError);
    }, SAVE_DEBOUNCE_MS);
    this.#saveTimer.unref();
  }

  async #save(): Promise<void> {
    const window = this.#window;
    if (!window || window.isDestroyed()) return;
    const bounds = this.#placement?.snapshot(window);
    if (!bounds) return;
    const state: StoredWindowState = {
      ...bounds,
      zoom_level: this.#zoomLevel,
      ...(this.#spellcheck ? { spellcheck: this.#spellcheck } : {}),
    };
    await writeWindowState(this.#windowStatePath, state);
  }
}
