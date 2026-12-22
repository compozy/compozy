const reportInterval = 1000;

type Emit = (type: string, data: Record<string, unknown>) => void;

/**
 * Reports the native input of the operator, which the daemon cannot see. The daemon ends operator
 * control after a time without input, and it does not put a page with typed text to sleep.
 *
 * The first input and the first typed character of a document go at once. Later input goes at most
 * once per second, and the last input always goes.
 */
export class GuestActivity {
  readonly #emit: Emit;
  /** The loader of the main frame, as in the `Page.frameNavigated` events the daemon reads. */
  #document = "";
  #typed = false;
  #first = true;
  #waiting: number | undefined;
  #timer: NodeJS.Timeout | undefined;

  constructor(emit: Emit) {
    this.#emit = emit;
  }

  documentChanged(loader: string): void {
    if (loader === this.#document) return;
    this.flush();
    this.#document = loader;
    this.#typed = false;
    this.#first = true;
  }

  input(epoch: number, typed: boolean): void {
    const now = this.#first || (typed && !this.#typed);
    this.#first = false;
    this.#typed ||= typed;
    this.#waiting = epoch;
    if (now || !this.#timer) this.flush();
  }

  /** Answers the daemon, which asks before it unloads the page. */
  answer(epoch: number, request_id: string | undefined): void {
    this.#emit("input_activity", { ...this.#state(epoch), request_id });
  }

  /** Sends the input that waits for the next report. */
  flush(): void {
    if (this.#waiting === undefined) return;
    this.#emit("input_activity", this.#state(this.#waiting));
    this.#waiting = undefined;
    clearTimeout(this.#timer);
    this.#timer = setTimeout(() => {
      this.#timer = undefined;
      this.flush();
    }, reportInterval);
    this.#timer.unref();
  }

  close(): void {
    this.flush();
    clearTimeout(this.#timer);
  }

  #state(epoch: number) {
    return { epoch, document: this.#document, typed: this.#typed };
  }
}
