import { vi } from "vitest";

import { createEventRecorder } from "@/test/event-recorder";

import type { TerminalSocket } from "../../adapters/terminal-socket";
import type { TerminalStreamSink } from "../terminal-protocol-client";
import {
  encodeTerminalServerControlFrame,
  encodeTerminalServerOutputFrame,
  TERMINAL_SERVER_OP,
  type TerminalControlOpcode,
} from "../terminal-wire";

type TerminalJSONControlPayload = Record<string, unknown> & {
  seq?: string;
  from_seq?: string;
  to_seq?: string;
};

export interface TerminalScreenFixture {
  mode_preamble?: string;
  content: string;
  seq: string;
  truncated: boolean;
  busy: boolean;
  untrusted: boolean;
  spill?: Record<string, unknown>;
}

interface AttachedFrameFixture extends TerminalJSONControlPayload {
  seq: string;
  truncated: boolean;
  cols: number;
  rows: number;
  mode: string;
}

/**
 * A scripted terminal socket and emulator sink.
 *
 * Only the two real I/O boundaries are replaced — the WebSocket and the
 * emulator. Frame encoding, decoding, credit accounting and the resync sequence
 * all run for real, so the assertions are about the client's behaviour rather
 * than about the harness.
 */

export interface FakeTerminalSocket extends TerminalSocket {
  readonly sent: Uint8Array[];
  readonly path: string;
  closed: boolean;
  open(): void;
  deliver(frame: Uint8Array): void;
  drop(): void;
}

export function createFakeSocketFactory(): {
  factory: (path: string) => TerminalSocket;
  sockets: FakeTerminalSocket[];
  waitForSocket(count: number): Promise<void>;
  last(): FakeTerminalSocket;
} {
  const sockets: FakeTerminalSocket[] = [];
  const ready = createEventRecorder<void>();
  return {
    sockets,
    waitForSocket: ready.waitForCount,
    last: () => {
      const socket = sockets.at(-1);
      if (!socket) throw new Error("no socket was opened");
      return socket;
    },
    factory: (path: string) => {
      let onclose: TerminalSocket["onclose"] = null;
      let observed = false;
      const markReady = () => {
        if (observed) return;
        observed = true;
        ready.record();
      };
      const socket: FakeTerminalSocket = {
        path,
        sent: [],
        closed: false,
        onopen: null,
        onmessage: null,
        get onclose() {
          return onclose;
        },
        set onclose(handler) {
          onclose = handler;
          if (handler) markReady();
        },
        onerror: null,
        close: () => {
          socket.closed = true;
          markReady();
        },
        send: data => {
          socket.sent.push(data);
        },
        open: () => socket.onopen?.(new Event("open")),
        deliver: frame => {
          const buffer = frame.buffer.slice(
            frame.byteOffset,
            frame.byteOffset + frame.byteLength
          ) as ArrayBuffer;
          socket.onmessage?.({ data: buffer } as MessageEvent<unknown>);
        },
        drop: () => {
          socket.closed = true;
          socket.onclose?.(new CloseEvent("close"));
        },
      };
      sockets.push(socket);
      return socket;
    },
  };
}

export interface FakeSink extends TerminalStreamSink {
  readonly parsed: string[];
  readonly dimensions: Array<{ cols: number; rows: number }>;
  resets: number;
  /** Releases the pending parse for the write at `index`. */
  completeWrite(index: number): void;
  writeCount(): number;
  waitForWrite(count: number): Promise<void>;
  waitForParse(count: number): Promise<void>;
}

/** A sink whose parse completion is under the test's control. */
export function createFakeSink(options: { autoParse?: boolean } = {}): FakeSink {
  const writes = createEventRecorder<() => void>();
  const parsed = createEventRecorder<string>();
  const decoder = new TextDecoder();
  const sink: FakeSink = {
    parsed: parsed.events,
    waitForWrite: writes.waitForCount,
    waitForParse: parsed.waitForCount,
    dimensions: [],
    resets: 0,
    write: data =>
      new Promise<void>(resolve => {
        const text = typeof data === "string" ? data : decoder.decode(data);
        const settle = () => {
          parsed.record(text);
          resolve();
        };
        if (options.autoParse === false) {
          writes.record(settle);
          return;
        }
        settle();
      }),
    reset: () => {
      sink.resets += 1;
    },
    applyDimensions: dimensions => {
      sink.dimensions.push(dimensions);
    },
    completeWrite: index => writes.events[index]?.(),
    writeCount: () => writes.events.length,
  };
  return sink;
}

export function serverControlFrame(
  op: TerminalControlOpcode,
  payload: TerminalJSONControlPayload
): Uint8Array {
  return encodeTerminalServerControlFrame(op, payload);
}

