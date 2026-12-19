import { createDeferred } from "@/test/event-recorder";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { browserApi } from "../../adapters/browser-api";
import { BrowserApiError } from "../../adapters/browser-http";
import { BrowserWireClient, type BrowserWireOptions } from "../browser-wire-client";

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
  onclose?: () => void;
  onmessage?: (message: { data: unknown }) => void;
  messages: unknown[] = [];
  constructor(readonly url: string) {
    TestSocket.sockets.push(this);
  }
  send(raw: string) {
    this.messages.push(JSON.parse(raw));
  }
  close() {
    this.readyState = 3;
    this.onclose?.();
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
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});
async function connect(options: Partial<BrowserWireOptions> = {}) {
  const callbacks = { onFrame: vi.fn(), onStatus: vi.fn(), onEvent: vi.fn() };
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
describe("BrowserWireClient", () => {
  it("acknowledges probes and decoded frames in order, including decoder failures", async () => {
    const gate = createDeferred<void>();
    const onFrame = vi
      .fn()
      .mockReturnValueOnce(gate.promise)
      .mockRejectedValueOnce(new Error("bad jpeg"));
    const { socket, onStatus } = await connect({ onFrame });
    expect(socket?.url).toContain("/c/remote/api/workspaces/one/browsers/tab/stream?ticket=once");
    expect(socket?.binaryType).toBe("arraybuffer");
    socket?.receive(new ArrayBuffer(0));
    socket?.receive(new ArrayBuffer(22));
    socket?.receive(new ArrayBuffer(19));
    await vi.advanceTimersByTimeAsync(0);
    expect(socket?.messages).toEqual([{ type: "ack" }]);
    expect(onFrame).toHaveBeenCalledTimes(1);
    gate.resolve();
    await vi.advanceTimersByTimeAsync(0);
    expect(socket?.messages).toEqual([{ type: "ack" }, { type: "ack" }, { type: "ack" }]);
    expect(onStatus).toHaveBeenCalledWith("degraded", expect.any(String));
  });
  it("blocks operator inputs for a read ticket but accepts flow control", async () => {
    const { socket } = await connect({ readOnly: true });
    expect(browserApi.attachTicket).toHaveBeenCalledWith(
      expect.anything(),
      "tab",
      "read",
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
  it("renews the single-use ticket after disconnect and stops on gone", async () => {
    const { socket, onStatus, onEvent } = await connect();
    vi.mocked(browserApi.attachTicket).mockResolvedValue({ ...ticket, ticket: "twice" });
    socket?.close();
    await vi.advanceTimersByTimeAsync(399);
    expect(TestSocket.sockets).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(1);
    const next = TestSocket.sockets[1];
    expect(next?.url).toContain("ticket=twice");
    next?.receive(JSON.stringify({ type: "pointer", x: 8, y: 2 }));
    expect(onEvent).toHaveBeenCalledWith({ type: "pointer", x: 8, y: 2 });
    next?.receive(JSON.stringify({ type: "gone", message: "Closed" }));
    await vi.advanceTimersByTimeAsync(16000);
    expect(onStatus).toHaveBeenCalledWith("gone", "Closed");
    expect(TestSocket.sockets).toHaveLength(2);
  });
  it.each(["online", "focus", "pageshow", "visibilitychange"])(
    "retries once on %s and resets the backoff after a wake",
    async name => {
      const { socket } = await connect();
      client.setFrameCap(15);
      socket?.close();
      await vi.advanceTimersByTimeAsync(400);
      TestSocket.sockets[1]?.close();
      const target = name === "visibilitychange" ? document : window;
      target.dispatchEvent(new Event(name));
      window.dispatchEvent(new Event("focus"));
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
      window.dispatchEvent(new Event("online"));
      await vi.advanceTimersByTimeAsync(16000);
      expect(TestSocket.sockets).toHaveLength(4);
    }
  );
  it("never retries a denied ticket", async () => {
    vi.mocked(browserApi.attachTicket).mockRejectedValue(
      new BrowserApiError("Denied", 403, "permission_denied")
    );
    const { onStatus } = await connect();
    await vi.advanceTimersByTimeAsync(60000);
    expect(onStatus).toHaveBeenCalledWith("error", "Denied");
    expect(browserApi.attachTicket).toHaveBeenCalledTimes(1);
    expect(TestSocket.sockets).toHaveLength(0);
  });
  it("drops frames that finish after disposal", async () => {
    const gate = createDeferred<void>();
    const { socket } = await connect({ onFrame: () => gate.promise });
    socket?.receive(new ArrayBuffer(4));
    await vi.advanceTimersByTimeAsync(0);
    client.close();
    gate.resolve();
    await vi.advanceTimersByTimeAsync(16000);
    expect(socket?.messages).toEqual([]);
    expect(TestSocket.sockets).toHaveLength(1);
  });
});
