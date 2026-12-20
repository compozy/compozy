import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
/**
 * The live terminal connection.
 *
 * Owns one terminal's byte stream: minting a fresh attach pass per attempt,
 * decoding frames, resynchronising from a server snapshot after a gap,
 * and reconnecting with jittered backoff.
 *
 * It owns no rendering or authorization policy. The emulator is reached
 * through a sink, while the attach mode decides whether local input is sent.
 */

import { readTerminal } from "../adapters/terminal-api";
import type { TerminalSocket } from "../adapters/terminal-socket";
import { detachTerminalStreamHandlers, openTerminalStream } from "./terminal-stream-open";
import type {
  TerminalProtocolClientOptions,
  TerminalStreamStatus,
} from "./terminal-protocol-contract";
import type { TerminalSignal } from "../types";
import { decodeTerminalServerFrame, TERMINAL_SERVER_OP } from "./terminal-wire";
import { TerminalCommandSender } from "./terminal-command-sender";
import { terminalStreamFatalCode } from "./terminal-stream-fatal";
import {
  defaultSchedule,
  TERMINAL_ATTACH_DEADLINE_MS,
  TERMINAL_MAX_STALLED_ATTACHES,
  terminalBackoffDelay,
} from "./terminal-backoff";
import { dispatchTerminalControlFrame } from "./terminal-control-frames";
import {
  createTerminalFrameConsumers,
  type TerminalFrameConsumers,
} from "./terminal-frame-consumers";
import { TerminalReplayState } from "./terminal-replay-state";
import type {
  TerminalAttachedFrame,
  TerminalGapFrame,
  TerminalResizedFrame,
} from "./terminal-wire-schema";

export type {
  TerminalProtocolClientOptions,
  TerminalStreamHandlers,
  TerminalStreamSink,
  TerminalStreamStatus,
} from "./terminal-protocol-contract";

export class TerminalProtocolClient {
  private socket: TerminalSocket | null = null;
  private socketOpen = false;
  /**
   * Which connection is current.
   *
   * Catching up after a gap is asynchronous, and the socket can die while it
   * runs. Work started on one connection must never report its result onto
   * another — a resync that finished after a disconnect would otherwise reopen
   * input with no socket underneath it.
   */
  private connectionEpoch = 0;
  private stopped = false;
  /**
   * The terminal itself is over — an EXIT frame arrived, or the daemon refused
   * a connection pass because the terminal is gone. Unlike a dropped socket,
   * this is not recoverable by reconnecting: the stream settles as `closed`
   * and the exit surface owns the story from here.
   */
  private ended = false;
  private attempt = 0;
  private readonly replay = new TerminalReplayState();
  private readonly sender = new TerminalCommandSender({
    // A socket that has not opened yet cannot carry a frame; handing it out
    // would record sends that never happened.
    socket: () => (this.socketOpen ? this.socket : null),
    reportError: (cause: unknown, fallback: string) => this.reportClientError(cause, fallback),
  });
  private inputEnabled = false;
  private readonly consumers: TerminalFrameConsumers;
  private cancelReconnect: (() => void) | null = null;
  /**
   * The current attempt's deadline for reaching `ATTACHED`.
   *
   * A socket can sit in `CONNECTING`, or open and stay silent, without ever
   * firing `close` — and only `close` schedules a reconnect. The deadline is
   * what turns that silence into a retry, then into a stated failure.
   */
  private cancelAttachDeadline: (() => void) | null = null;
  /** Aborts the current attempt's pass mint when its deadline passes. */
  private attemptAbort: AbortController | null = null;
  private stalledAttempts = 0;
  private readonly abort = new AbortController();

  constructor(private readonly options: TerminalProtocolClientOptions) {
    this.consumers = createTerminalFrameConsumers(
      {
        write: data => this.options.sink.write(data),
        reset: () => this.options.sink.reset(),
        readSnapshot: () =>
          readTerminal(
            this.options.workspaceId,
            this.options.terminalId,
            { view: "screen" },
            this.options.scope,
            this.abort.signal,
            this.options.computerId
          ),
        commit: seqEnd => this.replay.commit(seqEnd),
        currentEpoch: () => this.connectionEpoch,
        isStopped: () => this.stopped,
        isGapCancelled: () => this.replay.isResyncCancelled(this.stopped, this.connectionEpoch),
        replayTarget: () => this.replay.replayTarget,
        discardReplay: () => this.replay.discardReplay,
        finishReplay: () => this.replay.finishReplay(),
        onReplayComplete: () => {
          if (!this.consumers.resync.isRunning) this.setInputEnabled(this.options.mode === "write");
        },
        onTrustedFrame: frame => this.options.handlers?.onRedactedInput?.(frame),
        setStatus: status => this.setStatus(status),
        setInputEnabled: enabled => this.setInputEnabled(enabled),
        onRecovered: () => this.options.handlers?.onGapCleared?.(),
        mayWrite: () => this.options.mode === "write",
        reportError: (cause, fallback) => this.reportClientError(cause, fallback),
        reconnectFromCommitted: () => this.reconnectFromCommitted(),
        resynchronize: () => void this.startResync(),
      },
      getLocale()
    );
  }

