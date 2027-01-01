export class AutomationApiError extends Error {
  constructor(
    message: string,
    public readonly status: number,
    /** The stable code of the daemon, when the answer has one. */
    public readonly code?: string
  ) {
    super(message);
    this.name = "AutomationApiError";
  }
}
