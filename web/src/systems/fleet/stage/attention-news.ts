/**
 * Decides when a screen reader hears that a session needs the owner. It tells only new questions,
 * and a busy map never talks more than one time in ten seconds.
 */
export interface Ask {
  /** One question of one session. A second question of the same session is news again. */
  key: string;
  title: string;
  computer: string;
}

export interface News {
  /** Grows with each message, so two equal messages are still two. */
  id: number;
  /** The first new question. */
  ask: Ask;
  /** All new questions of this message. */
  count: number;
}

export const QUIET_MS = 10_000;

export class AttentionNews {
  /** Null before the first picture. What waits already at that time is not news. */
  private known: ReadonlySet<string> | null = null;
  private fresh: readonly Ask[] = [];
  private tell: ((news: News) => void) | null = null;
  private toldAt = -Infinity;
  private count = 0;
  private timer: ReturnType<typeof setTimeout> | undefined;

  listen(tell: (news: News) => void): () => void {
    this.tell = tell;
    this.plan();
    return () => {
      clearTimeout(this.timer);
      this.timer = undefined;
      this.tell = null;
    };
  }

  /** `asks` are all the questions that are open now. */
  update(asks: readonly Ask[]): void {
    const { known } = this;
    this.known = new Set(asks.map(({ key }) => key));
    if (!known) return;
    const waiting = new Set(this.fresh.map(({ key }) => key));
    // A question that got its answer while it waited here is no news.
    this.fresh = asks.filter(({ key }) => waiting.has(key) || !known.has(key));
    this.plan();
  }

  private plan(): void {
    if (!this.tell || this.timer || this.fresh.length === 0) return;
    const wait = this.toldAt + QUIET_MS - performance.now();
    if (wait <= 0) this.send();
    else this.timer = setTimeout(this.send, wait);
  }

  private send = (): void => {
    this.timer = undefined;
    const [ask] = this.fresh;
    if (!ask || !this.tell) return;
    this.count += 1;
    this.toldAt = performance.now();
    const news = { id: this.count, ask, count: this.fresh.length };
    this.fresh = [];
    this.tell(news);
  };
}
