import { setImmediate as nextTurn } from "node:timers/promises";
import { afterEach, describe, expect, it, vi } from "vitest";

import { createDeferred, createEventRecorder } from "@/test/event-recorder";

import { TerminalProtocolClient } from "../terminal-protocol-client";
import { TERMINAL_CLIENT_OP, TERMINAL_MAX_INPUT_BYTES, TERMINAL_SERVER_OP } from "../terminal-wire";
import {
  attachedFrame,
  createFakeSink,
  createFakeSocketFactory,
  rawServerControlFrame,
  serverControlFrame,
  serverOutputFrame,
  stubTerminalFetch,
  type FakeTerminalSocket,
  type TerminalScreenFixture,
} from "./terminal-stream-harness";

/**
 * Canonical suite for the terminal protocol client (UT-076 through UT-079).
 *
 * Invariant: a fresh attach pass per attempt, `ATTACHED` then `OUTPUT` rendered
 * in order, input held closed across a `GAP` until the replayed snapshot has
 * been parsed, and browser attachments never backpressure the producer.
 */

const ACK_GRAIN_BYTES = 16 * 1024;

let restoreFetch: (() => void) | null = null;
const activeClients = new Set<TerminalProtocolClient>();

afterEach(() => {
  for (const client of activeClients) client.stop();
  activeClients.clear();
  restoreFetch?.();
  restoreFetch = null;
  vi.useRealTimers();
});

function buildClient(
  options: {
    mode?: "read" | "write";
    autoParse?: boolean;
    screen?: () => TerminalScreenFixture;
    deferScreen?: boolean;
    deferTicket?: boolean;
    ticketResponse?: () => { body: unknown; status: number };
    attachDeadline?: (run: () => void, delayMs: number) => () => void;
  } = {}
) {
  const stub = stubTerminalFetch({
    screen: options.screen,
    deferScreen: options.deferScreen,
    deferTicket: options.deferTicket,
    ...(options.ticketResponse ? { ticketResponse: options.ticketResponse } : {}),
  });
  restoreFetch = stub.restore;
  const sockets = createFakeSocketFactory();
  const sink = createFakeSink({ autoParse: options.autoParse });
  const statuses: string[] = [];
  const closed = createDeferred<void>();
  const inputEnabledEvents = createEventRecorder<boolean>();
  const inputEnabled = inputEnabledEvents.events;
  const presence: number[] = [];
  const redactedInputs: unknown[] = [];
  const gapsCleared: number[] = [];
  const exits: unknown[] = [];
  const streamErrorsEvents = createEventRecorder<unknown>();
  const streamErrors = streamErrorsEvents.events;
  const clientErrors: Error[] = [];
  const client = new TerminalProtocolClient({
    workspaceId: "ws-atlas",
    terminalId: "term-4f21c9a03b7e",
    scope: { profile: "work" },
    mode: options.mode ?? "write",
    sink,
    socketFactory: sockets.factory,
    random: () => 0,
    schedule: run => {
      const timer = setTimeout(run, 0);
      return () => clearTimeout(timer);
    },
    ...(options.attachDeadline ? { attachDeadline: options.attachDeadline } : {}),
    handlers: {
      onStatus: status => {
        statuses.push(status);
        if (status === "closed") closed.resolve();
      },
      onInputEnabledChange: enabled => inputEnabledEvents.record(enabled),
      onPresence: frame => presence.push(frame.viewers),
      onRedactedInput: frame => redactedInputs.push(frame),
      onGapCleared: () => gapsCleared.push(1),
      onExit: frame => exits.push(frame),
      onStreamError: error => streamErrorsEvents.record(error),
      onClientError: error => clientErrors.push(error),
    },
  });
  activeClients.add(client);
  return {
    client,
    sockets,
    sink,
    statuses,
    closed: closed.promise,
    inputEnabled,
    inputEnabledEvents,
    presence,
    redactedInputs,
    gapsCleared,
    exits,
    streamErrors,
    streamErrorsEvents,
    clientErrors,
    calls: stub.calls,
    fetchStub: stub,
  };
}

const GAP_FRAME = serverControlFrame(TERMINAL_SERVER_OP.gap, {
  from_seq: "100",
  to_seq: "49252",
  dropped_bytes: 49_152,
});

/** Attach deadlines the test fires by hand, instead of waiting ten seconds. */
function manualAttachDeadlines() {
  const armed: Array<{ run: () => void; delayMs: number; cancelled: boolean }> = [];
  return {
    armed,
    schedule: (run: () => void, delayMs: number) => {
      const entry = { run, delayMs, cancelled: false };
      armed.push(entry);
      return () => {
        entry.cancelled = true;
      };
    },
    /** Lets the current attempt's deadline pass. */
    expire: () => {
      const entry = armed.at(-1);
      if (!entry || entry.cancelled) throw new Error("no live attach deadline");
      entry.run();
    },
  };
}

function sentOpcodes(socket: FakeTerminalSocket): number[] {
  return socket.sent.map(frame => frame[0]);
}

function ackCredits(socket: FakeTerminalSocket): number[] {
  return socket.sent
    .filter(frame => frame[0] === TERMINAL_CLIENT_OP.ack)
    .map(frame =>
      new DataView(frame.buffer, frame.byteOffset, frame.byteLength).getUint32(1, false)
    );
}

