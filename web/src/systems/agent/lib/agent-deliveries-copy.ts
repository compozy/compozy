import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import type { PillTone } from "@compozy/ui";

import type { AgentDelivery } from "../types";
import type { DeliveryKind, DeliveryPeriod } from "./agent-deliveries-query";

export const DELIVERY_KIND_LABELS: Record<DeliveryKind, typeof m.agent_deliveries_kind_all> = {
  all: m.agent_deliveries_kind_all,
  report: m.agent_deliveries_kind_report,
  file: m.agent_deliveries_kind_file,
  pull_request: m.agent_deliveries_kind_pull_request,
};

export const DELIVERY_PERIOD_LABELS: Record<DeliveryPeriod, typeof m.agent_deliveries_period_all> =
  {
    "7d": m.agent_deliveries_period_week,
    "30d": m.agent_deliveries_period_month,
    all: m.agent_deliveries_period_all,
  };

export interface DeliveryState {
  label: string;
  tone: PillTone;
  /** The daemon's own sentence. It is too long for a pill. */
  sentence?: boolean;
}

const PR_STATES: Record<string, { label: typeof m.agent_deliveries_pr_open; tone: PillTone }> = {
  open: { label: m.agent_deliveries_pr_open, tone: "neutral" },
  draft: { label: m.agent_deliveries_pr_draft, tone: "neutral" },
  merged: { label: m.agent_deliveries_pr_merged, tone: "success" },
  closed: { label: m.agent_deliveries_pr_closed, tone: "neutral" },
};

/** What the daemon knows now about a delivery: the pull request, or the file on the disk. */
export function deliveryState(
  delivery: AgentDelivery,
  unavailable: string,
  locale: Locale
): DeliveryState | null {
  if (delivery.kind === "pull_request") {
    if (!delivery.pr_state) {
      return { label: m.agent_deliveries_pr_unknown({}, { locale }), tone: "neutral" };
    }
    const known = PR_STATES[delivery.pr_state];
    return known
      ? { label: known.label({}, { locale }), tone: known.tone }
      : { label: delivery.pr_state, tone: "neutral" };
  }
  switch (delivery.file_state) {
    case "unchanged":
      return { label: m.agent_deliveries_file_unchanged({}, { locale }), tone: "neutral" };
    case "changed":
      return { label: m.agent_deliveries_file_changed({}, { locale }), tone: "neutral" };
    case "missing":
      return { label: m.agent_deliveries_file_missing({}, { locale }), tone: "warning" };
    case "unavailable":
      return { label: unavailable, tone: "warning", sentence: true };
    default:
      return null;
  }
}

export function deliveryDay(iso: string, locale: Locale) {
  const at = new Date(iso);
  return Number.isNaN(at.getTime()) ? "" : at.toLocaleDateString(locale, { dateStyle: "long" });
}
