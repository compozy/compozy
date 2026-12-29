import {
  createPromptSend,
  failPromptSend,
  retryPromptSend,
  settlePromptSend,
  type PromptSend,
  type PromptSendMode,
  type SendPromptResult,
} from "@compozy/client-core";
import { AppState, type NativeEventSubscription } from "react-native";

import { isSuspended, toComputerApiError } from "@/data/api-error";
import type { QueuedInput, SessionSummary } from "@/data/sessions";

import {
  draftPrompt,
  joinText,
  type ComposerDraft,
  type DraftStorage,
} from "./composer/composer-store";
import { promptPreview, queuedPrompt, type QueuedPrompt } from "./composer/queued-prompts";
import {
  isFinalRefusal,
  refusalFeedback,
  sendFeedback,
  type SendFeedback,
} from "./composer/send-feedback";
import type { OutgoingPrompt } from "./transcript/outgoing-message";

export interface SendOptions {
  worktreeId?: string | null;
  /** The user's explicit choice for a busy session. Without it the computer's default applies. */
  mode?: PromptSendMode;
  /** Takes the draft back after a final refusal. False when the field already has another one. */
  takeBack?(draft: ComposerDraft): boolean;
}

interface OutboxItem {
  send: PromptSend;
  /** Undefined until the first session read. Null means no verified worktree binding. */
  worktreeId?: string | null;
  missingWorktree?: boolean;
  retryOnMissing?: boolean;
  /** Its local images show until the transcript has the message. */
  draft: ComposerDraft;
  takeBack: SendOptions["takeBack"];
  /** The queue of the computer had it at the last read. */
  waiting: boolean;
  /** The same prompt can never go out, so its draft goes back to a composer. */
  refused: boolean;
}

export interface PromptOutboxDeps {
  deliver(send: PromptSend): Promise<SendPromptResult>;
  createId(): string;
  discardImage(uri: string): void;
  /** The typed text of the prompts that the computer did not accept yet, for the next launch. */
  unsent: DraftStorage;
}

/** An open screen of the session. */
export interface PromptOutboxView {
  onChange(): void;
  /** The computer accepted a prompt, so its turn and its queue changed. */
  onAccepted(): void;
  /** What the computer did with a prompt. Null when there is nothing to say. */
  onFeedback(feedback: SendFeedback | null): void;
}

/** A command that the computer runs itself, so no message comes to the transcript. */
function isControl(result: SendPromptResult): boolean {
  return Boolean(result.side || result.goal || result.tool_grant) || result.delivery === "none";
}

/** True until the computer has the prompt. Only these prompts stay when the user leaves. */
function isUnsent({ send, waiting }: OutboxItem): boolean {
  return !waiting && (send.status === "sending" || send.status === "failed");
}

/** The computer refused the prompt, so its text goes back to the composer. */
function isRefused({ send, refused }: OutboxItem): boolean {
  return refused && send.status === "failed";
}

/**
 * The user's prompts between the tap on send and their place in the transcript. A prompt gets its
 * identity once, so a second delivery of the same prompt never starts a second turn (US-014.EC-1).
 * It works without a screen: `session-outbox.ts` keeps one for each session.
 */
export class PromptOutbox {
  private items: OutboxItem[] = [];
  /** Prompts whose delivery stopped because the app went to the background. */
  private readonly interrupted = new Set<string>();
  private foreground: NativeEventSubscription | null = null;
  private readonly views = new Set<PromptOutboxView>();
  /** The text that `deps.unsent` has now. */
  private unsentText = "";

  constructor(private readonly deps: PromptOutboxDeps) {}

  /** Connects a screen. The returned function disconnects it, and the unsent prompts stay. */
  open(view: PromptOutboxView): () => void {
    this.views.add(view);
    return () => {
      this.views.delete(view);
      // The composer closes with its screen, so it cannot take a draft back.
      this.setItems(this.items.map(item => ({ ...item, takeBack: undefined })));
      if (this.views.size === 0) this.drop(item => !isUnsent(item));
    };
  }

