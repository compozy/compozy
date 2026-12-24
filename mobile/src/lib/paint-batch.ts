/** The longest wait for a paint. An app in the background can stay without one. */
const FALLBACK_MS = 100;

/** Runs `run` once, at the next animation frame or after the fallback. The result cancels it. */
function beforeNextPaint(run: () => void): () => void {
  const cancel = () => {
    cancelAnimationFrame(frame);
    clearTimeout(fallback);
  };
  const start = () => {
    cancel();
    run();
  };
  const frame = requestAnimationFrame(start);
  const fallback = setTimeout(start, FALLBACK_MS);
  return cancel;
}

/** Collects the items that arrive between two paints, so one call applies all of them in order. */
export class PaintBatch<Item> {
  private waiting: Item[] = [];
  private cancel: (() => void) | null = null;

  constructor(private readonly apply: (items: readonly Item[]) => void) {}

  push(item: Item) {
    this.waiting.push(item);
    this.cancel ??= beforeNextPaint(this.drain);
  }

  /** Applies the waiting items now. */
  drain = () => {
    const items = this.waiting;
    this.clear();
    if (items.length > 0) this.apply(items);
  };

  /** Drops the waiting items. */
  clear() {
    this.cancel?.();
    this.cancel = null;
    this.waiting = [];
  }
}