  start(): void {
    if (this.stopped) return;
    void this.connect();
  }

  /** Detaches politely, then stops. The terminal itself keeps running. */
  stop(): void {
    if (this.stopped) return;
    this.stopped = true;
    // Anything still in flight belongs to a connection nobody is watching.
    this.connectionEpoch += 1;
    this.cancelReconnect?.();
    this.cancelReconnect = null;
    this.clearAttachDeadline();
    this.attemptAbort?.abort();
    this.abort.abort();
    const socket = this.socket;
    this.socket = null;
    this.socketOpen = false;
    if (socket) {
      // Exactly one DETACH per attachment.
      this.sender.detachOnClose(socket);
      detachTerminalStreamHandlers(socket);
      socket.close(1000, "detached");
    }
    this.setStatus("closed");
  }

  /** Sends a keystroke or a paste. Refused locally while input is gated. */
  sendInput(data: string): void {
    if (!this.inputEnabled) return;
    this.sender.input(data);
  }

  proposeDimensions(cols: number, rows: number): void {
    this.sender.recordProposal(cols, rows);
    // Read-only presentation attachments do not resize the shared PTY.
    if (this.options.mode === "write") this.sender.flushProposal();
  }

  sendSignal(signal: TerminalSignal): void {
    this.sender.signal(signal);
  }

  private setStatus(status: TerminalStreamStatus): void {
    this.options.handlers?.onStatus?.(status);
  }

  private setInputEnabled(enabled: boolean): void {
    if (this.inputEnabled === enabled) return;
    this.inputEnabled = enabled;
    this.options.handlers?.onInputEnabledChange?.(enabled);
  }

  private async connect(): Promise<void> {
    if (this.stopped) return;
    this.setStatus(this.attempt === 0 ? "connecting" : "reconnecting");
    // Let the previous connection finish with the screen before asking where to
    // resume. Two reasons, both about the same thing:
    //
    // A write still being parsed will commit when it lands, and a resume point
    // read before that would ask the daemon to replay bytes about to appear —
    // drawing them twice.
    //
    // A catch-up still waiting on its snapshot owns the gap buffer. Opening the
    // next socket first would push that connection's replay into a buffer the
    // old pass is about to throw away, and the screen would never come back.
    await this.consumers.resync.idle();
    await this.consumers.emulator.drain();
    if (this.stopped) return;
    let socket: TerminalSocket;
    const resumedFrom = this.replay.beginConnectionAttempt();
    // Read once: a vote recorded while the mint is in flight is not in this
    // query, so it must not be marked as carried below.
    const carriedProposal = this.sender.proposed;
    const attemptAbort = new AbortController();
    this.attemptAbort = attemptAbort;
    this.armAttachDeadline(attemptAbort);
    try {
      socket = await openTerminalStream({
        workspaceId: this.options.workspaceId,
        terminalId: this.options.terminalId,
        computerId: this.options.computerId,
        scope: this.options.scope,
        mode: this.options.mode,
        viewer: this.options.viewer,
        // Browser rendering can pause without a visibility event reaching the daemon.
        flow: "drop",
        afterSeq: resumedFrom > 0n ? resumedFrom : undefined,
        proposed: carriedProposal,
        ...(this.options.socketFactory ? { socketFactory: this.options.socketFactory } : {}),
        signal: attemptAbort.signal,
      });
    } catch (cause) {
      // A mint aborted by its own deadline was already handed to the stall path.
      if (this.stopped || attemptAbort.signal.aborted) return;
      this.clearAttachDeadline();
      const fatalCode = terminalStreamFatalCode(cause, getLocale());
      if (fatalCode !== null) {
        this.ended = true;
        // An exited terminal already has its exit surface; the other refusals
        // have no catalog row to speak for them, so the daemon's sentence does.
        if (fatalCode !== "terminal_exited" && cause instanceof Error) {
          this.options.handlers?.onStreamError?.({
            error: { code: fatalCode, message: cause.message },
          });
        }
        this.setStatus("closed");
        return;
      }
      this.reportClientError(
        cause,
        m.terminal_failed_to_open_a_connection_pass({}, { locale: getLocale() })
      );
      this.scheduleReconnect();
      return;
    }
    if (this.stopped || attemptAbort.signal.aborted) {
      socket.close(1000, "detached");
      return;
    }
    this.socket = socket;
    this.socketOpen = false;
    this.connectionEpoch += 1;
    this.sender.markProposalCarried(carriedProposal);
    socket.onopen = () => {
      if (this.socket !== socket) return;
      this.socketOpen = true;
      // Any size measured while this connection was opening goes out now.
      if (this.options.mode === "write") this.sender.flushProposal();
    };
    socket.onmessage = event => this.handleMessage(event);
    socket.onerror = () => this.setStatus("reconnecting");
    socket.onclose = event => {
      if (this.stopped || this.socket !== socket) return;
      this.clearAttachDeadline();
      this.socket = null;
      this.socketOpen = false;
      // Anything still in flight belongs to a connection that no longer exists.
      this.connectionEpoch += 1;
      this.setInputEnabled(false);
      // A detached client asked to be closed.
      if (this.sender.detachSent) return;
      if (event.code === 4402) {
        this.ended = true;
        this.options.handlers?.onStreamError?.({
          error: {
            code: "remote_entitlement_unavailable",
            message:
              event.reason ||
              m.terminal_remote_access_paused_your_pro_plan_is_inactive(
                {},
                { locale: getLocale() }
              ),
          },
        });
        this.setStatus("closed");
        return;
      }
      if (event.code === 4403) {
        this.ended = true;
        this.options.handlers?.onStreamError?.({
          error: {
            code: "remote_scope_denied",
            message:
              event.reason ||
              m.terminal_permission_denied_on_this_computer({}, { locale: getLocale() }),
          },
        });
        this.setStatus("closed");
        return;
      }
      if (this.ended) {
        this.setStatus("closed");
        return;
      }
      this.scheduleReconnect();
    };
  }