  add(draft: ComposerDraft, { mode, takeBack, worktreeId }: SendOptions = {}) {
    const send = createPromptSend(
      { text: draftPrompt(draft), attachments: draft.attachments, mode },
      this.deps.createId
    );
    this.setItems([
      ...this.items,
      { send, draft, takeBack, worktreeId, waiting: false, refused: false },
    ]);
    this.changed();
    void this.deliver(send);
  }

  retry(messageId: string, worktreeId?: string | null) {
    const item = this.find(messageId);
    if (item?.send.status !== "failed") return;
    this.retryItem(item, worktreeId);
  }

  /** A refusal can arrive before, during or after the computer changes folders. */
  continueInProject(expected: string) {
    for (const item of this.items) {
      if (item.worktreeId !== expected || !isUnsent(item)) continue;
      if (item.missingWorktree) this.retryItem(item, null);
      else if (item.send.status === "sending") item.retryOnMissing = true;
    }
  }

  private retryItem(item: OutboxItem, worktreeId?: string | null) {
    const send = retryPromptSend(item.send);
    this.update(send, { worktreeId });
    void this.deliver(send);
  }

  /** Only a read that starts after the refusal can confirm a restore. */
  worktreeRefusals() {
    return new Set(this.items.filter(item => item.missingWorktree).map(item => item.send));
  }

  /** Release a restored prompt for manual retry. A restore is not consent to send it. */
  syncWorktree(summary: SessionSummary, refusedBefore: ReadonlySet<PromptSend>) {
    const { worktree_id: id, worktree_missing: missing } = summary;
    let restored = false;
    for (const item of this.items) {
      // The first detail must confirm a missing binding for a prompt sent before it arrived.
      if (item.worktreeId === undefined) item.worktreeId = missing && id ? id : null;
      if (id && id !== item.worktreeId) item.retryOnMissing = false;
      if (!refusedBefore.has(item.send)) continue;
      if (id && (missing !== false || (item.worktreeId && item.worktreeId !== id))) continue;
      item.missingWorktree = false;
      restored = true;
    }
    return restored;
  }

  /** Gives the refused prompts, with their images, to the composer of a screen that opens. */
  takeRefused(): ComposerDraft[] {
    const refused = this.items.filter(isRefused);
    if (refused.length === 0) return [];
    this.setItems(this.items.filter(item => !isRefused(item)));
    this.changed();
    return refused.map(({ draft }) => draft);
  }

  /** Sends again in the foreground. The user already sent these prompts, so no tap is needed. */
  private resume() {
    this.foreground?.remove();
    this.foreground = null;
    for (const messageId of Array.from(this.interrupted)) {
      this.interrupted.delete(messageId);
      const item = this.find(messageId);
      if (!item) continue;
      const send = retryPromptSend(item.send);
      this.update(send);
      void this.deliver(send);
    }
  }

  /** Drops the prompts that the transcript shows now. */
  settle(shown: ReadonlySet<string>) {
    this.drop(({ send }) => shown.has(send.messageId));
  }

  /** The prompts that wait in the computer's queue, as the phone knows it now. */
  queuedIds(): Set<string> {
    return new Set(
      this.items
        .filter(({ send, waiting }) => waiting || send.status === "queued")
        .map(({ send }) => send.messageId)
    );
  }

  /**
   * Drops a prompt that left the queue: its turn started, or someone removed it on the computer.
   * `queuedBefore` are the prompts that waited when the read began. A later one is not in it yet.
   */
  syncQueue(queue: readonly QueuedInput[], queuedBefore: ReadonlySet<string>) {
    const waiting = new Set(queue.map(input => input.message_id));
    this.drop(({ send }) => queuedBefore.has(send.messageId) && !waiting.has(send.messageId));
    this.setItems(this.items.map(item => ({ ...item, waiting: waiting.has(item.send.messageId) })));
  }

  /** The prompts below the transcript: on their way, or not sent. */
  outgoing(queue: readonly QueuedInput[]): OutgoingPrompt[] {
    const waiting = new Set(queue.map(input => input.message_id));
    return this.items
      .filter(({ send }) => send.status !== "queued" && !waiting.has(send.messageId))
      .map(present);
  }

