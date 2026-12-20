import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_management";
/**
 * Plain-language operator copy, eligibility, and error mapping helpers for
 * session checkpoint rewind (`COPY.md`, `_dx.md`, `_uiux.md`).
 */
import { SessionApiError } from "../adapters/session-api-errors";
import {
  isAuthoritativeRewindRefusal,
  isSessionNotFoundRewindError,
} from "../adapters/session-rewind-api";
import type { SessionPayload } from "../types";
import { sessionMoveIsSealed } from "./session-move-state";
import type { SessionRewindErrorState } from "./session-rewind-types";

export { ineligibleRewindMessage, shortCommitSha } from "./session-rewind-view-copy";

/**
 * Client-side mirror of daemon rewind eligibility (`_spec.md` Business Rule 2).
 * Returns plain-language refusal copy when ineligible, or `null` when eligible.
 */
export function sessionRewindRefusal(
  session: Pick<SessionPayload, "archived_at" | "computer_move" | "lineage" | "type">,
  options: { hasLiveGoal?: boolean } = {},
  locale: Locale = getLocale()
): string | null {
  if (session.archived_at !== null) {
    return m.session_management_unarchive_this_session_before_rewinding({}, { locale });
  }
  if (sessionMoveIsSealed(session.computer_move)) {
    return m.session_management_this_session_moved_to_another_computer({}, { locale });
  }
  if (
    (session.type ?? "user") !== "user" ||
    session.lineage?.kind === "spawn" ||
    options.hasLiveGoal === true
  ) {
    return m.session_management_managed_sessions_cannot_be_rewound({}, { locale });
  }
  return null;
}

export function canRewindSession(
  session: Pick<SessionPayload, "archived_at" | "computer_move" | "lineage" | "type">,
  options: { hasLiveGoal?: boolean } = {},
  locale: Locale = getLocale()
): boolean {
  return sessionRewindRefusal(session, options, locale) === null;
}

/**
 * Matches `/rewind` with optional trailing search query in the composer.
 */
export function parseRewindCommand(text: string): { query: string } | null {
  const match = /^\/rewind(?:\s+([\s\S]*))?$/.exec(text.trim());
  if (!match) return null;
  return { query: (match[1] ?? "").trim() };
}

/** Compact relative age label for checkpoint rows (`just now`, `2m ago`, `3h ago`, `2d ago`). */
export function formatCheckpointRelativeTime(
  isoTimestamp: string,
  nowMs = Date.now(),
  locale: Locale = getLocale()
): string {
  const parsed = Date.parse(isoTimestamp);
  if (Number.isNaN(parsed)) return "";
  const diffSeconds = Math.max(0, Math.floor((nowMs - parsed) / 1000));
  if (diffSeconds < 45) return m.session_management_just_now({}, { locale });
  const minutes = Math.floor(diffSeconds / 60);
  if (minutes < 60) return m.session_management_minutes_m_ago({ minutes }, { locale });
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return m.session_management_hours_h_ago({ hours }, { locale });
  const days = Math.floor(hours / 24);
  return m.session_management_days_d_ago({ days }, { locale });
}

const FILE_ONLY_FALLBACK_CODES: ReadonlySet<string> = new Set([
  "rewind_plan_changed",
  "rewind_shared_workspace",
  "rewind_files_unavailable",
  "rewind_checkout_mismatch",
  "rewind_checkout_unavailable",
  "rewind_skipped_path_conflict",
  "rewind_recovery_incomplete",
  "rewind_recovery_changed",
  "remote_scope_required",
]);

function nonBlankDetail(
  details: Readonly<Record<string, string>> | null,
  key: string
): string | undefined {
  const raw = details?.[key];
  return typeof raw === "string" && raw.trim().length > 0 ? raw : undefined;
}

