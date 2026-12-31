import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";
// Session messages (`_uiux.md` S1–S4): the one wire → view mapping for the
// daemon's typed facts about agent-to-agent messages. Every surface reads these
// view models, never the raw payloads, so the shapes in `_dx.md` change here
// only:
// - `metadata.custom.origin` on a user message (`PromptOriginMeta`, S1), including the
//   `component` origin of a message a card sent (transcript components S5);
// - `metadata.custom.synthetic` with kind `session_reply` on a system message (S2);
// - `metadata.custom.synthetic` with kind `monitor` on a system message (monitor wake);
// - the `data-compozy-session-message` part beside a `compozy__session_prompt` call (S3);
// - `origin` on a queued input (`SessionInputPayload.origin`, S4).
// S1/S4 read the generated `PromptOriginPayload`. The UI transcript's metadata
// and data parts are untyped in the OpenAPI document (`metadata: unknown`), so
// S2/S3 read DTOs that mirror the daemon structs (`transcript.inputUISyntheticMeta`,
// `transcript.UISessionMessagePayload`), checked here once. The reply wake's
// text is daemon-authored and never parsed: identity, outcome, links and the
// answer come only from the typed fields.

import type { PromptOriginPayload, SessionInputPayload } from "../types";
import { isRecord, stringField } from "./timeline-message-parts";

export const SESSION_MESSAGE_PART_NAME = "data-compozy-session-message";
export const SESSION_PROMPT_TOOL_NAME = "compozy__session_prompt";
const ORIGIN_KIND_SESSION = "session";
const ORIGIN_KIND_COMPONENT = "component";
const SYNTHETIC_KIND_SESSION_REPLY = "session_reply";
const SYNTHETIC_KIND_MONITOR = "monitor";
const MONITOR_REASON_PREFIX = "monitor_";

/** Who sent a session message (`PromptOriginMeta`); the daemon stamps it, the client never infers it. */
export interface SessionMessageOrigin {
  sessionId: string;
  workspaceId: string;
  /** Provider mark for the avatar; `null` when the daemon recorded none. */
  agentName: string | null;
  /** The sender's title when it sent; the card shows the current title (Gap 6). */
  titleAtSend: string | null;
  hop: number;
  notifyOnComplete: boolean;
  replyWatchId: string | null;
  /** The message id this one answers (`in_reply_to`); absent when it answers nothing. */
  inReplyTo?: string;
  /** The account ID of the sender's computer; absent for this computer and for a device. */
  computerId?: string;
  /** The computer name when it sent, or the device name when there is no computer ID. */
  computerName?: string;
  /** The profile of the sender on its computer; absent in an older record. */
  profileId?: string;
}

/**
 * How a reply ended (`reason` on the reply wake); `expired` is a watch its TTL
 * released before the target answered. Anything newer reads `unknown`.
 */
export type SessionReplyOutcome =
  | "completed"
  | "failed"
  | "canceled"
  | "dropped"
  | "expired"
  | "unknown";

/** A `session_reply` wake (S2), from `metadata.custom.synthetic`. */
export interface SessionReplyMeta {
  /**
   * Local head reply watch ID (matches the sent card's `reply_watch_id`), or the
   * revision-specific wake event ID on a remote reply whose stable watch ID lives in `watchIds`.
   */
  watchId: string;
  /** True when a follow-up will come for the primary watch (`watchId` locally, or `watchIds[0]` remotely). Absent means final. */
  interim?: boolean;
  /**
   * Every watch ID this wake answers: omitted for a single local watch, a stable singleton
   * for a single remote watch, or all answered watch IDs when multiple watches coalesce.
   */
  watchIds?: readonly string[];
  targetSessionId: string;
  targetWorkspaceId: string;
  targetAgentName: string | null;
  targetTitle?: string;
  computerId?: string;
  computerName?: string;
  outcome: SessionReplyOutcome;
  /** The target's answer (or the error summary when it failed); `""` when the turn left none. */
  text: string;
  truncated: boolean;
}

/**
 * How a sent message actually reached the target: `steer` and `interrupt` only
 * when the daemon reported an interrupt-then-prompt delivery, else `queue` (no
 * chip, Gap 3). A steer to an idle target started directly and reads `queue`.
 */
export type SessionMessageMode = "queue" | "steer" | "interrupt";

