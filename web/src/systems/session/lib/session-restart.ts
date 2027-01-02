import { restartReason, type RestartReason } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";

import type { SessionPayload } from "../types";

type Message = (inputs: Record<string, never>, options: { locale: Locale }) => string;

const REASONS: Record<RestartReason, Message> = {
  interruption_too_old: m.session_status_restart_interruption_too_old,
  operator_stop: m.session_status_restart_operator_stop,
  crash_loop: m.session_status_restart_crash_loop,
  attempt_limit: m.session_status_restart_attempt_limit,
  disabled: m.session_status_restart_disabled,
  archived: m.session_status_restart_archived,
  permissions_changed: m.session_status_restart_permissions_changed,
  directory_missing: m.session_status_restart_directory_missing,
  worktree_missing: m.session_status_restart_worktree_missing,
  provider_unavailable: m.session_status_restart_provider_unavailable,
  question_expired: m.session_status_restart_question_expired,
  continuation_failed: m.session_status_restart_continuation_failed,
  unknown: m.session_status_restart_unknown,
};

/** One short phrase about why an interrupted session did not continue. */
export function restartReasonPhrase(
  restart: NonNullable<SessionPayload["restart"]>,
  locale: Locale
): string {
  return REASONS[restartReason(restart.reason)]({}, { locale });
}
