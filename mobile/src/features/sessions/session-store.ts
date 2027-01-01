import {
  SESSION_MOVED_EVENT_TYPE,
  entriesSessionMoveEvents,
  flattenTranscriptEntries,
  nextTranscriptPageParam,
  reconcileTranscriptTail,
  reduceTranscriptStream,
  transcriptPageFromResponse,
  transcriptPageMatchesFence,
  transcriptStreamCursor,
  type TranscriptEntry,
  type TranscriptPageParam,
  type TranscriptPages,
  type TranscriptStreamAction,
} from "@compozy/client-core";
import { AppState } from "react-native";

import { isSuspended, toComputerApiError } from "@/data/api-error";
import type {
  AttachmentImage,
  QueuedInput,
  SessionRef,
  SessionSummary,
  StreamHandle,
  TranscriptFrame,
  TranscriptMessage,
} from "@/data/sessions";
import { pacedRuns } from "@/lib/paced-runs";
import { PaintBatch } from "@/lib/paint-batch";

import type { ComposerDraft } from "./composer/composer-store";
import { QueueActions } from "./composer/queue-actions";
import type { SendFeedback } from "./composer/send-feedback";
import type { PromptOutbox, PromptOutboxView, SendOptions } from "./prompt-outbox";
import { sessionOutbox, type SessionOutboxDeps } from "./session-outbox";
import { FIRST_SNAPSHOT, type SessionSnapshot } from "./session-snapshot";
import { shareLoadedEntries } from "./share-equal";
import { SeenMark } from "./seen-mark";
import { SummaryReads, type StaleCheck, type WorktreeCheck } from "./summary-reads";
import { applyTranscriptFrames } from "./transcript-frames";

const SUMMARY_POLL_MS = 10_000;
/** A turn reports changes all the time, and each read asks for the status and the queue. */
const CHANGE_PACE = { delayMs: 300, intervalMs: 1_500 };
const REOPEN_MIN_MS = 1_000;
const REOPEN_MAX_MS = 15_000;
const FEEDBACK_MS = 6_000;

/**
 * One open session: its transcript with the live stream, its status, and the prompts on their way
 * (US-013 to US-015). The transcript pages own the resume cursor, so a drop loses no event.
 */
export class SessionStore {
  private snapshot = FIRST_SNAPSHOT;
  private pages: TranscriptPages<TranscriptMessage> | undefined;
  private queue: QueuedInput[] = [];
  private shown: ReadonlySet<string> = new Set();
  /** The prompts on their way. It stays when this store stops. */
  readonly outbox: PromptOutbox;
  private readonly view: PromptOutboxView;
  /** Edit, steer, and remove for the messages in `queued`. */
  readonly queueActions: QueueActions;
  private readonly attachments = new Map<string, Promise<AttachmentImage>>();
  private readonly listeners = new Set<() => void>();

  private running = false;
  private connecting: Promise<void> | null = null;
  private stream: StreamHandle | null = null;
  /** The frames of `stream` that wait for the next paint. */
  private readonly frames = new PaintBatch<TranscriptFrame>(frames => this.applyFrames(frames));
  private watch: StreamHandle | null = null;
  private stopListening: (() => void) | null = null;
  private poll: ReturnType<typeof setInterval> | null = null;
  private reopenTimer: ReturnType<typeof setTimeout> | null = null;
  private reopenDelay = REOPEN_MIN_MS;
  private readonly summaryReads = new SummaryReads(
    stale => this.fetchSummary(stale),
    () => this.running && this.available()
  );
  private readonly changes = pacedRuns(async () => {
    await this.summaryReads.active;
    await this.readSummary();
  }, CHANGE_PACE);
  private readonly seen = new SeenMark(() => this.deps.api.markSeen(this.ref));
  private feedbackTimer: ReturnType<typeof setTimeout> | null = null;
  private leaving = false;

