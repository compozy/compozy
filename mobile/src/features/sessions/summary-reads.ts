import type { PromptSend } from "@compozy/client-core";

/** Tells a read whether a confirmation came after it began. */
export type StaleCheck = () => boolean;

/** A folder check that starts before its read. Only the refusals before it can follow its answer. */
export interface WorktreeCheck {
  refused: ReadonlySet<PromptSend>;
  stale: StaleCheck;
}

/**
 * The reads of the session status, one at a time. A request during a read starts one more read
 * after it. When the computer confirms a folder change, each read that began before it is old.
 */
export class SummaryReads {
  private reading: Promise<void> | null = null;
  private again = false;
  private confirmed = 0;

  constructor(
    private readonly read: (stale: StaleCheck) => Promise<void>,
    /** False when the store cannot read now, so no read starts, the next one included. */
    private readonly canRead: () => boolean
  ) {}

  /** The read now, or null. */
  get active(): Promise<void> | null {
    return this.reading;
  }

  request(): Promise<void> {
    if (!this.canRead()) return Promise.resolve();
    if (this.reading) {
      this.again = true;
      return this.reading;
    }
    this.reading = this.read(this.stale()).finally(() => {
      this.reading = null;
      if (!this.again) return;
      this.again = false;
      void this.request();
    });
    return this.reading;
  }

  /** The computer confirmed the folder of the session. No earlier answer can replace it. */
  confirm() {
    this.confirmed += 1;
  }

  /** Starts a check. It becomes true when a confirmation comes after this call. */
  stale(): StaleCheck {
    const confirmed = this.confirmed;
    return () => confirmed !== this.confirmed;
  }
}
