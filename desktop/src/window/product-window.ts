import { ProductLoadError } from "../boot/desktop-failure";
import { dialog, type BrowserWindow, type IpcMainEvent } from "electron";

import { productDeepLink, productNavigationURL, type DeepLinkQueue } from "../deep-links/deep-link";
import { writeWindowState, readWindowState, type StoredWindowState } from "./window-state-store";
import { CrashRecoveryBudget } from "./crash-recovery-policy";
import { checkpointBrowser, installWebviewGate, keepPageZoom } from "../browser/webview-gate";
import { guardWindowNavigation } from "./security";
import { loadFirstPage, loadShellPage, newProductWindow, type ProductView } from "./product-view";
import { wireProductInput } from "./product-window-input";
import { RecoveryPrompt, type ReopenCause } from "./recovery-prompt";
import { ShellRoutes } from "./shell-routes";
import { presentWindow, type WindowPresentation } from "./window-presentation";
import type { WindowTheme } from "./window-theme";
import { WindowPlacement } from "./window-placement";
import { isProductMainFrame } from "../product/product-bridge-controller";
import { nextZoomLevel, type ZoomDirection } from "./zoom-policy";
import { applySpellcheck, type SpellcheckSettings } from "./context-menu";
import { askUpdateUnload, askUnload, resolveBlockedUnload } from "./unload-prompt";

const SAVE_DEBOUNCE_MS = 250;
/**
 * How long a requested close waits for the page to unload or to ask. A renderer that cannot run
 * its `beforeunload` must not block a quit, so the close then counts as answered.
 */
