/**
 * One screen, one queue.
 *
 * Writes, resets and snapshot replays all mutate the same emulator, and a write
 * only resolves when the emulator has finished parsing it. Left unordered, a
 * write issued before a gap can land *after* the reset that was meant to
 * replace it, putting pre-gap bytes back on a screen that had already moved on.
 *
 * Everything that touches the screen goes through here, so the order on screen
 * is the order the operations were issued in.
 */
export const TERMINAL_RENDER_BUFFER_BYTES = 1024 * 1024;
export const TERMINAL_RENDER_BUFFER_FRAMES = 1024;

const WRITE_BUDGET = 8192;
const ECHO_BYTES = 64;
const WRITE_DEADLINE_MS = 8;

type PendingOperation = {
  operation: (() => Promise<void>) | null;
  bytes: number;
  frames: number;
};

type Paint = (data: Uint8Array, through: bigint, replayComplete: boolean) => Promise<void>;

interface OutputBatch {
  chunks: Uint8Array[];
  bytes: number;
  charged: number;
  end: bigint;
  complete: boolean;
  paint: Paint;
  fail: (error: unknown) => void;
}

function joinBatch(batch: OutputBatch): Uint8Array {
  if (batch.chunks.length === 1) return batch.chunks[0]!;
  const output = new Uint8Array(batch.bytes);
  let offset = 0;
  for (const chunk of batch.chunks) {
    output.set(chunk, offset);
    offset += chunk.byteLength;
  }
  return output;
}

export class TerminalEmulatorQueue {
  private chain: Promise<void> = Promise.resolve();
  private readonly pending = new Set<PendingOperation>();
  private pendingBytes = 0;
  private pendingFrames = 0;
  private batch?: OutputBatch;
  private deadline?: ReturnType<typeof setTimeout>;
  private frame?: number;
  private hidden = false;
  private resume?: () => void;

  constructor(private readonly onOverflow: (through: bigint) => void) {}

  setVisible(visible: boolean): void {
    this.hidden = !visible;
    if (visible) {
      this.flush();
      this.resume?.();
      this.resume = undefined;
    } else {
      this.cancelSchedule();
    }
  }

  /**
   * Charge each frame against both limits even when it shares a parse callback.
   *
   * `charged` counts against the byte limit; the caller lowers it for output
   * that another limit already bounds.
   */
  output(
    seq: bigint,
    data: Uint8Array,
    complete: boolean,
    paint: Paint,
    fail: (error: unknown) => void,
    charged = data.byteLength
  ): void {
    if (
      this.batch &&
      (this.batch.end !== seq || this.batch.bytes + data.byteLength > WRITE_BUDGET)
    ) {
      this.flush();
    }
    const end = seq + BigInt(data.byteLength);
    if (
      this.exceedsLimit(charged + (this.batch?.charged ?? 0), 1 + (this.batch?.chunks.length ?? 0))
    ) {
      this.overflow(end);
      return;
    }
    const batch: OutputBatch = (this.batch ??= {
      chunks: [],
      bytes: 0,
      charged: 0,
      end,
      complete,
      paint,
      fail,
    });
    batch.chunks.push(data);
    batch.end = end;
    batch.bytes += data.byteLength;
    batch.charged += charged;
    batch.complete = complete;
    const echo = !this.hidden && this.pendingFrames === 0 && batch.bytes <= ECHO_BYTES;
    if (echo || complete || batch.bytes >= WRITE_BUDGET) this.flush();
    else if (!this.hidden && this.deadline === undefined) {
      this.deadline = setTimeout(() => this.flush(), WRITE_DEADLINE_MS);
      if (typeof requestAnimationFrame === "function")
        this.frame = requestAnimationFrame(() => this.flush());
    }
  }

  flush(): void {
    const batch = this.batch;
    if (!batch) return;
    this.cancelSchedule();
    this.batch = undefined;
    void this.enqueue(
      () => batch.paint(joinBatch(batch), batch.end, batch.complete),
      batch.charged,
      batch.chunks.length
    ).catch(batch.fail);
  }

  /** Resets, redaction markers and snapshot recovery never share a parse with output. */
  run(operation: () => Promise<void>, bytes = 0, through = 0n): Promise<void> {
    this.flush();
    if (bytes > 0 && this.exceedsLimit(bytes, 1)) {
      this.overflow(through);
      return Promise.resolve();
    }
    return this.enqueue(operation, bytes, 1);
  }

  get busy(): boolean {
    return Boolean(this.batch || this.pendingFrames);
  }

  drain(): Promise<void> {
    this.flush();
    return this.chain;
  }

  private cancelSchedule(): void {
    if (this.deadline !== undefined) clearTimeout(this.deadline);
    if (this.frame !== undefined) cancelAnimationFrame(this.frame);
    this.deadline = undefined;
    this.frame = undefined;
  }

  private exceedsLimit(bytes: number, frames: number): boolean {
    return (
      this.pendingBytes + bytes > TERMINAL_RENDER_BUFFER_BYTES ||
      this.pendingFrames + frames > TERMINAL_RENDER_BUFFER_FRAMES
    );
  }

  private overflow(through: bigint): void {
    void this.discardPending();
    this.onOverflow(through);
  }

  /** Drop unparsed work, then wait for any write already inside xterm. */
  discardPending(): Promise<void> {
    this.cancelSchedule();
    this.batch = undefined;
    for (const pending of this.pending) {
      pending.operation = null;
      this.release(pending);
    }
    this.pending.clear();
    // Release a cancelled queue head without making subsequent output visible.
    this.resume?.();
    this.resume = undefined;
    return this.chain;
  }

  private release(pending: PendingOperation): void {
    this.pendingBytes -= pending.bytes;
    this.pendingFrames -= pending.frames;
  }

  private enqueue(operation: () => Promise<void>, bytes: number, frames: number): Promise<void> {
    const pending: PendingOperation = { operation, bytes, frames };
    this.pending.add(pending);
    this.pendingBytes += bytes;
    this.pendingFrames += frames;
    const invoke = async () => {
      if (this.hidden && pending.operation) {
        await new Promise<void>(resolve => {
          this.resume = resolve;
        });
      }
      this.pending.delete(pending);
      const work = pending.operation;
      pending.operation = null;
      if (!work) return;
      try {
        await work();
      } finally {
        this.release(pending);
      }
    };
    const next = this.chain.then(invoke);
    this.chain = next.catch(() => undefined);
    return next;
  }
}
