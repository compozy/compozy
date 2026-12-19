/**
 * Maturity vocabulary shared by the frontmatter schema (`source.config.ts`) and the masthead that
 * renders it. One fixed set of words keeps COPY.md's claim standards checkable: a page either
 * carries one of these labels or documents shipped behavior and carries none.
 *
 * Kept out of `source.config.ts` because that module may only export collections.
 */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/docs_ui";
export const MATURITY_LEVELS = ["shipped", "beta", "alpha"] as const;

export type MaturityLevel = (typeof MATURITY_LEVELS)[number];

const MATURITY_LABELS: Record<MaturityLevel, string> = {
  shipped: "Shipped",
  beta: "Beta",
  alpha: "Alpha",
};

export function maturityLabel(level: MaturityLevel, locale: Locale = "en"): string {
  if (level === "shipped") return m.docs_ui_shipped({}, { locale });
  return MATURITY_LABELS[level];
}
