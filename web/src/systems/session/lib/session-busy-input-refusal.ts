import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/composer_states";
import { SessionApiError } from "../adapters/session-api-errors";
import { isSendAcknowledgmentLost } from "./session-unconfirmed-send";

/**
 * Closed set of reasons a send does not go out. Daemon codes keep their
 * `_dx.md` spelling; the client-only reasons (`send_in_flight`, `disconnected`,
 * `not_delivered`) name gates the browser applies before or instead of a daemon answer.
 */
export type SessionBusyInputRefusalCode =
  | "active_turn_mismatch"
  | "turn_ended"
  | "session_not_promptable"
  | "steer_attachments_unsupported"
  | "queue_full"
  | "entry_dispatching"
  | "send_conflict"
  | "input_agent_authored"
  | "send_in_flight"
  | "disconnected"
  | "not_delivered";

export interface SessionBusyInputRefusal {
  code: SessionBusyInputRefusalCode;
  /** The daemon's own sentence when it sent one; used by `not_delivered`. */
  message: string | null;
  /** The turn the daemon reports as active after a strict-fence refusal. */
  currentTurnId: string | null;
  /** How many files the refused draft carried (steer refusals name them). */
  attachmentCount: number;
  /** The cap a `queue_full` refusal named; `null` for every other reason. */
  queueCap: number | null;
}

/** Thrown by busy-input gates and mapped from daemon refusals; the draft is never consumed. */
export class SessionBusyInputRefusalError extends Error {
  readonly refusal: SessionBusyInputRefusal;

  constructor(refusal: Partial<SessionBusyInputRefusal> & Pick<SessionBusyInputRefusal, "code">) {
    const resolved: SessionBusyInputRefusal = {
      attachmentCount: refusal.attachmentCount ?? 0,
      code: refusal.code,
      currentTurnId: refusal.currentTurnId ?? null,
      message: refusal.message ?? null,
      queueCap: refusal.queueCap ?? null,
    };
    super(describeSessionBusyInputRefusal(resolved, getLocale()));
    this.name = "SessionBusyInputRefusalError";
    this.refusal = resolved;
  }
}

const DAEMON_REFUSAL_CODES: ReadonlySet<string> = new Set([
  "active_turn_mismatch",
  "session_not_promptable",
  "steer_attachments_unsupported",
  "queue_full",
  "entry_dispatching",
  "send_conflict",
  "input_agent_authored",
]);

function isDaemonRefusalCode(code: string): code is SessionBusyInputRefusalCode {
  return DAEMON_REFUSAL_CODES.has(code);
}

function isAbortError(error: unknown): boolean {
  return (
    typeof error === "object" && error !== null && "name" in error && error.name === "AbortError"
  );
}

/**
 * Classifies a failed busy send. Aborts (owner replaced) yield `null` — nothing
 * to report; every other failure becomes a refusal so the composer states the
 * reason instead of a silent no-op (US-004.AC-3).
 */
export function sessionBusyInputRefusalFromError(
  error: unknown,
  context: { attachmentCount?: number } = {}
): SessionBusyInputRefusal | null {
  if (isAbortError(error)) return null;
  if (error instanceof SessionBusyInputRefusalError) {
    return {
      ...error.refusal,
      attachmentCount: context.attachmentCount ?? error.refusal.attachmentCount,
    };
  }
  const attachmentCount = context.attachmentCount ?? 0;
  if (error instanceof SessionApiError && error.code !== null && isDaemonRefusalCode(error.code)) {
    const currentTurnId = error.currentTurnId;
    // A fence refusal with no live turn means the turn settled: send normally.
    const code: SessionBusyInputRefusalCode =
      error.code === "active_turn_mismatch" && currentTurnId === null ? "turn_ended" : error.code;
    return {
      attachmentCount,
      code,
      currentTurnId,
      message: error.message,
      queueCap: error.queueCap,
    };
  }
  const message = error instanceof Error && error.message.trim().length > 0 ? error.message : null;
  return { attachmentCount, code: "not_delivered", currentTurnId: null, message, queueCap: null };
}