/** The call behind a "Sent to" card: in flight, admitted, or refused. */
export type SessionSentCallState = "sending" | "sent" | "failed";

/** The `data-compozy-session-message` part (S3). */
export interface SessionSentMessagePart {
  /** The selector of the call. A name can move to another computer, so it never makes a link. */
  targetComputer?: string;
  /** The computer that got the message and its name then; absent until the result, and in an older record. */
  targetComputerId?: string;
  targetComputerName?: string;
  toolCallId: string;
  targetSessionId: string;
  targetWorkspaceId: string;
  messageId: string | null;
  mode: SessionMessageMode;
  replyWatchId: string | null;
  /** The message id this send answers (`in_reply_to`); absent when it answers nothing. */
  inReplyTo?: string;
  state: SessionSentCallState;
  /** The target is a paused always-on agent: the message waits and arrives on resume (S12). */
  held: boolean;
}

const REPLY_OUTCOMES: ReadonlySet<string> = new Set<SessionReplyOutcome>([
  "completed",
  "failed",
  "canceled",
  "dropped",
  "expired",
  "unknown",
]);

export function sessionMessageMetadata(metadata: unknown): Record<string, unknown> | null {
  if (!isRecord(metadata)) return null;
  return isRecord(metadata.custom) ? metadata.custom : metadata;
}

function trimmedOrNull(value: string | undefined): string | null {
  const text = value?.trim();
  return text ? text : null;
}

/** The generated `PromptOriginMeta` DTO, or `null` when it is absent or not a session origin. */
export function sessionMessageOriginFromPayload(
  origin: PromptOriginPayload | null | undefined
): SessionMessageOrigin | null {
  if (!origin || origin.kind !== ORIGIN_KIND_SESSION) return null;
  const sessionId = origin.session_id?.trim();
  if (!sessionId) return null;
  const inReplyTo = trimmedOrNull(origin.in_reply_to);
  const computerId = trimmedOrNull(origin.computer_id);
  const computerName = trimmedOrNull(origin.computer_name);
  const profileId = trimmedOrNull(origin.profile_id);
  return {
    sessionId,
    workspaceId: origin.workspace_id?.trim() ?? "",
    agentName: trimmedOrNull(origin.agent_name),
    titleAtSend: trimmedOrNull(origin.title_at_send),
    hop: Number.isFinite(origin.hop) ? origin.hop : 0,
    notifyOnComplete: origin.notify_on_complete === true,
    replyWatchId: trimmedOrNull(origin.reply_watch_id),
    ...(inReplyTo ? { inReplyTo } : {}),
    ...(computerId ? { computerId } : {}),
    ...(computerName ? { computerName } : {}),
    ...(profileId ? { profileId } : {}),
  };
}

// UI message metadata is untyped on the wire (`metadata: unknown`): the origin
// key carries the same DTO as the event and queue payloads, checked here once.
function originPayloadFromRecord(value: unknown): PromptOriginPayload | null {
  if (!isRecord(value)) return null;
  const { kind, session_id: sessionId, workspace_id: workspaceId, hop } = value;
  if (typeof kind !== "string" || typeof sessionId !== "string") return null;
  return {
    kind,
    session_id: sessionId,
    workspace_id: typeof workspaceId === "string" ? workspaceId : "",
    hop: typeof hop === "number" ? hop : 0,
    agent_name: stringField(value, "agent_name"),
    title_at_send: stringField(value, "title_at_send"),
    notify_on_complete: value.notify_on_complete === true,
    reply_watch_id: stringField(value, "reply_watch_id"),
    in_reply_to: stringField(value, "in_reply_to"),
    computer_id: stringField(value, "computer_id"),
    computer_name: stringField(value, "computer_name"),
    profile_id: stringField(value, "profile_id"),
  };
}

/** The sender of a user message (S1); `null` for the operator's own prompts. */
export function sessionMessageOrigin(metadata: unknown): SessionMessageOrigin | null {
  return sessionMessageOriginFromPayload(
    originPayloadFromRecord(sessionMessageMetadata(metadata)?.origin)
  );
}

