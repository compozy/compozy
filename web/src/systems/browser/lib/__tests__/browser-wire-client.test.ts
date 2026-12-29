import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, renderHook } from "@testing-library/react";
import { createElement, type PropsWithChildren } from "react";
import { createDeferred } from "@/test/event-recorder";
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";
import { browserApi } from "../../adapters/browser-api";
import { BrowserApiError } from "../../adapters/browser-http";
import { BrowserPageContext } from "../../hooks/use-browser-page-events";
import { useBrowserTabCommands } from "../../hooks/use-browser-tab-commands";
import { useBrowserTabStream } from "../../hooks/use-browser-tab-stream";
import { browserTabFixture } from "../../mocks/browser-wire-fixtures";
import { browserTabViewStore } from "../../stores/browser-tab-view-store";
import { CLOSE_HOLD_MS } from "../browser-closing-pages";
import { installBrowserInput } from "../browser-input";
import {
  BrowserWireClient,
  type BrowserWireEvent,
  type BrowserWireOptions,
} from "../browser-wire-client";

vi.mock("@/lib/hosted-browser-auth", async importOriginal => ({
  ...(await importOriginal<typeof import("@/lib/hosted-browser-auth")>()),
  isHostedBrowserMode: () => false,
}));

class TestSocket {
  static OPEN = 1;
  static sockets: TestSocket[] = [];
  readyState = 1;
  bufferedAmount = 0;
  binaryType = "";
  onopen?: () => void;
  onclose?: (event: { reason: string }) => void;
  onmessage?: (message: { data: unknown }) => void;
  messages: unknown[] = [];
  constructor(readonly url: string) {
    TestSocket.sockets.push(this);
  }
  send(raw: string) {
    this.messages.push(JSON.parse(raw));
  }
  close(_code?: number, reason = "") {
    this.readyState = 3;
    this.onclose?.({ reason });
  }
  receive(data: unknown) {
    this.onmessage?.({ data });
  }
}
const ticket = { mode: "operate", ticket: "once", expires_at: "2026-12-19T02:00:00Z" };
let client: BrowserWireClient;
beforeEach(() => {
  vi.useFakeTimers();
  TestSocket.sockets = [];
  vi.stubGlobal("WebSocket", TestSocket);
  vi.spyOn(browserApi, "attachTicket").mockResolvedValue(ticket);
});
afterEach(() => {
  client.close();
  browserTabViewStore.trigger.scopeEvicted();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});
