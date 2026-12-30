/** Older computers can wrap the refusal in a session error without a code. */
export function missingWorktreeError(text: string | null | undefined): boolean {
  return /(?:^|:\s*)worktree_missing(?:$|:)/u.test(text?.trim() ?? "");
}

/**
 * A failed call to one computer. The data source throws it for every refusal and
 * for every lost connection, so screens never read a transport error.
 */
export class ComputerApiError extends Error {
  /** HTTP status of the computer's answer. 0 when no answer arrived. */
  readonly status: number;
  /** Error code of the computer (`session_not_found`) or of the transport (`suspended`). */
  readonly code: string | null;
  /** The request field that the computer refused. */
  readonly field: string | null;
  readonly terminalApproval?: { approval_status: string; edited?: boolean; decided_by?: string };
  /** `provider_error` of the answer: the text of the agent's provider, when it sent one. */
  readonly providerError: string | null;
  /**
   * Why the computer refused, in its own words. Null when it sent no text and when no answer
   * arrived. A screen shows this one: `message` has an English default for the logs.
   */
  readonly reason: string | null;

  constructor(input: {
    status: number;
    field?: string | null;
    terminalApproval?: ComputerApiError["terminalApproval"];
    code?: string | null;
    message?: string;
    providerError?: string | null;
  }) {
    super(input.message || "The computer did not answer.");
    this.name = "ComputerApiError";
    this.status = input.status;
    this.field = input.field ?? null;
    this.terminalApproval = input.terminalApproval;
    this.code =
      input.status > 0 && !input.providerError && missingWorktreeError(input.message)
        ? "worktree_missing"
        : (input.code ?? null);
    this.providerError = input.providerError ?? null;
    this.reason =
      input.status > 0 && this.code !== "worktree_missing"
        ? input.providerError || input.message || null
        : null;
  }
}

/** The app went to the background and the bridge closed its tunnels. It is normal, not a failure. */
export const SUSPENDED_CODE = "suspended";

/** Reads any thrown value as a computer error. An unknown value means that no answer arrived. */
export function toComputerApiError(cause: unknown): ComputerApiError {
  if (cause instanceof ComputerApiError) return cause;
  const code =
    typeof cause === "object" && cause !== null && "code" in cause && typeof cause.code === "string"
      ? cause.code
      : null;
  return new ComputerApiError({
    status: 0,
    code,
    message: cause instanceof Error ? cause.message : undefined,
  });
}

export function isSuspended(cause: unknown): boolean {
  return toComputerApiError(cause).code === SUSPENDED_CODE;
}

export function providerNeedsLogin(code: string | null | undefined): boolean {
  return code === "provider_not_authenticated" || code === "provider_auth_required";
}