/** Extension notices have no peer session. Never derive the source from the message or its id. */
export function extensionMessageSource(
  metadata: unknown,
  locale: Locale = getLocale()
): string | null {
  const origin = sessionMessageMetadata(metadata)?.origin;
  if (!isRecord(origin) || origin.kind !== "extension") return null;
  const provenance = stringField(origin, "provenance")?.trim();
  const host = provenance?.startsWith("extension:")
    ? provenance.slice("extension:".length).trim()
    : "";
  if (!host || host.startsWith("sha256:")) return m.transcript_status_extension({}, { locale });
  return host === "swarm" ? m.transcript_status_swarm({}, { locale }) : host;
}

/** Older prompts lack an origin. Operator-confirmed component actions also belong to the operator. */
export function isOperatorPrompt(metadata: unknown): boolean {
  const custom = sessionMessageMetadata(metadata);
  if (isRecord(custom?.synthetic) || custom?.synthetic === true || custom?.synthetic_kind)
    return false;
  const origin = custom?.origin;
  if (origin == null) return true;
  return isRecord(origin) && (origin.kind === "operator" || origin.kind === ORIGIN_KIND_COMPONENT);
}

/** The component that sent an operator message through a `prompt_session` action. */
export interface ComponentMessageOrigin {
  /** `component:<component_id>`. */
  provenance: string;
  /** The component title when the operator sent the message, for the "via" label. */
  titleAtSend: string;
}

/**
 * The component origin of a user message (`origin.kind: "component"`); `null` for every other
 * message. The daemon stamps it when the operator confirms a card's `prompt_session` action.
 */
export function componentMessageOrigin(metadata: unknown): ComponentMessageOrigin | null {
  const origin = sessionMessageMetadata(metadata)?.origin;
  if (!isRecord(origin) || origin.kind !== ORIGIN_KIND_COMPONENT) return null;
  const provenance = trimmedOrNull(stringField(origin, "provenance"));
  const titleAtSend = trimmedOrNull(stringField(origin, "title_at_send"));
  if (!provenance) return null;
  return { provenance, titleAtSend: titleAtSend ?? provenance.replace(/^component:/u, "") };
}

/** The sender of a queued input (S4); `null` for operator and other-actor entries. */
export function queuedInputOrigin(input: SessionInputPayload): SessionMessageOrigin | null {
  return sessionMessageOriginFromPayload(input.origin);
}

/**
 * `transcript.inputUISyntheticMeta`: the typed subset of a synthetic wake the
 * UI metadata carries (`metadata.synthetic`). `summary` (the reply text) is
 * projected only for `session_reply`.
 */
interface SessionReplySyntheticPayload {
  kind: string;
  wake_event_id?: string;
  child_session_id?: string;
  child_workspace_id?: string;
  child_agent_name?: string;
  child_computer_id?: string;
  child_computer_name?: string;
  child_title?: string;
  reason?: string;
  /** The reply text, bounded to 12,000 runes by the daemon. */
  summary?: string;
  reply_truncated?: boolean;
  reply_interim?: boolean;
  reply_watch_ids?: string[];
  hop?: number;
}

function stringListField(record: Record<string, unknown>, key: string): string[] | undefined {
  const value = record[key];
  if (!Array.isArray(value)) return undefined;
  const seen = new Set<string>();
  for (const entry of value) {
    if (typeof entry !== "string") continue;
    const trimmed = entry.trim();
    if (trimmed) seen.add(trimmed);
  }
  return seen.size > 0 ? [...seen] : undefined;
}

function replySyntheticPayload(value: unknown): SessionReplySyntheticPayload | null {
  if (!isRecord(value) || value.kind !== SYNTHETIC_KIND_SESSION_REPLY) return null;
  return {
    kind: SYNTHETIC_KIND_SESSION_REPLY,
    wake_event_id: stringField(value, "wake_event_id"),
    child_session_id: stringField(value, "child_session_id"),
    child_workspace_id: stringField(value, "child_workspace_id"),
    child_agent_name: stringField(value, "child_agent_name"),
    child_computer_id: stringField(value, "child_computer_id"),
    child_computer_name: stringField(value, "child_computer_name"),
    child_title: stringField(value, "child_title"),
    reason: stringField(value, "reason"),
    summary: stringField(value, "summary"),
    reply_truncated: value.reply_truncated === true,
    reply_interim: value.reply_interim === true,
    reply_watch_ids: stringListField(value, "reply_watch_ids"),
    hop: typeof value.hop === "number" ? value.hop : undefined,
  };
}

