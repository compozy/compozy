import type { Evidence } from "../types";

/** Stroke dashes per evidence: solid is a stored link, dashed a rule, dotted a missing record. */
export const EVIDENCE_DASH: Record<Evidence, string | undefined> = {
  recorded: undefined,
  derived: "6 4",
  unknown: "1.5 5",
};

export const EVIDENCE_STROKE: Record<Evidence, string> = {
  recorded: "var(--color-fg-2)",
  derived: "var(--color-fg-2)",
  unknown: "var(--color-subtle)",
};
