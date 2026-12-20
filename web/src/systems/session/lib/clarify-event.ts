import { getLocale, type Locale } from "@compozy/i18n";
import { z } from "zod";

import type { AgentEventPayload } from "@/systems/session/types";

/** The durable `clarify` transcript event type discriminator. */
export const CLARIFY_EVENT_TYPE = "clarify";

const clarifyStatusSchema = z.enum(["pending", "resolved", "timed_out", "canceled"]);

const clarifyItemAnswerSchema = z.object({
  choice: z.number().nullable().optional(),
  choice_indices: z.array(z.number()).optional(),
  text: z.string().optional(),
});

const clarifyAnswerSchema = z.object({
  choice: z.number().nullable().optional(),
  choice_indices: z.array(z.number()).optional(),
  text: z.string().optional(),
  fallback: z.boolean().optional(),
  answers: z.array(clarifyItemAnswerSchema).nullable().optional(),
});

const clarifyItemSchema = z.object({
  question: z.string(),
  description: z.string().optional(),
  choices: z.array(z.string()).nullable().optional(),
  multiple: z.boolean().optional(),
  truncated_choices: z.number().optional(),
});

const clarifyRequestSchema = z.object({
  request_id: z.string().min(1),
  workspace_id: z.string().optional(),
  session_id: z.string().optional(),
  agent_name: z.string().optional(),
  question: z.string(),
  choices: z.array(z.string()).optional(),
  mode: z.string().optional(),
  questions: z.array(clarifyItemSchema).nullable().optional(),
  asked_at: z.string().optional(),
  deadline: z.string().nullable().optional(),
});

/** Canonical `ClarifyEvent` wire shape carried by the `data-compozy-event` clarify payload. */
const clarifyEventSchema = z.object({
  status: clarifyStatusSchema,
  request: clarifyRequestSchema,
  answer: clarifyAnswerSchema.nullish(),
  at: z.string().optional(),
});

export type ClarifyStatus = z.infer<typeof clarifyStatusSchema>;

/** One answer of a questionnaire, in question order: a zero-based choice or written text. */
interface ClarifyEventItemAnswer {
  choice: number | null;
  /** The marked choices of a multiple field, in the order the operator marked them. */
  choice_indices: number[];
  text: string;
}

interface ClarifyEventAnswer extends ClarifyEventItemAnswer {
  fallback: boolean;
  /** A questionnaire's answers, in question order; empty for a single question. */
  answers: ClarifyEventItemAnswer[];
}

/** One question of a questionnaire as the durable event recorded it. */
interface ClarifyEventItem {
  question: string;
  description?: string;
  choices?: string[];
  /** The field is answered with a set of marked choices. */
  multiple?: boolean;
  /** The provider choices dropped before rendering. */
  truncated_choices?: number;
}

export interface ClarifyEventRequest {
  request_id: string;
  workspace_id?: string;
  session_id?: string;
  agent_name?: string;
  /** The single question, or the first title of a questionnaire. */
  question: string;
  choices?: string[];
  /** `blocking` (the default) or `nonblocking`. */
  mode?: string;
  /** A questionnaire's questions; absent for a single question. */
  questions?: ClarifyEventItem[];
  asked_at?: string;
  deadline?: string | null;
}

/**
 * Parsed view of a durable `clarify` transcript event. The pending card renders from the live GET,
 * never from this payload; terminal receipts are truthful historical evidence read from it.
 */