describe("TerminalProtocolClient", () => {
  it("Should mint a pass, attach, and render output", async () => {
    const { client, sockets, sink, calls } = buildClient({});
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);

    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    socket.deliver(serverOutputFrame("0", "bun run dev\r\n"));
    await sink.waitForParse(1);
    expect(sink.parsed).toContain("bun run dev\r\n");

    expect(calls.filter(url => url.includes("/attach-ticket"))).toHaveLength(1);
    expect(socket.path).toContain("ticket=tkt-1");
    expect(socket.path).toContain("mode=write");
    expect(socket.path).toContain("flow=drop");
    // The daemon's size lands from the first frame; nothing else set it.
    expect(sink.dimensions).toEqual([{ cols: 96, rows: 28 }]);
    client.stop();
  });

  it("Should paint the first echo immediately, combine adjacent bytes and drain them before exit", async () => {
    const { client, sockets, sink, exits } = buildClient({ autoParse: false });
    client.start();
    await sockets.waitForSocket(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    socket.deliver(serverOutputFrame("0", "x"));
    await sink.waitForWrite(1);
    socket.deliver(serverOutputFrame("1", "hello"));
    socket.deliver(serverOutputFrame("6", " world"));
    socket.deliver(
      serverControlFrame(TERMINAL_SERVER_OP.exit, {
        cause: "exited",
        exit_code: 0,
        signal: null,
        seq: "12",
      })
    );
    socket.drop();
    expect(exits).toHaveLength(0);
    sink.completeWrite(0);
    await sink.waitForWrite(2);
    expect(sink.parsed).toEqual(["x"]);
    sink.completeWrite(1);
    await nextTurn();
    expect(sink.parsed).toEqual(["x", "hello world"]);
    expect(exits).toHaveLength(1);
    expect(ackCredits(socket)).toEqual([]);
  });

  it("Should flush a partial batch at its deadline and resume only after its parse", async () => {
    const { client, sockets, sink } = buildClient({ autoParse: false });
    client.start();
    await sockets.waitForSocket(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    vi.useFakeTimers();
    socket.deliver(serverOutputFrame("0", "a".repeat(128)));
    socket.deliver(serverOutputFrame("128", "b".repeat(64)));
    await vi.advanceTimersByTimeAsync(7);
    expect(sink.writeCount()).toBe(0);
    await vi.advanceTimersByTimeAsync(1);
    expect(sink.writeCount()).toBe(1);
    vi.useRealTimers();
    socket.drop();
    expect(sockets.sockets).toHaveLength(1);
    sink.completeWrite(0);
    await sockets.waitForSocket(2);
    expect(sockets.last().path).toContain("after_seq=192");
    expect(sink.parsed).toEqual(["a".repeat(128) + "b".repeat(64)]);
  });

  it("Should keep hidden output bounded, defer painting and recover the full screen on reveal", async () => {
    const { client, sockets, sink, fetchStub, inputEnabledEvents } = buildClient({
      deferScreen: true,
    });
    client.start();
    await sockets.waitForSocket(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    client.setVisible(false);
    for (let seq = 0; seq <= 1024; seq++) socket.deliver(serverOutputFrame(String(seq), "x"));
    await fetchStub.waitForScreenRead(1);
    fetchStub.resolveScreen({ content: "complete", seq: "1025" });
    socket.deliver(serverOutputFrame("1025", " tail"));
    await nextTurn();
    expect(sink.parsed).toEqual([]);
    client.setVisible(true);
    await inputEnabledEvents.waitForCount(3);
    expect(sink.parsed).toEqual(["complete", " tail"]);
    expect(ackCredits(socket)).toEqual([]);
  });

  it("Should discard a suspended write and its queue without releasing the visibility hold", async () => {
    const { client, sockets, sink } = buildClient({});
    client.start();
    await sockets.waitForSocket(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    await nextTurn();
    client.setVisible(false);
    socket.deliver(serverOutputFrame("0", "old"));
    socket.deliver(
      serverControlFrame(TERMINAL_SERVER_OP.redactedInput, { seq: "3", characters: 2 })
    );
    socket.deliver(serverOutputFrame("4", "tail"));
    await nextTurn();
    await client.discardPendingOutput();
    socket.deliver(serverOutputFrame("8", "later"));
    socket.deliver(
      serverControlFrame(TERMINAL_SERVER_OP.redactedInput, { seq: "13", characters: 1 })
    );
    await nextTurn();
    expect(sink.parsed).toEqual([]);
    client.setVisible(true);
    await sink.waitForParse(2);
    expect(sink.parsed).toEqual(["later", expect.stringContaining("1")]);
  });

  it("Should wait for an active parse before replacing the live screen", async () => {
    const { client, sockets, sink } = buildClient({ autoParse: false });
    client.start();
    await sockets.waitForSocket(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    await nextTurn();
    socket.deliver(serverOutputFrame("0", "parsing"));
    await sink.waitForWrite(1);
    socket.deliver(serverOutputFrame("7", "obsolete"));
    const replaced = vi.fn();
    const replacement = client.discardPendingOutput().then(replaced);
    await nextTurn();
    expect(replaced).not.toHaveBeenCalled();
    sink.completeWrite(0);
    await replacement;
    expect(sink.parsed).toEqual(["parsing"]);
    expect(sink.writeCount()).toBe(1);
    expect(replaced).toHaveBeenCalledOnce();
  });

  it("Should never combine a redacted marker with output on either side", async () => {
    const { client, sockets, sink, redactedInputs } = buildClient();
    client.start();
    await sockets.waitForSocket(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    client.setVisible(false);
    socket.deliver(serverOutputFrame("0", "a"));
    socket.deliver(serverOutputFrame("1", "b"));
    socket.deliver(
      serverControlFrame(TERMINAL_SERVER_OP.redactedInput, { seq: "2", characters: 3 })
    );
    socket.deliver(serverOutputFrame("3", "c"));
    client.setVisible(true);
    await sink.waitForParse(3);
    expect(redactedInputs).toEqual([{ seq: 2n, characters: 3 }]);
    expect(sink.parsed).toEqual(["ab", expect.stringContaining("3"), "c"]);
  });

  it("Should mint a fresh pass for every reconnect attempt", async () => {
    const { client, sockets, calls } = buildClient({});
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    sockets.last().open();
    sockets.last().deliver(attachedFrame());

    sockets.last().drop();
    await sockets.waitForSocket(2);
    expect(sockets.sockets).toHaveLength(2);

    const ticketCalls = calls.filter(url => url.includes("/attach-ticket"));
    expect(ticketCalls).toHaveLength(2);
    // A reused pass is `ticket_invalid`, so the second upgrade must carry a
    // different one.
    expect(sockets.sockets[0].path).toContain("ticket=tkt-1");
    expect(sockets.sockets[1].path).toContain("ticket=tkt-2");
    client.stop();
  });

  it("Should retry an attempt that never reaches ATTACHED instead of waiting forever", async () => {
    // #1607: a socket stuck in CONNECTING fires neither open nor close.
    const deadlines = manualAttachDeadlines();
    const { client, sockets, statuses, calls, streamErrors } = buildClient({
      attachDeadline: deadlines.schedule,
    });
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    expect(deadlines.armed[0].delayMs).toBeGreaterThan(0);

    deadlines.expire();

    expect(sockets.sockets[0].closed).toBe(true);
    expect(statuses.at(-1)).toBe("reconnecting");
    await sockets.waitForSocket(2);
    expect(sockets.sockets).toHaveLength(2);
    // The stalled pass is never reused: the retry mints its own.
    expect(calls.filter(url => url.includes("/attach-ticket"))).toHaveLength(2);
    expect(sockets.sockets[1].path).toContain("ticket=tkt-2");

    sockets.last().open();
    sockets.last().deliver(attachedFrame());
    expect(statuses.at(-1)).toBe("connected");
    // Attached in time: this attempt's deadline can no longer fire.
    expect(deadlines.armed.at(-1)?.cancelled).toBe(true);
    expect(streamErrors).toEqual([]);
    client.stop();
  });

  it("Should cancel a mint that outlives its deadline and ignore its late pass", async () => {
    const deadlines = manualAttachDeadlines();
    const { client, sockets, statuses, fetchStub } = buildClient({
      attachDeadline: deadlines.schedule,
      deferTicket: true,
    });
    client.start();
    await fetchStub.waitForTicket(1);
    expect(fetchStub.heldTickets()).toHaveLength(1);

    deadlines.expire();

    expect(fetchStub.heldTickets()[0].aborted).toBe(true);
    expect(statuses.at(-1)).toBe("reconnecting");
    await fetchStub.waitForTicket(2);
    expect(fetchStub.heldTickets()).toHaveLength(2);
    expect(fetchStub.heldTickets()[1].aborted).toBe(false);

    // The abandoned mint answers anyway: its socket is closed, never adopted.
    fetchStub.resolveTicket(0, "tkt-late");
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    expect(sockets.sockets[0].path).toContain("ticket=tkt-late");
    expect(sockets.sockets[0].closed).toBe(true);

    fetchStub.resolveTicket(1, "tkt-retry");
    await sockets.waitForSocket(2);
    expect(sockets.sockets).toHaveLength(2);
    const retry = sockets.last();
    expect(retry.path).toContain("ticket=tkt-retry");
    retry.open();
    retry.deliver(attachedFrame());
    expect(retry.closed).toBe(false);
    expect(statuses.at(-1)).toBe("connected");
    client.stop();
  });

  it("Should state a retryable failure after repeated stalled attempts", async () => {
    const deadlines = manualAttachDeadlines();
    const { client, sockets, statuses, streamErrors } = buildClient({
      attachDeadline: deadlines.schedule,
    });
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    // Never opens.
    deadlines.expire();
    await sockets.waitForSocket(2);
    expect(sockets.sockets).toHaveLength(2);
    // Opens, then stays silent: no ATTACHED either.
    sockets.last().open();
    deadlines.expire();
    await sockets.waitForSocket(3);
    expect(sockets.sockets).toHaveLength(3);
    expect(streamErrors).toEqual([]);
    vi.useFakeTimers();
    deadlines.expire();

    expect(sockets.sockets.every(socket => socket.closed)).toBe(true);
    expect(streamErrors).toEqual([
      {
        error: {
          code: "attach_timeout",
          message: "The terminal did not connect after 3 attempts.",
        },
      },
    ]);
    expect(statuses.at(-1)).toBe("closed");
    // Give any wrongly scheduled reconnect its chance to fire.
    await vi.advanceTimersByTimeAsync(5);
    expect(sockets.sockets).toHaveLength(3);
    client.stop();
  });

  it("Should resume from the last sequence it rendered", async () => {
    const { client, sockets, sink } = buildClient({});
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    sockets.last().open();
    sockets.last().deliver(attachedFrame({ seq: "1024" }));
    // The replay ends where the attach said it would, however long its payload
    // is — a truncated one carries a synthetic prefix that belongs to no
    // absolute position.
    sockets.last().deliver(serverOutputFrame("0", "replayed screen"));
    // Then the live tail measures itself.
    sockets.last().deliver(serverOutputFrame("1024", "abcdef"));
    // Both are drawn before the socket dies: the cursor may only claim bytes
    // the emulator actually parsed.
    await sink.waitForParse(2);
    expect(sink.parsed).toHaveLength(2);

    sockets.last().drop();
    await sockets.waitForSocket(2);
    expect(sockets.sockets).toHaveLength(2);

    expect(sockets.sockets[1].path).toContain("after_seq=1030");
    client.stop();
  });

  it("Should preserve a u64 resume cursor above JavaScript safe integers", async () => {
    const { client, sockets, sink } = buildClient({});
    const sequence = 9_007_199_254_740_993n;
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame({ seq: (sequence + 1n).toString() }));
    socket.deliver(serverOutputFrame(sequence.toString(), "x"));
    await sink.waitForParse(1);
    expect(sink.parsed).toEqual(["x"]);

    socket.drop();
    await sockets.waitForSocket(2);
    expect(sockets.sockets).toHaveLength(2);
    expect(sockets.sockets[1].path).toContain(`after_seq=${sequence + 1n}`);
    client.stop();
  });

  it("Should reset a retained screen before drawing a from-zero replay", async () => {
    // The emulator buffer outlives connections by design, and a brand-new
    // client always asks for the whole history. Without a reset ahead of that
    // replay, the same screen paints twice — once from the retained buffer,
    // once from the replay (the take-control / reconnect double-paint).
    const { client, sockets, sink } = buildClient({});
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    sockets.last().open();
    sockets.last().deliver(attachedFrame({ seq: "512" }));
    sockets.last().deliver(serverOutputFrame("0", "replayed screen"));
    await sink.waitForParse(1);
    expect(sink.parsed).toEqual(["replayed screen"]);

    expect(sink.resets).toBe(1);
    client.stop();
  });

  it("Should paint the retained history when the daemon cut the start of a first attach", async () => {
    const { client, sockets, sink, calls, inputEnabledEvents } = buildClient({});
    client.start();
    await sockets.waitForSocket(1);
    const socket = sockets.last();
    socket.open();
    const history = "\x1b[32moldest kept line\x1b[0m\r\n";
    const modes = "\x1b[?1h\x1b[?1049l\x1b[?2004h";
    const end = 3000 + history.length + 2;
    socket.deliver(attachedFrame({ seq: String(end), truncated: true, preamble: `\x1bc${modes}` }));
    socket.deliver(serverOutputFrame("3000", history));
    socket.deliver(serverOutputFrame(String(end - 2), "$ "));

    // The keyboard opens behind the history, never behind a snapshot of one screen.
    await inputEnabledEvents.waitForCount(1);
    expect(sink.resets).toBe(1);
    expect(sink.parsed.join("")).toBe(`${modes}${history}$ `);
    expect(calls.some(url => url.includes("view=screen"))).toBe(false);
    client.stop();
  });

  it("Should keep a full history when live output arrives before it is parsed", async () => {
    const { client, sockets, sink, calls } = buildClient({ autoParse: false });
    client.start();
    await sockets.waitForSocket(1);
    const socket = sockets.last();
    socket.open();
    const chunk = "x".repeat(32 * 1024);
    const frames = 32;
    socket.deliver(attachedFrame({ seq: String(frames * chunk.length) }));
    for (let index = 0; index < frames; index += 1) {
      socket.deliver(serverOutputFrame(String(index * chunk.length), chunk));
    }
    socket.deliver(serverOutputFrame(String(frames * chunk.length), "live tail"));

    for (let index = 0; index <= frames; index += 1) {
      await sink.waitForWrite(index + 1);
      sink.completeWrite(index);
    }
    expect(sink.parsed).toHaveLength(frames + 1);
    expect(sink.parsed.at(-1)).toBe("live tail");
    expect(calls.some(url => url.includes("view=screen"))).toBe(false);
    client.stop();
  });

  it("Should rebuild a resumed screen from a snapshot when the daemon cut the output", async () => {
    const { client, sockets, sink } = buildClient({
      screen: () => ({
        content: "rebuilt screen",
        seq: "9000",
        truncated: false,
        busy: false,
        untrusted: true,
      }),
    });
    client.start();
    await sockets.waitForSocket(1);
    sockets.last().open();
    sockets.last().deliver(attachedFrame());
    sockets.last().deliver(serverOutputFrame("0", "before"));
    await sink.waitForParse(1);
    sockets.last().drop();
    await sockets.waitForSocket(2);
    sockets.last().open();
    sockets.last().deliver(attachedFrame({ seq: "9000", truncated: true, preamble: "\x1bc" }));
    sockets.last().deliver(serverOutputFrame("8994", "suffix"));

    await sink.waitForParse(2);
    expect(sockets.last().path).toContain("after_seq=6");
    expect(sink.parsed).toEqual(["before", "rebuilt screen"]);
    client.stop();
  });

  it("Should leave the screen alone when a from-zero attach has nothing to replay", async () => {
    const { client, sockets, sink } = buildClient({});
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    sockets.last().open();
    // Nothing has ever run: the attach lands exactly on the resume point.
    sockets.last().deliver(attachedFrame({ seq: "0" }));
    expect(sink.dimensions).toHaveLength(1);

    expect(sink.resets).toBe(0);
    client.stop();
  });

  it("Should hold input closed across a gap until the replayed snapshot is parsed", async () => {
    const { client, sockets, sink, inputEnabled, inputEnabledEvents, statuses, gapsCleared } =
      buildClient({
        autoParse: false,
      });
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    await inputEnabledEvents.waitForCount(1);
    expect(inputEnabled).toEqual([true]);

    socket.deliver(GAP_FRAME);
    await inputEnabledEvents.waitForCount(2);
    expect(inputEnabled).toEqual([true, false]);
    await sink.waitForWrite(1);
    expect(sink.resets).toBe(1);
    expect(sink.writeCount()).toBe(1);
    expect(gapsCleared).toEqual([]);

    client.sendInput("whoami\r");
    expect(sentOpcodes(socket)).not.toContain(TERMINAL_CLIENT_OP.input);
    expect(statuses).toContain("resyncing");

    sink.completeWrite(0);

    await inputEnabledEvents.waitForCount(3);
    expect(inputEnabled).toEqual([true, false, true]);
    expect(gapsCleared).toEqual([1]);
    client.sendInput("whoami\r");
    expect(sentOpcodes(socket)).toContain(TERMINAL_CLIENT_OP.input);
    client.stop();
  });

  it("Should keep a reported gap visible when the snapshot is still busy", async () => {
    const { client, sockets, gapsCleared } = buildClient({
      screen: () => ({ content: "", seq: "4096", truncated: false, busy: true, untrusted: true }),
    });
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    socket.deliver(GAP_FRAME);

    await sockets.waitForSocket(2);
    expect(sockets.sockets).toHaveLength(2);
    expect(gapsCleared).toEqual([]);
    client.stop();
  });

  it("Should hold the live tail that arrives before the snapshot resolves", async () => {
    const { client, sockets, sink, inputEnabled, inputEnabledEvents, fetchStub } = buildClient({
      deferScreen: true,
    });
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    await inputEnabledEvents.waitForCount(1);
    expect(inputEnabled).toEqual([true]);

    socket.deliver(GAP_FRAME);
    await fetchStub.waitForScreenRead(1);
    expect(fetchStub.pendingScreenReads()).toBe(1);
    expect(inputEnabled).toEqual([true, false]);

    // The daemon keeps sending while the snapshot is in flight. One frame is
    // already covered by the snapshot, one continues past it.
    socket.deliver(serverOutputFrame("4086", "0123456789"));
    socket.deliver(serverOutputFrame("4096", "live tail\r\n"));

    // Nothing reached the screen yet: writing through here would put bytes on a
    // screen that is about to be reset.
    expect(sink.parsed).toEqual([]);
    expect(sink.resets).toBe(0);

    fetchStub.resolveScreen({ content: "current screen", seq: "4096" });

    await inputEnabledEvents.waitForCount(3);
    expect(inputEnabled).toEqual([true, false, true]);
    expect(sink.resets).toBe(1);
    // Reset, then the snapshot, then only the uncovered continuation — the
    // covered frame is dropped rather than replayed on top of it.
    expect(sink.parsed).toEqual(["current screen", "live tail\r\n"]);
    client.stop();
  });

  it("Should keep input closed until the whole reconciled parse lands", async () => {
    const { client, sockets, sink, inputEnabled, inputEnabledEvents } = buildClient({
      autoParse: false,
    });
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    await inputEnabledEvents.waitForCount(1);
    expect(inputEnabled).toEqual([true]);

    socket.deliver(GAP_FRAME);
    await sink.waitForWrite(1);
    expect(sink.writeCount()).toBe(1);
    expect(inputEnabled).toEqual([true, false]);

    // A frame arrives while the snapshot itself is still being parsed.
    socket.deliver(serverOutputFrame("4096", "tail after parse\r\n"));
    expect(sink.parsed).toEqual([]);

    sink.completeWrite(0);
    await sink.waitForWrite(2);
    expect(sink.writeCount()).toBe(2);
    // The snapshot is on screen, but the tail is not: input stays closed.
    expect(sink.parsed).toEqual(["current screen"]);
    expect(inputEnabled).toEqual([true, false]);

    sink.completeWrite(1);

    await inputEnabledEvents.waitForCount(3);
    expect(inputEnabled).toEqual([true, false, true]);
    expect(sink.parsed).toEqual(["current screen", "tail after parse\r\n"]);
    client.stop();
  });

  it("Should reconcile again when more is dropped mid-catch-up", async () => {
    const { client, sockets, sink, inputEnabled, inputEnabledEvents, fetchStub } = buildClient({
      deferScreen: true,
    });
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    await inputEnabledEvents.waitForCount(1);
    expect(inputEnabled).toEqual([true]);

    socket.deliver(GAP_FRAME);
    await fetchStub.waitForScreenRead(1);
    expect(fetchStub.pendingScreenReads()).toBe(1);
    socket.deliver(GAP_FRAME);
    fetchStub.resolveScreen({ content: "stale screen", seq: "4096" });

    // The snapshot in flight was already stale, so a second pass runs before
    // input reopens.
    await fetchStub.waitForScreenRead(2);
    expect(fetchStub.pendingScreenReads()).toBe(1);
    expect(inputEnabled).toEqual([true, false]);

    fetchStub.resolveScreen({ content: "fresh screen", seq: "8192" });

    await inputEnabledEvents.waitForCount(3);
    expect(inputEnabled).toEqual([true, false, true]);
    expect(sink.parsed).toEqual(["stale screen", "fresh screen"]);
    expect(sink.resets).toBe(2);
    client.stop();
  });

  it("Should keep an inactive writable renderer on drop flow and recover its ordered output", async () => {
    const { client, sockets, sink } = buildClient({ autoParse: false });
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());

    const half = "x".repeat(ACK_GRAIN_BYTES / 2);
    socket.deliver(serverOutputFrame("0", half));
    socket.deliver(serverOutputFrame((ACK_GRAIN_BYTES / 2).toString(), half));
    // One write at a time: the emulator is a single screen, and two writes in
    // flight could land in either order.
    await sink.waitForWrite(1);
    expect(sink.writeCount()).toBe(1);

    // Both halves have arrived, but nothing has been parsed yet.
    expect(ackCredits(socket)).toEqual([]);

    sink.completeWrite(0);
    // Completing the first write lets the second start.
    await sink.waitForWrite(2);
    expect(sink.writeCount()).toBe(2);
    expect(ackCredits(socket)).toEqual([]);

    sink.completeWrite(1);
    await sink.waitForParse(2);
    expect(sink.parsed).toEqual([half, half]);
    // The output consumer returns any credit after the sink promise settles.
    await nextTurn();
    expect(socket.path).toContain("mode=write");
    expect(socket.path).toContain("flow=drop");
    expect(ackCredits(socket)).toEqual([]);
    client.stop();
  });

  it.each([
    { replaying: false, chunkBytes: 32 * 1024, count: 100, staleSeq: 1024 * 1024 },
    { replaying: true, chunkBytes: 32 * 1024, count: 100, staleSeq: 1024 * 1024 },
    { replaying: false, chunkBytes: 1, count: 3100, staleSeq: 1024 },
    { replaying: true, chunkBytes: 1, count: 3100, staleSeq: 1024 },
  ])(
    "Should recover overflowing buffers with $chunkBytes-byte frames during replay=$replaying",
    async ({ replaying, chunkBytes, count, staleSeq }) => {
      const { client, sockets, sink, inputEnabled, inputEnabledEvents, fetchStub } = buildClient({
        autoParse: false,
        deferScreen: true,
      });
      client.start();
      await sockets.waitForSocket(1);
      expect(sockets.sockets).toHaveLength(1);
      const socket = sockets.last();
      socket.open();
      socket.deliver(attachedFrame({ seq: replaying ? "8" : "0" }));
      socket.deliver(serverOutputFrame("0", "inflight"));
      await sink.waitForWrite(1);
      expect(sink.writeCount()).toBe(1);

      const chunk = "x".repeat(chunkBytes);
      let seq = 8;
      for (let index = 0; index < count; index += 1) {
        socket.deliver(serverOutputFrame(String(seq), chunk));
        seq += chunk.length;
      }
      await fetchStub.waitForScreenRead(1);
      expect(fetchStub.pendingScreenReads()).toBe(1);
      expect(inputEnabled).toEqual(replaying ? [] : [true, false]);
      fetchStub.resolveScreen({ content: "stale snapshot", seq: String(staleSeq) });
      sink.completeWrite(0);
      await sink.waitForWrite(2);
      expect(sink.writeCount()).toBe(2);
      sink.completeWrite(1);

      // The held tail also overflowed while the snapshot was in flight. Fetch
      // again instead of rendering a suffix over a screen that still has a gap.
      await fetchStub.waitForScreenRead(2);
      expect(fetchStub.pendingScreenReads()).toBe(1);
      expect(inputEnabled).toEqual(replaying ? [] : [true, false]);
      fetchStub.resolveScreen({ content: "current snapshot", seq: String(seq) });
      await sink.waitForWrite(3);
      expect(sink.writeCount()).toBe(3);
      sink.completeWrite(2);
      await inputEnabledEvents.waitForCount(replaying ? 1 : 3);
      expect(inputEnabled).toEqual(replaying ? [true] : [true, false, true]);
      expect(sink.parsed).toEqual(["inflight", "stale snapshot", "current snapshot"]);

      socket.deliver(serverOutputFrame(String(seq), "live tail"));
      await sink.waitForWrite(4);
      expect(sink.writeCount()).toBe(4);
      sink.completeWrite(3);
      expect(sink.parsed.at(-1)).toBe("live tail");
      await nextTurn();
      expect(sockets.sockets).toHaveLength(1);
      expect(ackCredits(socket)).toEqual([]);
      client.stop();
    }
  );

  it("Should never return credit while watching", async () => {
    const { client, sockets, sink } = buildClient({ mode: "read" });
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    socket.deliver(serverOutputFrame("0", "y".repeat(ACK_GRAIN_BYTES * 2)));
    await sink.waitForParse(1);
    expect(sink.parsed).toHaveLength(1);
    await nextTurn();

    expect(socket.path).toContain("flow=drop");
    expect(ackCredits(socket)).toEqual([]);
    client.stop();
  });

  it("Should report daemon presence frames", async () => {
    const { client, sockets, presence } = buildClient();
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    socket.deliver(serverControlFrame(TERMINAL_SERVER_OP.presence, { viewers: 2 }));

    expect(presence).toEqual([2]);
    client.stop();
  });

  it("Should keep shell marker text as output and trust only REDACTED_INPUT metadata", async () => {
    const { client, sockets, sink, redactedInputs } = buildClient();
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());

    const marker = "hidden input · 6 characters";
    const markerBytes = new TextEncoder().encode(marker).byteLength;
    socket.deliver(serverOutputFrame("0", marker));
    socket.deliver(
      serverControlFrame(TERMINAL_SERVER_OP.redactedInput, {
        seq: markerBytes.toString(),
        characters: 6,
      })
    );

    await sink.waitForParse(2);
    expect(sink.parsed).toEqual([marker, marker]);
    expect(redactedInputs).toEqual([{ seq: BigInt(markerBytes), characters: 6 }]);

    socket.drop();
    await sockets.waitForSocket(2);
    expect(sockets.sockets).toHaveLength(2);
    expect(sockets.sockets[1].path).toContain(`after_seq=${BigInt(markerBytes) + 1n}`);
    client.stop();
  });

  it("Should apply only the authoritative size, never its own proposal", async () => {
    const { client, sockets, sink } = buildClient({});
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame({ cols: 96, rows: 28 }));

    client.proposeDimensions(132, 44);

    expect(sink.dimensions).toEqual([{ cols: 96, rows: 28 }]);
    expect(sentOpcodes(socket)).toContain(TERMINAL_CLIENT_OP.resize);

    socket.deliver(serverControlFrame(TERMINAL_SERVER_OP.resized, { cols: 120, rows: 36 }));

    expect(sink.dimensions).toEqual([
      { cols: 96, rows: 28 },
      { cols: 120, rows: 36 },
    ]);
    client.stop();
  });

  it("Should deliver a size vote made before the socket opened", async () => {
    const { client, sockets } = buildClient({});
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();

    // The emulator finished its first fit while the upgrade was still opening.
    client.proposeDimensions(220, 50);
    expect(sentOpcodes(socket)).not.toContain(TERMINAL_CLIENT_OP.resize);

    socket.open();
    socket.deliver(attachedFrame());
    expect(sentOpcodes(socket)).toContain(TERMINAL_CLIENT_OP.resize);
  });

  it("Should not repeat a vote the upgrade query already carried", async () => {
    const { client, sockets } = buildClient({});
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    sockets.last().open();
    sockets.last().deliver(attachedFrame());
    client.proposeDimensions(220, 50);
    expect(sentOpcodes(sockets.last())).toContain(TERMINAL_CLIENT_OP.resize);

    sockets.last().drop();
    await sockets.waitForSocket(2);
    expect(sockets.sockets).toHaveLength(2);
    const reconnected = sockets.last();
    expect(reconnected.path).toContain("cols=220");
    expect(reconnected.path).toContain("rows=50");

    reconnected.open();
    reconnected.deliver(attachedFrame({ cols: 220, rows: 50 }));
    expect(sentOpcodes(reconnected)).not.toContain(TERMINAL_CLIENT_OP.resize);
  });

  it("Should keep watcher size votes off the wire", async () => {
    const { client, sockets } = buildClient({ mode: "read" });
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());

    client.proposeDimensions(220, 50);

    expect(sentOpcodes(socket)).not.toContain(TERMINAL_CLIENT_OP.resize);
  });

  it("Should surface a stream refusal instead of retrying it as content", async () => {
    const { client, sockets, streamErrors } = buildClient({ mode: "read" });
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(
      serverControlFrame(TERMINAL_SERVER_OP.error, {
        error: {
          code: "slow_consumer",
          message: "viewer queue was full for 10s",
        },
      })
    );

    expect(streamErrors).toEqual([
      { error: { code: "slow_consumer", message: "viewer queue was full for 10s" } },
    ]);
    client.stop();
  });

  it("Should close input and report the exit when the program ends", async () => {
    const { client, sockets, inputEnabled, exits } = buildClient();
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    socket.deliver(
      serverControlFrame(TERMINAL_SERVER_OP.exit, {
        cause: "exited",
        exit_code: 0,
        signal: null,
        seq: "8192",
      })
    );

    expect(exits).toEqual([{ cause: "exited", exit_code: 0, signal: null, seq: 8192n }]);
    expect(inputEnabled.at(-1)).toBe(false);
    client.stop();
  });

  it("Should settle as closed instead of reconnecting after the program exits", async () => {
    const { client, sockets, statuses, exits, calls } = buildClient();
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    socket.deliver(
      serverControlFrame(TERMINAL_SERVER_OP.exit, {
        cause: "signaled",
        exit_code: null,
        signal: "HUP",
        seq: "16",
      })
    );
    expect(exits).toHaveLength(1);

    vi.useFakeTimers();
    socket.drop();
    expect(statuses.at(-1)).toBe("closed");
    // Give any wrongly scheduled reconnect its chance to fire.
    await vi.advanceTimersByTimeAsync(5);
    expect(sockets.sockets).toHaveLength(1);
    expect(calls.filter(url => url.includes("/attach-ticket"))).toHaveLength(1);
  });

  it("Should stop retrying when the daemon says the terminal is gone", async () => {
    const { client, sockets, statuses, closed, streamErrors, calls } = buildClient({
      ticketResponse: () => ({
        status: 409,
        body: { error: { code: "terminal_exited", message: "terminal has exited" } },
      }),
    });
    vi.useFakeTimers();
    client.start();
    await closed;
    expect(statuses.at(-1)).toBe("closed");
    await vi.advanceTimersByTimeAsync(5);

    expect(sockets.sockets).toHaveLength(0);
    expect(calls.filter(url => url.includes("/attach-ticket"))).toHaveLength(1);
    // The exit surface owns an exited terminal; no extra refusal is invented.
    expect(streamErrors).toHaveLength(0);
  });

  it("Should refuse a pipe attachment without opening or retrying a socket", async () => {
    const { client, statuses, closed, streamErrors, calls, sockets } = buildClient({
      ticketResponse: () => ({
        status: 422,
        body: { error: { code: "terminal_not_interactive", message: "pipe terminal" } },
      }),
    });
    vi.useFakeTimers();
    client.start();
    await closed;
    expect(statuses.at(-1)).toBe("closed");
    await vi.advanceTimersByTimeAsync(30);
    expect(calls.filter(url => url.includes("/attach-ticket"))).toHaveLength(1);
    expect(sockets.sockets).toHaveLength(0);
    expect(streamErrors[0]).toMatchObject({ error: { code: "terminal_not_interactive" } });
  });

  it("Should surface expiry as a stream refusal and settle closed", async () => {
    const { client, statuses, streamErrors, streamErrorsEvents } = buildClient({
      ticketResponse: () => ({
        status: 404,
        body: { error: { code: "terminal_expired", message: "terminal has expired" } },
      }),
    });
    client.start();
    await streamErrorsEvents.waitForCount(1);
    expect(streamErrors).toHaveLength(1);

    expect(streamErrors[0]).toEqual({
      error: { code: "terminal_expired", message: "terminal has expired" },
    });
    expect(statuses.at(-1)).toBe("closed");
  });

  it("Should reconnect after a binary frame cannot be decoded", async () => {
    const { client, sockets } = buildClient();
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);

    sockets.last().deliver(new Uint8Array([TERMINAL_SERVER_OP.output]));

    await sockets.waitForSocket(2);
    expect(sockets.sockets).toHaveLength(2);
    expect(sockets.sockets[0].closed).toBe(true);
  });

  it("Should reject a text frame and reconnect from the binary protocol", async () => {
    const { client, sockets, clientErrors } = buildClient();
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);

    sockets.last().onmessage?.({ data: "not-binary" } as MessageEvent<unknown>);

    await sockets.waitForSocket(2);
    expect(sockets.sockets).toHaveLength(2);
    expect(sockets.sockets[0].closed).toBe(true);
    expect(clientErrors).toEqual([new Error("The terminal stream sent a non-binary frame.")]);
  });

  it("Should accept an ATTACHED sequence encoded as a JSON number", async () => {
    const { client, sockets, statuses } = buildClient();
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);

    const socket = sockets.last();
    socket.open();
    socket.deliver(
      rawServerControlFrame(TERMINAL_SERVER_OP.attached, rawAttachedPayload({ seq: 0 }))
    );

    expect(statuses).toContain("connected");
    expect(sockets.sockets).toHaveLength(1);
    client.stop();
  });

  it("Should stay connecting after the socket opens until ATTACHED arrives", async () => {
    const { client, sockets, statuses } = buildClient();
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);

    sockets.last().open();

    expect(statuses).not.toContain("connected");
    expect(statuses.at(-1)).toBe("connecting");
    client.stop();
  });

  it.each([
    ["negative sequence", { ...rawAttachedPayload(), seq: -1 }],
    ["out-of-range dimensions", { ...rawAttachedPayload(), cols: 2_001 }],
    ["an unknown extra field", { ...rawAttachedPayload(), future: true }],
  ])("Should reconnect after an ATTACHED frame has %s", async (_case, payload) => {
    const { client, sockets } = buildClient();
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);

    sockets.last().deliver(rawServerControlFrame(TERMINAL_SERVER_OP.attached, payload));

    await sockets.waitForSocket(2);
    expect(sockets.sockets).toHaveLength(2);
    expect(sockets.sockets[0].closed).toBe(true);
  });

  it("Should frame a paste larger than the daemon accepts, byte for byte", async () => {
    const { client, sockets, inputEnabled } = buildClient();
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    // Input has to be genuinely open, or nothing would be sent at all.
    expect(inputEnabled.at(-1)).toBe(true);

    // A paste is one event of any size; the daemon refuses anything over 64 KiB.
    const paste = "y".repeat(TERMINAL_MAX_INPUT_BYTES + 500);
    client.sendInput(paste);

    const frames = inputFrames(socket);
    expect(frames.length).toBe(2);
    for (const frame of frames) {
      expect(frame.byteLength).toBeLessThanOrEqual(TERMINAL_MAX_INPUT_BYTES);
    }
    expect(new TextDecoder().decode(concat(frames))).toBe(paste);
    client.stop();
  });

  it("Should never split a character across two input frames", async () => {
    const { client, sockets, inputEnabled } = buildClient();
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    expect(inputEnabled.at(-1)).toBe(true);

    // A three-byte character straddling the 64 KiB boundary: cutting it would
    // decode to a different string than the one that was pasted.
    const filler = "z".repeat(TERMINAL_MAX_INPUT_BYTES - 1);
    const paste = `${filler}€${"z".repeat(10)}`;
    client.sendInput(paste);

    const frames = inputFrames(socket);
    expect(frames.length).toBe(2);
    // The boundary frame stops before the character rather than inside it.
    expect(frames[0].byteLength).toBe(TERMINAL_MAX_INPUT_BYTES - 1);
    expect(new TextDecoder().decode(concat(frames))).toBe(paste);
    // Each frame decodes on its own — no replacement characters anywhere.
    for (const frame of frames) {
      expect(new TextDecoder("utf-8", { fatal: true }).decode(frame)).not.toContain("�");
    }
    client.stop();
  });
});

