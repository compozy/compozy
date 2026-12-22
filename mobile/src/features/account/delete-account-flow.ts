import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_account";

import type { AccountApi, StoreSource } from "@/data/account";
import type { BiometricsApi } from "@/data/data-source";
import type { AuthProvider, BiometricResult } from "@/data/types";

import {
  codeProblem,
  CONFIRM_EMAIL,
  deleteProblem,
  INITIAL_DELETE_ACCOUNT,
  reauthProblem,
  sameEmail,
  verifyProblem,
  type DeleteAccountProblem,
  type DeleteAccountState,
} from "./delete-account-state";

export interface DeleteAccountDeps {
  account: Pick<AccountApi, "reauthenticate" | "submitReauthCode" | "deleteAccount">;
  biometrics: Pick<BiometricsApi, "authenticate">;
  email: string;
  provider: AuthProvider;
  /** The server deletes the account. `storeSubscription` keeps billing the user. */
  onDeleted(storeSubscription: StoreSource | null): void;
}

/**
 * Deletes the account (US-006, Business Rule 5). The server owns the proof of a fresh sign-in. The
 * local screen-lock check runs before each delete call, whatever the app-lock setting, and it never
 * replaces that proof.
 */
export class DeleteAccountFlow {
  private state: DeleteAccountState = INITIAL_DELETE_ACCOUNT;
  private readonly listeners = new Set<() => void>();
  private closed = false;

  constructor(private readonly deps: DeleteAccountDeps) {}

  subscribe = (listener: () => void) => {
    this.closed = false;
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
      // The user left the screen: a late provider answer must not continue the deletion.
      this.closed = this.listeners.size === 0;
    };
  };

  getSnapshot = () => this.state;

  /** Proves a new sign-in with the provider. The code step uses it to get a new code. */
  reauthenticate = async (): Promise<void> => {
    const from = this.state;
    if (from.busy !== null || from.step === "email") return;
    const { account, provider } = this.deps;
    this.set(
      from.step === "code"
        ? { ...from, busy: "resend", error: null, notice: null }
        : { step: "intro", busy: "provider", error: null }
    );
    const outcome = await account
      .reauthenticate(provider, {
        onProviderReturned: () => {
          if (this.state.step === "intro") this.set({ ...this.state, busy: "checking" });
        },
      })
      .catch(() => ({ kind: "error", error: "unknown" }) as const);
    if (this.closed) {
      this.state = INITIAL_DELETE_ACCOUNT;
      return;
    }
    switch (outcome.kind) {
      case "fresh":
        this.set(CONFIRM_EMAIL);
        return;
      case "email_code":
        this.set({
          step: "code",
          sentTo: outcome.sentTo,
          busy: null,
          error: null,
          notice: null,
        });
        return;
      case "cancelled":
        this.set({ ...from, busy: null, error: null });
        return;
      case "error": {
        const problem = reauthProblem(outcome.error);
        this.set(
          from.step === "code"
            ? { ...from, busy: null, error: null, notice: problem }
            : { ...from, busy: null, error: problem }
        );
      }
    }
  };

  submitCode = async (code: string): Promise<void> => {
    const from = this.state;
    if (from.step !== "code" || from.busy !== null) return;
    this.set({ ...from, busy: "code", error: null, notice: null });
    const outcome = await this.deps.account
      .submitReauthCode(code)
      .catch(() => ({ kind: "error", error: "unknown" }) as const);
    if (outcome.kind === "fresh") this.set(CONFIRM_EMAIL);
    else {
      const problem = codeProblem(outcome.error);
      const wrongCode = outcome.error === "invalid_code";
      this.set({
        ...from,
        busy: null,
        error: wrongCode ? problem : null,
        notice: wrongCode ? null : problem,
      });
    }
  };

  confirm = async (typedEmail: string): Promise<void> => {
    if (this.state.step !== "email" || this.state.busy !== null) return;
    if (!sameEmail(typedEmail, this.deps.email)) {
      this.set({ ...CONFIRM_EMAIL, error: "email_mismatch" });
      return;
    }
    this.set({ ...CONFIRM_EMAIL, busy: "verify" });
    const verified = await this.deps.biometrics
      .authenticate(m.mobile_account_verify_reason({}, { locale: getLocale() }), {
        allowPasscode: true,
      })
      .catch((): BiometricResult => "failed");
    if (verified !== "success") {
      this.fail(verifyProblem(verified));
      return;
    }
    if (this.closed) {
      this.set(CONFIRM_EMAIL);
      return;
    }
    this.set({ ...CONFIRM_EMAIL, busy: "delete" });
    const outcome = await this.deps.account
      .deleteAccount(typedEmail.trim())
      .catch(() => ({ kind: "error", error: "unknown" }) as const);
    if (outcome.kind === "deleting") {
      // The screen stays busy until the sign-in screen replaces it.
      this.deps.onDeleted(outcome.storeSubscription);
      return;
    }
    // US-006.EC-1: the proof is older than 10 minutes, so the flow starts again.
    if (outcome.error === "not_fresh") {
      this.set({ step: "intro", busy: null, error: deleteProblem("not_fresh") });
      return;
    }
    if (outcome.error === "email_mismatch") {
      this.set({ ...CONFIRM_EMAIL, error: "email_mismatch" });
      return;
    }
    this.fail(deleteProblem(outcome.error));
  };

  private fail(notice: DeleteAccountProblem | null) {
    this.set({ ...CONFIRM_EMAIL, notice });
  }

  private set(state: DeleteAccountState) {
    this.state = state;
    for (const listener of this.listeners) listener();
  }
}
