import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/account";
import type {
  SignInNoticeFixture,
  SignInReauthReason,
} from "@/systems/computers/mocks/remote-computers-fixtures-sign-in";

import type { AccountStatusPayload } from "../adapters/account-api";

export type ExtendedSignInReauthReason = SignInReauthReason | "account_suspended";

export type ExtendedSignInNoticeKind =
  | SignInNoticeFixture["kind"]
  | "rate_limited"
  | "linked_other_account"
  | "suspended";

export interface ResolvedSignInNotice {
  kind: ExtendedSignInNoticeKind;
  message: string;
  retryable?: boolean;
  showUnlinkAction?: boolean;
  showSupportLink?: boolean;
}

export interface ResolvedSignInView {
  title: string;
  subtitle?: string;
  notice?: ResolvedSignInNotice;
  buttonsDisabled: boolean;
  tokenRevoked: boolean;
  suspended: boolean;
}

const REAUTH_REASON_MESSAGES = (locale: Locale): Record<SignInReauthReason, string> => ({
  get device_revoked() {
    return m.account_this_computer_was_removed_from_your_account_sign({}, { locale });
  },
  get account_deleted() {
    return m.account_your_account_was_deleted({}, { locale });
  },
  get session_invalid() {
    return m.account_your_session_ended_sign_in_again({}, { locale });
  },
  get computer_unlinked() {
    return m.account_this_computer_was_unlinked_from_your_account_sign({}, { locale });
  },
  get token_revoked() {
    return m.account_this_account_token_was_revoked({}, { locale });
  },
});

/** True when the installation sign-in gate blocks normal app routes and requires U0. */
export function isAccountGateBlocked(status: AccountStatusPayload | undefined): boolean {
  if (!status) return false;
  return status.gate === "enforced" && !status.signed_in && status.state !== "signed_in";
}

/**
 * True when the daemon admits this account to its account and computer streams. It always refuses an
 * account token (`account_token_local_only`), and a WebSocket cannot tell that refusal from an outage.
 */
export function canOpenAccountStreams(status: AccountStatusPayload | undefined): boolean {
  return status?.signed_in === true && status.source !== "token";
}

/** True when the daemon is running inside a policy or offline sign-in grace window. */
export function isAccountGraceActive(status: AccountStatusPayload | undefined): boolean {
  if (!status) return false;
  return status.gate === "grace" && !status.signed_in && status.grace != null;
}

/** Sanitizes a post-sign-in redirect target to a safe in-app relative URL. */
export function sanitizeSignInRedirect(raw: unknown): string | undefined {
  if (typeof raw !== "string") return undefined;
  const trimmed = raw.trim();
  if (!trimmed.startsWith("/") || trimmed.startsWith("//")) return undefined;
  if (trimmed === "/sign-in" || trimmed.startsWith("/sign-in?")) return undefined;
  return trimmed;
}

/** Formats the `rate_limited` notice copy for the given remaining seconds. */
export function formatRateLimitedMessage(
  remainingSeconds: number,
  locale: Locale = getLocale()
): string {
  const minutes = Math.max(1, Math.ceil(remainingSeconds / 60));
  return minutes === 1
    ? m.account_too_many_sign_in_attempts_try_again_in({}, { locale })
    : m.account_too_many_sign_in_attempts_try_again_in_minutes({ minutes }, { locale });
}

