import { type InputLease, type InputLeases, LeaseRefused } from "./input-lease";

type Emit = (type: string, data: Record<string, unknown>) => void;

interface LeaseRequest {
  id: string;
  control: AbortController;
  lease: InputLease | undefined;
}

/** The lease that the daemon asked for one page. The daemon asks for the next one after its end. */
export class PageLease {
  readonly #leases: InputLeases;
  readonly #guestId: number;
  readonly #emit: Emit;
  #request: LeaseRequest | undefined;

  constructor(leases: InputLeases, guestId: number, emit: Emit) {
    this.#leases = leases;
    this.#guestId = guestId;
    this.#emit = emit;
  }

  /** Set from the grant until the daemon ends the lease, also after the operator typed. */
  get lease(): InputLease | undefined {
    return this.#request?.lease;
  }

  async request(request_id: string, timeoutMs: number): Promise<void> {
    this.cancel();
    const request: LeaseRequest = {
      id: request_id,
      control: new AbortController(),
      lease: undefined,
    };
    this.#request = request;
    try {
      request.lease = await this.#leases.acquire(
        this.#guestId,
        timeoutMs,
        request.control.signal,
        reason => this.#emit("input_lease_lost", { request_id, reason })
      );
      this.#emit("input_lease_res", { request_id, ok: true });
    } catch (error) {
      if (this.#request === request) this.#request = undefined;
      const reason = error instanceof LeaseRefused ? error.reason : "cancelled";
      this.#emit("input_lease_res", { request_id, ok: false, reason });
    }
  }

  end(request_id: string | undefined): void {
    if (this.#request?.id === request_id) this.cancel();
  }

  /** A takeover, a drain, a closed page and a lost relay end the wait and the lease at once. */
  cancel(): void {
    this.#request?.control.abort();
    this.#request = undefined;
  }
}
