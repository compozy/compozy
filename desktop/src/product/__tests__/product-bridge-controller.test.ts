import { EventEmitter } from "node:events";

import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { describe, expect, it, vi } from "vitest";
import type { BrowserWindow, IpcMainInvokeEvent, NativeImage } from "electron";

import { AttentionBadge } from "../attention-badge";
import type { FileOpener } from "../file-opener";
import { ProductBridgeController, type ProductTarget } from "../product-bridge-controller";
import {
  PRODUCT_IPC_CHANNEL,
  PRODUCT_METHOD_VALUES,
  type ProductMethod,
} from "../product-contract";
import { createPermissionSettings } from "../../native-apps/permission-settings";
import type { GlobalShortcutPolicy } from "../../shortcuts/global-shortcut-policy";

const ORIGIN = "http://127.0.0.1:2123";
const PARAMS = { path: "/repo/a.ts", line: 3, roots: ["/repo"] };
/** Parameters that each action accepts. */
const VALID_PARAMS: Record<ProductMethod, unknown> = {
  "global_shortcuts.sync": { bindings: [] },
  "global_shortcuts.status": {},
  "theme.set": { preference: "dark" },
  "locale.get": {},
  "locale.set": { preference: "en", locale: "en" },
  "dialog.pick_directory": {},
  "files.open_in_editor": PARAMS,
  "files.list_open_targets": {},
  "files.open_with": { ...PARAMS, target: "cursor" },
  "attention.set_badge": { count: 1 },
  "attention.reveal": {},
  "native_apps.open_permission": { permission: "accessibility" },
};

type Handler = (event: IpcMainInvokeEvent, method: unknown, params: unknown) => Promise<unknown>;

function frame(origin: string) {
  return { origin, url: `${origin}/sessions` };
}

function productWindow() {
  const mainFrame = frame(ORIGIN);
  const productContents = Object.assign(new EventEmitter(), { mainFrame });
  const events = new EventEmitter();
  const setOverlayIcon = vi.fn();
  const isDestroyed = vi.fn<() => boolean>(() => false);
  const window = Object.assign(events, {
    webContents: productContents,
    isDestroyed,
    setOverlayIcon,
  }) as unknown as BrowserWindow;
  const productEvent = { sender: productContents, senderFrame: mainFrame } as never;
  return { window, events, setOverlayIcon, isDestroyed, productContents, mainFrame, productEvent };
}

function harness(platform: NodeJS.Platform = "darwin") {
  let handler: Handler | null = null;
  const first = productWindow();
  const { window } = first;
  let target: ProductTarget | null = { window, origin: ORIGIN };
  const open = vi.fn<FileOpener["open"]>(async () => ({ status: "opened" }));
  const listOpenTargets = vi.fn(async () => []);
  const openWith = vi.fn(async () => ({ status: "opened" as const }));
  const setBadgeCount = vi.fn((_count?: number) => true);
  const createFromBitmap = vi.fn(
    (pixels: Buffer, size: { width: number; height: number }) =>
      ({ pixels, size }) as unknown as NativeImage
  );
  const tray = vi.fn();
  const badge = new AttentionBadge({ setBadgeCount }, platform, { createFromBitmap }, tray);
  const reveal = vi.fn();
  const openExternal = vi.fn(async () => undefined);
  const locale = { preference: "system" as const, set: vi.fn() };
  const controller = new ProductBridgeController({
    ipcMain: {
      handle: (channel: string, listener: Handler) => {
        expect(channel).toBe(PRODUCT_IPC_CHANNEL);
        handler = listener;
      },
      removeHandler: vi.fn(),
    } as never,
    shortcuts: { unregisterAll: vi.fn() } as unknown as GlobalShortcutPolicy,
    locale,
    theme: { set: vi.fn() },
    directories: { pick: vi.fn() },
    files: {
      open,
      listOpenTargets,
      openWith,
    },
    badge,
    reveal,
    openPermission: createPermissionSettings({ platform, open: openExternal }),
    productTarget: () => target,
  });
  controller.register();
  const invoke = async (
    event: Partial<IpcMainInvokeEvent>,
    params: unknown = PARAMS,
    method = "files.open_in_editor"
  ) => await handler!(event as IpcMainInvokeEvent, method, params);
  return {
    invoke,
    locale,
    controller,
    badge,
    tray,
    setBadgeCount,
    reveal,
    openExternal,
    listOpenTargets,
    openWith,
    open,
    createFromBitmap,
    ...first,
    /** Shows a new window, as the recovery of a page that stopped does. */
    replaceWindow: () => {
      const next = productWindow();
      target = { window: next.window, origin: ORIGIN };
      return next;
    },
    detach: () => {
      target = null;
    },
  };
}

