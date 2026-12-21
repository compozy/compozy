/** A failed provider usage request with its HTTP status and daemon error code. */
export class ProviderUsageApiError extends Error {
  constructor(
    message: string,
    /** HTTP status; `0` when the daemon could not be reached at all. */
    public readonly status: number,
    /** The daemon's error code (`provider_usage_disabled`, `profile_not_found`, …). */
    public readonly code?: string
  ) {
    super(message);
    this.name = "ProviderUsageApiError";
  }

  /** The request never got an HTTP answer: the daemon is unreachable. */
  get unreachable(): boolean {
    return this.status === 0;
  }
}
