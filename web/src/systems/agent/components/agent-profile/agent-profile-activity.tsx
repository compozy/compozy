import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
/** The agent's payoff in numbers: how much it did, when, and what it cost. */
import { Moon } from "@compozy/ui/icons";
import { useState } from "react";

import { Chart, Empty, Eyebrow, Panel, PillGroup, Section, StatusBreakdown } from "@compozy/ui";

import {
  HOME_OUTCOMES_LEGEND_CLASS,
  HOME_USAGE_HEADLINE_CLASS,
  HomePulseHeatmap,
} from "@/systems/dashboard";
import { useProfileReadScope } from "@/systems/profiles";
import {
  ProviderUsageRow,
  providerUsageRowNames,
  useProviderUsage,
  useProviderUsagePreferences,
  useUsageClock,
} from "@/systems/provider-usage";

import { agentActivityView, agentCostView } from "../../lib/agent-profile";
import type { AgentActivityPayload } from "../../types";

const SERIES = (locale: Locale) =>
  [
    {
      key: "quiet",
      get label() {
        return m.agent_nothing_new({}, { locale });
      },
      fill: "var(--color-bar-fill)",
    },
    {
      key: "reported",
      get label() {
        return m.agent_told_you_something({}, { locale });
      },
      fill: "var(--color-viz-bar)",
    },
    {
      key: "needed",
      get label() {
        return m.agent_needed_you({}, { locale });
      },
      fill: "var(--color-fg)",
    },
  ] as const;

const WINDOWS = (locale: Locale) => [
  {
    value: "7",
    get label() {
      return m.agent_7_days({}, { locale });
    },
  },
  {
    value: "30",
    get label() {
      return m.agent_30_days({}, { locale });
    },
  },
];

/** The dashboard's chart headline: the number, then what it means on one line. */
function Headline({ value, note }: { value: string; note: string }) {
  return (
    <div className={HOME_USAGE_HEADLINE_CLASS}>
      <span className="text-kpi-value font-semibold text-fg-strong tabular-nums">{value}</span>
      <span className="text-small-body text-subtle">{note}</span>
    </div>
  );
}

function Legend() {
  const locale = useLocale();

  return (
    <div className={HOME_OUTCOMES_LEGEND_CLASS}>
      {SERIES(locale).map(entry => (
        <span className="inline-flex items-center gap-1.5" key={entry.key}>
          <span
            aria-hidden="true"
            className="size-2 rounded-xs"
            style={{ background: entry.fill }}
          />
          {entry.label}
        </span>
      ))}
    </div>
  );
}

export function AgentFirstDay({ name, alwaysOn }: { name: string; alwaysOn: boolean }) {
  const locale = useLocale();

  return (
    <Section label={m.agent_how_its_been_going({}, { locale })}>
      <Panel bodyClassName="px-6 py-14">
        <Empty
          description={
            alwaysOn
              ? m.agent_add_it_to_a_project_and_everything_it({}, { locale })
              : m.agent_start_a_session_and_everything_it_does_finds({}, { locale })
          }
          fill={false}
          icon={Moon}
          title={m.agent_name_hasnt_started_yet({ name }, { locale })}
        />
      </Panel>
    </Section>
  );
}

/** No route answers yet: says so, instead of claiming the agent did nothing. */
export function AgentActivityUnavailable() {
  const locale = useLocale();

  return (
    <Section label={m.agent_how_its_been_going({}, { locale })}>
      <Panel bodyClassName="px-6 py-10">
        <Empty
          description={m.agent_this_version_of_compozyos_doesnt_report_activity_for({}, { locale })}
          fill={false}
          icon={Moon}
          size="compact"
          title={m.agent_activity_isnt_available_yet({}, { locale })}
        />
      </Panel>
    </Section>
  );
}

