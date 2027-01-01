import {
  componentMessageOrigin,
  isOperatorPrompt,
  parseSessionMoveArrival,
  queuedInputOrigin,
  type SessionMessageOrigin,
} from "@compozy/client-core/transcript";
import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";
import type { ComputerId } from "@/lib/computer-scope";
import type { SessionInputPayload, SessionInputsResponse } from "../types";
import { attachmentExtensionMark, isImageAttachmentMime } from "./attachment-kinds";
import { sessionAttachmentBytesURL } from "./attachment-url";
import { extensionMessageSource } from "./extension-message-source";

export type QueuedPromptAttachmentPreview =
  | { kind: "image"; url: string }
  | { kind: "file"; mark: string };

export interface QueuedPromptAttachmentSummary {
  fileCount: number;
  imageCount: number;
  preview?: QueuedPromptAttachmentPreview;
}

/** Closed daemon queue status set; the client never adds to it (Part II Key Decision). */
export type QueuedPromptStatus = "queued" | "dispatching" | "sent" | "failed" | "canceled";

/**
 * Who parked the entry when it was not this operator: the daemon's
 * `owner_kind` (goal, coordinator, supervision, …) and its identifier. An
 * operator-owned row carries no owner and no attribution.
 */
export interface QueuedPromptOwner {
  kind: string;
  id: string | null;
}

/** A dispatch refusal can hand the edit to the composer while its origin remains visible. */
export type QueuedPromptEditOutcome =
  | "replaced"
  | { kind: "refused"; message: string; handOff?: () => void }
  | { kind: "failed"; message: string | null };

export interface QueuedPrompt {
  attachments?: QueuedPromptAttachmentSummary;
  /** Daemon wakes merged into this row; absent for every other entry. */
  coalescedWakes?: number;
  id: string;
  mode?: string;
  /** Another actor's entry; `null` for the operator's own rows. */
  owner: QueuedPromptOwner | null;
  /**
   * The session that sent this message (S4); absent for every other entry. Its text is agent-authored: it can be steered or removed, never edited.
   */
  sender?: SessionMessageOrigin;
  /**
   * Run order from the daemon list (1-based): the list arrives in the daemon's
   * dispatch rank (human input first), the same rank `queue_position` reports.
   */
  position: number;
  status?: string;
  text: string;
  /** A hold restricts delivery and mutations without changing the source or cap tier. */
  held?: boolean;
  heldReason?: string;
  /** When a hold ends by itself. Only a provider limit has this time. */
  heldUntil?: string;
  componentTitle?: string;
  steerDelivery?: SessionInputPayload["steer_delivery"];
  syntheticKind?: string;
}

export function queuedPromptAttachmentSummary(
  attachments: SessionInputPayload["attachments"],
  workspaceId: string,
  sessionId: string,
  computerId?: ComputerId,
  locale: Locale = getLocale()
): QueuedPromptAttachmentSummary | undefined {
  if (!attachments || attachments.length === 0) return undefined;

  const first = attachments[0];
  const imageCount = attachments.filter(attachment =>
    isImageAttachmentMime(attachment.mime_type)
  ).length;
  const fileCount = attachments.length - imageCount;
  const imageURL = isImageAttachmentMime(first.mime_type)
    ? sessionAttachmentBytesURL(
        workspaceId,
        sessionId,
        `compozy://session-attachments/${first.id}`,
        computerId
      )
    : null;

  return {
    fileCount,
    imageCount,
    preview: imageURL
      ? { kind: "image", url: imageURL }
      : { kind: "file", mark: attachmentExtensionMark(first.name, first.mime_type, locale) },
  };
}

/**
 * Owner attribution from the daemon's `owner_kind` / `owner_id` pair. An
 * absent or blank kind is the operator's own entry (`null`); `user` reads the
 * same way because the strip never names the operator to themselves.
 */
export function queuedPromptOwner(
  ownerKind: string | null | undefined,
  ownerId: string | null | undefined
): QueuedPromptOwner | null {
  const kind = ownerKind?.trim() ?? "";
  if (kind.length === 0 || kind === "user") return null;
  const id = ownerId?.trim() ?? "";
  return { id: id.length > 0 ? id : null, kind };
}

/** A pending row that still participates in Clear all. */
export function isQueuedPromptMutable(prompt: Pick<QueuedPrompt, "status">): boolean {
  return prompt.status === undefined || prompt.status === "queued";
}

/** Keep queue actions and the composer cap on the same trusted identity. */
export function isOperatorQueuedPrompt(prompt: QueuedPrompt): boolean {
  return prompt.owner === null && !prompt.sender && !prompt.coalescedWakes && !prompt.syntheticKind;
}

/** An edit replaces the complete text, so a message that carries the notice of a move stays as it is. */
export function canEditQueuedPrompt(prompt: QueuedPrompt): boolean {
  return (
    isQueuedPromptMutable(prompt) &&
    isOperatorQueuedPrompt(prompt) &&
    !prompt.held &&
    !prompt.componentTitle &&
    parseSessionMoveArrival(prompt.text) === null
  );
}

