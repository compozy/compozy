import { randomUUID } from "node:crypto";

interface Pending<Reply> {
  resolve: (reply: Reply) => void;
  reject: (error: Error) => void;
}

/** Requests from the app to the daemon. Each one gets exactly one answer or one error. */
export class RelayRequests<Reply> {
  readonly #send: (frame: Record<string, unknown>) => void;
  readonly #pending = new Map<string, Pending<Reply>>();
  #closed = false;

  constructor(send: (frame: Record<string, unknown>) => void) {
    this.#send = send;
  }

  send(frame: Record<string, unknown>, ms: number, signal?: AbortSignal): Promise<Reply> {
    const request_id = randomUUID();
    const answer = Promise.withResolvers<Reply>();
    const stop = (message: string) => {
      this.#pending.delete(request_id);
      answer.reject(new Error(message));
    };
    if (this.#closed || signal?.aborted) {
      stop("Browser relay disconnected.");
      return answer.promise;
    }
    const timer = setTimeout(() => stop("Browser relay timeout."), ms);
    const abort = () => stop("Browser page closed.");
    signal?.addEventListener("abort", abort, { once: true });
    this.#pending.set(request_id, answer);
    this.#send({ ...frame, request_id });
    return answer.promise.finally(() => {
      clearTimeout(timer);
      signal?.removeEventListener("abort", abort);
    });
  }

  answer(request_id: string | undefined, reply: Reply): void {
    if (!request_id) return;
    const pending = this.#pending.get(request_id);
    this.#pending.delete(request_id);
    pending?.resolve(reply);
  }

  close(): void {
    this.#closed = true;
    for (const { reject } of this.#pending.values())
      reject(new Error("Browser relay disconnected."));
    this.#pending.clear();
  }
}