  /** The prompts above the field: the computer's queue, then the ones that it does not list yet. */
  queued(queue: readonly QueuedInput[], shown: ReadonlySet<string>): QueuedPrompt[] {
    const listed = queue.map(queuedPrompt).filter(({ id }) => !shown.has(id));
    const known = new Set(listed.map(({ id }) => id));
    const fresh = this.items
      .filter(({ send }) => send.status === "queued" && !known.has(send.messageId))
      .map(({ send }): QueuedPrompt => ({
        id: send.messageId,
        entryId: null,
        text: send.text,
        ...promptPreview(send),
        source: null,
        state: null,
        imageCount: send.attachments.length,
        actions: [],
      }));
    return [...listed, ...fresh];
  }

  /** Forgets every prompt and deletes its local images. */
  dispose() {
    this.interrupted.clear();
    this.foreground?.remove();
    this.foreground = null;
    this.drop(() => true);
  }

  private async deliver(send: PromptSend) {
    const id = send.messageId;
    try {
      const result = await this.deps.deliver(send);
      const item = this.find(id);
      // Without a screen there is no row to keep. The next visit reads the prompt from the computer.
      if (item && (isControl(result) || this.views.size === 0)) {
        this.drop(({ send: { messageId } }) => messageId === id);
        this.changed();
      } else if (item) {
        this.update(settlePromptSend(item.send, result));
        this.feedback(sendFeedback(send, result));
      }
      this.views.forEach(view => view.onAccepted());
    } catch (cause) {
      const item = this.find(id);
      if (!item) return;
      if (isSuspended(cause)) {
        this.interrupt(id);
        return;
      }
      const error = toComputerApiError(cause);
      if (item.retryOnMissing && error.code === "worktree_missing") {
        this.retryItem(item, null);
        return;
      }
      const refused = isFinalRefusal(error);
      if (refused && item.takeBack?.(item.draft)) {
        // The composer owns the draft and its images again.
        this.setItems(this.items.filter(other => other !== item));
        this.changed();
      } else {
        this.update(failPromptSend(item.send), {
          refused,
          missingWorktree: error.code === "worktree_missing",
        });
      }
      this.feedback(refusalFeedback(error));
    }
  }

  /** The error can arrive after the app is back. Then no later return would send the prompt. */
  private interrupt(messageId: string) {
    this.interrupted.add(messageId);
    if (AppState.currentState === "active") {
      this.resume();
      return;
    }
    this.foreground ??= AppState.addEventListener("change", state => {
      if (state === "active") this.resume();
    });
  }

  private changed() {
    this.views.forEach(view => view.onChange());
  }

  private feedback(feedback: SendFeedback | null) {
    this.views.forEach(view => view.onFeedback(feedback));
  }

  private find(messageId: string): OutboxItem | undefined {
    return this.items.find(item => item.send.messageId === messageId);
  }

  private update(
    send: PromptSend,
    change: Partial<Pick<OutboxItem, "refused" | "missingWorktree" | "worktreeId">> = {}
  ) {
    this.setItems(
      this.items.map(item =>
        item.send.messageId === send.messageId
          ? {
              ...item,
              send,
              refused: false,
              missingWorktree: false,
              retryOnMissing: false,
              ...change,
            }
          : item
      )
    );
    this.changed();
  }

  /** Only the typed text goes to the disk. A quote is transcript content (Business Rule 35). */
  private setItems(items: OutboxItem[]) {
    this.items = items;
    const text = joinText(...items.filter(isUnsent).map(({ draft }) => draft.text));
    if (text === this.unsentText) return;
    this.unsentText = text;
    this.deps.unsent.write(text);
  }

  private drop(match: (item: OutboxItem) => boolean) {
    const dropped = this.items.filter(match);
    if (dropped.length === 0) return;
    this.setItems(this.items.filter(item => !match(item)));
    for (const { draft } of dropped) draft.imageUris.forEach(this.deps.discardImage);
  }
}

function present({ send, draft, worktreeId, missingWorktree }: OutboxItem): OutgoingPrompt {
  return {
    id: send.messageId,
    text: send.text,
    images: draft.imageUris,
    ...(missingWorktree ? { missingWorktreeId: worktreeId ?? null } : {}),
    // An accepted prompt keeps "Sending…" for the moment before the transcript shows it.
    status: send.status === "failed" ? "failed" : "sending",
  };
}
