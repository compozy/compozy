import { EventEmitter } from "node:events";
import type { Duplex } from "node:stream";
import type { WebContents } from "electron";
import { describe, expect, it, vi } from "vitest";

import { CdpRelay } from "../cdp-relay";

import { createBrowserBridge } from "../renderer-bridge";

vi.mock("electron", () => ({ app: {}, session: {}, dialog: {} }));

describe("product browser IPC", () => {
  it("accepts download progress and sends only an opaque ID to reveal the file", async () => {
    const on = vi.fn();
    const invoke = vi.fn();
    const bridge = createBrowserBridge({ invoke, on, removeListener: vi.fn() });
    const listener = vi.fn();
    bridge.on("download", listener);
    const receive = on.mock.calls.find(([channel]) => channel === "browser:download")?.[1] as (
      event: unknown,
      data: unknown
    ) => void;
    const notice = {
      tab_id: "tab",
      download_id: "d1",
      filename: "doc.txt",
      state: "progressing",
      received: 10,
      total: 20,
    };
    receive({}, { ...notice, filename: "../file" });
    receive({}, { ...notice, received: -1 });
    receive({}, { ...notice, state: "unknown" });
    receive({}, { ...notice, reason: "expired" });
    receive({}, { ...notice, state: "failed", reason: "unknown" });
    receive({}, notice);
    expect(listener).toHaveBeenCalledExactlyOnceWith(notice);
    const expired = { ...notice, state: "failed", reason: "expired" };
    receive({}, expired);
    expect(listener).toHaveBeenLastCalledWith(expired);
    await expect(bridge.showDownload("/file")).rejects.toThrow();
    await bridge.showDownload("d1");
    expect(invoke).toHaveBeenCalledExactlyOnceWith("browser:show-download", "d1");
    receive({}, { ...notice, state: "kept" });
    expect(listener).toHaveBeenLastCalledWith({ ...notice, state: "kept" });
    await expect(bridge.saveDownload("/file")).rejects.toThrow();
    await bridge.saveDownload("d1");
    expect(invoke).toHaveBeenLastCalledWith("browser:save-download", "d1");
    receive({}, { ...notice, state: "cancelled" });
    expect(listener).toHaveBeenLastCalledWith({ ...notice, state: "cancelled" });
    await expect(bridge.cancelDownload("/file")).rejects.toThrow();
    await bridge.cancelDownload("d1");
    expect(invoke).toHaveBeenLastCalledWith("browser:cancel-download", "d1");
  });

  it("gives a valid keymap to the app and passes on only complete key presses", async () => {
    const on = vi.fn();
    const invoke = vi.fn();
    const bridge = createBrowserBridge({ invoke, on, removeListener: vi.fn() });
    const modifiers = { alt: false, control: true, meta: false, shift: false };
    const keymap = [
      { ...modifiers, code: "KeyK", page: true },
      { ...modifiers, key: "l", page: false },
    ];
    await bridge.setKeymap(keymap);
    expect(invoke).toHaveBeenCalledExactlyOnceWith("browser:keymap", keymap);
    for (const chord of [
      { ...modifiers, control: false, code: "KeyK", page: false },
      { ...modifiers, page: false },
    ])
      await expect(bridge.setKeymap([chord])).rejects.toThrow();
    expect(invoke).toHaveBeenCalledOnce();

    const listener = vi.fn();
    bridge.on("shortcut", listener);
    const receive = on.mock.calls.find(([channel]) => channel === "browser:shortcut")?.[1] as (
      event: unknown,
      data: unknown
    ) => void;
    const press = { tab_id: "tab_1", ...modifiers, code: "KeyK", key: "k" };
    receive({}, { ...press, shift: undefined });
    receive({}, { ...press, key: "" });
    receive({}, press);
    expect(listener).toHaveBeenCalledExactlyOnceWith(press);
  });

  it("passes on only a complete page menu and only its known actions", async () => {
    const on = vi.fn();
    const invoke = vi.fn();
    const bridge = createBrowserBridge({ invoke, on, removeListener: vi.fn() });
    const listener = vi.fn();
    bridge.on("context_menu", listener);
    const receive = on.mock.calls.find(([channel]) => channel === "browser:context_menu")?.[1] as (
      event: unknown,
      data: unknown
    ) => void;
    const menu = {
      tab_id: "tab_1",
      menu_id: "menu-1",
      x: 10,
      y: 20,
      target: "field",
      selected: false,
      text: "",
      url: "",
      link_url: "",
      actions: ["paste"],
    };
    receive({}, { ...menu, x: Number.NaN });
    receive({}, { ...menu, target: "window" });
    receive({}, { ...menu, actions: ["close"] });
    receive({}, menu);
    expect(listener).toHaveBeenCalledExactlyOnceWith(menu);
    await bridge.menuAction("tab_1", "menu-1", "paste");
    expect(invoke).toHaveBeenCalledExactlyOnceWith(
      "browser:menu-action",
      "tab_1",
      "menu-1",
      "paste"
    );
    await expect(bridge.menuAction("../tab", "menu-1", "paste")).rejects.toThrow();
  });

  it("tells the shell to lend the keyboard only with a complete notice", () => {
    const on = vi.fn();
    const bridge = createBrowserBridge({ invoke: vi.fn(), on, removeListener: vi.fn() });
    expect(bridge.lendsKeyboard).toBe(true);
    const listener = vi.fn();
    bridge.on("keyboard", listener);
    const receive = on.mock.calls.find(([channel]) => channel === "browser:keyboard")?.[1] as (
      event: unknown,
      data: unknown
    ) => void;
    receive({}, { tab_id: "tab_1" });
    receive({}, { tab_id: "tab_1", page: "yes" });
    receive({}, { tab_id: "tab_1", page: false });
    expect(listener).toHaveBeenCalledExactlyOnceWith({ tab_id: "tab_1", page: false });
  });

  it("accepts only browser shortcuts and valid native display settings", async () => {
    const on = vi.fn();
    const invoke = vi.fn();
    const bridge = createBrowserBridge({ invoke, on, removeListener: vi.fn() });
    await bridge.setDisplay("tab_1", true, 1.25);
    expect(invoke).toHaveBeenCalledExactlyOnceWith("browser:display", "tab_1", true, 1.25);
    await expect(bridge.setDisplay("tab_1", true, Number.NaN)).rejects.toThrow();
    await bridge.setPlace("tab_1", 590, 555);
    expect(invoke).toHaveBeenLastCalledWith("browser:place", "tab_1", 590, 555);
    await expect(bridge.setPlace("tab_1", 590.5, 555)).rejects.toThrow();
    const listener = vi.fn();
    bridge.on("shortcut", listener);
    const receive = on.mock.calls.find(([channel]) => channel === "browser:shortcut")?.[1] as (
      event: unknown,
      data: unknown
    ) => void;
    const shortcut = { tab_id: "tab_1", key: "l", meta: false };
    receive({}, { ...shortcut, key: "q" });
    receive({}, { ...shortcut, meta: 1 });
    receive({}, shortcut);
    expect(listener).toHaveBeenCalledExactlyOnceWith(shortcut);
  });

  it("returns only a blank guest URL and the bound partition", async () => {
    const src = "about:blank#tab=tab_1&gen=3&nonce=" + "a".repeat(48);
    const partition = "persist:browser-0123456789abcdef0123";
    const invoke = vi.fn().mockResolvedValue({ src, partition, hidden: "private" });
    const bridge = createBrowserBridge({ invoke, on: vi.fn(), removeListener: vi.fn() });
    await expect(bridge.authorize("tab_1")).resolves.toEqual({ src, partition });
    expect(invoke).toHaveBeenCalledWith("browser:authorize", "tab_1");
    await expect(bridge.authorize("tab_2")).rejects.toThrow();
    await expect(bridge.authorize("../tab")).rejects.toThrow();
    expect(invoke).toHaveBeenCalledTimes(2);
  });

  it("returns only a valid relay client id", async () => {
    const id = "0f8fad5b-d9cb-469f-a165-70867728950e";
    const invoke = vi.fn().mockResolvedValueOnce(id).mockResolvedValueOnce({ id });
    const bridge = createBrowserBridge({ invoke, on: vi.fn(), removeListener: vi.fn() });
    await expect(bridge.clientId()).resolves.toBe(id);
    expect(invoke).toHaveBeenCalledExactlyOnceWith("browser:client-id");
    await expect(bridge.clientId()).rejects.toThrow();
  });

  it("exposes a tab-scoped DevTools toggle and allows only typed state events", async () => {
    const invoke = vi.fn();
    const on = vi.fn();
    const bridge = createBrowserBridge({ invoke, on, removeListener: vi.fn() });
    await bridge.toggleDevTools("tab_1");
    expect(invoke).toHaveBeenCalledWith("browser:toggle-devtools", "tab_1");
    await expect(bridge.toggleDevTools("../tab")).rejects.toThrow();
    expect(invoke).toHaveBeenCalledOnce();
    const listener = vi.fn();
    bridge.on("devtools", listener);
    const receive = on.mock.calls.find(([channel]) => channel === "browser:devtools")?.[1] as (
      event: unknown,
      data: unknown
    ) => void;
    receive({}, { tab_id: "tab_1", open: 1 });
    receive({}, { tab_id: "tab_1", open: true });
    expect(listener).toHaveBeenCalledExactlyOnceWith({ tab_id: "tab_1", open: true });
  });

  it("only forwards pick cancellations with a valid tab and annotation session", () => {
    const on = vi.fn();
    const bridge = createBrowserBridge({ invoke: vi.fn(), on, removeListener: vi.fn() });
    const listener = vi.fn();
    bridge.on("pick_cancelled", listener);
    const receive = on.mock.calls.find(
      ([channel]) => channel === "browser:pick_cancelled"
    )?.[1] as (event: unknown, data: unknown) => void;
    const cancellation = { tab_id: "tab_1", annotation_session_id: "bas_1" };
    receive({}, { tab_id: "tab_1" });
    receive({}, { ...cancellation, tab_id: "../tab" });
    receive({}, cancellation);
    expect(listener).toHaveBeenCalledExactlyOnceWith(cancellation);
  });

  it("filters invalid picks and removes the listener", () => {
    const on = vi.fn();
    const removeListener = vi.fn();
    const bridge = createBrowserBridge({ invoke: vi.fn(), on, removeListener });
    const listener = vi.fn();
    const unsubscribe = bridge.on("pick", listener);
    const receive = on.mock.calls.find(([channel]) => channel === "browser:pick")?.[1] as (
      event: unknown,
      data: unknown
    ) => void;
    const pick = { tab_id: "tab_1", annotation_session_id: "bas_1", x: 5, y: 9 };
    receive({}, { ...pick, x: NaN });
    receive({}, pick);
    expect(listener).toHaveBeenCalledExactlyOnceWith(pick);
    unsubscribe();
    expect(removeListener).toHaveBeenCalledWith("browser:pick", receive);
  });
});

