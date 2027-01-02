/** A failed instance call with the daemon's stable code, e.g. `agent_instance_limit`. */
export class AgentInstanceApiError extends Error {
  readonly status: number;
  readonly code: string;
  /** The body of the refusal, for a caller that needs more than its code. */
  readonly body: unknown;

  constructor(message: string, status: number, code = "", body: unknown = null) {
    super(message);
    this.name = "AgentInstanceApiError";
    this.status = status;
    this.code = code;
    this.body = body;
  }
}