/** Maps a preview or commit failure into a structured dialog alert state. */
export function mapRewindErrorToState(
  error: unknown,
  options: { attemptLocked: boolean; mode: "files" | "conversation" },
  locale: Locale = getLocale()
): SessionRewindErrorState {
  if (error instanceof SessionApiError) {
    const isNotFound = isSessionNotFoundRewindError(error);
    const code = isNotFound ? "session_not_found" : (error.code ?? "unknown");
    const authoritative = isAuthoritativeRewindRefusal(error, {
      hasLockedAttempt: options.attemptLocked,
    });
    const attemptLocked = options.attemptLocked && !authoritative;
    if (attemptLocked) {
      return {
        code,
        title: m.session_management_rewind_outcome_unconfirmed({}, { locale }),
        description:
          error.message ||
          m.session_management_could_not_confirm_whether_the_rewind_completed_try({}, { locale }),
        canSwitchToConversationOnly: false,
        attemptLocked: true,
        blocksConfirm: true,
      };
    }

    const canSwitchToConversationOnly =
      options.mode === "files" &&
      (FILE_ONLY_FALLBACK_CODES.has(code) ||
        (code === "rewind_file_restore_failed" && error.details?.rolled_back === "true"));

    switch (code) {
      case "session_not_found":
        return {
          code,
          title: m.session_management_session_not_found({}, { locale }),
          description: m.session_management_this_session_is_no_longer_available({}, { locale }),
          canSwitchToConversationOnly: false,
          attemptLocked: false,
          blocksConfirm: true,
        };
      case "rewind_target_not_found":
        return {
          code,
          title: m.session_management_checkpoint_no_longer_available({}, { locale }),
          description:
            error.message ||
            m.session_management_checkpoint_message_not_found_in_this_session({}, { locale }),
          canSwitchToConversationOnly: false,
          attemptLocked: false,
          blocksConfirm: true,
        };
      case "rewind_plan_changed": {
        const recoveryCheckoutRoot = nonBlankDetail(error.details, "recovery_checkout_root");
        const recoveryToken = nonBlankDetail(error.details, "recovery_token");
        const isRecoveryDrift = Boolean(recoveryToken);
        return {
          code,
          title: isRecoveryDrift
            ? m.session_management_checkout_recovery_state_changed({}, { locale })
            : m.session_management_workspace_files_changed_since_the_preview({}, { locale }),
          description:
            error.message ||
            (isRecoveryDrift
              ? m.session_management_interrupted_file_recovery_records_changed_for_this_checkout(
                  {},
                  { locale }
                )
              : m.session_management_workspace_files_changed_since_the_preview_refresh_the(
                  {},
                  { locale }
                )),
          canSwitchToConversationOnly: options.mode === "files",
          attemptLocked: false,
          ...(isRecoveryDrift ? { canRecoverCheckout: true } : {}),
          ...(recoveryCheckoutRoot ? { recoveryCheckoutRoot } : {}),
          ...(recoveryToken ? { recoveryToken } : {}),
          blocksConfirm: true,
        };
      }
      case "rewind_fence_conflict":
        return {
          code,
          title: m.session_management_the_conversation_changed({}, { locale }),
          description:
            error.message ||
            m.session_management_the_conversation_changed_refresh_and_try_again({}, { locale }),
          canSwitchToConversationOnly: false,
          attemptLocked: false,
          blocksConfirm: true,
        };
      case "rewind_stop_timeout":
        return {
          code,
          title: m.session_management_the_active_turn_did_not_stop_in_time({}, { locale }),
          description:
            error.message ||
            m.session_management_the_active_turn_did_not_stop_in_time_2({}, { locale }),
          canSwitchToConversationOnly: false,
          attemptLocked: false,
          blocksConfirm: true,
        };
      case "rewind_recovery_incomplete": {
        const recoveryCheckoutRoot = nonBlankDetail(error.details, "recovery_checkout_root");
        const recoveryToken = nonBlankDetail(error.details, "recovery_token");
        return {
          code,
          title: m.session_management_previous_file_restore_needs_recovery({}, { locale }),
          description:
            error.message ||
            m.session_management_a_previous_file_restore_did_not_finish_recovering({}, { locale }),
          canSwitchToConversationOnly: options.mode === "files",
          attemptLocked: false,
          canRecoverCheckout: true,
          ...(recoveryCheckoutRoot ? { recoveryCheckoutRoot } : {}),
          ...(recoveryToken ? { recoveryToken } : {}),
          blocksConfirm: true,
        };
      }
      case "rewind_recovery_changed": {
        const recoveryCheckoutRoot = nonBlankDetail(error.details, "recovery_checkout_root");
        const recoveryToken = nonBlankDetail(error.details, "recovery_token");
        return {
          code,
          title: m.session_management_checkout_recovery_state_changed({}, { locale }),
          description:
            error.message ||
            m.session_management_interrupted_file_recovery_records_changed_for_this_checkout(
              {},
              { locale }
            ),
          canSwitchToConversationOnly: options.mode === "files",
          attemptLocked: false,
          canRecoverCheckout: true,
          ...(recoveryCheckoutRoot ? { recoveryCheckoutRoot } : {}),
          ...(recoveryToken ? { recoveryToken } : {}),
          blocksConfirm: true,
        };
      }
      case "rewind_file_restore_failed": {
        const rolledBack = error.details?.rolled_back === "true";
        return {
          code,
          title: rolledBack
            ? m.session_management_could_not_restore_workspace_files({}, { locale })
            : m.session_management_rewind_outcome_unconfirmed({}, { locale }),
          description:
            error.message ||
            (rolledBack
              ? m.session_management_could_not_restore_workspace_files_from_the_checkpoint(
                  {},
                  { locale }
                )
              : m.session_management_could_not_confirm_whether_workspace_files_were_restored(
                  {},
                  { locale }
                )),
          canSwitchToConversationOnly,
          attemptLocked: !rolledBack && options.attemptLocked,
          canRecoverCheckout: !rolledBack,
          blocksConfirm: true,
        };
      }
      case "rewind_shared_workspace":
        return {
          code,
          title: m.session_management_another_session_shares_this_checkout({}, { locale }),
          description:
            error.message ||
            m.session_management_file_restore_requires_an_isolated_checkout_another_session(
              {},
              { locale }
            ),
          canSwitchToConversationOnly: options.mode === "files",
          attemptLocked: false,
          blocksConfirm: true,
        };
      default:
        return {
          code,
          title: attemptLocked
            ? m.session_management_rewind_status_unconfirmed({}, { locale })
            : m.session_management_couldnt_rewind_this_session({}, { locale }),
          description:
            error.message ||
            (attemptLocked
              ? m.session_management_the_connection_was_interrupted_before_confirmation_arrived_try(
                  {},
                  { locale }
                )
              : m.session_management_refresh_the_preview_and_try_again({}, { locale })),
          canSwitchToConversationOnly,
          attemptLocked,
          blocksConfirm: true,
        };
    }
  }

  return {
    code: "network_error",
    title: options.attemptLocked
      ? m.session_management_rewind_status_unconfirmed({}, { locale })
      : m.session_management_couldnt_reach_this_session({}, { locale }),
    description:
      error instanceof Error && error.message
        ? error.message
        : options.attemptLocked
          ? m.session_management_the_connection_was_interrupted_before_confirmation_arrived_try(
              {},
              { locale }
            )
          : m.session_management_check_your_connection_and_try_again({}, { locale }),
    canSwitchToConversationOnly: false,
    attemptLocked: options.attemptLocked,
    blocksConfirm: true,
  };
}
