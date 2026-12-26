// Suite: ticketed event source
// Invariant: one owned transport reconnects with stable backoff and preserves its cursor. A wake ends
// a pending wait, and a WebSocket that sent heartbeats and then went silent is replaced.
// Boundary IN: browser EventSource tickets, retry timing, open stability, and cleanup.
// Boundary OUT: domain payload reduction, owned by each stream consumer suite.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createDeferred, createEventRecorder } from "@/test/event-recorder";

import { resetHostedBrowserAuth, setHostedBrowserMode } from "@/lib/hosted-browser-auth";
import { STREAM_STALL_MS, STREAM_WAKE_STALL_MS } from "@/lib/stream-silence";
import { createStreamEventSource } from "@/lib/ticketed-event-source";
import { defaultEventSourceFactory } from "@/systems/session/hooks/session-stream-source";

class FakeEventSource {
  static opened = createEventRecorder<FakeEventSource>();

  static get instances() {
    return this.opened.events;
  }

  onmessage: ((event: MessageEvent) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;
  onopen: ((event: Event) => void) | null = null;
  closed = false;

  readonly listeners = new Map<string, Set<EventListener>>();

  constructor(readonly url: string) {
    FakeEventSource.opened.record(this);
  }

  addEventListener(type: string, listener: EventListener) {
    const existing = this.listeners.get(type);
    if (existing) existing.add(listener);
    else this.listeners.set(type, new Set([listener]));
  }

  removeEventListener(type: string, listener: EventListener) {
    this.listeners.get(type)?.delete(listener);
  }

  close() {
    this.closed = true;
  }

  emit(type: string, event: Event) {
    for (const listener of this.listeners.get(type) ?? []) listener(event);
  }
}

class FakeWebSocket {
  static opened = createEventRecorder<FakeWebSocket>();