const CLOSE_ANSWER_DEADLINE_MS = 2_000;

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
  readonly #onQuit: () => void;
  readonly #onError: (error: Error) => void;
  readonly #crashes = new CrashRecoveryBudget();
  readonly #prompt: RecoveryPrompt;
  #view: ProductView | null = null;
  /** The window that a recovery replaces. It stays until the new window shows the product. */
  #replaced: ProductView | null = null;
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
    /** Runs each time a new window shows the product: once per `create()` and per recovery. */
    onReady: () => Promise<void>;
    openLogs: () => Promise<unknown>;
    onQuit: () => void;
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
    this.#onQuit = options.onQuit;
    this.#onError = options.onError;
    this.#prompt = new RecoveryPrompt(dialog, options.openLogs);
  }

  /**
   * Opens the product window. It stays hidden until its page is ready. A page that fails or misses
   * its deadline destroys the window and rejects, so the boot window can show the cause.
   */
  async create(): Promise<void> {
    if (this.current()) return;
    await this.#open(this.#origin, await readWindowState(this.#windowStatePath));
  }

  async #open(url: string, saved: StoredWindowState | null): Promise<void> {
    const view = this.#build(saved);
    this.#view = view;
    try {
      await loadFirstPage(view, url);
    } catch (error) {
      if (this.#view === view) this.#view = null;
      if (!view.window.isDestroyed()) view.window.destroy();
      if (error instanceof ProductLoadError) throw error;
      this.#onError(asError(error));
      throw new ProductLoadError("load");
    }
  }

  #build(saved: StoredWindowState | null): ProductView {
    const placement = new WindowPlacement(saved);
    this.#zoomLevel = saved?.zoom_level ?? 0;
    this.#spellcheck = saved?.spellcheck;
    const window = newProductWindow({
      placement,
      theme: this.#theme,
      preloadPath: this.#preloadPath,
      iconPath: this.#iconPath,
    });
    installWebviewGate(window, this.#origin, this.#preloadPath, () => this.#closeAnswer !== null);
    if (this.#spellcheck) {
      applySpellcheck(window.webContents.session, this.#spellcheck, process.platform);
    }
    this.#theme.track(window, "chrome");
    placement.track(window, () => this.#scheduleSave());
    guardWindowNavigation(window, this.#origin, this.#onError);
    const fromShell = (event: IpcMainEvent) => isProductMainFrame(event, this.current());
    const routes = new ShellRoutes(window.webContents, fromShell);
    const view: ProductView = { window, placement, routes, ready: false };
    wireProductInput(window, {
      fromShell,
      adjustZoom: direction => this.adjustZoom(direction),
      toggleDevTools: () => this.toggleDevTools(),
      spellcheckChanged: settings => {
        this.#spellcheck = settings;
        this.#scheduleSave();
      },
    });
    this.#wireLifecycle(view);
    return view;
  }

  /** The live product window and the origin it serves, or `null` before creation or after close. */
  current(): { window: BrowserWindow; origin: string } | null {
    const window = this.#view?.window;
    if (!window || window.isDestroyed()) return null;
    return { window, origin: this.#origin };
  }

  /** Brings the window to the front. A window that still loads shows itself when it is ready. */
  focus(): void {
    const view = this.#view;
    if (!view?.ready || view.window.isDestroyed()) return;
    const window = view.window;
    if (window.isMinimized()) {
      window.once("restore", () => presentWindow(window, this.#presentation));
      window.restore();
    } else {
      presentWindow(window, this.#presentation);
    }
    this.#navigatePending();
  }

  send(event: "shell:summon", payload: { command_id: string }): void {
    this.current()?.window.webContents.send(event, payload);
  }

  navigate(path: string): void {
    this.#links.push(productDeepLink(path));
    this.focus();
  }

  adjustZoom(direction: ZoomDirection): void {
    const window = this.current()?.window;
    if (!window) return;
    this.#zoomLevel = nextZoomLevel(this.#zoomLevel, direction);
    window.webContents.setZoomLevel(this.#zoomLevel);
    keepPageZoom(window.webContents);
    this.#scheduleSave();
  }

  toggleDevTools(): void {
    const window = this.current()?.window;
    if (!window) return;
    if (window.webContents.isDevToolsOpened()) {
      window.webContents.closeDevTools();
      return;
    }
    window.webContents.openDevTools({ mode: "detach" });
  }

  /** True while the window shows a loaded page of its runtime, not a failed or pending load. */
  isLoaded(): boolean {
    const view = this.#view;
    return !!view && !view.window.isDestroyed() && view.ready && view.routes.document === "page";
  }

  /** True while the window shows the error page of a load that failed and nothing replaces it. */
  isFailed(): boolean {
    const view = this.#view;
    if (!view?.ready || view.window.isDestroyed()) return false;
    return view.routes.document === "failed" && !view.window.webContents.isLoadingMainFrame();
  }

  /**
   * Reloads the current route from the runtime. Resolves `false` when it replaced no page: the
   * operator kept the page, or the first load is still in flight and has its own result.
   */
  async reload(): Promise<boolean> {
    const view = this.#view;
    if (!view?.ready || view.window.isDestroyed()) return false;
    return await this.#loadOver(view, view.window.webContents.getURL() || this.#origin);
  }

  async flushState(): Promise<void> {
    if (this.#saveTimer) clearTimeout(this.#saveTimer);
    this.#saveTimer = null;
    await this.#save();
  }

  /** The current product path with its query, or `null` before load or on the default view. */
  route(): string | null {
    const window = this.current()?.window;
    if (!window) return null;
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
      this.#destroy();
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
    this.#destroy();
    if (earlierFailure !== undefined) throw earlierFailure;
  }

  /** Ends the window and a recovery that is in flight. */
  #destroy(): void {
    const views = [this.#view, this.#replaced];
    this.#view = null;
    this.#replaced = null;
    this.#prompt.dismiss();
    this.#links.reset();
    for (const view of views) {
      if (view && !view.window.isDestroyed()) view.window.destroy();
    }
  }

  #wireLifecycle(view: ProductView): void {
    const { window } = view;
    window.webContents.on("did-finish-load", () => {
      // An error page finishes its load too, but it is not the product.
      if (view.routes.document !== "page") return;
      window.webContents.setZoomLevel(this.#zoomLevel);
      this.#prompt.dismiss();
      this.#scheduleSave();
      if (!view.ready) {
        view.ready = true;
        view.placement.restore(window);
        presentWindow(window, this.#presentation);
        void this.#onReady().catch(this.#onError);
      }
      this.#navigatePending();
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
    window.webContents.on("render-process-gone", (_event, { reason, exitCode }) => {
      this.#onError(new Error(`Product renderer exited: ${reason} (exit code ${exitCode}).`));
      // A window that is not ready reports the crash through its load.
      if (this.#view !== view || !view.ready) return;
      const decision = this.#crashes.record(Date.now());
      const observer = Reflect.get(globalThis, "__compozyCrashDecisionObserver");
      if (process.env.COMPOZY_DESKTOP_E2E === "1" && typeof observer === "function") {
        observer(decision);
      }
      const recovery = decision === "reload" ? this.#recover(view) : this.#ask(view, "crash");
      void recovery.catch(this.#onError);
    });
    // The window event also follows a close that the page refused. The page event does not.
    window.webContents.on("unresponsive", () => {
      this.#onError(new Error("Product renderer became unresponsive."));
      // A close that waits for the page has its own deadline.
      if (this.#view !== view || !view.ready || this.#closeAnswer) return;
      void this.#prompt
        .askReload(window)
        .then(async reload => {
          if (reload) await this.#recover(view);
        })
        .catch(this.#onError);
    });
    window.webContents.on("responsive", () => {
      if (this.#view === view) this.#prompt.dismiss();
    });
    window.on("closed", () => {
      if (this.#view === view || this.#replaced === view) this.#destroy();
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

  /**
   * Replaces a window whose page crashed or does not answer. The earlier window stays until the
   * new one shows the product. A load that fails asks the operator, so the window never stays dead
   * without an action.
   */
  async #recover(view: ProductView): Promise<void> {
    if (this.#view !== view || view.window.isDestroyed()) return;
    this.#prompt.dismiss();
    const url = view.window.webContents.getURL() || this.#origin;
    const saved = await readWindowState(this.#windowStatePath);
    // Another recovery, a close or a runtime handoff can win during the read.
    if (this.#view !== view || view.window.isDestroyed()) return;
    this.#replaced = view;
    try {
      await this.#open(url, saved);
    } catch (error) {
      if (this.#replaced !== view) return;
      this.#replaced = null;
      this.#view = view;
      this.#onError(asError(error));
      await this.#ask(view, "load");
      return;
    }
    if (this.#replaced !== view) return;
    this.#replaced = null;
    if (!view.window.isDestroyed()) view.window.destroy();
  }

  async #ask(view: ProductView, cause: ReopenCause): Promise<void> {
    const answer = await this.#prompt.askReopen(view.window, cause);
    if (answer === "quit") this.#onQuit();
    if (answer === "reopen") await this.#recover(view);
  }

  /**
   * Loads `url` over the page the window shows. Stay on the unload prompt cancels the load and
   * resolves `false`: the page keeps its edits, so a caller such as the runtime reconnect must not
   * try again. Any other failure rejects. A declined unload never commits a navigation, so a page
   * that is gone marks a real failure, even when a prompt for another close was declined.
   */
  async #loadOver(view: ProductView, url: string): Promise<boolean> {
    if (this.#shellLoadsInFlight === 0) this.#unloadDeclined = false;
    this.#shellLoadsInFlight += 1;
    try {
      await loadShellPage(view, url);
      return true;
    } catch (error) {
      if (!this.#unloadDeclined || view.routes.document !== "page") throw error;
      return false;
    } finally {
      this.#shellLoadsInFlight -= 1;
      if (this.#shellLoadsInFlight === 0) this.#unloadDeclined = false;
    }
  }

  #navigatePending(): void {
    const view = this.#view;
    if (!view?.ready || view.window.isDestroyed() || this.#navigating) return;
    const path = this.#links.setReady();
    if (!path) return;
    const target = productNavigationURL(this.#origin, path);
    if (view.routes.document === "page" && view.window.webContents.getURL() === target) return;
    // A shell that listens changes its own route, so its pages and unsaved edits stay.
    if (view.routes.open(target)) return;
    this.#navigating = true;
    void this.#loadOver(view, target)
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
    const view = this.#view;
    if (!view || view.window.isDestroyed()) return;
    const bounds = view.placement.snapshot(view.window);
    if (!bounds) return;
    const state: StoredWindowState = {
      ...bounds,
      zoom_level: this.#zoomLevel,
      ...(this.#spellcheck ? { spellcheck: this.#spellcheck } : {}),
    };
    await writeWindowState(this.#windowStatePath, state);
  }
}
