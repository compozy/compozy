import { toComputerApiError } from "@/data/api-error";

/** Why an approval did not apply. Nothing was approved, and the person can try again. */
export type ApprovalProblem =
  | "offline"
  /** Too many failed checks. The system asks for the passcode of the phone first. */
  | "biometrics_locked"
  | "biometrics_missing"
  | "biometrics_changed"
  /** This phone has no confirmed key for the computer. */
  | "not_set_up"
  | "clock"
  /** The signed bytes are not the ones of the request. */
  | "mismatch"
  | "failed";

/** True when only a new setup of this phone can help. */
export function needsSetup(problem: ApprovalProblem | null): boolean {
  return problem === "not_set_up" || problem === "biometrics_changed";
}

/** The bridge gives these codes before it sends anything. */
const NOT_SENT = new Set([
  "not_connected",
  "signed_out",
  "grant_unavailable",
  "cloud_unreachable",
  "hosted_route_unavailable",
  "invalid_request",
]);

const SIGN_PROBLEMS: Record<string, ApprovalProblem | null> = {
  // The person or the system closed the check. The card is ready again without a message.
  approval_cancelled: null,
  suspended: null,
  approval_biometrics_locked: "biometrics_locked",
  approval_biometrics_missing: "biometrics_missing",
  approval_key_invalid: "biometrics_changed",
  approval_key_missing: "not_set_up",
  credential_approver_unconfirmed: "not_set_up",
  signer_invalid: "failed",
  keychain_failed: "failed",
  keystore_failed: "failed",
  credentials_locked: "failed",
  bridge_failed: "failed",
};

/** Reads a failure of the signature. The proof never left the phone. */
export function signProblem(cause: unknown): ApprovalProblem | null {
  const { code, status } = toComputerApiError(cause);
  if (code && code in SIGN_PROBLEMS) return SIGN_PROBLEMS[code] ?? null;
  return status === 0 ? "offline" : "failed";
}

const REFUSED: Record<string, ApprovalProblem> = {
  credential_clock_skew: "clock",
  credential_approval_invalid: "mismatch",
  credential_approver_unconfirmed: "not_set_up",
};

/** Reads a failure of a call that signs and also sends, such as a setup. */
export function setupProblem(cause: unknown): ApprovalProblem | null {
  const { code } = toComputerApiError(cause);
  return (code && REFUSED[code]) || signProblem(cause);
}

/**
 * Reads a failure after a decision was sent. `read`: only the computer knows the result, because
 * the decision can have arrived, or the request ended first. `lost`: no answer says which one.
 */
export function afterSend(
  cause: unknown
): { kind: "problem"; problem: ApprovalProblem } | { kind: "read"; lost: boolean } {
  const { code, status } = toComputerApiError(cause);
  if (status === 0) {
    return code && NOT_SENT.has(code)
      ? { kind: "problem", problem: "offline" }
      : { kind: "read", lost: true };
  }
  const refused = code ? REFUSED[code] : undefined;
  if (refused) return { kind: "problem", problem: refused };
  if (status >= 500) return { kind: "read", lost: true };
  const ended = status === 404 || status === 409;
  return ended ? { kind: "read", lost: false } : { kind: "problem", problem: "failed" };
}