/** A queue action mutates an existing entry. A refusal says nothing about a new send or draft. */
export function describeQueuedPromptRefusal(
  error: unknown,
  action: "edit" | "steer" | "remove",
  locale: Locale
): string | null {
  if (!(error instanceof SessionApiError)) return null;
  if (error.status === 404)
    return m.composer_states_this_queue_item_is_no_longer_available({}, { locale });
  if (error.status !== 409) return null;
  switch (error.code) {
    case "entry_terminal":
      return m.composer_states_this_message_is_no_longer_in_the_queue({}, { locale });
    case "entry_dispatching":
      return m.composer_states_this_message_is_already_sending({}, { locale });
    case "input_held":
      return m.composer_states_this_message_is_held_until_the_agent_resumes({}, { locale });
    case "input_protected":
      return m.composer_states_this_automated_message_cant_be_edited_or_steered({}, { locale });
    case "input_agent_authored":
      if (action === "steer")
        return m.composer_states_you_can_only_steer_the_original_message({}, { locale });
      return action === "edit"
        ? m.composer_states_you_cant_edit_this_message({}, { locale })
        : null;
    default:
      return null;
  }
}

/** The plain sentence the composer shows; the code rides beside it as mono. */
export function describeSessionBusyInputRefusal(
  refusal: SessionBusyInputRefusal,
  locale: Locale = getLocale()
): string {
  switch (refusal.code) {
    case "active_turn_mismatch":
      return m.composer_states_not_sent_the_turn_changed_before_this_went({}, { locale });
    case "turn_ended":
      return m.composer_states_not_sent_the_turn_ended_send_it_normally({}, { locale });
    case "session_not_promptable":
      return m.composer_states_not_sent_this_session_is_stopped_resume_it({}, { locale });
    case "steer_attachments_unsupported": {
      const files =
        refusal.attachmentCount === 1
          ? m.composer_states_the_file({}, { locale })
          : m.composer_states_the_attachment_count_files(
              {
                attachment_count: refusal.attachmentCount,
              },
              { locale }
            );
      return m.composer_states_not_sent_this_server_doesnt_support_files_in({ files }, { locale });
    }
    case "queue_full":
      return refusal.queueCap
        ? m.composer_states_not_queued_the_queue_is_full_queue_cap(
            {
              queue_cap: refusal.queueCap,
              queue_cap1: refusal.queueCap,
            },
            { locale }
          )
        : m.composer_states_not_queued_the_queue_is_full_steer_or({}, { locale });
    case "entry_dispatching":
      return m.composer_states_that_one_is_already_sending_your_edit_is({}, { locale });
    case "send_conflict":
      return m.composer_states_not_sent_this_message_changed_while_it_was({}, { locale });
    case "input_agent_authored":
      return m.composer_states_you_cant_edit_this_message({}, { locale });
    case "send_in_flight":
      return m.composer_states_not_sent_another_send_is_still_in_flight({}, { locale });
    case "disconnected":
      return m.composer_states_not_sent_youre_disconnected_right_now_your_draft({}, { locale });
    case "not_delivered":
      return refusal.message
        ? m.composer_states_not_sent_message({ message: refusal.message }, { locale })
        : m.composer_states_not_sent_compozy_os_didnt_answer_your_draft({}, { locale });
  }
}

/**
 * What a failed busy send is, truthfully. A refusal is a proven non-delivery:
 * a client gate that never let the request leave, or the daemon's own answer
 * (a 4xx). Anything else — a transport failure, a 5xx, an unknown error — left
 * admission unknown: the daemon may have accepted the send before the answer
 * was lost, so the composer must not say "Not sent"; the retained identity in
 * the queue strip is the truth and Retry replays it (US-007). Aborts are `null`.
 */
export type SessionBusyInputFailure =
  | { kind: "refusal"; refusal: SessionBusyInputRefusal }
  | { kind: "unconfirmed"; message: string | null };

export function classifySessionBusyInputFailure(
  error: unknown,
  context: { attachmentCount?: number } = {}
): SessionBusyInputFailure | null {
  if (isAbortError(error)) return null;
  const proven = error instanceof SessionBusyInputRefusalError || !isSendAcknowledgmentLost(error);
  if (proven) {
    const refusal = sessionBusyInputRefusalFromError(error, context);
    return refusal ? { kind: "refusal", refusal } : null;
  }
  const message = error instanceof Error && error.message.trim().length > 0 ? error.message : null;
  return { kind: "unconfirmed", message };
}

/** The composer's line for a send whose acknowledgment was lost; the strip row carries Retry. */
export function describeSessionBusyInputUnconfirmed(
  message: string | null,
  locale: Locale = getLocale()
): string {
  const browserError =
    !message ||
    /^(Failed to fetch|NetworkError when attempting to fetch resource|Load failed)\.?$/iu.test(
      message.trim()
    );
  const detail = browserError ? m.composer_states_compozy_os_didnt_answer({}, { locale }) : message;
  return m.composer_states_not_confirmed_detail_retry_replays_the_same_message(
    { detail },
    { locale }
  );
}
