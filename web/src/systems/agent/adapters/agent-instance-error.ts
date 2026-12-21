/** A failed instance call with the daemon's stable code, e.g. `agent_instance_limit`. */
export class AgentInstanceApiError extends Error {
  readonly status: number;
  readonly code: string;

  constructor(message: string, status: number, code = "") {
    super(message);
    this.name = "AgentInstanceApiError";
    this.status = status;
    this.code = code;
  }
}