  private handleMessage(event: MessageEvent<unknown>): void {
    const data = event.data;
    if (!(data instanceof ArrayBuffer) && !(data instanceof Uint8Array)) {
      this.reportClientError(
        new Error(
          m.terminal_the_terminal_stream_sent_a_non_binary_frame({}, { locale: getLocale() })
        ),
        m.terminal_the_terminal_stream_sent_a_non_binary_frame({}, { locale: getLocale() })
      );
      this.reconnectFromCommitted();
      return;
    }
    let frame;
    try {
      frame = decodeTerminalServerFrame(data, getLocale());
    } catch (cause) {
      this.reportClientError(
        cause,
        m.terminal_the_terminal_stream_sent_a_frame_this_client({}, { locale: getLocale() })
      );
      this.reconnectFromCommitted();
      return;
    }
    if (frame.op === TERMINAL_SERVER_OP.output) {
      this.consumers.output.consume(frame.seq, frame.bytes);
      return;
    }
    this.consumeControl(frame.op, frame.payload);
  }

  /**
   * Abandons this connection and asks again from the last byte on screen.
   *
   * Used when the screen can no longer be trusted to be continuous. The cursor
   * is not moved, so the daemon replays whatever was missed.
   */
  private reconnectFromCommitted(): void {
    this.clearAttachDeadline();
    const socket = this.socket;
    this.socket = null;
    this.socketOpen = false;
    this.connectionEpoch += 1;
    this.setInputEnabled(false);
    if (socket) {
      detachTerminalStreamHandlers(socket);
      socket.close(1000, "resync failed");
    }
    this.scheduleReconnect();
  }

  private consumeControl(op: number, payload: unknown): void {
    const handlers = this.options.handlers;
    try {
      dispatchTerminalControlFrame(op, payload, {
        onAttached: frame => this.applyAttached(frame),
        onPresence: frame => handlers?.onPresence?.(frame),
        onRedactedInput: frame => this.consumers.redactedInput.consume(frame),
        onTitle: title => handlers?.onTitle?.(title),
        onResized: frame => this.applyResized(frame),
        onGap: frame => void this.resynchronize(frame),
        onExit: frame => {
          this.ended = true;
          this.setInputEnabled(false);
          handlers?.onExit?.(frame);
        },
        onError: frame => handlers?.onStreamError?.(frame),
      });
    } catch (cause) {
      this.reportClientError(
        cause,
        m.terminal_the_terminal_stream_sent_an_unreadable_frame({}, { locale: getLocale() })
      );
      this.reconnectFromCommitted();
    }
  }