/** The reply wake of a system message (S2); `null` for every other synthetic kind. */
export function sessionReplyMeta(metadata: unknown): SessionReplyMeta | null {
  const synthetic = replySyntheticPayload(sessionMessageMetadata(metadata)?.synthetic);
  if (!synthetic) return null;
  const watchId = trimmedOrNull(synthetic.wake_event_id);
  const targetSessionId = trimmedOrNull(synthetic.child_session_id);
  if (!watchId || !targetSessionId) return null;
  const reason = synthetic.reason?.trim() ?? "";
  return {
    watchId,
    ...(synthetic.reply_interim ? { interim: true } : {}),
    ...(synthetic.reply_watch_ids ? { watchIds: synthetic.reply_watch_ids } : {}),
    targetSessionId,
    targetWorkspaceId: synthetic.child_workspace_id?.trim() ?? "",
    targetAgentName: trimmedOrNull(synthetic.child_agent_name),
    ...(synthetic.child_computer_id ? { computerId: synthetic.child_computer_id.trim() } : {}),
    ...(synthetic.child_computer_name
      ? { computerName: synthetic.child_computer_name.trim() }
      : {}),
    ...(synthetic.child_title ? { targetTitle: synthetic.child_title.trim() } : {}),
    outcome: REPLY_OUTCOMES.has(reason) ? (reason as SessionReplyOutcome) : "unknown",
    text: synthetic.summary?.trim() ?? "",
    truncated: synthetic.reply_truncated === true,
  };
}

/** What a fired session monitor observed (`reason` on the monitor wake, minus `monitor_`). */
export type SessionMonitorWakeReason =
  | "exit"
  | "match"
  | "timeout"
  | "stalled"
  | "timer_elapsed"
  | "terminal_unavailable"
  | "pull_request_changed"
  | "pull_request_merged"
  | "pull_request_closed"
  | "forge_unavailable"
  | "fire_cap_reached"
  | "condition_met"
  | "unknown";

const MONITOR_REASONS: ReadonlySet<string> = new Set<SessionMonitorWakeReason>([
  "exit",
  "match",
  "timeout",
  "stalled",
  "timer_elapsed",
  "terminal_unavailable",
  "pull_request_changed",
  "pull_request_merged",
  "pull_request_closed",
  "forge_unavailable",
  "fire_cap_reached",
  "condition_met",
]);

/** A `monitor` wake: a daemon-owned monitor the agent registered fired and woke this session. */
export interface SessionMonitorWakeMeta {
  monitorId: string;
  /** The agent's own description of what the monitor waited for. */
  description: string;
  reason: SessionMonitorWakeReason;
}

/** The monitor wake of a system message; `null` for every other synthetic kind. */
export function sessionMonitorWakeMeta(metadata: unknown): SessionMonitorWakeMeta | null {
  const synthetic = sessionMessageMetadata(metadata)?.synthetic;
  if (!isRecord(synthetic) || synthetic.kind !== SYNTHETIC_KIND_MONITOR) return null;
  const monitorId = trimmedOrNull(stringField(synthetic, "wake_event_id"));
  if (!monitorId) return null;
  const rawReason = stringField(synthetic, "reason")?.trim() ?? "";
  const reason = rawReason.startsWith(MONITOR_REASON_PREFIX)
    ? rawReason.slice(MONITOR_REASON_PREFIX.length)
    : rawReason;
  return {
    monitorId,
    description: stringField(synthetic, "summary")?.trim() ?? "",
    reason: MONITOR_REASONS.has(reason) ? (reason as SessionMonitorWakeReason) : "unknown",
  };
}

/** `transcript.UISessionMessagePayload`: the `data-compozy-session-message` part. */
interface SessionMessagePartPayload {
  tool_call_id: string;
  target_session_id: string;
  target_workspace_id?: string;
  target_computer?: string;
  target_computer_id?: string;
  target_computer_name?: string;
  message_id?: string;
  /** The requested mode (`queue` · `steer` · `interrupt`). */
  mode?: string;
  /** The result's delivery: `none` · `direct` · `after_turn` · `interrupt_then_prompt` · `queued` · `held`; absent until the call returns. */
  delivery?: string;
  /** How a steer landed: `injected` · `pending_injection` · `interrupt_fallback`. */
  steer_delivery?: string;
  reply_watch_id?: string;
  in_reply_to?: string;
  /** `running` while the call is in flight, `done` once it returned, `error` when it failed. */
  state: string;
}