export function canSteerQueuedPrompt(prompt: QueuedPrompt): boolean {
  return (
    isQueuedPromptMutable(prompt) &&
    !prompt.owner &&
    !prompt.held &&
    (Boolean(prompt.sender) || isOperatorQueuedPrompt(prompt)) &&
    prompt.mode !== "steer" &&
    prompt.mode !== "interrupt"
  );
}

export function queueDeliveryLabel(
  prompt: QueuedPrompt,
  locale: Locale = getLocale()
): string | null {
  if (prompt.held || !isQueuedPromptMutable(prompt)) return null;
  switch (prompt.steerDelivery) {
    case "pending_boundary":
    case "pending_injection":
      return m.transcript_status_waiting_for_the_current_tool({}, { locale });
    case "after_turn":
      return m.transcript_status_after_this_turn({}, { locale });
    case "interrupt_fallback":
      return m.transcript_status_interrupting({}, { locale });
    default:
      return null;
  }
}

function inputOwner(
  input: SessionInputPayload,
  sender: SessionMessageOrigin | null,
  locale: Locale
): QueuedPromptOwner | null {
  const extension = extensionMessageSource({ origin: input.origin }, locale);
  if (extension) return { kind: "extension", id: extension };
  const owner = queuedPromptOwner(input.owner_kind, input.owner_id);
  if (owner) return owner;
  if (input.synthetic_kind || input.coalesced_wakes || (!sender && !isOperatorPrompt(input))) {
    return { kind: "synthetic", id: null };
  }
  return null;
}

export function queuedWakeLabel(kind: string | undefined, locale: Locale): string {
  switch (kind) {
    case "monitor":
      return m.transcript_status_monitor({}, { locale });
    case "session_reply":
      return m.transcript_status_session_reply({}, { locale });
    case "subagent_wake":
      return m.transcript_status_subagent_update({}, { locale });
    case "session_child":
    case "session_child_settled":
      return m.transcript_status_child_session({}, { locale });
    default:
      return m.transcript_status_system({}, { locale });
  }
}

/**
 * The strip's read model from the daemon queue list, in dispatch order. Every
 * row is a durable entry the daemon accepted; position is its list index and
 * attribution comes from the daemon’s origin, owner and synthetic metadata.
 */
export function queuedPromptsFromInputs(
  inputs: readonly SessionInputPayload[] | undefined,
  workspaceId: string,
  sessionId: string,
  computerId?: ComputerId,
  locale: Locale = getLocale()
): QueuedPrompt[] {
  if (!inputs) return [];
  return inputs.map((input, index) => {
    const attachments = queuedPromptAttachmentSummary(
      input.attachments,
      workspaceId,
      sessionId,
      computerId,
      locale
    );
    const sender = queuedInputOrigin(input);
    const component = componentMessageOrigin(input);
    return {
      id: input.id,
      mode: input.mode,
      owner: inputOwner(input, sender, locale),
      position: index + 1,
      status: input.status,
      text: input.text,
      ...(input.coalesced_wakes ? { coalescedWakes: input.coalesced_wakes } : {}),
      ...(attachments ? { attachments } : {}),
      ...(sender ? { sender } : {}),
      ...(component ? { componentTitle: component.titleAtSend } : {}),
      ...(input.held
        ? { held: true, heldReason: input.held_reason, heldUntil: input.held_until ?? undefined }
        : {}),
      ...(input.steer_delivery ? { steerDelivery: input.steer_delivery } : {}),
      ...(input.synthetic_kind ? { syntheticKind: input.synthetic_kind } : {}),
    };
  });
}

/**
 * Rows counted against `queue.cap`. The cap bounds operator input only: agent
 * messages and daemon wakes hold their own capacity and never refuse the operator.
 */
export function operatorQueuedCount(prompts: readonly QueuedPrompt[]): number {
  return prompts.filter(isOperatorQueuedPrompt).length;
}

/** The row label for merged wakes, whose text is agent-facing. */
export function coalescedWakesLabel(
  wakes: number,
  locale: Locale = getLocale(),
  kind?: string
): string {
  if (kind === "session_child") {
    return m.transcript_status_child_session_updates({ wakes }, { locale });
  }
  return wakes === 1
    ? m.transcript_status_1_monitor_fired({}, { locale })
    : m.transcript_status_monitors_fired({ wakes }, { locale });
}

/**
 * The cap the daemon reports on the queue list (`queue.cap`), the only owner
 * of "full" before any refusal. `null` when the response predates the summary.
 */
export function queueCapFromInputs(response: SessionInputsResponse | undefined): number | null {
  const cap = response?.queue?.cap;
  return typeof cap === "number" && Number.isInteger(cap) && cap > 0 ? cap : null;
}

/**
 * A cache write that changes only the list keeps the daemon's queue summary as
 * it was: the cap is not the client's to invent, and the entry count is
 * reread through the owner's invalidation rather than recounted here.
 */
export function withCachedInputs(
  current: SessionInputsResponse | undefined,
  inputs: SessionInputPayload[]
): SessionInputsResponse {
  return current?.queue !== undefined ? { inputs, queue: current.queue } : { inputs };
}