  static get instances() {
    return this.opened.events;
  }
  onmessage: ((event: MessageEvent) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;
  onopen: ((event: Event) => void) | null = null;
  onclose: ((event: Event) => void) | null = null;
  closed = false;

  constructor(readonly url: string) {
    FakeWebSocket.opened.record(this);
  }

  close() {
    this.closed = true;
  }
}

function ticketResponse(ticket: string): Response {
  return new Response(JSON.stringify({ ticket, expires_at: "2026-08-07T00:00:00Z" }), {
    status: 201,
    headers: { "Content-Type": "application/json" },
  });
}

function requestPath(input: RequestInfo | URL): string {
  if (input instanceof Request) return new URL(input.url).pathname;
  if (input instanceof URL) return input.pathname;
  return new URL(input).pathname;
}

async function settled(): Promise<void> {
  await FakeEventSource.opened.waitForCount(1);
  expect(FakeEventSource.instances.length).toBeGreaterThan(0);
}

describe("ticketed event source", () => {
  beforeEach(() => {
    resetHostedBrowserAuth();
    FakeEventSource.opened = createEventRecorder<FakeEventSource>();
    FakeWebSocket.opened = createEventRecorder<FakeWebSocket>();
    vi.stubGlobal("EventSource", FakeEventSource);
    vi.stubGlobal("WebSocket", FakeWebSocket);
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    resetHostedBrowserAuth();
  });

  it("Should open a local stream on the bare URL and keep native reconnect", async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    const source = createStreamEventSource("/api/sessions/catalog-stream");
    await settled();

    const native = FakeEventSource.instances[0];
    expect(native.url).toBe("/api/sessions/catalog-stream");

    native.onerror?.(new Event("error"));
    // A local stream is left to the browser's own retry: the socket stays open
    // and no second connection is created.
    expect(native.closed).toBe(false);
    expect(FakeEventSource.instances).toHaveLength(1);

    expect(fetchMock).not.toHaveBeenCalled();
    source.close();
  });

  it.each(["local", "hosted"] as const)(
    "Should deliver named WebSocket events and resume with fresh authorization on %s listeners",
    async mode => {
      setHostedBrowserMode(mode === "hosted");
      vi.useFakeTimers();
      let issued = 0;
      vi.stubGlobal(
        "fetch",
        vi.fn((input: RequestInfo | URL) => {
          expect(requestPath(input)).toBe("/remote/v1/stream-tickets");
          return Promise.resolve(ticketResponse(`socket-${++issued}`));
        })
      );
      const source = createStreamEventSource("/api/logs/stream?component=profile&replay=false", {
        transport: "websocket",
        resumeWithLastEventId: true,
      });
      const named = vi.fn();
      const messages = vi.fn();
      const errors = vi.fn();
      source.addEventListener("profile.renamed", named);
      source.addEventListener("error", errors);
      source.onmessage = messages;
      await FakeWebSocket.opened.waitForCount(1);
      expect(FakeWebSocket.instances).toHaveLength(1);
      expect(FakeEventSource.instances).toHaveLength(0);
      const first = FakeWebSocket.instances[0];
      expect(new URL(first.url).protocol).toBe("ws:");
      expect(new URL(first.url).searchParams.get("remote_ticket")).toBe(
        mode === "hosted" ? "socket-1" : null
      );
      first.onmessage?.(new MessageEvent("message", { data: ": stream ready\n\n" }));
      first.onmessage?.(
        new MessageEvent("message", {
          data: 'id: 2026-10-02T23:00:00Z|17\nevent: profile.renamed\ndata: {"profile_name":"studio"}\n\n',
        })
      );
      expect(named).toHaveBeenCalledTimes(1);
      expect(named.mock.calls[0][0]).toMatchObject({
        type: "profile.renamed",
        data: '{"profile_name":"studio"}',
        lastEventId: "2026-10-02T23:00:00Z|17",
      });
      expect(messages).not.toHaveBeenCalled();
      first.onclose?.(new Event("close"));
      expect(errors).toHaveBeenCalledTimes(1);
      expect(first.closed).toBe(true);
      await vi.advanceTimersByTimeAsync(500);
      await FakeWebSocket.opened.waitForCount(2);
      expect(FakeWebSocket.instances).toHaveLength(2);
      const second = new URL(FakeWebSocket.instances[1].url);
      expect(second.searchParams.get("last_event_id")).toBe("2026-10-02T23:00:00Z|17");
      expect(second.searchParams.get("remote_ticket")).toBe(mode === "hosted" ? "socket-2" : null);
      source.close();
      expect(FakeWebSocket.instances[1].closed).toBe(true);
      await vi.advanceTimersByTimeAsync(16_000);
      expect(FakeWebSocket.instances).toHaveLength(2);
    }
  );

  it("Should keep a previous-release computer live when its stream declines the upgrade", async () => {
    vi.useFakeTimers();
    const path = "/c/cmp_A/api/sessions/s1/stream?profile=work&frames=transcript";
    const source = defaultEventSourceFactory(path);
    const delivery = vi.fn();
    const errors = vi.fn(() => source.close());
    source.onerror = errors;
    source.addEventListener("error", errors);
    source.addEventListener("transcript_snapshot", delivery);
    await FakeWebSocket.opened.waitForCount(1);
    const socket = FakeWebSocket.instances[0];
    socket.onerror?.(new Event("error"));
    await settled();

    expect(socket.closed).toBe(true);
    expect(errors).not.toHaveBeenCalled();
    const fallback = FakeEventSource.instances[0];
    expect(fallback.url).toBe(path);
    const snapshot = new MessageEvent("transcript_snapshot", { data: "snapshot" });
    fallback.emit("transcript_snapshot", snapshot);
    expect(delivery).toHaveBeenCalledExactlyOnceWith(snapshot);
    await vi.advanceTimersByTimeAsync(STREAM_STALL_MS + 1);
    window.dispatchEvent(new Event("focus"));
    expect(FakeWebSocket.instances).toHaveLength(1);
    expect(FakeEventSource.instances).toHaveLength(1);
    expect(fallback.closed).toBe(false);
    expect(errors).not.toHaveBeenCalled();
    source.close();
    expect(fallback.closed).toBe(true);
    fallback.emit("transcript_snapshot", snapshot);
    expect(delivery).toHaveBeenCalledTimes(1);
  });

  it("Should retry the upgrade after a local fallback error and resume the observed cursor", async () => {
    vi.useFakeTimers();
    const source = createStreamEventSource("/api/sessions/catalog-stream", {
      transport: "websocket",
      resumeWithLastEventId: true,
    });
    const errors = vi.fn();
    const changed = vi.fn();
    source.addEventListener("error", errors);
    source.addEventListener("changed", changed);
    await FakeWebSocket.opened.waitForCount(1);
    FakeWebSocket.instances[0].onerror?.(new Event("error"));
    await settled();
    const fallback = FakeEventSource.instances[0];
    fallback.onopen?.(new Event("open"));
    fallback.emit("changed", new MessageEvent("changed", { lastEventId: "41" }));
    expect(errors).not.toHaveBeenCalled();
    fallback.onerror?.(new Event("error"));
    expect(errors).toHaveBeenCalledOnce();
    expect(fallback.closed).toBe(true);
    await vi.advanceTimersByTimeAsync(499);
    expect(FakeWebSocket.instances).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(1);
    await FakeWebSocket.opened.waitForCount(2);
    const restored = FakeWebSocket.instances[1];
    expect(new URL(restored.url).searchParams.get("last_event_id")).toBe("41");
    restored.onopen?.(new Event("open"));
    restored.onmessage?.(
      new MessageEvent("message", { data: "id: 42\nevent: changed\ndata: {}\n\n" })
    );
    expect(changed).toHaveBeenCalledTimes(2);
    expect(FakeEventSource.instances).toHaveLength(1);
    source.close();
    expect(restored.closed).toBe(true);
  });

  it("Should mint fresh hosted tickets for each upgrade and fallback with the same cursor", async () => {
    setHostedBrowserMode(true);
    vi.useFakeTimers();
    let issued = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.resolve(ticketResponse(`tkt_${++issued}`)))
    );
    const path = "/c/cmp_A/api/workspaces/w1/worktrees/wt1/stream";
    const source = createStreamEventSource(path, {
      transport: "websocket",
      resumeWithLastEventId: true,
    });
    const changed = vi.fn<EventListener>();
    source.addEventListener("changed", changed);
    await FakeWebSocket.opened.waitForCount(1);
    expect(new URL(FakeWebSocket.instances[0].url).searchParams.get("remote_ticket")).toBe("tkt_1");
    FakeWebSocket.instances[0].onclose?.(new Event("close"));
    await settled();
    const fallback = FakeEventSource.instances[0];
    expect(fallback.url).toBe(`${path}?remote_ticket=tkt_2`);
    const event = new MessageEvent("changed", { lastEventId: "41" });
    fallback.emit("changed", event);
    expect(changed).toHaveBeenCalledExactlyOnceWith(event);
    fallback.onerror?.(new Event("error"));
    expect(fallback.closed).toBe(true);
    await vi.advanceTimersByTimeAsync(500);
    await FakeWebSocket.opened.waitForCount(2);
    const retry = FakeWebSocket.instances[1];
    const retryUrl = new URL(retry.url);
    expect(retryUrl.pathname + retryUrl.search).toBe(
      `${path}?last_event_id=41&remote_ticket=tkt_3`
    );
    expect(FakeEventSource.instances).toHaveLength(1);
    retry.onclose?.(new Event("close"));
    await FakeEventSource.opened.waitForCount(2);
    expect(FakeEventSource.instances[1].url).toBe(`${path}?after_sequence=41&remote_ticket=tkt_4`);
    expect(FakeWebSocket.instances).toHaveLength(2);
    source.close();
  });

