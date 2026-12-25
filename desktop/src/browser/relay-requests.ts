import { randomUUID } from "node:crypto";

interface Pending<Reply> {
  resolve: (reply: Reply) => void;
  reject: (error: Error) => void;
}

/** Requests from the app to the daemon. Each one gets exactly one answer or one error. */
export class RelayRequests<Reply> {
  readonly #send: (frame: Record<string, unknown>) => void;
  readonly #pending = new Map<string, Pending<Reply>>();
  readonly #shared = new Map<string, Promise<Reply>>();
  #closed = false;

  constructor(send: (frame: Record<string, unknown>) => void) {
    this.#send = send;
  }

  /** `ended` runs if the app ends the request before its answer. The daemon does not know it. */
  send(
    frame: Record<string, unknown>,
    ms: number,
    signal?: AbortSignal,
    ended?: (request_id: string) => void
  ): Promise<Reply> {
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
    const end = (message: string) => {
      if (!this.#pending.has(request_id)) return;
      stop(message);
      ended?.(request_id);
    };
    const timer = setTimeout(() => end("Browser relay timeout."), ms);
    const abort = () => end("Browser request cancelled.");
    signal?.addEventListener("abort", abort, { once: true });
    this.#pending.set(request_id, answer);
    this.#send({ ...frame, request_id });
    return answer.promise.finally(() => {
      clearTimeout(timer);
      signal?.removeEventListener("abort", abort);
    });
  }

  /** The daemon accepts one request of this type at a time. Callers that overlap share its answer. */
  sendShared(type: string, ms: number): Promise<Reply> {
    const active = this.#shared.get(type);
    if (active) return active;
    const reply = this.send({ type }, ms).finally(() => this.#shared.delete(type));
    this.#shared.set(type, reply);
    return reply;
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
