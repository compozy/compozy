import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import { Chart, Empty, Eyebrow, Panel, PillGroup, Section } from "@compozy/ui";

import {
  HOME_USAGE_WINDOWS,
  normalizeHomeUsageWindow,
  type HomeOverview,
  type HomeUsageWindow,
} from "../types";
import { formatHomeTokens } from "../lib/home-formatters";
import { HomeProfileShare } from "./home-profile-share";
import { HOME_USAGE_HEADLINE_CLASS } from "./home-zone-shape";
import { humanizeAgentSlug } from "@/systems/agent";

export interface HomeUsageChartProps {
  /** The aggregate read is on — the labeled per-profile breakdown belongs. */
  profileAggregate?: boolean;
  usage: HomeOverview["usage"];
  window: HomeUsageWindow;
  onWindowChange: (window: HomeUsageWindow) => void;
}

function usageFigure(usage: HomeOverview["usage"], locale: Locale = getLocale()): string {
  const cost = usage.estimated_cost;
  if (cost === undefined || cost === null) {
    if (usage.cost_status === "included") {
      return m.dashboard_cost_included_length_days({ length: usage.days.length }, { locale });
    }
    return m.dashboard_length_days({ length: usage.days.length }, { locale });
  }
  const head = [
    "≈",
    cost.toLocaleString(getLocale(), {
      minimumFractionDigits: 2,
      maximumFractionDigits: 2,
      useGrouping: false,
    }),
    usage.cost_currency,
    m.dashboard_estimate({}, { locale }),
  ]
    .filter(part => part !== undefined && part !== null && part !== "")
    .join(" ");
  return m.dashboard_head_length_days({ head, length: usage.days.length }, { locale });
}

/**
 * Zone 4b — tokens per day for the persisted 7/30/90d window, painted with
 * neutral data ink, plus the 30d per-agent share bar. Cost lines render only
 * from truthful provenance; the retention footnote appears when the window
 * outruns pruned history.
 */
export function HomeUsageChart({
  usage,
  window,
  onWindowChange,
  profileAggregate = false,
}: HomeUsageChartProps) {
  const locale = useLocale();

  const hasData = usage.days.some(day => day.tokens > 0);
  const costPerToken =
    usage.estimated_cost !== undefined && usage.estimated_cost !== null && usage.total_tokens > 0
      ? usage.estimated_cost / usage.total_tokens
      : null;

  const footnotes: string[] = [];
  if (usage.truncated) {
    footnotes.push(
      m.dashboard_showing_retention_days_of_window_days_days_older(
        { retention_days: usage.retention_days, window_days: usage.window_days },
        { locale }
      )
    );
  }
  if (usage.estimated_cost !== undefined && usage.estimated_cost !== null) {
    footnotes.push(m.dashboard_cost_is_estimated_from_model_catalog_pricing_and({}, { locale }));
  }

  return (
    <Section
      bodyClassName="flex flex-1 flex-col"
      className="flex min-h-full flex-col"
      data-slot="home-usage"
      label={m.dashboard_usage_cost({}, { locale })}
      right={
        <PillGroup
          items={HOME_USAGE_WINDOWS.map(value => ({
            value: String(value),
            label: m.dashboard_value_d({ value }, { locale }),
          }))}
          onChange={next => onWindowChange(normalizeHomeUsageWindow(Number(next)))}
          size="sm"
          value={String(window)}
        />
      }
    >
      <Panel bodyClassName="flex flex-1 flex-col gap-3" className="flex-1">
        <div className={HOME_USAGE_HEADLINE_CLASS}>
          <span className="text-kpi-value font-semibold text-fg-strong tabular-nums">
            {formatHomeTokens(usage.total_tokens, locale)}
          </span>
          <span className="text-small-body text-subtle">{usageFigure(usage, locale)}</span>
        </div>
        {hasData ? (
          <Chart
            ariaLabel={m.dashboard_tokens_per_day_over_the_selected_window_days(
              { window_days: usage.window_days },
              { locale }
            )}
            axisFormat={value => formatHomeTokens(value, locale)}
            className="min-h-[100px] flex-1"
            format={value =>
              costPerToken === null
                ? m.dashboard_format_home_tokens_tokens(
                    { format_home_tokens: String(formatHomeTokens(value, locale)) },
                    { locale }
                  )
                : m.dashboard_format_home_tokens_tokens_value(
                    {
                      format_home_tokens: String(formatHomeTokens(value, locale)),
                      value: (value * costPerToken).toLocaleString(locale, {
                        minimumFractionDigits: 2,
                        maximumFractionDigits: 2,
                        useGrouping: false,
                      }),
                    },
                    { locale }
                  )
            }
            height="fill"
            kind="area"
            labels={usage.days.map(day => day.date)}
            series={[{ label: "Tokens", values: usage.days.map(day => day.tokens) }]}
          />
        ) : (
          <Empty
            description={m.dashboard_daily_token_usage_charts_here_as_agents_work({}, { locale })}
            title={m.dashboard_no_usage_recorded_in_this_window({}, { locale })}
          />
        )}
        {footnotes.length > 0 ? (
          <p className="text-eyebrow leading-relaxed text-muted-foreground">
            {footnotes.join(" ")}
          </p>
        ) : null}
        <HomeAgentShare share={usage.agent_share} />
        {profileAggregate ? (
          <HomeProfileShare profiles={usage.profiles} windowDays={usage.window_days} />
        ) : null}
      </Panel>
    </Section>
  );
}

const SHARE_RAMP = [
  "var(--color-viz-line)",
  "var(--color-viz-bar)",
  "var(--color-viz-other)",
  "var(--color-bar-fill)",
] as const;

function HomeAgentShare({ share }: { share: HomeOverview["usage"]["agent_share"] }) {
  const locale = useLocale();

  if (share.length === 0) {
    return null;
  }
  const label = share
    .map(entry => `${humanizeAgentSlug(entry.agent_name)} ${Math.round(entry.fraction * 100)}%`)
    .join(", ");

  return (
    <div
      className="-mx-5 mt-auto border-t border-line-soft px-5 pt-3.5"
      data-slot="home-agent-share"
    >
      <div className="mb-2.5 flex items-center justify-between gap-3">
        <Eyebrow className="text-subtle">{m.dashboard_per_agent_share({}, { locale })}</Eyebrow>
        <span className="text-eyebrow text-muted-foreground">
          {m.dashboard_last_30_days({}, { locale })}
        </span>
      </div>
      <div
        aria-label={m.dashboard_token_share_by_agent_label({ label }, { locale })}
        className="flex h-2.5 gap-0.5 overflow-hidden rounded-xs"
        role="img"
      >
        {share.map((entry, index) => (
          <span
            key={entry.agent_name}
            style={{
              background: SHARE_RAMP[Math.min(index, SHARE_RAMP.length - 1)],
              width: `${Math.max(1, entry.fraction * 100)}%`,
            }}
          />
        ))}
      </div>
      <div className="mt-2.5 flex flex-wrap items-center gap-4 text-small-body text-muted-foreground">
        {share.map((entry, index) => (
          <span className="inline-flex items-center gap-1.5" key={entry.agent_name}>
            <span
              aria-hidden="true"
              className="size-2 rounded-xs"
              style={{ background: SHARE_RAMP[Math.min(index, SHARE_RAMP.length - 1)] }}
            />
            {humanizeAgentSlug(entry.agent_name)}{" "}
            <span className="text-eyebrow tabular-nums text-subtle">
              {Math.round(entry.fraction * 100)}% · {formatHomeTokens(entry.tokens, locale)}
            </span>
          </span>
        ))}
      </div>
    </div>
  );
}
