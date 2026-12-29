import type { Locale } from "@compozy/i18n";
import { mobile_composer_worktree_missing } from "@compozy/i18n/messages/mobile_composer";
import * as m from "@compozy/i18n/messages/mobile_errors";

import { ComputerApiError } from "@/data/api-error";

/** The computer runs a release that does not let a phone use the route. */
const REFUSED_FOR_PHONES = "operation_not_allowed_for_device_kind";
/** Another device changed the labels. The sheet reads them again by itself. */
const STALE_LABELS = "session_label_stale";
/** The session is not stopped, although the phone can show it as stopped. */
const ARCHIVE_NEEDS_STOP = "session_archive_requires_stopped";

export function archiveNeedsStop(cause: unknown): boolean {
  return cause instanceof ComputerApiError && cause.code === ARCHIVE_NEEDS_STOP;
}

/**
 * Why a session verb failed, in one or two sentences. State keeps the cause, and the view asks for
 * the words. The text of the provider and of the computer stays as they sent it.
 */
export function actionFailureReason(cause: unknown, locale: Locale): string {
  // The phone itself failed, for example its clipboard.
  if (!(cause instanceof ComputerApiError)) return m.mobile_errors_try_again({}, { locale });
  const { status, code, reason } = cause;
  if (status === 0) return m.mobile_errors_computer_no_answer({}, { locale });
  if (code === "worktree_missing") return mobile_composer_worktree_missing({}, { locale });
  if (code === REFUSED_FOR_PHONES) return m.mobile_errors_update_computer({}, { locale });
  if (code === "session_not_found") return m.mobile_errors_session_gone({}, { locale });
  if (code === STALE_LABELS) return m.mobile_errors_labels_changed({}, { locale });
  return reason ?? m.mobile_errors_try_again({}, { locale });
}
