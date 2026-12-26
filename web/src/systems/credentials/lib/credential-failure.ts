import { CredentialsApiError } from "../adapters/credentials-api";
import { SystemCheckCanceledError } from "./credential-webauthn";

/** Why a decision did not reach a result. Only `unknown` can hide a decision that was saved. */
export type DecisionFailure =
  /** The person closed the system check. */
  | { kind: "canceled" }
  /** Nothing was sent, or the daemon refused it. */
  | { kind: "clock" }
  | { kind: "mismatch" }
  /** The key of this device no longer approves. */
  | { kind: "device" }
  /** Someone else closed the request first. */
  | { kind: "resolved" }
  | { kind: "refused"; message: string }
  /** It was sent, and no answer came. The daemon can have saved it. */
  | { kind: "unknown" };

const BY_CODE: Readonly<Record<string, DecisionFailure>> = {
  credential_clock_skew: { kind: "clock" },
  credential_approval_invalid: { kind: "mismatch" },
  credential_approver_unconfirmed: { kind: "device" },
  credential_approver_missing: { kind: "device" },
  credential_already_resolved: { kind: "resolved" },
};

/** Reads the error of a call that was sent. */
export function sentFailure(error: unknown): DecisionFailure {
  if (!(error instanceof CredentialsApiError)) return { kind: "unknown" };
  const known = error.code ? BY_CODE[error.code] : undefined;
  if (known) return known;
  // A relay can lose the answer after the daemon saved the decision.
  if (error.status >= 500 || error.status === 408) return { kind: "unknown" };
  return { kind: "refused", message: error.message };
}

/** Reads the error of the system check, before anything was sent. */
export function systemCheckFailure(error: unknown): DecisionFailure {
  if (error instanceof SystemCheckCanceledError) return { kind: "canceled" };
  return { kind: "refused", message: "" };
}

/** True when the computer did not answer, so nothing about the request is known now. */
export function computerIsOffline(error: unknown): boolean {
  if (error instanceof CredentialsApiError) return error.code === "computer_offline";
  // `fetch` rejects with this type when the connection fails.
  return error instanceof TypeError;
}