/** Encodes intentionally malformed JSON for parser rejection tests. */
export function rawServerControlFrame(op: number, payload: unknown): Uint8Array {
  return encodeTerminalServerControlFrame(op as TerminalControlOpcode, payload);
}

export function serverOutputFrame(seq: string, text: string): Uint8Array {
  return encodeTerminalServerOutputFrame(BigInt(seq), text);
}

export function attachedFrame(overrides: Partial<AttachedFrameFixture> = {}): Uint8Array {
  return serverControlFrame(TERMINAL_SERVER_OP.attached, {
    seq: "0",
    truncated: false,
    cols: 96,
    rows: 28,
    mode: "pty",
    ...overrides,
  });
}

export interface TerminalFetchStub {
  calls: string[];
  /** Releases a screen read that was held open, with the given body. */
  resolveScreen(
    body: Pick<TerminalScreenFixture, "content" | "seq"> & Partial<TerminalScreenFixture>
  ): void;
  /** How many screen reads are waiting to be released. */
  pendingScreenReads(): number;
  waitForScreenRead(count: number): Promise<void>;
  waitForTicket(count: number): Promise<void>;
  /** Mints held open by `deferTicket`, in request order, with their abort state. */
  heldTickets(): Array<{ aborted: boolean }>;
  /** Answers the held mint at `index` with `ticket`, even if it was aborted. */
  resolveTicket(index: number, ticket: string): void;
  restore(): void;
}

/**
 * Stubs the two REST calls the client makes, without touching the adapter.
 *
 * `deferScreen` holds the snapshot read open so a test can deliver live frames
 * into the window between the gap and the snapshot — the exact window where a
 * naive resync loses or interleaves bytes.
 */
export function stubTerminalFetch(handlers: {
  ticket?: () => unknown;
  /** Full control of the mint response, for refusal tests. Wins over `ticket`. */
  ticketResponse?: () => { body: unknown; status: number };
  screen?: () => TerminalScreenFixture;
  deferScreen?: boolean;
  /**
   * Holds every mint open until the test answers it. The request's signal is
   * recorded rather than honoured, so a test can also deliver a late answer to
   * a mint the client already gave up on.
   */
  deferTicket?: boolean;
}): TerminalFetchStub {
  const calls: string[] = [];
  const tickets = createEventRecorder<{
    signal: AbortSignal | null;
    resolve: (body: unknown) => void;
  }>();
  const screenReads = createEventRecorder<void>();
  const heldTickets = tickets.events;
  const pendingScreens: Array<(body: unknown) => void> = [];
  const original = globalThis.fetch;
  const defaultScreen = {
    content: "current screen",
    seq: "4096",
    truncated: false,
    busy: false,
    untrusted: true,
  };
  const stub = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === "string" ? input : input.toString();
    calls.push(url);
    if (url.includes("/attach-ticket") && handlers.deferTicket) {
      const body = await new Promise<unknown>(resolve =>
        tickets.record({ signal: init?.signal ?? null, resolve })
      );
      return jsonResponse(body, 201);
    }
    if (url.includes("/attach-ticket")) {
      if (handlers.ticketResponse) {
        const response = handlers.ticketResponse();
        return jsonResponse(response.body, response.status);
      }
      const body = handlers.ticket?.() ?? {
        ticket: `tkt-${calls.length}`,
        expires_at: "2026-08-25T12:00:30Z",
      };
      return jsonResponse(body, 201);
    }
    if (url.includes("/read")) {
      if (handlers.deferScreen) {
        const body = await new Promise<unknown>(resolve => {
          pendingScreens.push(resolve);
          screenReads.record();
        });
        return jsonResponse(body, 200);
      }
      return jsonResponse(handlers.screen?.() ?? defaultScreen, 200);
    }
    return jsonResponse({ error: { code: "not_stubbed", message: url } }, 500);
  });
  globalThis.fetch = stub as unknown as typeof globalThis.fetch;
  return {
    calls,
    waitForScreenRead: screenReads.waitForCount,
    waitForTicket: tickets.waitForCount,
    pendingScreenReads: () => pendingScreens.length,
    heldTickets: () => heldTickets.map(held => ({ aborted: held.signal?.aborted ?? false })),
    resolveTicket: (index, ticket) =>
      heldTickets[index]?.resolve({ ticket, expires_at: "2026-08-25T12:00:30Z" }),
    resolveScreen: body => {
      const resolve = pendingScreens.shift();
      resolve?.({ ...defaultScreen, ...body });
    },
    restore: () => {
      globalThis.fetch = original;
    },
  };
}

function jsonResponse(body: unknown, status: number): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}