export function AgentActivitySection({
  activity,
  label,
  onDemand,
}: {
  activity: AgentActivityPayload;
  label: string;
  onDemand: boolean;
}) {
  const locale = useLocale();

  const [days, setDays] = useState("30");
  const view = agentActivityView(activity, Number(days), locale);
  const cost = agentCostView(activity, locale);
  return (
    <>
      <Section
        label={m.agent_how_its_been_going({}, { locale })}
        right={<PillGroup items={WINDOWS(locale)} onChange={setDays} size="sm" value={days} />}
      >
        <Panel bodyClassName="flex flex-col gap-3">
          <Headline
            note={(view.reports === 1 ? m.agent_report_per_day_one : m.agent_report_per_day_many)(
              { per_day: view.perDay.toLocaleString(locale) },
              { locale }
            )}
            value={view.reports.toLocaleString(locale)}
          />
          <Chart
            ariaLabel={m.agent_label_s_activity_day_by_day({ label }, { locale })}
            className="min-w-0"
            height={132}
            kind="stacked"
            labels={view.days.map(day => day.date)}
            legend={false}
            series={SERIES(locale).map(entry => ({
              label: entry.label,
              color: entry.fill,
              values: view.days.map(day => day[entry.key]),
            }))}
          />
          {onDemand ? null : <Legend />}
        </Panel>
      </Section>
      <Section
        label={m.agent_what_it_cost({}, { locale })}
        right={
          <span className="text-eyebrow text-muted-foreground">
            {m.agent_last_30_days({}, { locale })}
          </span>
        }
      >
        <Panel bodyClassName="flex flex-col gap-3">
          <Headline note={cost.note} value={cost.cost} />
          {cost.projects.length > 0 ? (
            <div className="-mx-5 flex flex-col gap-2.5 border-t border-line-soft px-5 pt-3.5">
              <Eyebrow className="text-subtle">{m.agent_by_project({}, { locale })}</Eyebrow>
              <StatusBreakdown
                items={cost.projects.map(project => ({
                  ...project,
                  label: (
                    <span className="min-w-0 truncate" title={project.label}>
                      {project.label}
                    </span>
                  ),
                }))}
              />
            </div>
          ) : null}
        </Panel>
      </Section>
    </>
  );
}

export function AgentRhythmSection({ activity }: { activity: AgentActivityPayload }) {
  const locale = useLocale();

  const busiest = activity.busy_by_hour.reduce<AgentActivityPayload["busy_by_hour"][number] | null>(
    (best, bucket) => (bucket.events > (best?.events ?? 0) ? bucket : best),
    null
  );
  if (activity.busy_by_hour.length === 0) return null;
  return (
    <HomePulseHeatmap
      label={m.agent_when_its_busy({}, { locale })}
      pulse={{
        buckets: [...activity.busy_by_hour],
        busiest,
        longest_session: null,
        window_days: 14,
      }}
    />
  );
}

/** The agent's subscription, when the operator's usage reads know about its provider. */
export function AgentPlanCard({ provider }: { provider: string | null }) {
  const locale = useLocale();

  const { destination } = useProfileReadScope();
  const usage = useProviderUsage(destination, { enabled: Boolean(provider) });
  const { namesHidden } = useProviderUsagePreferences(usage.viewModel?.profileId ?? "");
  const now = useUsageClock();
  const rows = usage.viewModel?.rows ?? [];
  // A provider that uses the proxy has one row for each account there.
  const own = rows.filter(row => row.providerId === provider);
  if (own.length === 0) return null;
  const names = providerUsageRowNames(rows, namesHidden);
  return (
    <Section label={m.agent_your_plan({}, { locale })}>
      {/* The row keeps its own 16px inset, so the body adds what lands it on the panel's 20px edge. */}
      <Panel bodyClassName="@container/usage p-1">
        <ul className="flex max-h-96 flex-col overflow-y-auto [scrollbar-width:thin]">
          {own.map(row => (
            <li key={row.id}>
              <ProviderUsageRow
                className="overflow-hidden rounded-lg"
                isMacHost={usage.viewModel?.keychainSupported ?? false}
                now={now}
                name={names.get(row.id)}
                row={row}
              />
            </li>
          ))}
        </ul>
      </Panel>
    </Section>
  );
}
