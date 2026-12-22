import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_details";

import type { SessionUsage } from "@/data/session-actions";
import { numberFormat } from "@/lib/number-format";

import type { ContextReading } from "../composer/context-usage";

export interface UsageFact {
  id: "cost" | "tokens" | "turns";
  label: string;
  value: string;
}

const known = (value: number | null | undefined): value is number =>
  typeof value === "number" && Number.isFinite(value);

function money(amount: number, currency: string | undefined, locale: Locale): string {
  const code = currency?.trim().toUpperCase() ?? "";
  // Below one unit, a third digit keeps small amounts readable, as on the desktop.
  const digits = Math.abs(amount) < 1 ? 3 : 2;
  return numberFormat(locale, {
    style: "currency",
    currency: /^[A-Z]{3}$/.test(code) ? code : "USD",
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  }).format(amount);
}

/**
 * The status of the computer decides, and not the amount (`web/src/lib/cost-provenance.ts`). An
 * estimate always has its mark. Null when the computer reported no cost.
 */
function costText(
  { cost_status, total_cost, cost_currency }: SessionUsage,
  locale: Locale
): string | null {
  switch (cost_status) {
    case "included":
      return m.mobile_details_cost_included({}, { locale });
    case "unknown":
      return m.mobile_details_cost_unavailable({}, { locale });
    case "estimated":
      return known(total_cost) ? `≈ ${money(total_cost, cost_currency, locale)}` : null;
    case "actual":
      return known(total_cost) ? money(total_cost, cost_currency, locale) : null;
    default:
      return null;
  }
}

/** What the session spent. A fact that the agent did not report is absent. */
export function usageFacts(usage: SessionUsage, locale: Locale): UsageFact[] {
  const number = numberFormat(locale);
  const facts: [UsageFact["id"], string, string | null][] = [
    ["cost", m.mobile_details_total_cost({}, { locale }), costText(usage, locale)],
    [
      "tokens",
      m.mobile_details_total_tokens({}, { locale }),
      known(usage.total_tokens) ? number.format(usage.total_tokens) : null,
    ],
    [
      "turns",
      m.mobile_details_turns({}, { locale }),
      usage.turn_count > 0 ? number.format(usage.turn_count) : null,
    ],
  ];
  return facts.flatMap(([id, label, value]) => (value ? [{ id, label, value }] : []));
}

/** The context that the computer reports. An old or missing report gives null. */
export function usageContext({ context }: SessionUsage): ContextReading | null {
  const { state, stale, used, size } = context;
  if (stale || (state !== "reported" && state !== "estimated_size")) return null;
  return known(used) && known(size) && used >= 0 && size > 0 ? { used, size } : null;
}