function wakeSources() {
  return {
    events: new EventTarget(),
    visibility: Object.assign(new EventTarget(), { hidden: false }),
  };
}
async function connect(options: Partial<BrowserWireOptions> = {}) {
  const callbacks = {
    onFrame: vi.fn(),
    onStatus: vi.fn(),
    onEvent: vi.fn(),
    onTabMissing: vi.fn(),
  };
  client = new BrowserWireClient({
    scope: { workspaceId: "one", computerId: "remote" },
    tabId: "tab",
    readOnly: false,
    ...callbacks,
    ...options,
  });
  client.start();
  await vi.advanceTimersByTimeAsync(0);
  const socket = TestSocket.sockets[0];
  socket?.onopen?.();
  return { socket, ...callbacks };
}
function reports(socket?: TestSocket) {
  return (socket?.messages ?? []).filter(
    (message): message is { type: string; client_id: string; on_screen: boolean } =>
      (message as { type: string }).type === "on_screen"
  );
}
const onScreenFeatures = JSON.stringify({ type: "control", features: ["display", "on_screen"] });
const pageScope = { workspaceId: "one", computerId: "local" };
function tabCommands() {
  const queries = new QueryClient();
  const { result } = renderHook(() => useBrowserTabCommands(pageScope), {
    wrapper: ({ children }: PropsWithChildren) =>
      createElement(QueryClientProvider, { client: queries }, children),
  });
  return result.current;
}
async function showPage(life = 2) {
  const view = renderHook(() =>
    useBrowserTabStream({
      scope: pageScope,
      tabId: "tab",
      life,
      readOnly: false,
      visible: true,
      onFrame: vi.fn(),
      onEvent: vi.fn(),
    })
  );
  await act(() => vi.advanceTimersByTimeAsync(0));
  return view;
}
async function attach(index: number) {
  await act(async () => {
    TestSocket.sockets[index]?.onopen?.();
    TestSocket.sockets[index]?.receive(onScreenFeatures);
    await vi.advanceTimersByTimeAsync(0);
  });
}
describe("BrowserWireClient", () => {
  it("forwards page notices in order while a read-only viewer pauses frames", async () => {
    const { socket, onEvent } = await connect({ readOnly: true });
    client.pause(true);
    const notices: BrowserWireEvent[] = [
      { type: "navigation" },
      { type: "annotation_ended", annotation_session_id: "review", document_seq: 3 },
      { type: "popup", url: "about:blank", tab_id: "child", opener_tab_id: "tab" },
    ];
    for (const notice of notices) socket?.receive(JSON.stringify(notice));
    expect(onEvent.mock.calls).toEqual(notices.map(notice => [notice]));
  });
  it("acknowledges probes and pictures on arrival, also while a decode is slow or fails (UT-011)", async () => {
    const gate = createDeferred<void>();
    const onFrame = vi
      .fn()
      .mockReturnValueOnce(gate.promise)
      .mockRejectedValueOnce(new Error("bad jpeg"));
    const { socket, onStatus } = await connect({ onFrame });
    expect(socket?.url).toContain("/c/remote/api/workspaces/one/browsers/tab/stream?ticket=once");
    expect(socket?.binaryType).toBe("arraybuffer");
    const ack = { type: "ack" };
    socket?.receive(new ArrayBuffer(0));
    socket?.receive(new ArrayBuffer(22));
    socket?.receive(new ArrayBuffer(19));
    expect(socket?.messages).toEqual([ack, ack, ack]);
    await vi.advanceTimersByTimeAsync(0);
    expect(onFrame).toHaveBeenCalledTimes(1);
    // More pictures than the window of an older client had. The connection stays.
    for (let i = 0; i < 16; i++) socket?.receive(new ArrayBuffer(20));
    expect(socket?.messages).toHaveLength(19);
    expect(TestSocket.sockets).toHaveLength(1);
    gate.resolve();
    await vi.advanceTimersByTimeAsync(0);
    expect(socket?.messages).toHaveLength(19);
    expect(onStatus).toHaveBeenLastCalledWith("degraded", expect.any(String));
  });
  it("shows the first and the newest picture of three that arrive during one decode (UT-014)", async () => {
    const gate = createDeferred<void>();
    const onFrame = vi.fn().mockReturnValueOnce(gate.promise);
    const { socket } = await connect({ onFrame });
    const pictures = [1, 2, 3].map(size => new ArrayBuffer(size));
    for (const picture of pictures) socket?.receive(picture);
    await vi.advanceTimersByTimeAsync(0);
    expect(onFrame.mock.calls.map(([jpeg]) => jpeg)).toEqual([pictures[0]]);
    gate.resolve();
    await vi.advanceTimersByTimeAsync(0);
    expect(onFrame.mock.calls.map(([jpeg]) => (jpeg as ArrayBuffer).byteLength)).toEqual([1, 3]);
  });
  it("names its features only to a daemon that asks for them (UT-012)", async () => {
    const wake = wakeSources();
    const { socket } = await connect({ wake });
    client.setDisplay({ cssWidth: 320, cssHeight: 160, dpr: 2, deviceWidth: 640 });
    const displays = (from?: TestSocket) =>
      (from?.messages ?? []).filter(message => (message as { type: string }).type === "display");
    const request = { type: "display", css_width: 320, css_height: 160, dpr: 2 };
    socket?.receive(JSON.stringify({ type: "control", features: ["display", "client_features"] }));
    expect(displays(socket)).toEqual([{ ...request, features: ["wide_window", "page_info"] }]);

    // The next connection can reach an older daemon.
    socket?.close();
    wake.events.dispatchEvent(new Event("online"));
    await vi.advanceTimersByTimeAsync(0);
    const older = TestSocket.sockets[1];
    older?.onopen?.();
    older?.receive(JSON.stringify({ type: "control", features: ["display"] }));
    expect(displays(older)).toEqual([request]);
    for (let i = 0; i < 6; i++) older?.receive(new ArrayBuffer(8));
    expect(
      older?.messages.filter(message => (message as { type: string }).type === "ack")
    ).toHaveLength(6);
  });
  it("negotiates display updates once per connection and respects legacy peers", async () => {
    const wake = wakeSources();
    const { socket } = await connect({ wake });
    const display = { cssWidth: 320, cssHeight: 160, dpr: 2, deviceWidth: 640, theme: "dark" };
    client.setDisplay(display);
    socket?.receive(JSON.stringify({ type: "control" }));
    const cap = { type: "frame_cap", max_width: 640 };
    expect(socket?.messages).toEqual([cap]);
    const features = JSON.stringify({ type: "control", features: ["display"] });
    socket?.receive(features);
    socket?.receive(features);
    client.setDisplay({ ...display });
    const request = { type: "display", css_width: 320, css_height: 160, dpr: 2, theme: "dark" };
    expect(socket?.messages).toEqual([cap, request]);
    socket?.close();
    wake.events.dispatchEvent(new Event("online"));
    await vi.advanceTimersByTimeAsync(0);
    const resumed = TestSocket.sockets[1];
    expect(resumed?.url).toContain("&paused=true");
    resumed?.onopen?.();
    expect(resumed?.messages).toEqual([cap]);
    resumed?.receive(features);
    resumed?.receive(features);
    expect(resumed?.messages).toEqual([cap, request, { type: "resume" }]);
    client.setDisplay({ ...display, theme: "light" });
    expect(resumed?.messages.at(-2)).toEqual({ ...request, theme: "light" });
  });
  it("reports whether the page is on screen, once per change and again on a new stream (UT-039)", async () => {
    const wake = wakeSources();
    const { socket } = await connect({ wake });
    client.setOnScreen(true, false);
    socket?.receive(JSON.stringify({ type: "control", features: ["display"] }));
    await vi.advanceTimersByTimeAsync(0);
    // An older daemon does not know the message.
    expect(reports(socket)).toEqual([]);

    socket?.receive(onScreenFeatures);
    socket?.receive(onScreenFeatures);
    client.setOnScreen(true, false);
    await vi.advanceTimersByTimeAsync(0);
    client.setOnScreen(true, true);
    await vi.advanceTimersByTimeAsync(0);
    client.setOnScreen(false, true);
    await vi.advanceTimersByTimeAsync(0);
    const id = reports(socket)[0]?.client_id;
    expect(id).toMatch(/^[0-9a-f]{32}$/);
    expect(reports(socket)).toEqual([
      { type: "on_screen", client_id: id, on_screen: true, focused: false },
      { type: "on_screen", client_id: id, on_screen: true, focused: true },
      { type: "on_screen", client_id: id, on_screen: false, focused: false },
    ]);

    client.setOnScreen(true, false);
    socket?.close();
    wake.events.dispatchEvent(new Event("online"));
    await vi.advanceTimersByTimeAsync(0);
    const resumed = TestSocket.sockets[1];
    resumed?.onopen?.();
    resumed?.receive(onScreenFeatures);
    await vi.advanceTimersByTimeAsync(0);
    expect(reports(resumed)).toEqual([
      { type: "on_screen", client_id: id, on_screen: true, focused: false },
    ]);
  });
  it.each([
    { state: "in use", report: { on_screen: true, focused: true } },
    {
      state: "beside the window in use",
      window: false,
      report: { on_screen: true, focused: false },
    },
    {
      state: "in a client that lost focus",
      inUse: false,
      report: { on_screen: true, focused: false },
    },
    { state: "not on screen", visible: false },
    { state: "in a hidden document", hidden: true },
  ])(
    "reports a page $state (UT-039)",
    async ({
      window: windowFocused = true,
      inUse = true,
      visible = true,
      hidden = false,
      report,
    }) => {
      vi.spyOn(document, "hasFocus").mockReturnValue(inUse);
      const documentHidden = vi.spyOn(document, "hidden", "get").mockReturnValue(hidden);
      const page = { ask: vi.fn(), download: vi.fn(), focused: windowFocused };
      const { unmount } = renderHook(
        () =>
          useBrowserTabStream({
            scope: { workspaceId: "one", computerId: "local" },
            tabId: "tab",
            readOnly: false,
            visible,
            onFrame: vi.fn(),
            onEvent: vi.fn(),
          }),
        {
          wrapper: ({ children }: PropsWithChildren) =>
            createElement(BrowserPageContext, { value: page }, children),
        }
      );
      await act(() => vi.advanceTimersByTimeAsync(0));
      const [socket] = TestSocket.sockets;
      await act(async () => {
        socket?.onopen?.();
        socket?.receive(onScreenFeatures);
        await vi.advanceTimersByTimeAsync(0);
      });
      expect(reports(socket).at(-1)).toMatchObject(report ?? { on_screen: false, focused: false });

      documentHidden.mockReturnValue(true);
      await act(async () => {
        document.dispatchEvent(new Event("visibilitychange"));
        await vi.advanceTimersByTimeAsync(0);
      });
      expect(reports(socket).at(-1)).toMatchObject({ on_screen: false, focused: false });
      unmount();
    }
  );
  it("tells the window when another window takes the page and when the page returns", async () => {
    const page = { ask: vi.fn(), download: vi.fn(), connect: vi.fn() };
    const { result, unmount } = renderHook(
      () =>
        useBrowserTabStream({
          scope: { workspaceId: "one", computerId: "local" },
          tabId: "tab",
          readOnly: false,
          visible: true,
          onFrame: vi.fn(),
          onEvent: vi.fn(),
        }),
      {
        wrapper: ({ children }: PropsWithChildren) =>
          createElement(BrowserPageContext, { value: page }, children),
      }
    );
    const attach = async (index: number) => {
      await act(() => vi.advanceTimersByTimeAsync(0));
      act(() => {
        TestSocket.sockets[index]?.onopen?.();
        TestSocket.sockets[index]?.receive(onScreenFeatures);
      });
    };
    await attach(0);
    expect(page.connect).toHaveBeenLastCalledWith(expect.objectContaining({ connected: true }));
    act(() => TestSocket.sockets[0]?.close(1000, "browser_tab_shown_elsewhere"));
    expect(page.connect).toHaveBeenLastCalledWith(expect.objectContaining({ connected: false }));
    act(() => result.current.showHere());
    expect(page.connect).toHaveBeenLastCalledWith(undefined);
    await attach(1);
    expect(page.connect).toHaveBeenLastCalledWith(expect.objectContaining({ connected: true }));
    unmount();
  });
  describe("after Reopen in this window", () => {
    const requests = () => vi.mocked(browserApi.attachTicket).mock.calls.map(call => call[2]);
    const operate = { mode: "operate" };
    const takeover = { mode: "operate", takeover: true };

    function reopenPage() {
      const tab = browserTabFixture({ tab_id: "tab", life: 2 });
      vi.spyOn(browserApi, "reopenTab").mockResolvedValue(tab);
      const commands = tabCommands();
      return act(() => commands.reopenTab("tab"));
    }

    it("takes the page from another window only until the first stream is attached", async () => {
      await reopenPage();
      // The view can mount again before its stream is attached.
      (await showPage()).unmount();
      const first = await showPage();
      expect(requests()).toEqual([takeover, takeover]);
      await attach(1);
      act(() => TestSocket.sockets[1]?.close());
      await act(() => vi.advanceTimersByTimeAsync(400));
      first.unmount();
      const next = await showPage();
      expect(requests().slice(2)).toEqual([operate, operate]);
      next.unmount();
    });

    it("takes the page back once when another window attached first", async () => {
      vi.mocked(browserApi.attachTicket).mockRejectedValueOnce(
        new BrowserApiError("Tab in use.", 409, "browser_tab_shown_elsewhere")
      );
      const { result, unmount } = await showPage();
      expect(result.current.state).toBe("elsewhere");
      await reopenPage();
      await act(() => vi.advanceTimersByTimeAsync(0));
      expect(requests()).toEqual([operate, takeover]);
      await attach(0);
      act(() => TestSocket.sockets[0]?.close(1000, "browser_tab_shown_elsewhere"));
      await act(() => vi.advanceTimersByTimeAsync(30000));
      expect(result.current.state).toBe("elsewhere");
      expect(requests()).toHaveLength(2);
      unmount();
    });

    it.each([
      { name: "before the page shows", early: true, asks: [takeover] },
      { name: "while the page shows", early: false, asks: [operate, takeover] },
    ])("asks one time when Reopen comes $name and the daemon refuses", async ({ early, asks }) => {
      vi.mocked(browserApi.attachTicket).mockRejectedValue(
        new BrowserApiError("Tab in use.", 409, "browser_tab_shown_elsewhere")
      );
      if (early) await reopenPage();
      const { result, unmount } = await showPage();
      if (!early) await reopenPage();
      await act(() => vi.advanceTimersByTimeAsync(30000));
      expect(requests()).toEqual(asks);
      expect(result.current.state).toBe("elsewhere");
      unmount();
    });

    it("does not take the page in another life of the tab", async () => {
      await reopenPage();
      const { unmount } = await showPage(3);
      expect(requests()).toEqual([operate]);
      unmount();
    });
  });
  describe("while its tab closes", () => {
    const tab = browserTabFixture({ tab_id: "tab" });
    async function controlledPage() {
      const answer = createDeferred<undefined>();
      const closeTab = vi.spyOn(browserApi, "closeTab").mockReturnValue(answer.promise);
      const { unmount } = await showPage();
      await attach(0);
      const [socket] = TestSocket.sockets;
      const connected = () => socket?.readyState === TestSocket.OPEN;
      const settle = (end: () => void) =>
        act(async () => {
          end();
          await vi.advanceTimersByTimeAsync(0);
        });
      return { answer, closeTab, unmount, socket, connected, settle, commands: tabCommands() };
    }

    it.each([
      { result: "closed", fails: false },
      { result: "failed to close", fails: true },
    ])("disconnects only after the daemon answers that it $result", async ({ fails }) => {
      const { answer, unmount, socket, connected, settle, commands } = await controlledPage();
      const before = socket?.messages.length;
      act(() => commands.closeTabs([tab]));
      unmount();
      // The daemon releases the control of a page that reports itself off screen.
      socket?.receive(onScreenFeatures);
      expect(socket?.messages.slice(before)).toEqual([{ type: "pause" }]);
      expect(connected()).toBe(true);
      await settle(() => (fails ? answer.reject(new Error("offline")) : answer.resolve(undefined)));
      expect(connected()).toBe(false);
    });

    it("disconnects when the daemon does not answer in time", async () => {
      const { answer, unmount, connected, settle, commands } = await controlledPage();
      act(() => commands.closeTabs([tab]));
      unmount();
      await act(() => vi.advanceTimersByTimeAsync(CLOSE_HOLD_MS - 1));
      expect(connected()).toBe(true);
      await act(() => vi.advanceTimersByTimeAsync(1));
      expect(connected()).toBe(false);
      await settle(() => answer.resolve(undefined));
    });

    it("stays connected from the close of its window to the close of the tab", async () => {
      const { answer, closeTab, unmount, connected, settle, commands } = await controlledPage();
      const windowClose = createDeferred<boolean>();
      const closed = commands.closeWithWindow([tab], windowClose.promise);
      unmount();
      expect(closeTab).not.toHaveBeenCalled();
      await settle(() => windowClose.resolve(true));
      expect(closeTab).toHaveBeenCalledOnce();
      expect(connected()).toBe(true);
      await settle(() => answer.resolve(undefined));
      await expect(closed).resolves.toEqual({ tab_id: tab.tab_id, life: tab.life });
      expect(connected()).toBe(false);
    });

    it("disconnects at once when only another tab closes", async () => {
      const { answer, unmount, connected, settle, commands } = await controlledPage();
      act(() => commands.closeTabs([browserTabFixture({ tab_id: "other" })]));
      unmount();
      expect(connected()).toBe(false);
      await settle(() => answer.resolve(undefined));
    });
  });
  it("keeps a measured pane paused until the first control, even after a visibility change", async () => {
    const wake = wakeSources();
    const { socket } = await connect({ wake });
    client.setDisplay({ cssWidth: 320, cssHeight: 160, dpr: 2, deviceWidth: 640 });
    socket?.close();
    wake.events.dispatchEvent(new Event("online"));
    await vi.advanceTimersByTimeAsync(0);
    const next = TestSocket.sockets[1];
    next?.onopen?.();
    client.pause(true);
    client.pause(false);
    expect(next?.messages).toEqual([{ type: "frame_cap", max_width: 640 }, { type: "pause" }]);
    next?.receive(JSON.stringify({ type: "control" }));
    expect(next?.messages.at(-1)).toEqual({ type: "resume" });
  });
  it("restores input on the same socket after a rejected height-only display change", async () => {
    const { socket, onStatus, onEvent, onFrame } = await connect();
    const display = { cssWidth: 320, cssHeight: 160, dpr: 2, deviceWidth: 640 };
    const cap = { type: "frame_cap", max_width: 640 };
    const input = { type: "text" as const, text: "a" };
    const frame = new ArrayBuffer(8);
    socket?.receive(JSON.stringify({ type: "control", features: ["display"] }));
    client.setDisplay(display);
    expect(socket?.messages.at(-1)).toEqual(cap);
    socket?.receive(frame);
    await vi.advanceTimersByTimeAsync(0);
    expect(client.send(input)).toBe(true);

    client.setDisplay({ ...display, cssHeight: 200 });
    expect(socket?.messages.slice(-2)).toEqual([
      { type: "display", css_width: 320, css_height: 200, dpr: 2 },
      cap,
    ]);
    const error = { type: "error", code: "browser_display_failed", message: "Display failed" };
    socket?.receive(JSON.stringify(error));
    expect(onEvent).toHaveBeenCalledWith(error);
    expect(client.send(input)).toBe(false);

    socket?.receive(frame);
    await vi.advanceTimersByTimeAsync(0);
    expect(onFrame).toHaveBeenCalledTimes(2);
    expect(onStatus).toHaveBeenLastCalledWith("live");
    expect(client.send(input)).toBe(true);
    expect(socket?.messages.slice(-2)).toEqual([{ type: "ack" }, input]);
    expect(browserApi.attachTicket).toHaveBeenCalledTimes(1);
  });
  it("holds a new size until the operator releases the button, so a drag is complete", async () => {
    const { socket } = await connect();
    const display = { cssWidth: 320, cssHeight: 160, dpr: 2, deviceWidth: 640 };
    socket?.receive(JSON.stringify({ type: "control", features: ["display"] }));
    client.setDisplay(display);
    socket?.receive(new ArrayBuffer(8));
    await vi.advanceTimersByTimeAsync(0);
    const start = socket?.messages.length;
    const mouse = { type: "mouse" as const, button: "left", clickCount: 1, modifiers: 0, y: 5 };
    const press = { ...mouse, action: "mousePressed" as const, buttons: 1, x: 1 };
    const move = { ...mouse, action: "mouseMoved" as const, buttons: 1, x: 40 };
    const release = { ...mouse, action: "mouseReleased" as const, buttons: 0, x: 40 };
    const key = { type: "key" as const, key: "a", code: "KeyA", text: "", modifiers: 0 };
    expect(client.send(press)).toBe(true);
    client.setDisplay({ ...display, cssHeight: 120 });
    expect(client.send(move)).toBe(true);
    expect(client.send(release)).toBe(true);
    // The input that ends with the button still reaches the page before the new size.
    expect(client.send({ ...key, action: "keyUp" })).toBe(true);
    await vi.advanceTimersByTimeAsync(0);
    expect(socket?.messages.slice(start)).toEqual([
      press,
      move,
      release,
      { ...key, action: "keyUp" },
      { type: "display", css_width: 320, css_height: 120, dpr: 2 },
      { type: "frame_cap", max_width: 640 },
    ]);
  });
  it("sends a held size when the button goes up without a message", async () => {
    const { socket } = await connect();
    const display = { cssWidth: 320, cssHeight: 160, dpr: 2, deviceWidth: 640 };
    const mouse = {
      type: "mouse" as const,
      button: "left",
      clickCount: 1,
      modifiers: 0,
      x: 1,
      y: 1,
    };
    const sizes = () =>
      (socket?.messages ?? []).flatMap(message =>
        (message as { type: string }).type === "display"
          ? [(message as { css_height: number }).css_height]
          : []
      );
    socket?.receive(JSON.stringify({ type: "control", features: ["display"] }));
    client.setDisplay(display);
    async function pressThenResize(cssHeight: number) {
      socket?.receive(new ArrayBuffer(8));
      await vi.advanceTimersByTimeAsync(0);
      expect(client.send({ ...mouse, action: "mousePressed", buttons: 1 })).toBe(true);
      client.setDisplay({ ...display, cssHeight });
      await vi.advanceTimersByTimeAsync(0);
      expect(sizes()).not.toContain(cssHeight);
    }
    await pressThenResize(120);
    socket?.receive(JSON.stringify({ type: "navigation" }));
    expect(client.send({ ...mouse, action: "mouseReleased", buttons: 0 })).toBe(false);
    await vi.advanceTimersByTimeAsync(0);
    expect(sizes()).toEqual([160, 120]);
    await pressThenResize(100);
    client.pause(true);
    await vi.advanceTimersByTimeAsync(0);
    expect(sizes()).toEqual([160, 120, 100]);
  });
  it("sends keys during a size change of the same document only", async () => {
    const { socket } = await connect();
    const display = { cssWidth: 320, cssHeight: 160, dpr: 2, deviceWidth: 640 };
    const text = { type: "text" as const, text: "a" };
    const move = {
      type: "mouse" as const,
      action: "mouseMoved" as const,
      button: "none",
      buttons: 0,
      clickCount: 0,
      modifiers: 0,
      x: 1,
      y: 1,
    };
    async function paint(revision: number, generation: number) {
      socket?.receive(JSON.stringify({ type: "frame_meta", revision, generation }));
      socket?.receive(new ArrayBuffer(8));
      await vi.advanceTimersByTimeAsync(0);
    }
    socket?.receive(JSON.stringify({ type: "control", features: ["display", "resize_keys"] }));
    client.setDisplay(display);
    // Nobody saw the page yet.
    expect(client.send(text)).toBe(false);
    await paint(1, 7);
    client.setDisplay({ ...display, cssHeight: 120 });
    expect(client.send(text)).toBe(true);
    const viewport = { mode: "fill", width: 320, height: 120 };
    socket?.receive(JSON.stringify({ type: "viewport", viewport, revision: 2 }));
    expect(client.send(text)).toBe(true);
    expect(socket?.messages.at(-1)).toEqual({ ...text, revision: 1, generation: 7 });
    expect(client.send(move)).toBe(false);
    await paint(2, 7);
    expect(client.send(move)).toBe(true);

    client.setDisplay(display);
    socket?.receive(JSON.stringify({ type: "navigation" }));
    expect(client.send(text)).toBe(false);
    await paint(2, 8);
    expect(client.send(text)).toBe(true);
    // The picture of another document ends the keys, also without a navigation event.
    socket?.receive(JSON.stringify({ type: "frame_meta", revision: 2, generation: 9 }));
    expect(client.send(text)).toBe(false);
    await paint(2, 9);
    client.pause(true);
    client.pause(false);
    expect(client.send(text)).toBe(false);
  });
  it("moves and scrolls during a size change, and presses only on the new picture (UT-016)", async () => {
    const decode = createDeferred<void>();
    const onFrame = vi
      .fn()
      .mockResolvedValueOnce(undefined)
      .mockReturnValueOnce(decode.promise)
      .mockResolvedValue(undefined);
    const { socket } = await connect({ onFrame });
    const at = { x: 1, y: 1, modifiers: 0 };
    const mouse = { ...at, type: "mouse" as const, clickCount: 0 };
    const move = { ...mouse, action: "mouseMoved" as const, button: "none", buttons: 0 };
    const drag = { ...move, button: "left", buttons: 1 };
    const press = { ...drag, action: "mousePressed" as const, clickCount: 1 };
    const wheel = { ...at, type: "wheel" as const, deltaX: 0, deltaY: 40 };
    const passive = { ...wheel, type: "passive_action" as const, action: "wheel" as const };
    const last = () => socket?.messages.at(-1);
    const picture = async (revision: number, generation: number) => {
      socket?.receive(JSON.stringify({ type: "frame_meta", revision, generation }));
      socket?.receive(new ArrayBuffer(8));
      await vi.advanceTimersByTimeAsync(0);
    };
    const features = ["display", "resize_keys", "client_features"];
    socket?.receive(JSON.stringify({ type: "control", features }));
    expect(client.send(wheel)).toBe(false);
    await picture(1, 7);

    const viewport = { mode: "fill", width: 320, height: 120 };
    socket?.receive(JSON.stringify({ type: "viewport", viewport, revision: 2 }));
    // The new picture arrived, but the operator still points at the old one.
    await picture(2, 7);
    expect(client.send(press)).toBe(false);
    expect(client.send(drag)).toBe(false);
    for (const input of [move, wheel]) {
      expect(client.send(input)).toBe(true);
      expect(last()).toEqual({ ...input, revision: 1, generation: 7 });
    }
    // The layer above an agent's page takes its size from the tab.
    expect(client.send(passive)).toBe(true);
    expect(last()).toEqual({ ...passive, revision: 2, generation: 7 });

    decode.resolve();
    await vi.advanceTimersByTimeAsync(0);
    expect(client.send(press)).toBe(true);
    expect(last()).toEqual({ ...press, revision: 2, generation: 7 });

    // Another document has other targets, so nothing goes to it before its picture.
    socket?.receive(JSON.stringify({ type: "navigation" }));
    for (const input of [move, wheel, passive]) expect(client.send(input)).toBe(false);
  });
  it("ends the picture and its input for a new document, not for a new title or a load (UT-025)", async () => {
    const { socket, onEvent, onFrame } = await connect();
    const text = { type: "text" as const, text: "a" };
    const drag = {
      type: "mouse" as const,
      action: "mouseMoved" as const,
      button: "left",
      buttons: 1,
      clickCount: 0,
      modifiers: 0,
      x: 1,
      y: 1,
    };
    const picture = async (generation: number) => {
      socket?.receive(JSON.stringify({ type: "frame_meta", revision: 1, generation }));
      socket?.receive(new ArrayBuffer(8));
      await vi.advanceTimersByTimeAsync(0);
    };
    const features = ["display", "resize_keys", "client_features"];
    socket?.receive(JSON.stringify({ type: "control", features }));
    await picture(7);
    const paint = onFrame.mock.calls[0]?.[1] as AbortSignal;
    for (const loading of [true, false]) {
      client.setLoading(loading);
      socket?.receive(JSON.stringify({ type: "page_info" }));
      expect(onEvent).toHaveBeenLastCalledWith({ type: "page_info" });
      expect(paint.aborted).toBe(false);
      expect(client.send(drag)).toBe(true);
      expect(client.send(text)).toBe(true);
    }
    socket?.receive(JSON.stringify({ type: "navigation" }));
    expect(paint.aborted).toBe(true);
    expect(client.send(drag)).toBe(false);
    expect(client.send(text)).toBe(false);
    await picture(8);
    expect(client.send(text)).toBe(true);
    expect(socket?.messages.at(-1)).toEqual({ ...text, revision: 1, generation: 8 });
  });
  describe("input on a page that is on screen", () => {
    async function pageInput(platform: string, ...features: string[]) {
      vi.spyOn(window.navigator, "platform", "get").mockReturnValue(platform);
      const { socket } = await connect();
      socket?.receive(JSON.stringify({ type: "control", features: ["display", ...features] }));
      socket?.receive(new ArrayBuffer(8));
      await vi.advanceTimersByTimeAsync(0);
      const canvas = document.createElement("canvas");
      vi.spyOn(canvas, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 640, 320));
      const proxy = document.createElement("textarea");
      const viewport = { mode: "fill", width: 640, height: 320 };
      const dispose = installBrowserInput(canvas, viewport, input => client.send(input), proxy);
      onTestFinished(() => dispose());
      const sent = () =>
        (socket?.messages ?? []).filter(message =>
          ["key", "mouse"].includes((message as { type: string }).type)
        );
      return { canvas, proxy, sent };
    }
    const down = { key: "ArrowDown", code: "ArrowDown" };
    const leave = { pointerType: "mouse", clientX: 100, clientY: 320 };

    it.each([
      ["MacIntel", "mac"],
      ["Win32", "windows"],
      ["Linux x86_64", "linux"],
    ])("describes each key of an operator on %s (UT-019)", async (system, platform) => {
      const { proxy, sent } = await pageInput(system, "client_features", "key_details");
      fireEvent.keyDown(proxy, down);
      fireEvent.keyDown(proxy, { ...down, repeat: true });
      fireEvent.keyDown(proxy, { key: "Shift", code: "ShiftRight", location: 2 });
      fireEvent.keyDown(proxy, { key: "5", code: "Numpad5", location: 3 });
      // The page keeps no key after the operator leaves it.
      fireEvent.blur(proxy);
      const arrow = { key: "ArrowDown", location: 0, keypad: false, platform };
      const shift = { key: "Shift", repeat: false, location: 2, keypad: false, platform };
      const five = { key: "5", repeat: false, location: 3, keypad: true, platform };
      expect(sent()).toMatchObject([
        { ...arrow, action: "rawKeyDown", repeat: false },
        { ...arrow, action: "rawKeyDown", repeat: true },
        { ...shift, action: "rawKeyDown" },
        { ...five, action: "keyDown", text: "5" },
        { ...arrow, action: "keyUp", repeat: false },
        { ...shift, action: "keyUp" },
        { ...five, action: "keyUp" },
      ]);
    });
    it("ends the hover when the pointer leaves the page, but not after a tap", async () => {
      const { canvas, sent } = await pageInput("MacIntel", "client_features", "pointer_left");
      fireEvent.pointerLeave(canvas, { ...leave, pointerType: "touch" });
      await vi.advanceTimersByTimeAsync(50);
      expect(sent()).toEqual([]);
      fireEvent.pointerMove(canvas, { ...leave, clientY: 300 });
      fireEvent.pointerLeave(canvas, leave);
      await vi.advanceTimersByTimeAsync(50);
      expect(sent()).toMatchObject([{ action: "mouseMoved", buttons: 0, left: true }]);
    });
    it("sends no new field to a daemon with client_features only (UT-052)", async () => {
      const { canvas, proxy, sent } = await pageInput("MacIntel", "client_features");
      fireEvent.keyDown(proxy, { ...down, repeat: true });
      fireEvent.pointerLeave(canvas, leave);
      await vi.advanceTimersByTimeAsync(50);
      expect(sent()).toEqual([
        {
          type: "key",
          action: "rawKeyDown",
          ...down,
          text: "",
          windowsVirtualKeyCode: 0,
          modifiers: 0,
        },
      ]);
    });
  });
  it("keeps the painted viewport interactive when a display error arrives after repaint", async () => {
    const { socket, onStatus, onEvent, onFrame } = await connect();
    socket?.receive(new ArrayBuffer(8));
    await vi.advanceTimersByTimeAsync(0);
    const error = { type: "error", code: "browser_display_failed", message: "Display failed" };
    socket?.receive(JSON.stringify(error));
    expect(onEvent).toHaveBeenCalledWith(error);
    expect(onStatus).toHaveBeenLastCalledWith("live");
    const input = { type: "text" as const, text: "a" };
    expect(client.send(input)).toBe(true);
    socket?.receive(new ArrayBuffer(8));
    await vi.advanceTimersByTimeAsync(0);
    expect(onFrame).toHaveBeenCalledTimes(2);
    expect(socket?.messages).toEqual([{ type: "ack" }, input, { type: "ack" }]);
    expect(browserApi.attachTicket).toHaveBeenCalledTimes(1);
  });
  it("keeps a replacement dialog interactive after a stale answer without a new frame", async () => {
    const { socket, onEvent, onStatus } = await connect();
    socket?.receive(new ArrayBuffer(8));
    await vi.advanceTimersByTimeAsync(0);
    const replacement = {
      type: "dialog",
      dialog: { type: "http_auth", dialog_id: "current", document_gen: 2 },
    };
    const error = { type: "error", code: "browser_stale_ref" };
    socket?.receive(JSON.stringify(replacement));
    socket?.receive(JSON.stringify(error));
    expect(onEvent.mock.calls).toEqual([[replacement], [error]]);
    expect(onStatus).toHaveBeenLastCalledWith("live");
    const answer = {
      type: "dialog" as const,
      dialog_id: "current",
      document_gen: 2,
      accept: false,
    };
    expect(client.send(answer)).toBe(true);
    expect(socket?.messages.at(-1)).toEqual(answer);
    expect(browserApi.attachTicket).toHaveBeenCalledTimes(1);
  });
  it("keeps session identifiers out of stream errors", async () => {
    const { socket, onStatus } = await connect();
    socket?.receive(
      JSON.stringify({ type: "error", message: "Control belongs to agent:sess-a7." })
    );
    expect(onStatus).toHaveBeenLastCalledWith("degraded", "Browser action failed.");
    socket?.receive(JSON.stringify({ type: "error", message: "The session sess-ab12 closed." }));
    expect(onStatus).toHaveBeenLastCalledWith("degraded", "Browser action failed.");
  });
  it("paints with page coordinates and preserves the configured preset on a zoom change", async () => {
    const { socket, onFrame, onEvent } = await connect();
    const viewport = { mode: "preset", preset_id: "nest-hub", width: 1024, height: 600 };
    const event = {
      type: "viewport",
      revision: 2,
      viewport,
      width: 512,
      height: 300,
      scale: 4,
      zoom: 2,
    };
    socket?.receive(JSON.stringify(event));
    socket?.receive(JSON.stringify({ type: "frame_meta", generation: 1, revision: 2, scale: 4 }));
    socket?.receive(new ArrayBuffer(8));
    await vi.advanceTimersByTimeAsync(0);
    expect(onEvent).toHaveBeenCalledWith(event);
    expect(onFrame.mock.calls[0]?.[2]).toEqual({ ...viewport, width: 512, height: 300, zoom: 2 });
  });
  it("discards a late decode and waits for the new document before accepting input", async () => {
    const gate = createDeferred<void>();
    const onFrame = vi.fn().mockResolvedValueOnce(undefined).mockReturnValueOnce(gate.promise);
    const { socket } = await connect({ onFrame });
    const text = { type: "text" as const, text: "a" };
    const frame = (generation: number) => {
      socket?.receive(JSON.stringify({ type: "frame_meta", generation, revision: 2, scale: 1 }));
      socket?.receive(new ArrayBuffer(8));
    };
    frame(1);
    await vi.advanceTimersByTimeAsync(0);
    expect(client.send(text)).toBe(true);
    frame(1);
    await vi.advanceTimersByTimeAsync(0);
    const pending = onFrame.mock.calls[1]?.[1] as AbortSignal;
    socket?.receive(JSON.stringify({ type: "navigation" }));
    expect(pending.aborted).toBe(true);
    gate.resolve();
    await vi.advanceTimersByTimeAsync(0);
    expect(socket?.messages.at(-1)).toEqual({ type: "ack" });
    expect(client.send(text)).toBe(false);
    frame(2);
    await vi.advanceTimersByTimeAsync(0);
    expect(client.send(text)).toBe(true);
    expect(socket?.messages.at(-1)).toEqual({ ...text, revision: 2, generation: 2 });

    const wheel = {
      type: "passive_action" as const,
      action: "wheel" as const,
      x: 1,
      y: 2,
      deltaX: 0,
      deltaY: 40,
      modifiers: 0,
    };
    expect(client.send(wheel)).toBe(true);
    expect(socket?.messages.at(-1)).toEqual({ ...wheel, revision: 2, generation: 2 });
    socket?.receive(JSON.stringify({ type: "navigation" }));
    expect(client.send(wheel)).toBe(false);
    // These do not name a point of a frame.
    expect(client.send({ type: "passive_action", action: "copy" })).toBe(true);
    expect(socket?.messages.at(-1)).toEqual({ type: "passive_action", action: "copy" });
  });
  it("scrolls a page that this client only watches, without a frame to name", async () => {
    const { socket } = await connect({ readOnly: true });
    const wheel = {
      type: "passive_action" as const,
      action: "wheel" as const,
      x: 1,
      y: 2,
      deltaX: 0,
      deltaY: 40,
      modifiers: 0,
    };
    expect(client.send(wheel)).toBe(true);
    expect(socket?.messages.at(-1)).toEqual(wheel);
    expect(client.send({ type: "text", text: "a" })).toBe(false);
  });
  it("rejects input until the current revision has finished painting", async () => {
    const gate = createDeferred<void>();
    const onFrame = vi
      .fn()
      .mockReturnValueOnce(gate.promise)
      .mockRejectedValueOnce(new Error("decode"));
    const { socket, onStatus } = await connect({ onFrame });
    const text = { type: "text" as const, text: "a" };
    const frame = (revision: number) => {
      socket?.receive(JSON.stringify({ type: "frame_meta", generation: 7, revision, scale: 2 }));
      socket?.receive(new ArrayBuffer(8));
    };
    expect(client.send(text)).toBe(false);
    frame(1);
    await vi.advanceTimersByTimeAsync(0);
    const old = onFrame.mock.calls[0]?.[1] as AbortSignal;
    socket?.receive(
      JSON.stringify({ type: "viewport", revision: 2, viewport: { width: 640, height: 320 } })
    );
    expect(old.aborted).toBe(true);
    gate.resolve();
    frame(1);
    frame(2);
    await vi.advanceTimersByTimeAsync(0);
    expect(onFrame).toHaveBeenCalledTimes(2);
    expect(onStatus).not.toHaveBeenCalledWith("live");
    expect(client.send(text)).toBe(false);
    frame(2);
    await vi.advanceTimersByTimeAsync(0);
    expect(onStatus).toHaveBeenCalledWith("live");
    expect(client.send(text)).toBe(true);
    expect(socket?.messages.at(-1)).toEqual({ ...text, revision: 2, generation: 7 });
    client.pause(true);
    frame(2);
    await vi.advanceTimersByTimeAsync(15000);
    expect(onFrame).toHaveBeenCalledTimes(3);
    expect(TestSocket.sockets).toHaveLength(1);
    client.pause(false);
    expect(client.send(text)).toBe(false);
    frame(2);
    await vi.advanceTimersByTimeAsync(0);
    expect(client.send(text)).toBe(true);
  });
  it("probes a stalled first frame and reconnects if only the probe returns", async () => {
    const { socket, onStatus } = await connect();
    await vi.advanceTimersByTimeAsync(10000);
    expect(socket?.messages).toEqual([{ type: "probe" }]);
    socket?.receive(new ArrayBuffer(0));
    await vi.advanceTimersByTimeAsync(3000);
    expect(onStatus).toHaveBeenCalledWith("reconnecting");
    await vi.advanceTimersByTimeAsync(400);
    expect(TestSocket.sockets).toHaveLength(2);
  });
  it("keeps an answered connection while the page loads, then waits for its picture", async () => {
    const { socket, onStatus } = await connect();
    socket?.receive(new ArrayBuffer(8));
    await vi.advanceTimersByTimeAsync(0);
    socket?.receive(JSON.stringify({ type: "navigation" }));
    client.setLoading(true);
    for (let probe = 0; probe < 3; probe++) {
      await vi.advanceTimersByTimeAsync(10000);
      expect(socket?.messages.at(-1)).toEqual({ type: "probe" });
      socket?.receive(new ArrayBuffer(0));
      await vi.advanceTimersByTimeAsync(0);
    }
    expect(onStatus).not.toHaveBeenCalledWith("reconnecting");

    client.setLoading(false);
    await vi.advanceTimersByTimeAsync(10000);
    socket?.receive(new ArrayBuffer(0));
    await vi.advanceTimersByTimeAsync(3000);
    expect(onStatus).toHaveBeenLastCalledWith("reconnecting");
  });
  it("keeps an answered connection while a dialog is open, and sends the last size after it", async () => {
    const { socket, onStatus } = await connect();
    const display = { cssWidth: 320, cssHeight: 160, dpr: 2, deviceWidth: 640 };
    const features = JSON.stringify({ type: "control", features: ["display"] });
    const sizes = (from?: TestSocket) =>
      (from?.messages ?? []).flatMap(message =>
        (message as { type: string }).type === "display"
          ? [(message as { css_height: number }).css_height]
          : []
      );
    client.setDisplay(display);
    socket?.receive(features);
    client.setDialogOpen(true);
    client.setDisplay({ ...display, cssHeight: 140 });
    client.setDisplay({ ...display, cssHeight: 120 });
    expect(sizes(socket)).toEqual([160]);

    socket?.close();
    await vi.advanceTimersByTimeAsync(400);
    const next = TestSocket.sockets[1];
    next?.onopen?.();
    next?.receive(features);
    onStatus.mockClear();
    for (let probe = 0; probe < 3; probe++) {
      await vi.advanceTimersByTimeAsync(10000);
      expect(next?.messages.at(-1)).toEqual({ type: "probe" });
      next?.receive(new ArrayBuffer(0));
      await vi.advanceTimersByTimeAsync(0);
    }
    expect(onStatus).not.toHaveBeenCalled();
    expect(sizes(next)).toEqual([]);
    client.setDialogOpen(false);
    expect(sizes(next)).toEqual([120]);
  });
  it("connects a lost stream again only when its page is on screen", async () => {
    const wake = wakeSources();
    const { socket, onStatus } = await connect({ wake });
    client.setOnScreen(true, false);
    client.setOnScreen(false, false);
    onStatus.mockClear();
    socket?.close();
    for (const name of ["focus", "online", "pageshow"]) wake.events.dispatchEvent(new Event(name));
    await vi.advanceTimersByTimeAsync(60000);
    expect(browserApi.attachTicket).toHaveBeenCalledTimes(1);
    expect(onStatus.mock.calls).toEqual([["connecting"]]);
    client.setOnScreen(true, false);
    await vi.advanceTimersByTimeAsync(0);
    expect(TestSocket.sockets).toHaveLength(2);

    // The page leaves the screen before the retry of a loss that the operator saw.
    TestSocket.sockets[1]?.close();
    expect(onStatus).toHaveBeenLastCalledWith("reconnecting");
    client.setOnScreen(false, false);
    await vi.advanceTimersByTimeAsync(60000);
    expect(TestSocket.sockets).toHaveLength(2);
    client.setOnScreen(true, false);
    await vi.advanceTimersByTimeAsync(0);
    expect(TestSocket.sockets).toHaveLength(3);
  });
  it("reconnects during a load when the probe has no answer", async () => {
    const { onStatus } = await connect();
    client.setLoading(true);
    await vi.advanceTimersByTimeAsync(13000);
    expect(onStatus).toHaveBeenLastCalledWith("reconnecting");
  });
  it("blocks operator inputs for a read ticket but accepts flow control", async () => {
    const { socket } = await connect({ readOnly: true });
    expect(browserApi.attachTicket).toHaveBeenCalledWith(
      expect.anything(),
      "tab",
      { mode: "read" },
      expect.any(AbortSignal)
    );
    expect(client.send({ type: "take_control" })).toBe(false);
    expect(client.send({ type: "text", text: "hidden" })).toBe(false);
    client.pause(true);
    client.pause(true);
    client.setFrameCap(15);
    client.pause(false);
    expect(socket?.messages).toEqual([
      { type: "pause" },
      { type: "frame_cap", max_fps: 15 },
      { type: "resume" },
    ]);
  });
  it("sends a focused menu selection and restores negotiated limits", async () => {
    const { socket } = await connect();
    client.send({ type: "select_menu", index: 0, value: "small", selector: "#size" });
    client.setFrameCap(0);
    expect(socket?.messages).toEqual([
      { type: "select_menu", index: 0, value: "small", selector: "#size" },
      { type: "frame_cap", max_fps: 0 },
    ]);
  });
  it.each([404, 410])("renews the ticket after disconnect and stops on HTTP %i", async status => {
    const { socket, onStatus, onEvent, onTabMissing } = await connect();
    vi.mocked(browserApi.attachTicket).mockResolvedValue({ ...ticket, ticket: "twice" });
    socket?.close();
    await vi.advanceTimersByTimeAsync(399);
    expect(TestSocket.sockets).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(1);
    const next = TestSocket.sockets[1];
    expect(next?.url).toContain("ticket=twice");
    next?.receive(JSON.stringify({ type: "pointer", x: 8, y: 2 }));
    expect(onEvent).toHaveBeenCalledWith({ type: "pointer", x: 8, y: 2 });
    vi.mocked(browserApi.attachTicket).mockRejectedValueOnce(
      new BrowserApiError("Closed", status, "browser_tab_not_found")
    );
    next?.close();
    await vi.advanceTimersByTimeAsync(16000);
    expect(onStatus).toHaveBeenLastCalledWith("error", "Closed");
    expect(onTabMissing).toHaveBeenCalledTimes(1);
    expect(browserApi.attachTicket).toHaveBeenCalledTimes(3);
    expect(TestSocket.sockets).toHaveLength(2);
  });
  it("stops after handover and spends the takeover flag only on the explicit request", async () => {
    const wake = wakeSources();
    const { socket, onStatus } = await connect({ wake });
    socket?.close(1000, "browser_tab_shown_elsewhere");
    wake.events.dispatchEvent(new Event("focus"));
    await vi.advanceTimersByTimeAsync(30000);
    expect(onStatus).toHaveBeenLastCalledWith("elsewhere");
    expect(browserApi.attachTicket).toHaveBeenCalledTimes(1);
    client.start({ takeover: true });
    await vi.advanceTimersByTimeAsync(0);
    expect(vi.mocked(browserApi.attachTicket).mock.calls[1]?.[2]).toEqual({
      mode: "operate",
      takeover: true,
    });
    TestSocket.sockets[1]?.close();
    await vi.advanceTimersByTimeAsync(400);
    expect(vi.mocked(browserApi.attachTicket).mock.calls[2]?.[2]).toEqual({ mode: "operate" });
  });
  it("keeps the scheduled retry when the page becomes hidden", async () => {
    const wake = wakeSources();
    const { socket } = await connect({ wake });
    socket?.close();
    wake.visibility.hidden = true;
    wake.visibility.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(399);
    expect(browserApi.attachTicket).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(browserApi.attachTicket).toHaveBeenCalledTimes(2);
  });
  it.each(["online", "focus", "pageshow", "visibilitychange"])(
    "retries once on %s and resets the backoff after a wake",
    async name => {
      const wake = wakeSources();
      const { socket } = await connect({ wake });
      client.setFrameCap(15);
      socket?.close();
      await vi.advanceTimersByTimeAsync(400);
      TestSocket.sockets[1]?.close();
      const target = name === "visibilitychange" ? wake.visibility : wake.events;
      target.dispatchEvent(new Event(name));
      expect(browserApi.attachTicket).toHaveBeenCalledTimes(3);
      wake.events.dispatchEvent(new Event("focus"));
      await vi.advanceTimersByTimeAsync(0);
      expect(TestSocket.sockets).toHaveLength(3);
      const resumed = TestSocket.sockets[2];
      resumed?.onopen?.();
      expect(resumed?.messages).toEqual([{ type: "frame_cap", max_fps: 15 }]);
      resumed?.close();
      await vi.advanceTimersByTimeAsync(400);
      expect(TestSocket.sockets).toHaveLength(4);
      TestSocket.sockets[3]?.close();
      client.close();
      wake.events.dispatchEvent(new Event("online"));
      await vi.advanceTimersByTimeAsync(16000);
      expect(TestSocket.sockets).toHaveLength(4);
    }
  );
  it("never retries a denied ticket", async () => {
    vi.mocked(browserApi.attachTicket).mockRejectedValue(
      new BrowserApiError("Denied", 403, "permission_denied")
    );
    const { onStatus, onTabMissing } = await connect();
    await vi.advanceTimersByTimeAsync(60000);
    expect(onStatus).toHaveBeenCalledWith("error", "Denied");
    expect(onTabMissing).not.toHaveBeenCalled();
    expect(browserApi.attachTicket).toHaveBeenCalledTimes(1);
    expect(TestSocket.sockets).toHaveLength(0);
  });
  it("drops frames that finish after disposal", async () => {
    const gate = createDeferred<void>();
    const { socket, onStatus } = await connect({ onFrame: () => gate.promise });
    socket?.receive(new ArrayBuffer(4));
    await vi.advanceTimersByTimeAsync(0);
    client.close();
    gate.resolve();
    await vi.advanceTimersByTimeAsync(16000);
    expect(socket?.messages).toEqual([{ type: "ack" }]);
    expect(onStatus).not.toHaveBeenCalledWith("live");
    expect(TestSocket.sockets).toHaveLength(1);
  });
});