  private applyAttached(frame: TerminalAttachedFrame): void {
    this.clearAttachDeadline();
    this.attempt = 0;
    this.stalledAttempts = 0;
    const replayPlan = this.replay.applyAttached(frame);
    // A client that asked for the whole history cannot vouch for what is
    // already on the screen: the emulator's buffer outlives connections by
    // design, so a fresh pass over a retained buffer would paint the replay on
    // top of the very bytes it repeats. The daemon prefixes its own reset only
    // on the truncated branch; the from-zero branch is this client's to clear.
    // Queued on the emulator so it lands ahead of the replay's writes.
    if (replayPlan.resetRetainedScreen) {
      const epoch = this.connectionEpoch;
      void this.consumers.emulator.run(async () => {
        if (epoch === this.connectionEpoch && !this.stopped) this.options.sink.reset();
      });
    }
    // The daemon's size is authoritative from the first frame; the client's own
    // proposal is only ever a vote.
    this.options.sink.applyDimensions({ cols: frame.cols, rows: frame.rows });
    this.setStatus("connected");
    this.options.handlers?.onAttached?.(frame);
    if (replayPlan.startResync) {
      // The daemon has already said the resume point missed bytes. Showing the
      // suffix as if it continued the screen would be a lie about what ran, so
      // the screen is rebuilt from a snapshot and the keyboard stays shut until
      // it is on screen.
      //
      // The replay itself is thrown away rather than held: it is a partial
      // screen with a synthetic prefix, and the snapshot replaces exactly what
      // it would have drawn. Marked as state, not inferred from arrival order —
      // it can land before or after the snapshot request resolves.
      void this.startResync();
      return;
    }
    // The keyboard waits for the replay. Typing into a screen the emulator has
    // not drawn yet answers a prompt that is not on it.
    if (replayPlan.inputReady) this.setInputEnabled(this.options.mode === "write");
  }

  private applyResized(frame: TerminalResizedFrame): void {
    this.options.sink.applyDimensions({ cols: frame.cols, rows: frame.rows });
    this.options.handlers?.onResized?.(frame);
  }

  /** Reports the gap, then hands the catch-up to the resync pass. */
  private async resynchronize(frame: TerminalGapFrame): Promise<void> {
    this.options.handlers?.onGap?.(frame);
    await this.startResync();
  }

  private async startResync(): Promise<void> {
    this.replay.beginResync(this.connectionEpoch);
    await this.consumers.resync.run();
  }

  private scheduleReconnect(): void {
    if (this.ended) {
      this.setStatus("closed");
      return;
    }
    if (this.stopped || this.cancelReconnect) return;
    this.setStatus("reconnecting");
    const delay = terminalBackoffDelay(this.attempt, this.options.random);
    this.attempt += 1;
    const schedule = this.options.schedule ?? defaultSchedule;
    this.cancelReconnect = schedule(() => {
      this.cancelReconnect = null;
      void this.connect();
    }, delay);
  }

  private armAttachDeadline(attemptAbort: AbortController): void {
    this.clearAttachDeadline();
    const schedule = this.options.attachDeadline ?? defaultSchedule;
    this.cancelAttachDeadline = schedule(() => {
      this.cancelAttachDeadline = null;
      if (this.stopped || this.attemptAbort !== attemptAbort) return;
      attemptAbort.abort();
      this.abandonStalledAttempt();
    }, TERMINAL_ATTACH_DEADLINE_MS);
  }

  private clearAttachDeadline(): void {
    this.cancelAttachDeadline?.();
    this.cancelAttachDeadline = null;
  }

  /**
   * Gives up on an attempt that never reached `ATTACHED`.
   *
   * The socket is closed without its handlers, so this is the one place that
   * decides what happens next: another attempt through the usual backoff, or,
   * after repeated stalls, a stated failure the person can retry from.
   */
  private abandonStalledAttempt(): void {
    const socket = this.socket;
    this.socket = null;
    this.socketOpen = false;
    this.connectionEpoch += 1;
    this.setInputEnabled(false);
    if (socket) {
      detachTerminalStreamHandlers(socket);
      socket.close(1000, "attach timed out");
    }
    this.stalledAttempts += 1;
    if (this.stalledAttempts < TERMINAL_MAX_STALLED_ATTACHES) {
      this.scheduleReconnect();
      return;
    }
    this.options.handlers?.onStreamError?.({
      error: {
        code: "attach_timeout",
        message: m.terminal_the_terminal_did_not_connect_after_value_attempts(
          {
            value: TERMINAL_MAX_STALLED_ATTACHES,
          },
          { locale: getLocale() }
        ),
      },
    });
    this.setStatus("closed");
  }

  private reportClientError(cause: unknown, fallback: string): void {
    const error = cause instanceof Error ? cause : new Error(fallback);
    this.options.handlers?.onClientError?.(error);
  }
}