/** Maps a sign-in API error or SSE failure code into a U0 notice. */
export function noticeFromSignInError(
  input: {
    code?: string;
    message?: string;
    retryAfterSeconds?: number;
  },
  locale: Locale = getLocale()
): ResolvedSignInNotice {
  const code = input.code?.trim();
  switch (code) {
    case "access_denied":
    case "cancelled":
    case "canceled":
      return { kind: "cancelled", message: m.account_sign_in_was_cancelled({}, { locale }) };
    case "account_login_expired":
    case "expired_token":
      return { kind: "timed_out", message: m.account_sign_in_timed_out_try_again({}, { locale }) };
    case "account_unavailable":
      return {
        kind: "cloud_unreachable",
        message: m.account_service_unavailable({}, { locale }),
        retryable: true,
      };
    case "account_cloud_unreachable":
    case "cloud_unavailable":
      return {
        kind: "cloud_unreachable",
        message: m.account_cant_reach_compozyos_check_your_connection({}, { locale }),
        retryable: true,
      };
    case "rate_limited":
      return {
        kind: "rate_limited",
        message: formatRateLimitedMessage(input.retryAfterSeconds ?? 60, locale),
      };
    case "account_suspended":
      return {
        kind: "suspended",
        message: m.account_this_account_is_suspended_9({}, { locale }),
        showSupportLink: true,
      };
    case "account_deleting":
      return {
        kind: "account_deleting",
        message: m.account_your_account_is_being_deleted_try_again_in({}, { locale }),
      };
    case "dpop_invalid":
      return {
        kind: "cancelled",
        message: m.account_couldnt_verify_this_computer_set_its_date_and({}, { locale }),
      };
    case "installation_linked_to_other_account":
    case "link_account_mismatch":
      return {
        kind: "linked_other_account",
        message:
          input.message?.trim() ||
          m.account_this_computer_is_linked_to_another_account_for({}, { locale }),
        showUnlinkAction: true,
      };
    default:
      return {
        kind: "cancelled",
        message:
          input.message?.trim() || m.account_sign_in_did_not_complete_try_again({}, { locale }),
      };
  }
}

/**
 * Resolves the U0 sign-in screen title, subtitle, notice, and control state from
 * `/api/account` status plus any active interactive sign-in feedback.
 */
export function resolveSignInView(
  status: AccountStatusPayload | undefined,
  options: {
    locale?: Locale;
    notice?: ResolvedSignInNotice | null;
    rateLimitRemainingSeconds?: number;
  } = {}
): ResolvedSignInView {
  const locale = options.locale ?? getLocale();
  const reason = status?.signed_out_reason ?? null;
  const isReauth = status?.state === "reauth_required";
  const isSuspended = reason === "account_suspended" || options.notice?.kind === "suspended";
  const isTokenRevoked = isReauth && reason === "token_revoked";
  const rateLimitRemaining = Math.max(0, options.rateLimitRemainingSeconds ?? 0);
  const isRateLimited = rateLimitRemaining > 0;

  let title = status?.pre_account_install
    ? m.account_sign_in_to_keep_using_compozyos({}, { locale })
    : m.account_sign_in_to_compozyos({}, { locale });
  let subtitle: string | undefined = status?.pre_account_install
    ? m.account_your_sessions_projects_and_settings_are_still_here({}, { locale })
    : m.account_run_coding_agents_on_all_your_computers({}, { locale });

  let notice: ResolvedSignInNotice | undefined = options.notice ?? undefined;

  if (isSuspended) {
    title = m.account_this_account_is_suspended({}, { locale });
    subtitle = undefined;
    notice = notice
      ? { ...notice, showSupportLink: true }
      : noticeFromSignInError({ code: "account_suspended" }, locale);
  } else if (isTokenRevoked) {
    title = m.account_sign_in_again({}, { locale });
    subtitle = undefined;
    notice = {
      kind: "token_revoked",
      message: REAUTH_REASON_MESSAGES(locale).token_revoked,
    };
  } else if (isReauth && reason && reason in REAUTH_REASON_MESSAGES(locale)) {
    title = m.account_sign_in_again({}, { locale });
    subtitle = undefined;
    notice = notice ?? {
      kind: "reauth",
      message: REAUTH_REASON_MESSAGES(locale)[reason as SignInReauthReason],
    };
  } else if (isReauth) {
    title = m.account_sign_in_again({}, { locale });
    subtitle = undefined;
    notice = notice ?? {
      kind: "reauth",
      message: REAUTH_REASON_MESSAGES(locale).session_invalid,
    };
  }

  if (isRateLimited && !isSuspended && !isTokenRevoked) {
    notice = {
      kind: "rate_limited",
      message: formatRateLimitedMessage(rateLimitRemaining, locale),
    };
  }

  const buttonsDisabled = notice?.kind === "cloud_unreachable" || isRateLimited;

  return {
    title,
    subtitle,
    notice,
    buttonsDisabled,
    tokenRevoked: isTokenRevoked,
    suspended: isSuspended,
  };
}
