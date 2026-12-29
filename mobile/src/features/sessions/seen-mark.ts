import type { SessionSummary } from "@/data/sessions";

/** The reader sees each result, so its "Done" or "Failed" mark does not stay in the list. */
export class SeenMark {
  private seenAt: string | null = null;

  constructor(private readonly markSeen: () => Promise<unknown>) {}

  mark(summary: SessionSummary) {
    if (summary.badge !== "done" && summary.badge !== "failed") return;
    if (this.seenAt === summary.updated_at) return;
    this.seenAt = summary.updated_at;
    this.markSeen().catch(() => {
      this.seenAt = null;
    });
  }

  reset() {
    this.seenAt = null;
  }
}