it("routes open_tab to the bound product and uses the latest migration generation for authorization", async () => {
  const on = vi.fn();
  const bridge = createBrowserBridge({ invoke: vi.fn(), on, removeListener: vi.fn() });
  expect(on).toHaveBeenCalledWith("browser:open_tab", expect.any(Function));
  const receive = on.mock.calls[0]?.[1] as (event: unknown, data: unknown) => void;
  const product = {
    id: 123,
    isDestroyed: () => false,
    mainFrame: { origin: "http://localhost:4190" },
    send: vi.fn((channel: string, data: unknown) => {
      if (channel === "browser:open_tab") receive({}, data);
    }),
  };
  const socket = Object.assign(new EventEmitter(), {
    setEncoding: vi.fn(),
    write: vi.fn(),
    destroy: vi.fn(),
    writableLength: 0,
  });
  const relay = new CdpRelay(socket as unknown as Duplex, product as unknown as WebContents, []);
  const send = (frame: object) => socket.emit("data", JSON.stringify(frame) + "\n");
  const open = {
    type: "open_tab",
    tab_id: "tab_1",
    workspace_id: "ws_1",
    product_wc_id: 123,
    driver_gen: 1,
  };
  try {
    send({ ...open, product_wc_id: 124 });
    send({ ...open, driver_gen: -1 });
    send({ ...open, tab_id: "../tab" });
    send({ ...open, workspace_id: "../workspace" });
    expect(product.send).not.toHaveBeenCalled();
    send({ ...open, attach_nonce: "must stay private" });
    send({ ...open, driver_gen: 2 });
    send(open);
    const mounted = vi.fn();
    const unsubscribe = bridge.on("open_tab", mounted);
    expect(mounted).toHaveBeenCalledExactlyOnceWith({
      tab_id: "tab_1",
      workspace_id: "ws_1",
      product_wc_id: 123,
      driver_gen: 2,
    });
    const authorization = relay.authorize("tab_1", 123);
    const request = JSON.parse(socket.write.mock.calls[0]?.[0]);
    expect(request).toMatchObject({
      type: "authorize_tab_req",
      driver_gen: 2,
      product_wc_id: 123,
      tab_id: "tab_1",
    });
    send({ ...open, driver_gen: 3 });
    expect(mounted).toHaveBeenCalledTimes(2);
    send({ ...request, type: "authorize_tab_res", attach_nonce: "stale" });
    await expect(authorization).rejects.toThrow("Browser attach denied.");
    unsubscribe();
    send({ ...open, driver_gen: 4 });
    expect(mounted).toHaveBeenCalledTimes(2);
    product.mainFrame.origin = "https://other.invalid";
    send({ ...open, driver_gen: 5 });
    expect(product.send).toHaveBeenCalledTimes(4);
  } finally {
    relay.close();
  }
});
