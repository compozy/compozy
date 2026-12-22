import {
  createPromptSend,
  failPromptSend,
  retryPromptSend,
  settlePromptSend,
  type PromptSend,
  type PromptSendMode,
  type SendPromptResult,
} from "@compozy/client-core";

import { isSuspended, toComputerApiError } from "@/data/api-error";
import type { QueuedInput } from "@/data/sessions";

import { draftPrompt, type ComposerDraft } from "./composer/composer-store";
import { promptPreview, queuedPrompt, type QueuedPrompt } from "./composer/queued-prompts";
import {
  isFinalRefusal,
  refusalFeedback,
  sendFeedback,
  type SendFeedback,
} from "./composer/send-feedback";
import type { OutgoingPrompt } from "./transcript/outgoing-message";

export interface SendOptions {
  /** The user's explicit choice for a busy session. Without it the computer's default applies. */
  mode?: PromptSendMode;
  /** Takes the draft back after a final refusal. False when the field already has another one. */
  takeBack?(draft: ComposerDraft): boolean;
}

interface OutboxItem {
  send: PromptSend;
  /** Its local images show until the transcript has the message. */
  draft: ComposerDraft;
  takeBack: SendOptions["takeBack"];
  /** The queue of the computer had it at the last read. */
  waiting: boolean;
}

export interface PromptOutboxDeps {
  deliver(send: PromptSend): Promise<SendPromptResult>;
  createId(): string;
  discardImage(uri: string): void;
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

/**
 * The user's prompts between the tap on send and their place in the transcript. A prompt gets its
 * identity once, so a second delivery of the same prompt never starts a second turn (US-014.EC-1).
 */
export class PromptOutbox {
  private items: OutboxItem[] = [];
  /** Prompts whose delivery stopped because the app went to the background. */
  private readonly interrupted = new Set<string>();

  constructor(private readonly deps: PromptOutboxDeps) {}

  add(draft: ComposerDraft, { mode, takeBack }: SendOptions = {}) {
    const send = createPromptSend(
      { text: draftPrompt(draft), attachments: draft.attachments, mode },
      this.deps.createId
    );
    this.items = [...this.items, { send, draft, takeBack, waiting: false }];
    this.deps.onChange();
    void this.deliver(send);
  }

  retry(messageId: string) {
    const item = this.find(messageId);
    if (item?.send.status !== "failed") return;
    const send = retryPromptSend(item.send);
    this.update(send);
    void this.deliver(send);
  }

  /** The app is in the foreground again. The user already sent these prompts, so no tap is needed. */
  resume() {
    for (const messageId of [...this.interrupted]) {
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
    this.items = this.items.map(item => ({ ...item, waiting: waiting.has(item.send.messageId) }));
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

  /** Deletes the local images of every prompt. */
  dispose() {
    this.interrupted.clear();
    this.drop(() => true);
  }

  private async deliver(send: PromptSend) {
    const id = send.messageId;
    try {
      const result = await this.deps.deliver(send);
      const item = this.find(id);
      if (item && isControl(result)) {
        this.drop(({ send: { messageId } }) => messageId === id);
        this.deps.onChange();
      } else if (item) {
        this.update(settlePromptSend(item.send, result));
        this.deps.onFeedback(sendFeedback(send, result));
      }
      this.deps.onAccepted();
    } catch (cause) {
      const item = this.find(id);
      if (!item) return;
      if (isSuspended(cause)) {
        this.interrupted.add(id);
        return;
      }
      const error = toComputerApiError(cause);
      if (isFinalRefusal(error) && item.takeBack?.(item.draft)) {
        // The composer owns the draft and its images again.
        this.items = this.items.filter(other => other !== item);
        this.deps.onChange();
      } else {
        this.update(failPromptSend(item.send));
      }
      this.deps.onFeedback(refusalFeedback(error));
    }
  }

  private find(messageId: string): OutboxItem | undefined {
    return this.items.find(item => item.send.messageId === messageId);
  }

  private update(send: PromptSend) {
    this.items = this.items.map(item =>
      item.send.messageId === send.messageId ? { ...item, send } : item
    );
    this.deps.onChange();
  }

  private drop(match: (item: OutboxItem) => boolean) {
    const dropped = this.items.filter(match);
    if (dropped.length === 0) return;
    this.items = this.items.filter(item => !match(item));
    for (const { draft } of dropped) draft.imageUris.forEach(this.deps.discardImage);
  }
}

function present({ send, draft }: OutboxItem): OutgoingPrompt {
  return {
    id: send.messageId,
    text: send.text,
    images: draft.imageUris,
    // An accepted prompt keeps "Sending…" for the moment before the transcript shows it.
    status: send.status === "failed" ? "failed" : "sending",
  };
}