describe("TerminalProtocolClient — teardown and races", () => {
  it("Should wait for a pending parse before deciding where to resume", async () => {
    const { client, sockets, sink, statuses, streamErrors } = buildClient({ autoParse: false });
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame({ seq: "100" }));
    socket.deliver(serverOutputFrame("83", "the screen so far"));
    await sink.waitForWrite(1);
    expect(sink.writeCount()).toBe(1);

    // The socket dies while those bytes are still being parsed. They may yet
    // land on the screen, so the resume point cannot be read until they have.
    socket.drop();
    expect(statuses.at(-1)).toBe("reconnecting");
    expect(sockets.sockets).toHaveLength(1);

    sink.completeWrite(0);
    await sockets.waitForSocket(2);
    expect(sockets.sockets).toHaveLength(2);

    // Drawn, so the reconnection asks for what comes after them.
    expect(sockets.sockets[1].path).toContain("after_seq=100");
    // Nothing was credited or reported on the socket that died.
    expect(ackCredits(socket)).toEqual([]);
    expect(streamErrors).toEqual([]);
  });

  it.each([
    {
      preamble: "\x1bc\x1b[?1049h\x1b[?1h\x1b=",
      modes: undefined,
      expected: "\x1b[?1049h\x1b[?1h\x1b=",
    },
    {
      preamble: "\x1b[?1049h",
      modes: "\x1bc\x1b[?1003h\x1b[?1006h\x1b[?1004h\x1b[?2004h",
      expected: "\x1b[?1003h\x1b[?1006h\x1b[?1004h\x1b[?2004h",
    },
    { preamble: "\x1b[?1049h", modes: "\x1bc", expected: "" },
    { preamble: "\x1bc\x1b[6n\x1b]52;c;bad\x07", modes: undefined, expected: "" },
  ])(
    "Should restore only replayable modes before the snapshot and gate replies ($expected)",
    async ({ preamble, modes, expected }) => {
      const { client, sockets, sink, inputEnabledEvents, calls } = buildClient({
        autoParse: false,
        screen: () => ({
          content: "one\ntwo",
          seq: "32",
          mode_preamble: modes,
          busy: false,
          truncated: false,
          untrusted: true,
        }),
      });
      client.start();
      await sockets.waitForSocket(1);
      const socket = sockets.last();
      socket.open();
      socket.deliver(attachedFrame({ truncated: true, preamble, seq: "32" }));
      socket.deliver(serverOutputFrame("28", "\x1b[6n"));
      await sink.waitForWrite(1);
      client.sendInput("\x1b[1;1R");
      expect(sentOpcodes(socket)).not.toContain(TERMINAL_CLIENT_OP.input);
      expect(calls.some(url => url.includes("include_modes=true"))).toBe(true);
      sink.completeWrite(0);
      await inputEnabledEvents.waitForCount(1);
      expect(sink.parsed).toEqual([expected + "one\r\ntwo"]);
      client.sendInput("x");
      expect(sentOpcodes(socket)).toContain(TERMINAL_CLIENT_OP.input);
    }
  );

  it("Should hold a truncated attach behind a snapshot before showing anything", async () => {
    const { client, sockets, sink, inputEnabled, inputEnabledEvents, calls } = buildClient({
      screen: () => ({
        content: "rebuilt screen",
        seq: "4096",
        truncated: false,
        busy: false,
        untrusted: true,
      }),
    });
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    // The daemon says the resume point missed bytes: the suffix it is about to
    // send does not continue the screen.
    socket.deliver(attachedFrame({ seq: "4096", truncated: true }));
    socket.deliver(serverOutputFrame("0", "partial suffix with a synthetic prefix"));

    await sink.waitForParse(1);
    expect(calls.some(url => url.includes("view=screen"))).toBe(true);
    expect(sink.parsed).toContain("rebuilt screen");
    // The truncated replay is never drawn; the snapshot replaced exactly what
    // it would have shown.
    expect(sink.parsed).not.toContain("partial suffix with a synthetic prefix");
    // The keyboard opened once, and only after the rebuilt screen was drawn —
    // never on the strength of the truncated attach alone.
    await inputEnabledEvents.waitForCount(1);
    expect(inputEnabled).toEqual([true]);
    client.stop();
  });

  it("Should keep the resume point behind a snapshot that was still being written", async () => {
    const { client, sockets, sink, statuses, fetchStub } = buildClient({
      autoParse: false,
      deferScreen: true,
    });
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame({ seq: "100" }));
    socket.deliver(serverOutputFrame("0", "before the gap"));
    await sink.waitForWrite(1);
    expect(sink.writeCount()).toBe(1);
    sink.completeWrite(0);

    socket.deliver(GAP_FRAME);
    await fetchStub.waitForScreenRead(1);
    expect(fetchStub.pendingScreenReads()).toBe(1);
    // The live tail keeps coming while the snapshot is fetched.
    socket.deliver(serverOutputFrame("49252", "after the gap"));
    fetchStub.resolveScreen({ content: "rebuilt", seq: "49252" });
    await sink.waitForWrite(2);
    expect(sink.writeCount()).toBe(2);

    // The connection dies with the snapshot still being parsed.
    socket.drop();
    expect(statuses.at(-1)).toBe("reconnecting");
    expect(sockets.sockets).toHaveLength(1);

    sink.completeWrite(1);
    await sockets.waitForSocket(2);
    expect(sockets.sockets).toHaveLength(2);
    // The snapshot was drawn, so it counts; the held tail behind it was not.
    expect(sockets.sockets[1].path).toContain("after_seq=49252");
    client.stop();
  });

  it("Should not open the next connection while a catch-up still holds the screen", async () => {
    const { client, sockets, statuses, fetchStub } = buildClient({ deferScreen: true });
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    socket.deliver(attachedFrame());
    socket.deliver(GAP_FRAME);
    await fetchStub.waitForScreenRead(1);
    expect(fetchStub.pendingScreenReads()).toBe(1);

    // The socket dies while the snapshot is still in flight. Reconnecting now
    // would hand the new connection's replay to a buffer the old pass is about
    // to discard, and the screen would never come back.
    socket.drop();
    expect(statuses.at(-1)).toBe("reconnecting");
    expect(sockets.sockets).toHaveLength(1);

    fetchStub.resolveScreen({ content: "rebuilt", seq: "49252" });
    await sockets.waitForSocket(2);
    expect(sockets.sockets).toHaveLength(2);
    client.stop();
  });

  it("Should keep the keyboard shut until the replay it was promised is drawn", async () => {
    const { client, sockets, sink, inputEnabled, inputEnabledEvents } = buildClient({
      autoParse: false,
    });
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    // The attach lands ahead of where this viewer is, so a replay is coming.
    socket.deliver(attachedFrame({ seq: "512" }));

    expect(inputEnabled).toEqual([]);
    client.sendInput("whoami\r");
    expect(sentOpcodes(socket)).not.toContain(TERMINAL_CLIENT_OP.input);

    socket.deliver(serverOutputFrame("495", "the screen so far"));
    await sink.waitForWrite(1);
    expect(sink.writeCount()).toBe(1);
    sink.completeWrite(0);

    await inputEnabledEvents.waitForCount(1);
    expect(inputEnabled).toEqual([true]);
    client.sendInput("whoami\r");
    expect(sentOpcodes(socket)).toContain(TERMINAL_CLIENT_OP.input);
    client.stop();
  });

  it("Should treat the first frame of a fresh attach as live, not as a replay", async () => {
    const { client, sockets, sink } = buildClient({});
    client.start();
    await sockets.waitForSocket(1);
    expect(sockets.sockets).toHaveLength(1);
    const socket = sockets.last();
    socket.open();
    // Nothing had run yet, so there is nothing to catch up on.
    socket.deliver(attachedFrame({ seq: "0" }));
    socket.deliver(serverOutputFrame("0", "abcdef"));
    await sink.waitForParse(1);
    expect(sink.parsed).toHaveLength(1);

    socket.drop();
    await sockets.waitForSocket(2);
    expect(sockets.sockets).toHaveLength(2);

    // Measured by its own length, because it was live output.
    expect(sockets.sockets[1].path).toContain("after_seq=6");
    client.stop();
  });
});

function rawAttachedPayload(overrides: Record<string, unknown> = {}) {
  return {
    seq: "0",
    truncated: false,
    cols: 96,
    rows: 28,
    mode: "pty",
    ...overrides,
  };
}

/** The payloads of every INPUT frame this client sent, in order. */
function inputFrames(socket: { sent: Uint8Array[] }): Uint8Array[] {
  return socket.sent
    .filter(frame => frame[0] === TERMINAL_CLIENT_OP.input)
    .map(frame => frame.subarray(1));
}

function concat(frames: Uint8Array[]): Uint8Array {
  const total = frames.reduce((sum, frame) => sum + frame.byteLength, 0);
  const joined = new Uint8Array(total);
  let offset = 0;
  for (const frame of frames) {
    joined.set(frame, offset);
    offset += frame.byteLength;
  }
  return joined;
}
