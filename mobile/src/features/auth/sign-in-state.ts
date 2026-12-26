import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_auth";

import type { AuthProvider, SignedOutReason, SignInErrorCode, SignInOutcome } from "@/data/types";

/**
 * Sign-in screen state (M1). `provider_open` covers the system sheet; `finishing`
 * covers enrollment after the provider returns ("Signing in…").
 */
export type SignInState =
  | { status: "idle"; notice?: SignedOutReason }
  | { status: "provider_open"; provider: AuthProvider }
  | { status: "finishing"; provider: AuthProvider }
  | { status: "error"; error: SignInErrorCode; provider: AuthProvider }
  | { status: "signed_in" };

export type SignInEvent =
  | { type: "start"; provider: AuthProvider }
  | { type: "provider_returned" }
  | { type: "result"; outcome: SignInOutcome }
  | { type: "dismiss" };

export function initialSignInState(notice?: SignedOutReason): SignInState {
  return notice ? { status: "idle", notice } : { status: "idle" };
}

export function signInReducer(state: SignInState, event: SignInEvent): SignInState {
  switch (event.type) {
    case "start":
      // One attempt at a time: a second tap while the sheet is open does nothing.
      if (state.status === "provider_open" || state.status === "finishing") return state;
      return { status: "provider_open", provider: event.provider };
    case "provider_returned":
      if (state.status !== "provider_open") return state;
      return { status: "finishing", provider: state.provider };
    case "result": {
      if (state.status !== "provider_open" && state.status !== "finishing") return state;
      const { outcome } = event;
      if (outcome.kind === "signed_in") return { status: "signed_in" };
      // US-001.EC-1: a cancelled sheet goes back to idle with no error.
      if (outcome.kind === "cancelled") return { status: "idle" };
      return { status: "error", error: outcome.error, provider: state.provider };
    }
    case "dismiss":
      return state.status === "error" ? { status: "idle" } : state;
  }
}

export interface SignInMessage {
  text: string;
  /** `retry` repeats the last provider; `support` writes to support. */
  action: "retry" | "support" | null;
}

/** Copy for error states and sign-out notices (US-001 ECs, US-007.AC-2). One short line each. */
export function signInMessage(state: SignInState, locale: Locale): SignInMessage | null {
  if (state.status === "idle") {
    if (state.notice !== "revoked") return null;
    return { text: m.mobile_auth_revoked({}, { locale }), action: null };
  }
  if (state.status !== "error") return null;
  switch (state.error) {
    case "app_update_required":
      return { text: m.mobile_auth_app_update_required({}, { locale }), action: null };
    case "offline":
      return { text: m.mobile_auth_offline({}, { locale }), action: "retry" };
    case "account_suspended":
      return { text: m.mobile_auth_suspended({}, { locale }), action: "support" };
    case "rate_limited":
      return { text: m.mobile_auth_rate_limited({}, { locale }), action: null };
    case "unknown":
      return { text: m.mobile_auth_failed({}, { locale }), action: "retry" };
  }
}

export const PROVIDER_LABEL: Record<AuthProvider, string> = {
  apple: "Apple",
  google: "Google",
  github: "GitHub",
};
