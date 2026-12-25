import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";
import * as core from "@compozy/i18n/messages/web_core";
import { apiErrorMessage } from "@/lib/api-client";
import { errorText, localizedDaemonError } from "@/lib/daemon-error-message";
import { sessionStore } from "../stores/session-store";
import { formatAttachmentSize } from "./attachment-kinds";
import { toast } from "@compozy/ui";

const MAX_REFUSAL_REASON_LENGTH = 400;

/**
 * The daemon refused the prompt before accepting it because the coding agent could not start with
 * the session's new MCP servers. Nothing was recorded, so the draft comes back and sending it
 * again retries the reload; there is no separate retry action.
 */
export const MCP_RELOAD_FAILED_CODE = "session_mcp_reload_failed";
export const SESSION_REBIND_TIMEOUT_CODE = "session_rebind_timeout";
/** The coding agent did not start, so the daemon recorded nothing and sending again is safe. */
const PROVIDER_START_FAILED_CODE = "provider_start_failed";
/** The message names a command or a skill that this session cannot run. */
const COMMAND_UNAVAILABLE_CODE = "command_unavailable";
/** The files of the message do not fit in one message to the coding agent. */
const ATTACHMENTS_TOO_LARGE_CODE = "prompt_attachments_too_large";

/** Reads the visible reason and identifies a rebind failure that preceded prompt admission. */
export function parseSessionPromptRefusal(
  status: number,
  body: string,
  locale: Locale
): { reason: string | null; rebindTimeout: boolean } {
  const trimmed = body.trim();
  if (trimmed.length === 0) return { reason: null, rebindTimeout: false };
  try {
    const payload: unknown = JSON.parse(trimmed);
    if (typeof payload !== "object" || payload === null)
      return { reason: null, rebindTimeout: false };
    const code = "code" in payload ? payload.code : null;
    const rebindTimeout =
      status === 504 &&
      code === SESSION_REBIND_TIMEOUT_CODE &&
      "retryable" in payload &&
      payload.retryable === true;
    const detail = errorText(payload, "error");
    if (detail && (code === MCP_RELOAD_FAILED_CODE || code === SESSION_REBIND_TIMEOUT_CODE)) {
      return { reason: codedRefusalReason(payload, detail, code, locale), rebindTimeout };
    }
    const known = detail
      ? (missingAttachmentReason(detail, locale) ?? localizedRefusalReason(payload, detail, locale))
      : undefined;
    const reason = known ?? apiErrorMessage(payload);
    return { reason: reason ? bounded(reason) : null, rebindTimeout };
  } catch {
    return {
      reason: missingAttachmentReason(trimmed, locale) ?? bounded(trimmed),
      rebindTimeout: false,
    };
  }
}

/** Tells the operator a prompt never became a turn; the draft itself is restored separately. */
export function notifySessionPromptNotSent(
  reason: string | null,
  sessionId: string,
  locale: Locale
): void {
  const sentence =
    reason && !/[\p{Sentence_Terminal}…]\p{Quotation_Mark}*$/u.test(reason) ? `${reason}.` : reason;
  toast.error(
    sentence
      ? m.transcript_status_message_not_sent_sentence_your_draft_was_kept({ sentence }, { locale })
      : m.transcript_status_couldnt_confirm_the_message_was_sent_your_draft({}, { locale }),
    { id: `session-prompt-refusal-${sessionId}` }
  );
}

/** Tells the operator a prompt without an answer waits in its session for Retry. */
export function notifySessionPromptUnconfirmed(sessionId: string, locale: Locale): void {
  toast.error(m.transcript_status_couldnt_confirm_the_message_was_sent_retry({}, { locale }), {
    id: `session-prompt-refusal-${sessionId}`,
  });
}

/** Clears only this session's obsolete refusal after a prompt is accepted. */
export function dismissSessionPromptNotSent(sessionId: string): void {
  toast.dismiss(`session-prompt-refusal-${sessionId}`);
  sessionStore.trigger.composerPromptRefusalDismissed({ sessionId });
}

/** Caps daemon refusal text before presenting it in a notification or chat error. */
function bounded(reason: string): string {
  if (reason.length <= MAX_REFUSAL_REASON_LENGTH) return reason;
  return `${reason.slice(0, MAX_REFUSAL_REASON_LENGTH - 1)}…`;
}

// The daemon's sentence ends by saying the message wasn't sent, then names its error code in
// parentheses. The notice says "not sent" once and never shows the code (it is in `code`).
function codedRefusalReason(body: object, reason: string, code: string, locale: Locale): string {
  // The daemon writes this sentence. Only its cause comes from the provider.
  const summary = localizedDaemonError(code, reason);
  if (summary && summary !== reason) {
    const detail = errorText(body, "provider_error");
    return bounded(
      detail ? core.web_core_error_with_details({ summary, detail }, { locale }) : summary
    );
  }
  return bounded(
    reason
      .replace(new RegExp(`\\s*\\(${code}\\)\\.?$`), "")
      .replace(/\.?\s*Your message wasn't sent\.?$/i, "")
  );
}

/** Localizes a refusal whose code and fields give the complete reason. */
function localizedRefusalReason(payload: object, reason: string, locale: Locale): string | null {
  const code = "code" in payload ? payload.code : null;
  if (code === COMMAND_UNAVAILABLE_CODE) {
    return m.transcript_status_message_uses_an_unavailable_command_or_skill({}, { locale });
  }
  if (code === ATTACHMENTS_TOO_LARGE_CODE) return attachmentsTooLargeReason(payload, locale);
  // Restart guidance keeps the code but replaces the daemon's sentence, so it stays visible as it is.
  if (code !== PROVIDER_START_FAILED_CODE || !reason.endsWith(`(${PROVIDER_START_FAILED_CODE})`)) {
    return null;
  }
  const details = "details" in payload ? payload.details : null;
  const provider =
    typeof details === "object" &&
    details !== null &&
    "provider_name" in details &&
    typeof details.provider_name === "string"
      ? details.provider_name
      : "";
  const cause =
    "provider_error" in payload && typeof payload.provider_error === "string"
      ? payload.provider_error.trim()
      : "";
  if (!provider || !cause) return null;
  return m.transcript_status_provider_could_not_start(
    { provider, reason: bounded(cause) },
    { locale }
  );
}

/** Names the total size of the files and the limit in the units of the reader. */
function attachmentsTooLargeReason(payload: object, locale: Locale): string | null {
  const details = "details" in payload ? payload.details : null;
  if (typeof details !== "object" || details === null) return null;
  const bytes = "bytes" in details ? Number(details.bytes) : Number.NaN;
  const limit = "max_bytes" in details ? Number(details.max_bytes) : Number.NaN;
  if (!Number.isFinite(bytes) || !Number.isFinite(limit)) return null;
  return m.transcript_status_attachments_are_too_large_for_one_message(
    { size: formatAttachmentSize(bytes, locale), limit: formatAttachmentSize(limit, locale) },
    { locale }
  );
}

/** Converts missing attachment diagnostics into recovery guidance for a retained draft. */
function missingAttachmentReason(reason: string, locale: Locale): string | undefined {
  return reason.includes("open prompt attachment") && reason.includes("attachment not found")
    ? m.transcript_status_an_attachment_is_no_longer_available_send_again({}, { locale })
    : undefined;
}