function sessionMessagePartPayload(data: unknown): SessionMessagePartPayload | null {
  if (!isRecord(data)) return null;
  const toolCallId = stringField(data, "tool_call_id");
  const targetSessionId = stringField(data, "target_session_id");
  if (toolCallId === undefined || targetSessionId === undefined) return null;
  return {
    tool_call_id: toolCallId,
    target_session_id: targetSessionId,
    target_workspace_id: stringField(data, "target_workspace_id"),
    target_computer: stringField(data, "target_computer"),
    target_computer_id: stringField(data, "target_computer_id"),
    target_computer_name: stringField(data, "target_computer_name"),
    message_id: stringField(data, "message_id"),
    mode: stringField(data, "mode"),
    delivery: stringField(data, "delivery"),
    steer_delivery: stringField(data, "steer_delivery"),
    reply_watch_id: stringField(data, "reply_watch_id"),
    in_reply_to: stringField(data, "in_reply_to"),
    state: stringField(data, "state") ?? "",
  };
}

const SENT_CALL_STATE: Record<string, SessionSentCallState> = {
  running: "sending",
  done: "sent",
  error: "failed",
};

const INTERRUPT_THEN_PROMPT = "interrupt_then_prompt";
/** `delivery: held` (`_dx.md`): a lineage target that is paused keeps the message until resume. */
const DELIVERY_HELD = "held";

// The requested mode earns its chip only when the result says the target's
// turn was steered or interrupted; `direct` (idle target), `after_turn` and
// `none` read as plain delivery, and so does a call with no result yet. A steer
// that fell back to interrupt-and-replace reads as Interrupted.
function sentMode(
  mode: string | undefined,
  delivery: string | undefined,
  steerDelivery: string | undefined
): SessionMessageMode {
  if (delivery !== INTERRUPT_THEN_PROMPT) return "queue";
  if (mode === "steer" && steerDelivery === "interrupt_fallback") return "interrupt";
  return mode === "steer" || mode === "interrupt" ? mode : "queue";
}

/** The S3 part, or `null` when the value is not one the card can name. */
export function sessionSentMessagePart(name: string, data: unknown): SessionSentMessagePart | null {
  if (name !== SESSION_MESSAGE_PART_NAME) return null;
  const part = sessionMessagePartPayload(data);
  const targetSessionId = trimmedOrNull(part?.target_session_id);
  if (!part || !targetSessionId) return null;
  const inReplyTo = trimmedOrNull(part.in_reply_to);
  return {
    toolCallId: part.tool_call_id.trim(),
    ...(part.target_computer ? { targetComputer: part.target_computer.trim() } : {}),
    ...(part.target_computer_id ? { targetComputerId: part.target_computer_id.trim() } : {}),
    ...(part.target_computer_name ? { targetComputerName: part.target_computer_name.trim() } : {}),
    targetSessionId,
    targetWorkspaceId: part.target_workspace_id?.trim() ?? "",
    messageId: trimmedOrNull(part.message_id),
    mode: sentMode(part.mode?.trim(), part.delivery?.trim(), part.steer_delivery?.trim()),
    replyWatchId: trimmedOrNull(part.reply_watch_id),
    ...(inReplyTo ? { inReplyTo } : {}),
    // An unknown state from a newer daemon reads as admitted: no spinner it cannot end.
    state: SENT_CALL_STATE[part.state.trim()] ?? "sent",
    held: part.delivery?.trim() === DELIVERY_HELD,
  };
}

/**
 * The message a `compozy__session_prompt` call sent, from its tool arguments: the arguments
 * themselves, or the MCP call envelope `{ server, tool, arguments }` Codex reports.
 */
export function sessionPromptMessageText(args: unknown): string {
  if (!isRecord(args)) return "";
  const direct = stringField(args, "message");
  if (direct !== undefined) return direct;
  return isRecord(args.arguments) ? (stringField(args.arguments, "message") ?? "") : "";
}

/** Providers can reuse a call id in later turns. A legacy part falls back to its own message. */
export function sessionSendKey(turnId: string | undefined, toolCallId: string): string {
  return JSON.stringify([turnId, toolCallId]);
}