  it("Should stop at an access refusal even before the first open", async () => {
    vi.useFakeTimers();
    const source = defaultEventSourceFactory("/c/cmp_A/api/sessions/s1/stream");
    await FakeWebSocket.opened.waitForCount(1);
    FakeWebSocket.instances[0].onclose?.(new CloseEvent("close", { code: 4401 }));
    await vi.advanceTimersByTimeAsync(8_000);
    expect(FakeEventSource.instances).toHaveLength(0);
    expect(FakeWebSocket.instances).toHaveLength(1);
    expect(FakeWebSocket.instances[0].closed).toBe(true);
    source.close();
  });

  describe("silent WebSocket", () => {
    async function openCatalogStream() {
      vi.useFakeTimers();
      const source = createStreamEventSource("/api/sessions/catalog-stream", {
        transport: "websocket",
      });
      const errors = vi.fn();
      source.onerror = errors;
      await FakeWebSocket.opened.waitForCount(1);
      const native = FakeWebSocket.instances[0];
      const receive = (data: string) => native.onmessage?.(new MessageEvent("message", { data }));
      receive(": session catalog stream ready\n\n");
      return { errors, native, receive, source };
    }

    it("Should replace a socket whose heartbeats stopped, and keep one that sends them", async () => {
      const { errors, native, receive, source } = await openCatalogStream();
      receive(": heartbeat\n\n");
      await vi.advanceTimersByTimeAsync(STREAM_STALL_MS - 1);
      receive(": heartbeat\n\n");
      await vi.advanceTimersByTimeAsync(STREAM_STALL_MS - 1);
      expect(FakeWebSocket.instances).toHaveLength(1);
      expect(errors).not.toHaveBeenCalled();

      await vi.advanceTimersByTimeAsync(1);
      expect(native.closed).toBe(true);
      expect(errors).toHaveBeenCalledOnce();
      await vi.advanceTimersByTimeAsync(500);
      expect(FakeWebSocket.instances).toHaveLength(2);
      source.close();
    });

    it("Should keep the quiet stream of a daemon that sends no heartbeats", async () => {
      const { errors, receive, source } = await openCatalogStream();
      receive("event: session_catalog_changed\ndata: {}\n\n");
      await vi.advanceTimersByTimeAsync(STREAM_STALL_MS * 4);
      window.dispatchEvent(new Event("online"));
      expect(FakeWebSocket.instances).toHaveLength(1);
      expect(errors).not.toHaveBeenCalled();
      source.close();
    });

    it("Should replace a socket that missed a heartbeat as soon as the computer wakes", async () => {
      const { errors, native, receive, source } = await openCatalogStream();
      receive(": heartbeat\n\n");
      window.dispatchEvent(new Event("focus"));
      expect(FakeWebSocket.instances).toHaveLength(1);

      // A sleep moves the clock and no timer runs.
      vi.setSystemTime(Date.now() + STREAM_WAKE_STALL_MS + 1);
      window.dispatchEvent(new Event("focus"));
      expect(native.closed).toBe(true);
      expect(errors).toHaveBeenCalledOnce();
      expect(FakeWebSocket.instances).toHaveLength(2);

      source.close();
      window.dispatchEvent(new Event("focus"));
      expect(FakeWebSocket.instances).toHaveLength(2);
    });

    it("Should end a pending reconnect wait when the network returns", async () => {
      const { native, source } = await openCatalogStream();
      native.onerror?.(new Event("error"));
      expect(FakeWebSocket.instances).toHaveLength(1);
      window.dispatchEvent(new Event("online"));
      expect(FakeWebSocket.instances).toHaveLength(2);
      await vi.advanceTimersByTimeAsync(8_000);
      expect(FakeWebSocket.instances).toHaveLength(2);
      source.close();
    });
  });