  constructor(
    private readonly ref: SessionRef,
    private readonly deps: SessionOutboxDeps
  ) {
    this.view = {
      onChange: () => this.publish(),
      onAccepted: () => void this.readSummary(),
      onFeedback: (feedback: SendFeedback | null) => this.showFeedback(feedback),
    };
    this.outbox = sessionOutbox(ref, deps);
    this.queueActions = new QueueActions({ ...deps, ...this.view, ref });
  }

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    if (this.listeners.size === 1) this.start();
    return () => {
      this.listeners.delete(listener);
      if (this.listeners.size === 0) this.stop();
    };
  };

  getSnapshot = () => this.snapshot;

  /** Reads the transcript and opens its stream. A second call joins the first one. */
  connect = (): Promise<void> => {
    this.connecting ??= this.openTranscript().finally(() => {
      this.connecting = null;
    });
    return this.connecting;
  };

  refresh = () => void this.readSummary();

  /** The user archives or deletes the session here, so a "not found" is not news for the screen. */
  setLeaving = (leaving: boolean) => {
    this.leaving = leaving;
  };

  send = (draft: ComposerDraft, options?: SendOptions) => {
    this.clearFeedback();
    this.outbox.add(draft, { ...options, worktreeId: this.currentBinding() });
  };

  private currentBinding() {
    const { summary } = this.snapshot;
    return summary ? (summary.worktree_id ?? null) : undefined;
  }

  /** The user writes the next message, so the result of the last one is old. */
  clearFeedback = () => {
    if (this.snapshot.feedback) this.showFeedback(null);
  };

  retryPrompt = (messageId: string) => this.outbox.retry(messageId, this.currentBinding());

  acceptWorktreeChange(expected: string, updated: SessionSummary, action: "send" | "fork") {
    const current = this.snapshot.summary?.worktree_id;
    if (current && current !== expected) return;
    this.summaryReads.confirm();
    this.publish({ summary: updated, feedback: null });
    if (!updated.worktree_id && action === "send") this.outbox.continueInProject(expected);
  }

  /** Starts a folder check, before the read of the session. */
  checkWorktree = (): WorktreeCheck => ({
    refused: this.outbox.worktreeRefusals(),
    stale: this.summaryReads.stale(),
  });

  /** The computer has the same folder again. Its refused prompts wait for a tap on Retry. */
  acceptWorktreeRestore({ refused, stale }: WorktreeCheck, current: SessionSummary) {
    const bound = this.currentBinding();
    if (!this.running || stale() || (bound !== undefined && bound !== current.worktree_id)) return;
    this.summaryReads.confirm();
    void this.applySummary(current, refused);
  }

  loadOlder = async (): Promise<void> => {
    const next = this.olderPage();
    if (!next || this.snapshot.loadingOlder) return;
    this.publish({ loadingOlder: true, olderFailed: false });
    let olderFailed = false;
    try {
      const { beforeSequence } = next;
      const response = await this.deps.api.transcript(this.ref, { beforeSequence });
      this.frames.drain();
      const current = this.olderPage();
      const same = current?.beforeSequence === beforeSequence;
      // A rewind or a long live turn can change the history during the read.
      if (this.running && this.pages && same && transcriptPageMatchesFence(response, next)) {
        this.setPages({
          pages: [...this.pages.pages, transcriptPageFromResponse(response)],
          pageParams: [...this.pages.pageParams, next],
        });
      }
    } catch {
      // The reader stays at the top of the loaded rows. The next scroll tries again.
      olderFailed = true;
    }
    this.publish({ loadingOlder: false, olderFailed });
  };

  /** Stops the turn (US-015). False when the computer did not get the request. */
  cancelTurn = async (): Promise<boolean> => {
    this.publish({ stopping: true });
    try {
      await this.deps.api.cancelTurn(this.ref);
    } catch {
      this.publish({ stopping: false });
      return false;
    }
    await this.readSummary();
    return true;
  };

  /** Reads each image once while the session is open. */
  loadAttachment = (attachmentId: string): Promise<AttachmentImage> => {
    const known = this.attachments.get(attachmentId);
    if (known) return known;
    const image = this.deps.api.attachmentImage(this.ref, attachmentId);
    this.attachments.set(attachmentId, image);
    image.catch(() => this.attachments.delete(attachmentId));
    return image;
  };

  private start() {
    this.running = true;
    const leaveOutbox = this.outbox.open(this.view);
    const appState = AppState.addEventListener("change", next => {
      if (next !== "active") {
        this.stopPoll();
        return;
      }
      this.startPoll();
      void this.readSummary();
      if (!this.stream) void this.connect();
    });
    this.stopListening = () => {
      appState.remove();
      leaveOutbox();
    };
    this.startPoll();
    void this.connect();
    void this.readSummary();
  }

  private stop() {
    // A waiting frame can confirm a prompt, and the outbox stays after the screen closes.
    this.frames.drain();
    this.running = false;
    this.stopPoll();
    this.stopListening?.();
    this.stopListening = null;
    this.closeStream();
    this.watch?.close();
    this.watch = null;
    this.changes.cancel();
    if (this.feedbackTimer) clearTimeout(this.feedbackTimer);
    this.feedbackTimer = null;
    this.queueActions.reset();
    this.attachments.clear();
    this.pages = undefined;
    this.queue = [];
    this.shown = new Set();
    this.seen.reset();
    this.snapshot = FIRST_SNAPSHOT;
  }

  private startPoll() {
    this.openWatch();
    this.poll ??= setInterval(() => {
      this.openWatch();
      void this.readSummary();
      if (!this.pages) void this.connect();
    }, SUMMARY_POLL_MS);
  }

  private stopPoll() {
    if (this.poll) clearInterval(this.poll);
    this.poll = null;
  }

  // Transcript

  private async openTranscript(): Promise<void> {
    if (!this.available()) return;
    if (!this.pages) {
      if (this.snapshot.status === "unreachable") this.publish({ status: "loading" });
      await this.readTail();
    }
    if (this.running && this.pages) this.openStream();
  }

  /** Reads the newest page and joins it with the loaded ones. */
  private async readTail(): Promise<void> {
    try {
      const response = await this.deps.api.transcript(this.ref);
      if (!this.running) return;
      this.frames.drain();
      this.followMoves(response.entries);
      const entries = shareLoadedEntries(this.pages, response.entries);
      const tail = transcriptPageFromResponse({ ...response, entries });
      this.setPages(reconcileTranscriptTail(this.pages, tail));
    } catch (cause) {
      if (!this.running) return;
      this.refused(cause);
      if (!this.pages && !isSuspended(cause)) this.publish({ status: "unreachable" });
    }
  }

  /** A session that moved away before it was opened. A session that moved here stays open. */
  private followMoves(entries: readonly TranscriptEntry<TranscriptMessage>[]) {
    const moved = entriesSessionMoveEvents(entries)
      .filter(event => event.type === SESSION_MOVED_EVENT_TYPE)
      .at(-1);
    if (moved?.role === "source") this.dispatch({ type: "event", moveEvents: [moved] });
  }

  private openStream() {
    // The computer ends the stream of a stopped session at once. The summary reports its restart.
    if (this.stream || !this.available() || this.snapshot.summary?.state === "stopped") return;
    if (this.reopenTimer) clearTimeout(this.reopenTimer);
    this.reopenTimer = null;
    this.dispatch({ type: "open" });
    const handle: StreamHandle = this.deps.api.openTranscript(
      this.ref,
      transcriptStreamCursor(this.pages),
      {
        onEvent: frame => {
          if (this.stream === handle) this.frames.push(frame);
        },
        onError: error => {
          if (this.stream !== handle || isSuspended(error)) return;
          // The frames came before the error. One of them can end this stream.
          this.frames.drain();
          if (this.stream !== handle) return;
          this.dispatch({ type: "error" });
          // The session can be gone. The stream error alone does not say so.
          void this.readSummary();
        },
        onClose: () => {
          if (this.stream === handle) this.frames.drain();
          if (this.stream !== handle) return;
          this.stream = null;
          this.reopenLater();
        },
      }
    );
    this.stream = handle;
  }

  private closeStream() {
    this.frames.clear();
    if (this.reopenTimer) clearTimeout(this.reopenTimer);
    this.reopenTimer = null;
    this.stream?.close();
    this.stream = null;
  }

  private reopenLater() {
    if (!this.running || !this.available()) return;
    this.dispatch({ type: "error" });
    this.reopenTimer ??= setTimeout(() => {
      this.reopenTimer = null;
      void this.connect();
    }, this.reopenDelay);
    this.reopenDelay = Math.min(this.reopenDelay * 2, REOPEN_MAX_MS);
  }

  private applyFrames(frames: readonly TranscriptFrame[]) {
    const applied = applyTranscriptFrames(this.pages, this.snapshot.stream, frames);
    this.outbox.settle(applied.received);
    if (applied.pages && applied.pages !== this.pages) {
      this.reopenDelay = REOPEN_MIN_MS;
      this.setPages(applied.pages, { stream: applied.stream });
    }
    if (!this.available()) this.closeStream();
    if (!applied.otherHistory) return;
    // Read the history again.
    this.closeStream();
    this.pages = undefined;
    void this.connect();
  }

  private olderPage(): TranscriptPageParam {
    const oldest = this.pages?.pages.at(-1);
    return oldest && nextTranscriptPageParam(oldest);
  }

  private setPages(
    pages: TranscriptPages<TranscriptMessage>,
    change: Partial<SessionSnapshot> = {}
  ) {
    this.pages = pages;
    const entries = flattenTranscriptEntries(pages);
    if (entries !== this.snapshot.entries) {
      this.shown = new Set(
        entries.filter(({ message }) => message.role === "user").map(({ message }) => message.id)
      );
      this.outbox.settle(this.shown);
    }
    this.publish({ ...change, status: "ready", entries, atStart: !this.olderPage() });
  }

  private available(): boolean {
    return this.snapshot.stream.availability.kind === "available";
  }

  private dispatch(action: TranscriptStreamAction) {
    const stream = reduceTranscriptStream(this.snapshot.stream, action);
    if (stream === this.snapshot.stream) return;
    this.publish({ stream });
    if (!this.available()) this.closeStream();
  }

  /** Reports a refusal by the computer. Only "not found" changes what the screen shows. */
  private refused(cause: unknown) {
    if (this.leaving) return;
    // A move that came before the refusal explains it, and names the new computer.
    this.frames.drain();
    const { status, code } = toComputerApiError(cause);
    if (status > 0) this.dispatch({ type: "refused", status, code });
  }

  // Status and queue

  private openWatch() {
    if (this.watch || !this.available()) return;
    const drop = () => {
      if (this.watch !== handle) return;
      this.watch = null;
      handle.close();
    };
    const handle: StreamHandle = this.deps.api.watchList(this.ref.computerId, {
      onEvent: ({ sessionIds }) => {
        // The other sessions of the computer have their own changes.
        if (sessionIds.length > 0 && !sessionIds.includes(this.ref.sessionId)) return;
        this.changes.request();
      },
      onError: error => {
        if (!isSuspended(error)) drop();
      },
      onClose: drop,
    });
    this.watch = handle;
  }

  private readSummary = () => this.summaryReads.request();

  private async fetchSummary(stale: StaleCheck): Promise<void> {
    const queuedBefore = this.outbox.queuedIds();
    const refusedBefore = this.outbox.worktreeRefusals();
    try {
      const [summary, queue] = await Promise.all([
        this.deps.api.get(this.ref),
        // The status matters more than the queue, so a failed read keeps the last queue.
        this.deps.api.queuedPrompts(this.ref).catch(() => null),
      ]);
      // A confirmed folder change came during the read. The next read replaces this old answer.
      if (!this.running || stale()) return;
      // These frames are older than the answer, and a stopped session closes its stream.
      this.frames.drain();
      if (queue) {
        this.queue = queue;
        this.outbox.syncQueue(queue, queuedBefore);
        this.queueActions.sync(queue);
      }
      await this.applySummary(summary, refusedBefore);
    } catch (cause) {
      // The rows stay. The stream reports the connection, and the poll reads the status again.
      if (this.running && !stale()) this.refused(cause);
    }
  }

  private async applySummary(summary: SessionSummary, refusedBefore: WorktreeCheck["refused"]) {
    const wasStopped = this.snapshot.summary?.state === "stopped";
    const restored = this.outbox.syncWorktree(summary, refusedBefore);
    const { feedback, stopping } = this.snapshot;
    this.publish({
      summary,
      stopping: stopping && summary.turn_running,
      feedback: restored && feedback?.rest === "worktree_missing" ? null : feedback,
    });
    this.seen.mark(summary);
    if (summary.state === "stopped" && !wasStopped) {
      this.closeStream();
      if (this.pages) await this.readTail();
    } else if (summary.state !== "stopped" && wasStopped) {
      await this.connect();
    }
  }

  /** A result goes away by itself. A refusal stays until the user acts on it. */
  private showFeedback(feedback: SendFeedback | null) {
    if (this.feedbackTimer) clearTimeout(this.feedbackTimer);
    this.feedbackTimer =
      feedback && feedback.kind !== "refused"
        ? setTimeout(() => this.showFeedback(null), FEEDBACK_MS)
        : null;
    this.publish({ feedback });
    if (feedback?.rest === "worktree_missing") this.refresh();
  }

  private publish(change: Partial<SessionSnapshot> = {}) {
    if (!this.running) return;
    this.snapshot = {
      ...this.snapshot,
      ...change,
      outgoing: this.outbox.outgoing(this.queue),
      queued: this.queueActions.view(this.outbox.queued(this.queue, this.shown)),
    };
    for (const listener of this.listeners) listener();
  }
}