describe("product bridge controller", () => {
  it("Should accept a resolved system language only from the product main frame", async () => {
    const run = harness();
    const report = { preference: "system", locale: "pt-BR" };
    expect(await run.invoke(run.productEvent, {}, "locale.get")).toBe("system");
    expect(await run.invoke(run.productEvent, report, "locale.set")).toBe("system");
    expect(run.locale.set).toHaveBeenCalledWith(report);
    await expect(
      run.invoke(run.productEvent, { ...report, preference: "en" }, "locale.set")
    ).rejects.toThrow("invalid");
    run.detach();
    await expect(run.invoke(run.productEvent, {}, "locale.get")).rejects.toThrow("not allowed");
    await expect(run.invoke(run.productEvent, report, "locale.set")).rejects.toThrow("not allowed");
    expect(run.locale.set).toHaveBeenCalledTimes(1);
  });
  it("Should open a file only for the product window main frame on the loopback origin", async () => {
    const run = harness();
    expect(await run.invoke(run.productEvent)).toEqual({ status: "opened" });
    expect(run.open).toHaveBeenCalledWith(PARAMS, run.window);
  });

  it("Should reject another origin, a subframe, another webContents, or no product window", async () => {
    const run = harness();
    const foreignMain = frame("http://127.0.0.1:9999");
    const rejected: Partial<IpcMainInvokeEvent>[] = [
      { sender: { mainFrame: foreignMain } as never, senderFrame: foreignMain as never },
      { sender: run.productContents as never, senderFrame: frame(ORIGIN) as never },
      { sender: run.productContents as never, senderFrame: null },
      (() => {
        const other = frame(ORIGIN);
        return { sender: { mainFrame: other } as never, senderFrame: other as never };
      })(),
    ];
    for (const event of rejected) {
      await expect(run.invoke(event)).rejects.toThrow("not allowed from this frame");
    }
    run.mainFrame.origin = "http://127.0.0.1:9999";
    await expect(run.invoke(run.productEvent)).rejects.toThrow("not allowed from this frame");
    run.mainFrame.origin = ORIGIN;
    run.detach();
    await expect(run.invoke(run.productEvent)).rejects.toThrow("not allowed from this frame");
    expect(run.open).not.toHaveBeenCalled();
  });

  it.each(PRODUCT_METHOD_VALUES)(
    "Should refuse %s from a page that is not the product main frame",
    async method => {
      const run = harness();
      const other = frame(ORIGIN);
      const outsiders: Partial<IpcMainInvokeEvent>[] = [
        { sender: { mainFrame: other } as never, senderFrame: other as never },
        { sender: run.productContents as never, senderFrame: other as never },
      ];
      for (const event of outsiders) {
        await expect(run.invoke(event, VALID_PARAMS[method], method)).rejects.toThrow(
          "not allowed from this frame"
        );
      }
      run.detach();
      await expect(run.invoke(run.productEvent, VALID_PARAMS[method], method)).rejects.toThrow(
        "not allowed from this frame"
      );
    }
  );

  it("Should reject invalid parameters before the sender or opener is consulted", async () => {
    const run = harness();
    await expect(
      run.invoke(run.productEvent, { ...PARAMS, roots: ["//host/share"] })
    ).rejects.toThrow("parameters are invalid");
    expect(run.open).not.toHaveBeenCalled();
  });
  it("Should authorize both target operations against the product main frame", async () => {
    const h = harness();
    expect(await h.invoke(h.productEvent, {}, "files.list_open_targets")).toEqual([]);
    expect(h.listOpenTargets).toHaveBeenCalledOnce();
    expect(
      await h.invoke(h.productEvent, { ...PARAMS, target: "cursor" }, "files.open_with")
    ).toEqual({ status: "opened" });
    expect(h.openWith).toHaveBeenCalledWith({ ...PARAMS, target: "cursor" }, h.window);
    h.detach();
    await expect(h.invoke(h.productEvent, {}, "files.list_open_targets")).rejects.toThrow(
      "not allowed"
    );
    await expect(
      h.invoke(h.productEvent, { ...PARAMS, target: "cursor" }, "files.open_with")
    ).rejects.toThrow("not allowed");
  });

  it("Should show the product page's attention count on the app icon only while the shell is live", async () => {
    const run = harness();
    const setBadge = async (count: number) =>
      await run.invoke(run.productEvent, { count }, "attention.set_badge");

    // Reported before the product state is published: kept, not shown yet.
    expect(await setBadge(3)).toEqual({ count: 3 });
    expect(run.setBadgeCount).not.toHaveBeenCalled();
    run.badge.follow("product");
    expect(run.setBadgeCount).toHaveBeenLastCalledWith(3);
    await setBadge(3);
    expect(run.setBadgeCount).toHaveBeenCalledOnce();

    // A runtime disconnect hides the badge; a soft reconnect keeps the page and restores it.
    run.badge.follow("disconnected");
    expect(run.setBadgeCount).toHaveBeenLastCalledWith(0);
    run.badge.follow("product");
    expect(run.setBadgeCount).toHaveBeenLastCalledWith(3);

    // A reload drops the old page's count until the new page reports its own.
    run.productContents.emit("did-navigate");
    expect(run.setBadgeCount).toHaveBeenLastCalledWith(0);
    await setBadge(5);
    expect(run.setBadgeCount).toHaveBeenLastCalledWith(5);
    await setBadge(0);
    expect(run.setBadgeCount).toHaveBeenLastCalledWith(0);

    // A crashed renderer cannot refresh its count, even when the window stays.
    await setBadge(4);
    run.productContents.emit("render-process-gone");
    expect(run.setBadgeCount).toHaveBeenLastCalledWith(0);

    await setBadge(2);
    run.productContents.emit("destroyed");
    expect(run.setBadgeCount).toHaveBeenLastCalledWith(0);
    expect(run.productContents.listenerCount("did-navigate")).toBe(0);
    expect(run.productContents.listenerCount("render-process-gone")).toBe(0);

    await setBadge(7);
    run.controller.unregister();
    expect(run.setBadgeCount).toHaveBeenLastCalledWith(0);
  });

  it("Should refresh the tray at zero and discard stale activity after a crash", async () => {
    const run = harness();
    run.badge.follow("product");
    await run.invoke(
      run.productEvent,
      { count: 0, working: true, close_behavior: "tray" },
      "attention.set_badge"
    );
    expect(run.tray).toHaveBeenLastCalledWith(0, true, "tray");
    await run.invoke(
      run.productEvent,
      { count: 2, working: false, close_behavior: "ask" },
      "attention.set_badge"
    );
    expect(run.tray).toHaveBeenLastCalledWith(2, false, "ask");
    run.productContents.emit("render-process-gone");
    expect(run.tray).toHaveBeenLastCalledWith(0, false, "quit");
  });

  it("Should accept a badge count only from the product main frame", async () => {
    const run = harness();
    run.badge.follow("product");
    const foreignMain = frame("http://127.0.0.1:9999");
    await expect(
      run.invoke(
        { sender: { mainFrame: foreignMain } as never, senderFrame: foreignMain as never },
        { count: 4 },
        "attention.set_badge"
      )
    ).rejects.toThrow("not allowed from this frame");
    await expect(
      run.invoke(run.productEvent, { count: -1 }, "attention.set_badge")
    ).rejects.toThrow("parameters are invalid");
    run.detach();
    await expect(run.invoke(run.productEvent, { count: 4 }, "attention.set_badge")).rejects.toThrow(
      "not allowed from this frame"
    );
    expect(run.setBadgeCount).not.toHaveBeenCalled();
  });

  it("Should reveal the product window only for its main frame", async () => {
    const run = harness();
    expect(await run.invoke(run.productEvent, {}, "attention.reveal")).toBeNull();
    expect(run.reveal).toHaveBeenCalledOnce();

    await expect(
      run.invoke(
        { sender: run.productContents as never, senderFrame: frame(ORIGIN) as never },
        {},
        "attention.reveal"
      )
    ).rejects.toThrow("not allowed from this frame");
    run.detach();
    await expect(run.invoke(run.productEvent, {}, "attention.reveal")).rejects.toThrow(
      "not allowed from this frame"
    );
    expect(run.reveal).toHaveBeenCalledOnce();
  });

  it.each([
    ["accessibility", "Privacy_Accessibility"],
    ["screen_recording", "Privacy_ScreenCapture"],
    ["input_monitoring", "Privacy_ListenEvent"],
  ])("Should open only the fixed settings page of the %s permission", async (permission, pane) => {
    const run = harness();
    const method = "native_apps.open_permission";
    expect(await run.invoke(run.productEvent, { permission }, method)).toBeNull();
    expect(run.openExternal).toHaveBeenCalledExactlyOnceWith(
      `x-apple.systempreferences:com.apple.preference.security?${pane}`
    );
  });

  it("Should open no settings page for an address, an unknown name, or another system", async () => {
    const method = "native_apps.open_permission";
    const run = harness();
    for (const params of [
      { permission: "https://example.com" },
      { permission: "toString" },
      { permission: "accessibility", url: "https://example.com" },
      {},
    ]) {
      await expect(run.invoke(run.productEvent, params, method)).rejects.toThrow("are invalid");
    }
    const other = harness("win32");
    await expect(
      other.invoke(other.productEvent, { permission: "accessibility" }, method)
    ).rejects.toThrow("not available on this system");
    expect(run.openExternal).not.toHaveBeenCalled();
    expect(other.openExternal).not.toHaveBeenCalled();
  });

  it("Should show the count on the Windows taskbar button with a text for screen readers", async () => {
    const run = harness("win32");
    const saved = getLocalePreference();
    const setBadge = async (count: number) =>
      await run.invoke(run.productEvent, { count }, "attention.set_badge");
    const icon = () => run.createFromBitmap.mock.lastCall?.[0];
    try {
      setLocalePreference("en");
      run.badge.follow("product");
      expect(await setBadge(1)).toEqual({ count: 1 });
      expect(run.setOverlayIcon).toHaveBeenLastCalledWith(
        run.createFromBitmap.mock.results[0]?.value,
        "1 item needs you"
      );
      const [pixels, { width, height }] = run.createFromBitmap.mock.lastCall!;
      expect(pixels).toHaveLength(width * height * 4);

      await setBadge(1200);
      expect(run.setOverlayIcon).toHaveBeenLastCalledWith(
        expect.anything(),
        "1,200 items need you"
      );
      expect(icon()?.equals(pixels)).toBe(false);

      // Windows drops an overlay that comes before the taskbar button. Leaving the window repeats it.
      setLocalePreference("pt-BR");
      run.events.emit("blur");
      expect(run.setOverlayIcon).toHaveBeenCalledTimes(3);
      expect(run.setOverlayIcon).toHaveBeenLastCalledWith(
        expect.anything(),
        "1.200 itens precisam de você"
      );

      run.badge.follow("disconnected");
      expect(run.setOverlayIcon).toHaveBeenLastCalledWith(null, "");
      run.events.emit("blur");
      expect(run.setOverlayIcon).toHaveBeenCalledTimes(4);
      run.controller.unregister();
      expect(run.events.listenerCount("blur")).toBe(0);
      expect(run.setBadgeCount).not.toHaveBeenCalled();
    } finally {
      setLocalePreference(saved);
    }
  });

  it("Should move the Windows overlay to a window that replaces the first one", async () => {
    const run = harness("win32");
    run.badge.follow("product");
    await run.invoke(run.productEvent, { count: 2 }, "attention.set_badge");
    const next = run.replaceWindow();
    // The count is equal, but the button of the new window has no overlay.
    await run.invoke(next.productEvent, { count: 2 }, "attention.set_badge");
    expect(run.setOverlayIcon).toHaveBeenLastCalledWith(null, "");
    expect(next.setOverlayIcon).toHaveBeenLastCalledWith(expect.anything(), expect.any(String));
    expect(next.setOverlayIcon).toHaveBeenCalledOnce();

    next.isDestroyed.mockReturnValue(true);
    next.productContents.emit("destroyed");
    expect(next.setOverlayIcon).toHaveBeenCalledOnce();
  });
});
