/**
 * Idempotent prompt send (Business Rule 23, US-014). A prompt gets its idempotency key and message
 * ID once, when the user taps send. Every retry reuses both, so a send that reached the computer
 * before the network failed never creates a second prompt (US-014.EC-1).
 */
import type { components } from "@compozy/client";

export type SendPromptRequest = components["schemas"]["SendPromptRequest"];
export type SendPromptResult = components["schemas"]["SendPromptResultPayload"];
export type PromptAttachmentRef = components["schemas"]["PromptAttachmentRef"];

/**
 * Headers for the prompt route. Without `Accept: application/json` the computer answers a prompt to
 * an idle session with the turn's event stream, so there is no `SendPromptResult` to settle.
 */
export const PROMPT_SEND_HEADERS = { Accept: "application/json" } as const;

/** What a prompt does to the running turn: wait for its end, join it, or replace it. */
export type PromptSendMode = "queue" | "steer" | "interrupt";

export type PromptSendStatus = "sending" | "failed" | "queued" | "sent";

export interface PromptSend {
  readonly messageId: string;
  readonly idempotencyKey: string;
  readonly text: string;
  readonly attachments: readonly PromptAttachmentRef[];
  /**
   * The user's explicit choice for a busy session. Null leaves it to the computer's default
   * (`session.busy_input.default_mode`), which also starts a stopped session again.
   */
  readonly mode: PromptSendMode | null;
  readonly status: PromptSendStatus;
  /** Number of send attempts, the first one included. */
  readonly attempts: number;
  /** The computer's queue position while `queued` (US-014.AC-2). */
  readonly queuePosition: number | null;
}

/** The composer can send when it has text or at least one attachment (US-014.EC-2, Decision D8). */
export function canSendPrompt(text: string, attachments: readonly unknown[] = []): boolean {
  return text.trim().length > 0 || attachments.length > 0;
}

/** Starts a send at the user's tap: the only moment a new identity is minted. */
export function createPromptSend(
  input: {
    readonly text: string;
    readonly attachments?: readonly PromptAttachmentRef[];
    readonly mode?: PromptSendMode | null;
  },
  createId: () => string
): PromptSend {
  return {
    messageId: createId(),
    idempotencyKey: createId(),
    text: input.text,
    attachments: input.attachments ?? [],
    mode: input.mode ?? null,
    status: "sending",
    attempts: 1,
    queuePosition: null,
  };
}

/** A retry after a failed attempt: same message ID, idempotency key, and mode, one more attempt. */
export function retryPromptSend(send: PromptSend): PromptSend {
  return { ...send, status: "sending", attempts: send.attempts + 1 };
}

export function failPromptSend(send: PromptSend): PromptSend {
  return { ...send, status: "failed" };
}

/**
 * Applies the computer's result. A replay of an earlier attempt (`replayed: true`) is the same
 * prompt; a result for another send is ignored. The match uses the idempotency key because every
 * result has it, while a `/side` result has no message ID.
 */
export function settlePromptSend(send: PromptSend, result: SendPromptResult): PromptSend {
  if (result.idempotency_key !== send.idempotencyKey) return send;
  const queued = result.disposition === "queued";
  return {
    ...send,
    status: queued ? "queued" : "sent",
    queuePosition: queued ? result.queue_position : null,
  };
}

/**
 * The request body. A phone sends only the fields in the mobile operation set: text, message
 * identity, idempotency, image attachment refs, and the busy mode (`_dx.md` § Mobile Operation Set).
 */
export function promptSendBody(send: PromptSend): SendPromptRequest {
  return {
    message: send.text,
    message_id: send.messageId,
    idempotency_key: send.idempotencyKey,
    ...(send.mode ? { mode: send.mode } : {}),
    ...(send.attachments.length > 0 ? { attachments: [...send.attachments] } : {}),
  };
}
