import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";
import { Coins } from "@compozy/ui/icons";

import { Collapsible, CollapsibleContent, Metric, MetricGrid } from "@compozy/ui";
import { describeCost } from "@/lib/cost-provenance";

import { hasReportableUsage } from "./session-inspector.logic";
import {
  SessionInspectorDisclosureHead,
  SessionInspectorEmpty,
  SessionInspectorSection,
  SessionInspectorSectionHead,
} from "./session-inspector-section";
import { SessionInspectorUsageSkeleton } from "./session-inspector-skeleton";
import type { InspectorUsage } from "./session-inspector-types";
import { SESSION_INSPECTOR_TILE } from "./session-inspector-tile";

function formatNumber(value: number | undefined, locale: Locale): string {
  if (typeof value !== "number" || !Number.isFinite(value)) return "—";
  return value.toLocaleString(locale);
}

type UsageCost = ReturnType<typeof describeCost>;

/** The in/out/cache split, for the curious: one fold, closed by default. */
function UsageBreakdown({ usage }: { usage: InspectorUsage }) {
  const locale = useLocale();

  return (
    <Collapsible>
      <SessionInspectorDisclosureHead data-testid="session-inspector-usage-breakdown-toggle">
        {m.session_inspector_token_breakdown({}, { locale })}
      </SessionInspectorDisclosureHead>
      <CollapsibleContent>
        <MetricGrid
          columns={2}
          className="grid-cols-2 gap-2 pt-2"
          data-testid="session-inspector-usage-breakdown"
        >
          <Metric
            size="compact"
            className={SESSION_INSPECTOR_TILE}
            data-testid="session-inspector-usage-tokens-in"
            label={m.session_inspector_tokens_in({}, { locale })}
            value={formatNumber(usage.tokensIn, locale)}
          />
          <Metric
            size="compact"
            className={SESSION_INSPECTOR_TILE}
            data-testid="session-inspector-usage-tokens-out"
            label={m.session_inspector_tokens_out({}, { locale })}
            value={formatNumber(usage.tokensOut, locale)}
          />
          {usage.cacheReadTokens != null ? (
            <Metric
              size="compact"
              className={SESSION_INSPECTOR_TILE}
              label={m.session_inspector_cache_read({}, { locale })}
              value={formatNumber(usage.cacheReadTokens, locale)}
            />
          ) : null}
          {usage.cacheWriteTokens != null ? (
            <Metric
              size="compact"
              className={SESSION_INSPECTOR_TILE}
              label={m.session_inspector_cache_write({}, { locale })}
              value={formatNumber(usage.cacheWriteTokens, locale)}
            />
          ) : null}
        </MetricGrid>
      </CollapsibleContent>
    </Collapsible>
  );
}

/** What the agent reported: the cost and total tiles, then the closed token breakdown. */
function ReportedUsage({ usage, cost }: { usage: InspectorUsage; cost: UsageCost }) {
  const locale = useLocale();

  return (
    <>
      <MetricGrid
        columns={2}
        className="grid-cols-2 gap-2"
        data-testid="session-inspector-usage-grid"
      >
        <Metric
          size="compact"
          className={SESSION_INSPECTOR_TILE}
          data-testid="session-inspector-usage-cost"
          label={m.session_inspector_total_cost({}, { locale })}
          subtext={cost.note ?? undefined}
          value={
            // The provenance word is a sentence, never dressed as an amount.
            cost.isAmount ? (
              cost.value
            ) : (
              <span className="text-small-body font-medium text-fg">{cost.value}</span>
            )
          }
        />
        <Metric
          size="compact"
          className={SESSION_INSPECTOR_TILE}
          data-testid="session-inspector-usage-total-tokens"
          label={m.session_inspector_total_tokens({}, { locale })}
          value={formatNumber(usage.totalTokens, locale)}
        />
      </MetricGrid>
      <UsageBreakdown usage={usage} />
    </>
  );
}

/** Usage while its first read is in flight, once reported, or when the agent has reported nothing. */
function UsageBody({
  usage,
  cost,
  loading,
}: {
  usage: InspectorUsage | null | undefined;
  cost: UsageCost;
  loading: boolean;
}) {
  const locale = useLocale();

  if (usage != null && hasReportableUsage(usage, cost)) {
    return <ReportedUsage usage={usage} cost={cost} />;
  }
  if (loading) return <SessionInspectorUsageSkeleton />;
  return (
    <SessionInspectorEmpty
      data-testid="session-inspector-usage-empty"
      description={m.session_inspector_token_counts_and_cost_land_here_once_the({}, { locale })}
      icon={Coins}
      title={m.session_inspector_no_usage_yet({}, { locale })}
    />
  );
}

export function SessionInspectorUsageSection({
  usage,
  loading = false,
}: {
  usage: InspectorUsage | null | undefined;
  /** The first usage read is in flight: tiles, not the "No usage yet" empty state. */
  loading?: boolean;
}) {
  const locale = useLocale();

  const cost = describeCost(
    {
      status: usage?.costStatus,
      source: usage?.costSource,
      amount: usage?.costUsd,
      currency: usage?.costCurrency,
    },
    locale
  );
  const turnCount = usage?.turnCount ?? 0;

  return (
    <SessionInspectorSection data-testid="session-inspector-usage">
      <SessionInspectorSectionHead
        meta={
          turnCount > 0 ? (
            <span data-testid="session-inspector-usage-turns">
              {m.session_inspector_across_turns(
                {
                  count: turnCount.toLocaleString(locale),
                  suffix: turnCount === 1 ? "" : "s",
                },
                { locale }
              )}
            </span>
          ) : undefined
        }
      >
        {m.session_inspector_tokens_cost({}, { locale })}
      </SessionInspectorSectionHead>
      <UsageBody usage={usage} cost={cost} loading={loading} />
    </SessionInspectorSection>
  );
}
