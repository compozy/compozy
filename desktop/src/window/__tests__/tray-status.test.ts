import type { BrowserWindow } from "electron";
import { describe, expect, it, onTestFinished, vi } from "vitest";

import { BootWindow } from "../boot-window";
import type { ProductWindow } from "../product-window";
import { TrayStatus } from "../tray-status";
import { presentProduct, requestProductFocus } from "../window-presentation";
import type { ProductView } from "../product-view";

// Isolate Electron menu events and native dialogs from the pure unload decision suite.
const shell = vi.hoisted(() => ({
  appOn: vi.fn<(event: string, handler: () => void) => void>(),
  menu: vi.fn<(items: { click?: () => void }[]) => void>(),
  ask: vi.fn<() => Promise<{ response: number }>>(),
  focus: vi.fn(),
}));

vi.mock("electron", async () => {
  const { EventEmitter } = await import("node:events");
  return {
    app: { name: "CompozyOS", on: shell.appOn, off: vi.fn(), focus: shell.focus },
    dialog: { showMessageBox: shell.ask },
    Menu: { buildFromTemplate: shell.menu },
    nativeImage: { createFromPath: () => ({ isEmpty: () => false, setTemplateImage: vi.fn() }) },
    Tray: class {
      isDestroyed = () => false;
      setImage = vi.fn();
      setToolTip = vi.fn();
      setContextMenu = vi.fn();
      destroy = vi.fn();
    },
    BrowserWindow: class {
      webContents = Object.assign(new EventEmitter(), {
        setWindowOpenHandler: vi.fn(),
        send: vi.fn(),
      });
      loadFile = vi.fn().mockResolvedValue(undefined);
      show = vi.fn();
      isVisible = () => this.show.mock.calls.length > 0;
      isFocused = this.isVisible;
      isDestroyed = () => false;
      isMinimized = () => false;
      moveTop = vi.fn();
      focus = vi.fn();
    },
  };
});

function trayFixture() {
  const platform = Object.getOwnPropertyDescriptor(process, "platform")!;
  Object.defineProperty(process, "platform", { ...platform, value: "darwin" });
  const controller = new AbortController();
  onTestFinished(() => {
    controller.abort();
    Object.defineProperty(process, "platform", platform);
    vi.clearAllMocks();
  });
  const window = { hide: vi.fn(), isDestroyed: () => false } as unknown as BrowserWindow;
  const event = { preventDefault: vi.fn() } as unknown as Electron.Event;
  const focus = vi.fn();
  const loaded = vi.fn(() => true);
  const product = { focus, isLoaded: loaded, isFailed: () => false, current: () => ({ window }) };
  const target = vi.fn<() => ProductWindow | null>(() => product as unknown as ProductWindow);
  const quit = vi.fn(async () => {});
  const error = vi.fn();
  const boot = new BootWindow({
    pagePath: "boot.html",
    preloadPath: "preload.js",
    presentation: "hidden",
    theme: { backgroundColor: () => "#fff", track: vi.fn() },
    onError: error,
  });
  const showBoot = vi.fn(() => boot.show());
  const tray = new TrayStatus({
    icon: "app.png",
    product: target,
    showBoot,
    quit,
    error,
    signal: controller.signal,
  });
  expect(error).not.toHaveBeenCalled();
  return { tray, controller, boot, showBoot, target, loaded, focus, window, event, quit, error };
}

function loadingProduct(): ProductView {
  return {
    window: {
      isDestroyed: () => false,
      isVisible: () => false,
      isMinimized: () => false,
      show: vi.fn(),
      moveTop: vi.fn(),
      focus: vi.fn(),
      once: vi.fn(),
    },
    ready: false,
    placement: { restore: vi.fn() },
  } as unknown as ProductView;
}

describe("tray recovery and native close", () => {
  it("shows hidden runtime recovery on Open and focuses the product after it returns", () => {
    const { boot, target, focus } = trayFixture();
    boot.page()!.emit("did-finish-load");
    expect(boot.presentation()).toBe("hidden");
    expect(shell.focus).not.toHaveBeenCalled();
    const open = shell.menu.mock.lastCall![0][0]!.click!;
    target.mockReturnValueOnce(null);
    open();
    expect(boot.presentation()).toBe("foreground");
    expect(shell.focus).toHaveBeenCalledOnce();
    open();
    expect(focus).toHaveBeenCalledOnce();
    expect(shell.focus).toHaveBeenCalledOnce();
  });

  it("retains an activation before the hidden boot page or replacement product finishes loading", () => {
    const { boot, loaded, focus } = trayFixture();
    loaded.mockReturnValue(false);
    const activate = shell.appOn.mock.calls.find(([name]) => name === "activate")![1];
    activate();
    expect(boot.presentation()).toBe("foreground");
    boot.page()!.emit("did-finish-load");
    expect(shell.focus).toHaveBeenCalledOnce();
    expect(focus).not.toHaveBeenCalled();
  });

  it("opens the product in front after activation on a hidden first launch", () => {
    const { boot, loaded } = trayFixture();
    loaded.mockReturnValue(false);
    boot.page()!.emit("did-finish-load");
    expect(boot.presentation()).toBe("hidden");
    shell.menu.mock.lastCall![0][0]!.click!();
    const view = loadingProduct();
    view.ready = true;
    presentProduct(view, null, boot.presentation());
    expect(view.window.focus).toHaveBeenCalledOnce();
    expect(view.placement.restore).toHaveBeenCalledWith(view.window);
  });

  it("defers Open until a hidden replacement loads when the boot window has closed", () => {
    const { loaded, focus, showBoot } = trayFixture();
    const view = loadingProduct();
    loaded.mockReturnValue(false);
    showBoot.mockReturnValue(false);
    focus.mockImplementation(() => requestProductFocus(view));
    shell.menu.mock.lastCall![0][0]!.click!();
    expect(view.window.show).not.toHaveBeenCalled();
    view.ready = true;
    presentProduct(view, loadingProduct(), "hidden");
    expect(view.window.focus).toHaveBeenCalledOnce();
    expect(view.placement.restore).toHaveBeenCalledWith(view.window);
  });

  it("leaves the native close alone for Quit and when no tray remains", async () => {
    const { tray, window, event, controller } = trayFixture();
    await tray.onClose(window, event);
    tray.update(0, false, "ask");
    controller.abort();
    await tray.onClose(window, event);
    expect(event.preventDefault).not.toHaveBeenCalled();
    expect(shell.ask).not.toHaveBeenCalled();
  });

  it("asks once asynchronously and discards an answer for a replaced window", async () => {
    const { tray, window, event, target, quit, error } = trayFixture();
    const answer = Promise.withResolvers<{ response: number }>();
    shell.ask.mockReturnValueOnce(answer.promise);
    tray.update(0, false, "ask");
    const waiting = tray.onClose(window, event);
    await tray.onClose(window, event);
    expect(event.preventDefault).toHaveBeenCalledTimes(2);
    expect(shell.ask).toHaveBeenCalledExactlyOnceWith(
      window,
      expect.objectContaining({ cancelId: 2 })
    );
    expect(window.hide).not.toHaveBeenCalled();
    target.mockReturnValueOnce(null);
    answer.resolve({ response: 0 });
    await waiting;
    expect(quit).not.toHaveBeenCalled();
    shell.ask.mockResolvedValueOnce({ response: 1 });
    await tray.onClose(window, event);
    expect(window.hide).toHaveBeenCalledOnce();
    expect(error).not.toHaveBeenCalled();
  });
});
