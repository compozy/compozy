/** A refused panel request with the daemon's error code (`_dx.md` "Errors"). */
export class SessionPanelApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly details: Record<string, unknown>;

  constructor(
    message: string,
    status: number,
    code: string,
    details: Record<string, unknown> = {}
  ) {
    super(message);
    this.name = "SessionPanelApiError";
    this.status = status;
    this.code = code;
    this.details = details;
  }
}