export interface ClarifyEventView {
  status: ClarifyStatus;
  requestId: string;
  request: ClarifyEventRequest;
  answer: ClarifyEventAnswer | null;
  at?: string;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** A `data-compozy-event` payload is a clarification lifecycle event. */
export function isClarifyEventData(value: unknown): value is AgentEventPayload {
  return isRecord(value) && value.type === CLARIFY_EVENT_TYPE;
}

function normalizeAnswer(
  status: ClarifyStatus,
  answer: z.infer<typeof clarifyAnswerSchema> | null | undefined
): ClarifyEventAnswer | null {
  if (status === "pending" || status === "canceled" || !answer) {
    return null;
  }
  return {
    choice: answer.choice ?? null,
    choice_indices: answer.choice_indices ?? [],
    text: answer.text ?? "",
    fallback: answer.fallback ?? false,
    answers: (answer.answers ?? []).map(item => ({
      choice: item.choice ?? null,
      choice_indices: item.choice_indices ?? [],
      text: item.text ?? "",
    })),
  };
}

/**
 * Parse the canonical clarify payload from a `data-compozy-event` part. The backend preserves the
 * `ClarifyEvent` under `data.raw`; we tolerate a top-level shape too. Returns `null` when the payload
 * is not (yet) a parseable clarify event so an unrenderable event degrades to nothing, never a crash.
 * Pending answer controls still read question/choices from the live GET; the durable question is
 * retained only for read-failure recovery, alongside the status, request id, and terminal evidence.
 */
export function parseClarifyEvent(data: AgentEventPayload): ClarifyEventView | null {
  for (const candidate of [data.raw, data]) {
    const parsed = clarifyEventSchema.safeParse(candidate);
    if (!parsed.success) {
      continue;
    }
    const { status, request, answer, at } = parsed.data;
    return {
      status,
      requestId: request.request_id,
      request: {
        request_id: request.request_id,
        workspace_id: request.workspace_id,
        session_id: request.session_id,
        agent_name: request.agent_name,
        question: request.question,
        choices: request.choices,
        ...(request.mode ? { mode: request.mode } : {}),
        ...(request.questions?.length
          ? {
              questions: request.questions.map(item => ({
                question: item.question,
                ...(item.description ? { description: item.description } : {}),
                ...(item.choices?.length ? { choices: item.choices } : {}),
                ...(item.multiple ? { multiple: true } : {}),
                ...(item.truncated_choices ? { truncated_choices: item.truncated_choices } : {}),
              })),
            }
          : {}),
        asked_at: request.asked_at,
        deadline: request.deadline,
      },
      answer: normalizeAnswer(status, answer),
      at,
    };
  }
  return null;
}

/**
 * Static, non-ticking deadline hint (absolute local time). The broker enforces the timeout server
 * side and emits a `timed_out` event; the client never runs a countdown.
 */
export function formatClarifyDeadline(
  deadline: string | null | undefined,
  locale: Locale = getLocale()
): string | null {
  if (!deadline) {
    return null;
  }
  const time = new Date(deadline);
  if (Number.isNaN(time.getTime())) {
    return null;
  }
  return time.toLocaleTimeString(locale, { hour: "numeric", minute: "2-digit" });
}

/**
 * Truthful terminal-answer label: the chosen option text for a resolved choice, the trimmed free
 * text for a resolved answer, or `null` when there is no real answer (timed out / canceled) — never
 * an invented answer.
 */
export function clarifyAnswerLabel(view: ClarifyEventView): string | null {
  const answer = view.answer;
  if (!answer) {
    return null;
  }
  if (answer.choice !== null) {
    const label = view.request.choices?.[answer.choice];
    if (label !== undefined) {
      return label;
    }
  }
  if (answer.choice_indices && answer.choice_indices.length > 0) {
    const labels = [...answer.choice_indices]
      .sort((a, b) => a - b)
      .map(index => view.request.choices?.[index])
      .filter((label): label is string => label !== undefined);
    if (labels.length > 0) {
      // The companion note rides with the marked set, so the receipt shows the
      // whole answer the operator gave.
      const companion = answer.text.trim();
      return companion === "" ? labels.join(", ") : `${labels.join(", ")} ${companion}`;
    }
  }
  const text = answer.text.trim();
  return text === "" ? null : text;
}

/** One question of a terminal clarify event with its truthful answer, for the receipt details. */
export interface ClarifyAnsweredItem {
  /** The wire identity is the request and the immutable position within its ordered batch. */
  id: string;
  question: string;
  answer: string | null;
}

function itemAnswerLabel(
  choices: readonly string[] | undefined,
  answer: { choice: number | null; choice_indices: number[]; text: string } | undefined
): string | null {
  if (!answer) return null;
  if (answer.choice !== null) {
    const label = choices?.[answer.choice];
    if (label !== undefined) return label;
  }
  if (answer.choice_indices.length > 0) {
    const labels = [...answer.choice_indices]
      .sort((a, b) => a - b)
      .map(index => choices?.[index])
      .filter((label): label is string => label !== undefined);
    if (labels.length > 0) {
      const companion = answer.text.trim();
      return companion === "" ? labels.join(", ") : `${labels.join(", ")} ${companion}`;
    }
  }
  const text = answer.text.trim();
  return text === "" ? null : text;
}

/**
 * Every question of a clarify event with its answer label, in question order. A single question
 * yields one row. An unanswered event (timed out, canceled) yields `null` answers, never invented ones.
 */
export function clarifyAnsweredItems(view: ClarifyEventView): ClarifyAnsweredItem[] {
  const questions = view.request.questions ?? [];
  if (questions.length === 0) {
    return [
      { id: view.requestId, question: view.request.question, answer: clarifyAnswerLabel(view) },
    ];
  }
  return questions.map((item, index) => ({
    id: `${view.requestId}:${index}`,
    question: item.question,
    answer: itemAnswerLabel(item.choices, view.answer?.answers[index]),
  }));
}

interface MessageLike {
  content?: unknown;
}

function isClarifyPart(
  part: unknown
): part is Record<string, unknown> & { data: AgentEventPayload } {
  if (!isRecord(part)) return false;
  const isEventPart =
    part.type === "data-compozy-event" || (part.type === "data" && part.name === "compozy-event");
  return isEventPart && isClarifyEventData(part.data);
}

interface ClarifyStatusEntry {
  requestId: string;
  status: ClarifyStatus;
}

const EMPTY_CLARIFY_ENTRIES: readonly ClarifyStatusEntry[] = [];
const EMPTY_CLARIFY_IDS: ReadonlySet<string> = new Set();

// Runtime and durable message content arrays are immutable snapshots; caching per
// content avoids re-running Zod `safeParse` on every historical message per chunk.
const clarifyEntriesByContent = new WeakMap<readonly unknown[], readonly ClarifyStatusEntry[]>();
const pendingClarifyByMessages = new WeakMap<readonly MessageLike[], ReadonlySet<string>>();

function clarifyEntries(content: readonly unknown[]): readonly ClarifyStatusEntry[] {
  const cached = clarifyEntriesByContent.get(content);
  if (cached) return cached;
  let entries: ClarifyStatusEntry[] | null = null;
  for (const part of content) {
    if (!isClarifyPart(part)) continue;
    const view = parseClarifyEvent(part.data);
    if (!view) continue;
    if (entries === null) entries = [];
    entries.push({ requestId: view.requestId, status: view.status });
  }
  const result = entries ?? EMPTY_CLARIFY_ENTRIES;
  clarifyEntriesByContent.set(content, result);
  return result;
}

/**
 * Request ids of clarify asks the transcript still shows as pending, in first-seen order. A
 * later lifecycle event for the same request supersedes the earlier one, so a settled question
 * drops out. Pure derivation over the same message shape the decision dock reads.
 */
export function derivePendingClarifyRequestIds(
  messages: readonly MessageLike[]
): ReadonlySet<string> {
  if (messages.length === 0) return EMPTY_CLARIFY_IDS;
  const cached = pendingClarifyByMessages.get(messages);
  if (cached) return cached;
  const statusByRequest = new Map<string, ClarifyStatus>();
  for (const message of messages) {
    if (!Array.isArray(message.content)) continue;
    for (const entry of clarifyEntries(message.content)) {
      statusByRequest.set(entry.requestId, entry.status);
    }
  }
  if (statusByRequest.size === 0) {
    pendingClarifyByMessages.set(messages, EMPTY_CLARIFY_IDS);
    return EMPTY_CLARIFY_IDS;
  }
  const pending = new Set<string>();
  for (const [requestId, status] of statusByRequest) {
    if (status === "pending") pending.add(requestId);
  }
  const result = pending.size === 0 ? EMPTY_CLARIFY_IDS : pending;
  pendingClarifyByMessages.set(messages, result);
  return result;
}