  it("Should open a remote stream with a minted ticket", async () => {
    setHostedBrowserMode(true);
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        expect(requestPath(input)).toBe("/remote/v1/stream-tickets");
        return Promise.resolve(ticketResponse("tkt_1"));
      })
    );
    const source = createStreamEventSource("/api/loop-runs/r1/events");
    await settled();

    expect(FakeEventSource.instances[0].url).toBe("/api/loop-runs/r1/events?remote_ticket=tkt_1");
    source.close();
  });

  it("Should authenticate the default session stream factory with a fresh ticket", async () => {
    setHostedBrowserMode(true);
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        expect(requestPath(input)).toBe("/remote/v1/stream-tickets");
        return Promise.resolve(ticketResponse("session-ticket"));
      })
    );

    const source = defaultEventSourceFactory("/api/sessions/session-1/stream");
    await FakeWebSocket.opened.waitForCount(1);

    expect(FakeEventSource.instances).toHaveLength(0);
    const url = new URL(FakeWebSocket.instances[0].url);
    expect(url.pathname + url.search).toBe(
      "/api/sessions/session-1/stream?remote_ticket=session-ticket"
    );
    source.close();
  });

  it("Should reconnect a remote stream with a fresh ticket instead of replaying a spent one", async () => {
    setHostedBrowserMode(true);
    vi.useFakeTimers();
    let issued = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn().mockImplementation((input: RequestInfo | URL) => {
        expect(requestPath(input)).toBe("/remote/v1/stream-tickets");
        issued += 1;
        return Promise.resolve(ticketResponse(`tkt_${issued}`));
      })
    );

    const source = createStreamEventSource("/api/loop-runs/r1/events");
    await FakeEventSource.opened.waitForCount(1);
    expect(FakeEventSource.instances).toHaveLength(1);
    const first = FakeEventSource.instances[0];

    const errors: Event[] = [];
    source.onerror = event => errors.push(event);
    first.onerror?.(new Event("error"));

    // The spent ticket must not be replayed: the socket is torn down.
    expect(errors).toHaveLength(1);
    expect(first.closed).toBe(true);

    await vi.advanceTimersByTimeAsync(600);
    await FakeEventSource.opened.waitForCount(2);
    expect(FakeEventSource.instances).toHaveLength(2);
    expect(FakeEventSource.instances[1].url).toBe("/api/loop-runs/r1/events?remote_ticket=tkt_2");

    source.close();
    vi.useRealTimers();
  });

  it("Should resume an opted-in durable stream from its last named event", async () => {
    setHostedBrowserMode(true);
    vi.useFakeTimers();
    let issued = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn().mockImplementation((input: RequestInfo | URL) => {
        expect(requestPath(input)).toBe("/remote/v1/stream-tickets");
        issued += 1;
        return Promise.resolve(ticketResponse(`tkt_${issued}`));
      })
    );

    const source = createStreamEventSource("/api/worktrees/wt_1/stream", {
      resumeWithLastEventId: true,
    });
    const listener: EventListener = vi.fn();
    source.addEventListener("worktree.exit_action_step", listener);
    await FakeEventSource.opened.waitForCount(1);
    expect(FakeEventSource.instances).toHaveLength(1);
    const frame = new MessageEvent("worktree.exit_action_step", { data: "{}" });
    Object.defineProperty(frame, "lastEventId", { value: "41" });
    FakeEventSource.instances[0].emit("worktree.exit_action_step", frame);
    FakeEventSource.instances[0].onerror?.(new Event("error"));

    await vi.advanceTimersByTimeAsync(600);
    await FakeEventSource.opened.waitForCount(2);
    expect(FakeEventSource.instances).toHaveLength(2);
    expect(FakeEventSource.instances[1].url).toBe(
      "/api/worktrees/wt_1/stream?after_sequence=41&remote_ticket=tkt_2"
    );

    source.close();
    vi.useRealTimers();
  });

  it("Should preserve reconnect backoff across short-lived open connections", async () => {
    setHostedBrowserMode(true);
    vi.useFakeTimers();
    let issued = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn().mockImplementation((input: RequestInfo | URL) => {
        expect(requestPath(input)).toBe("/remote/v1/stream-tickets");
        issued += 1;
        return Promise.resolve(ticketResponse(`tkt_${issued}`));
      })
    );

    const source = createStreamEventSource("/api/loop-runs/r1/events");
    await FakeEventSource.opened.waitForCount(1);
    expect(FakeEventSource.instances).toHaveLength(1);
    FakeEventSource.instances[0].onopen?.(new Event("open"));
    FakeEventSource.instances[0].onerror?.(new Event("error"));

    await vi.advanceTimersByTimeAsync(500);
    await FakeEventSource.opened.waitForCount(2);
    expect(FakeEventSource.instances).toHaveLength(2);
    FakeEventSource.instances[1].onopen?.(new Event("open"));
    FakeEventSource.instances[1].onerror?.(new Event("error"));

    await vi.advanceTimersByTimeAsync(500);
    expect(FakeEventSource.instances).toHaveLength(2);
    await vi.advanceTimersByTimeAsync(500);
    await FakeEventSource.opened.waitForCount(3);
    expect(FakeEventSource.instances).toHaveLength(3);

    source.close();
  });

  it("Should reset reconnect backoff after a stable open connection", async () => {
    setHostedBrowserMode(true);
    vi.useFakeTimers();
    let issued = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn().mockImplementation((input: RequestInfo | URL) => {
        expect(requestPath(input)).toBe("/remote/v1/stream-tickets");
        issued += 1;
        return Promise.resolve(ticketResponse(`tkt_${issued}`));
      })
    );

    const source = createStreamEventSource("/api/loop-runs/r1/events");
    await FakeEventSource.opened.waitForCount(1);
    expect(FakeEventSource.instances).toHaveLength(1);
    FakeEventSource.instances[0].onopen?.(new Event("open"));
    FakeEventSource.instances[0].onerror?.(new Event("error"));

    await vi.advanceTimersByTimeAsync(500);
    await FakeEventSource.opened.waitForCount(2);
    expect(FakeEventSource.instances).toHaveLength(2);
    FakeEventSource.instances[1].onopen?.(new Event("open"));
    await vi.advanceTimersByTimeAsync(8_000);
    FakeEventSource.instances[1].onerror?.(new Event("error"));

    await vi.advanceTimersByTimeAsync(499);
    expect(FakeEventSource.instances).toHaveLength(2);
    await vi.advanceTimersByTimeAsync(1);
    await FakeEventSource.opened.waitForCount(3);
    expect(FakeEventSource.instances).toHaveLength(3);

    source.close();
  });

  it("Should re-attach registered listeners to each reconnected socket", async () => {
    setHostedBrowserMode(true);
    vi.useFakeTimers();
    let issued = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn().mockImplementation((input: RequestInfo | URL) => {
        expect(requestPath(input)).toBe("/remote/v1/stream-tickets");
        issued += 1;
        return Promise.resolve(ticketResponse(`tkt_${issued}`));
      })
    );

    const source = createStreamEventSource("/api/loop-runs/r1/events");
    const received: string[] = [];
    source.addEventListener("task_event", event => {
      received.push((event as MessageEvent<string>).data);
    });
    await FakeEventSource.opened.waitForCount(1);
    expect(FakeEventSource.instances).toHaveLength(1);

    FakeEventSource.instances[0].emit("task_event", new MessageEvent("task_event", { data: "a" }));
    FakeEventSource.instances[0].onerror?.(new Event("error"));
    await vi.advanceTimersByTimeAsync(600);
    await FakeEventSource.opened.waitForCount(2);
    expect(FakeEventSource.instances).toHaveLength(2);

    FakeEventSource.instances[1].emit("task_event", new MessageEvent("task_event", { data: "b" }));
    expect(received).toEqual(["a", "b"]);

    source.close();
    vi.useRealTimers();
  });

  it("Should stop reconnecting once the consumer closes the stream", async () => {
    setHostedBrowserMode(true);
    vi.useFakeTimers();
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        expect(requestPath(input)).toBe("/remote/v1/stream-tickets");
        return Promise.resolve(ticketResponse("tkt_1"));
      })
    );

    const source = createStreamEventSource("/api/loop-runs/r1/events");
    await FakeEventSource.opened.waitForCount(1);
    expect(FakeEventSource.instances).toHaveLength(1);
    FakeEventSource.instances[0].onerror?.(new Event("error"));
    source.close();

    await vi.advanceTimersByTimeAsync(5_000);
    expect(FakeEventSource.instances).toHaveLength(1);
    vi.useRealTimers();
  });

  it("Should surface a failed mint as a stream error and retry on the backoff curve", async () => {
    setHostedBrowserMode(true);
    vi.useFakeTimers();
    const fetchMock = vi
      .fn()

      .mockResolvedValueOnce(
        new Response(JSON.stringify({ error: "boom" }), {
          status: 503,
          headers: { "Content-Type": "application/json" },
        })
      )
      .mockResolvedValue(ticketResponse("tkt_recovered"));
    vi.stubGlobal("fetch", fetchMock);

    const source = createStreamEventSource("/api/loop-runs/r1/events");
    const errors: Event[] = [];
    const failed = createDeferred<void>();
    source.onerror = event => {
      errors.push(event);
      failed.resolve();
    };

    await failed.promise;
    expect(errors).toHaveLength(1);
    expect(FakeEventSource.instances).toHaveLength(0);

    await vi.advanceTimersByTimeAsync(600);
    await FakeEventSource.opened.waitForCount(1);
    expect(FakeEventSource.instances).toHaveLength(1);
    expect(FakeEventSource.instances[0].url).toBe(
      "/api/loop-runs/r1/events?remote_ticket=tkt_recovered"
    );

    source.close();
    vi.useRealTimers();
  });

  it("Should forward open and message events to the consumer", async () => {
    setHostedBrowserMode(true);
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        expect(requestPath(input)).toBe("/remote/v1/stream-tickets");
        return Promise.resolve(ticketResponse("tkt_1"));
      })
    );
    const source = createStreamEventSource("/api/loop-runs/r1/events");
    await settled();

    const opened: Event[] = [];
    const messages: string[] = [];
    source.onopen = event => opened.push(event);
    source.onmessage = event => messages.push(event.data as string);

    FakeEventSource.instances[0].onopen?.(new Event("open"));
    FakeEventSource.instances[0].onmessage?.(new MessageEvent("message", { data: "frame" }));

    expect(opened).toHaveLength(1);
    expect(messages).toEqual(["frame"]);
    source.close();
  });
});
