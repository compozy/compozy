import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_account";

import type { DeleteAccountOutcome, ReauthCodeOutcome, ReauthOutcome } from "@/data/account";
import type { AuthProvider, BiometricResult } from "@/data/types";
import { PROVIDER_LABEL } from "@/features/auth/sign-in-state";

/** Why the flow stopped. The view selects the words, so a language change shows at once. */
export type DeleteAccountProblem =
  | "account_mismatch"
  | "sign_in_not_confirmed"
  | "sign_in_expired"
  | "sign_in_failed"
  | "invalid_code"
  | "code_failed"
  | "email_mismatch"
  | "no_screen_lock"
  | "not_verified"
  | "delete_failed"
  | "offline"
  | "rate_limited";

/** The three screens of the deletion flow (US-006). The system owns the biometric sheet. */
export type DeleteAccountState =
  | {
      step: "intro";
      /** `provider`: the provider is open. `checking`: the server verifies the sign-in. */
      busy: "provider" | "checking" | null;
      error: DeleteAccountProblem | null;
    }
  | {
      step: "code";
      sentTo: string;
      busy: "code" | "resend" | null;
      /** The code is wrong. The field shows it. */
      error: DeleteAccountProblem | null;
      /** Everything else that stops this step. It shows above the button. */
      notice: DeleteAccountProblem | null;
    }
  | {
      step: "email";
      /** `verify`: Face ID, fingerprint, or passcode. `delete`: the server deletes. */
      busy: "verify" | "delete" | null;
      /** The typed email is wrong. The field shows it. */
      error: DeleteAccountProblem | null;
      /** Everything else that stops the deletion. It shows above the button. */
      notice: DeleteAccountProblem | null;
    };

export const CONFIRM_EMAIL: Extract<DeleteAccountState, { step: "email" }> = {
  step: "email",
  busy: null,
  error: null,
  notice: null,
};

export const INITIAL_DELETE_ACCOUNT: DeleteAccountState = {
  step: "intro",
  busy: null,
  error: null,
};

export const REAUTH_CODE_LENGTH = 6;

type ErrorOf<Outcome extends { kind: string }> = Extract<
  Outcome,
  { kind: "error"; error: string }
>["error"];

const REAUTH_PROBLEM: Record<ErrorOf<ReauthOutcome>, DeleteAccountProblem> = {
  account_mismatch: "account_mismatch",
  not_fresh: "sign_in_not_confirmed",
  offline: "offline",
  rate_limited: "rate_limited",
  unknown: "sign_in_failed",
};

const CODE_PROBLEM: Record<ErrorOf<ReauthCodeOutcome>, DeleteAccountProblem> = {
  invalid_code: "invalid_code",
  offline: "offline",
  rate_limited: "rate_limited",
  unknown: "code_failed",
};

const DELETE_PROBLEM: Record<ErrorOf<DeleteAccountOutcome>, DeleteAccountProblem> = {
  email_mismatch: "email_mismatch",
  not_fresh: "sign_in_expired",
  offline: "offline",
  rate_limited: "rate_limited",
  unknown: "delete_failed",
};

export const reauthProblem = (error: ErrorOf<ReauthOutcome>) => REAUTH_PROBLEM[error];
export const codeProblem = (error: ErrorOf<ReauthCodeOutcome>) => CODE_PROBLEM[error];
export const deleteProblem = (error: ErrorOf<DeleteAccountOutcome>) => DELETE_PROBLEM[error];

/** Null for a canceled check: the user knows what happened. */
export function verifyProblem(
  result: Exclude<BiometricResult, "success">
): DeleteAccountProblem | null {
  switch (result) {
    case "cancelled":
      return null;
    case "unavailable":
      return "no_screen_lock";
    case "failed":
    case "passcode_required":
      return "not_verified";
  }
}

/** The words of a problem. `provider` signs the account in. */
export function problemText(
  problem: DeleteAccountProblem,
  provider: AuthProvider,
  locale: Locale
): string {
  const options = { locale };
  switch (problem) {
    case "account_mismatch":
      return m.mobile_account_problem_account_mismatch({}, options);
    case "sign_in_not_confirmed":
      return m.mobile_account_problem_sign_in_not_confirmed(
        { provider: PROVIDER_LABEL[provider] },
        options
      );
    case "sign_in_expired":
      return m.mobile_account_problem_sign_in_expired({}, options);
    case "sign_in_failed":
      return m.mobile_account_problem_sign_in_failed({}, options);
    case "invalid_code":
      return m.mobile_account_problem_invalid_code({}, options);
    case "code_failed":
      return m.mobile_account_problem_code_failed({}, options);
    case "email_mismatch":
      return m.mobile_account_problem_email_mismatch({}, options);
    case "no_screen_lock":
      return m.mobile_account_problem_no_screen_lock({}, options);
    case "not_verified":
      return m.mobile_account_problem_not_verified({}, options);
    case "delete_failed":
      return m.mobile_account_problem_delete_failed({}, options);
    case "offline":
      return m.mobile_account_problem_offline({}, options);
    case "rate_limited":
      return m.mobile_account_problem_rate_limited({}, options);
  }
}

/** The comparison that the server makes. It saves a request for a typing error, and no more. */
export function sameEmail(typed: string, email: string): boolean {
  return typed.trim().toLowerCase() === email.trim().toLowerCase();
}
