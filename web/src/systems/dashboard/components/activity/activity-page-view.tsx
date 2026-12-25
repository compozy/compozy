import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
/** S14: the Dashboard's Activity page, built from the Dashboard's own zones. */
import {
  CircleHelp,
  FileEdit,
  FilePlus2,
  FolderSearch,
  Globe,
  MoonStar,
  SquareTerminal,
  type LucideIcon,
} from "@compozy/ui/icons";
import { Fragment, type ReactNode } from "react";

import {
  Chart,
  Empty,
  Metric,
  MetricGrid,
  PAGE_CONTENT_GUTTER,
  Panel,
  Pill,
  Section,
  Sparkline,
  StatusBreakdown,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  cn,
  type PillTone,
} from "@compozy/ui";

import {
  STARTER_LABEL,
  type ActivityFilter,
  type ActivityModel,
  type ActivityResult,
  type ActivityRow,
} from "../../lib/activity-view";
import { HomePageMeta } from "../home-page-meta";
import { HomePulseHeatmap } from "../home-pulse-heatmap";
import {
  HOME_BODY_CLASS,
  HOME_OUTCOMES_LEGEND_CLASS,
  HOME_ZONE_PAIR_CLASS,
  HOME_ZONE_STACK_CLASS,
} from "../home-zone-shape";

const RESULT = (locale: Locale): Record<ActivityResult, { label: string; tone: PillTone }> => ({
  allowed: {
    get label() {
      return m.dashboard_allowed({}, { locale });
    },
    tone: "neutral",
  },
  declined: {
    get label() {
      return m.dashboard_declined({}, { locale });
    },
    tone: "neutral",
  },
  expired: {
    get label() {
      return m.dashboard_no_answer({}, { locale });
    },
    tone: "warning",
  },
});

// The chart paints an outcome in the color its figure and its rows use: amber is `No answer` alone.
const SERIES = (locale: Locale) =>
  [
    {
      key: "allowed",
      fill: "var(--color-viz-bar)",
      get label() {
        return m.dashboard_allowed({}, { locale });
      },
    },
    {
      key: "declined",
      fill: "var(--color-muted-foreground)",
      get label() {
        return m.dashboard_declined({}, { locale });
      },
    },
    {
      key: "expired",
      fill: "var(--color-warning)",
      get label() {
        return m.dashboard_no_answer({}, { locale });
      },
    },
  ] as const;

const ACTION_ICON: Record<string, LucideIcon> = {
  "Ran a command": SquareTerminal,
  "Wanted to run a command": SquareTerminal,
  "Edited a file": FileEdit,
  "Wanted to edit a file": FileEdit,
  "Wrote a file": FilePlus2,
  "Wanted to write a file": FilePlus2,
  "Read a file": FolderSearch,
  "Wanted to read a file": FolderSearch,
  "Looked something up": Globe,
  "Wanted to look something up": Globe,
};

export interface ActivityAgentMark {
  label: string;
  avatar: ReactNode;
}

function Trend({ label, values }: { label: string; values: readonly number[] }) {
  return <Sparkline ariaLabel={label} className="w-16" height={22} values={values} />;
}

function Stats({ filter, model }: { filter: ActivityFilter; model: ActivityModel }) {
  const locale = useLocale();

  const share = model.total > 0 ? Math.round((model.allowed / model.total) * 100) : 0;
  const series = (key: ActivityResult) => model.days.map(day => day[key]);
  return (
    <MetricGrid columns={4}>
      <Metric
        label={
          filter === "all"
            ? m.dashboard_actions({}, { locale })
            : m.dashboard_ran_without_you({}, { locale })
        }
        labelCase="eyebrow"
        subtext={m.dashboard_last_14_days({}, { locale })}
        trailing={
          <Trend
            label={m.dashboard_actions_per_day_over_the_last_14_days({}, { locale })}
            values={model.days.map(day => day.allowed + day.declined + day.expired)}
          />
        }
        value={model.total.toLocaleString(locale)}
      />
      <Metric
        label={m.dashboard_allowed({}, { locale })}
        labelCase="eyebrow"
        subtext={m.dashboard_share_went_straight_through({ share }, { locale })}
        trailing={
          <Trend label={m.dashboard_allowed_per_day({}, { locale })} values={series("allowed")} />
        }
        value={model.allowed.toLocaleString(locale)}
      />
      <Metric
        label={m.dashboard_declined({}, { locale })}
        labelCase="eyebrow"
        subtext={m.dashboard_a_rule_said_no({}, { locale })}
        trailing={
          <Trend label={m.dashboard_declined_per_day({}, { locale })} values={series("declined")} />
        }
        value={model.declined}
      />
      <Metric
        label={m.dashboard_no_answer({}, { locale })}
        labelCase="eyebrow"
        subtext={m.dashboard_waited_then_stopped({}, { locale })}
        tone={model.expired > 0 ? "warning" : "default"}
        trailing={
          <Trend label={m.dashboard_no_answer_per_day({}, { locale })} values={series("expired")} />
        }
        value={model.expired}
      />
    </MetricGrid>
  );
}

function Outcomes({ model }: { model: ActivityModel }) {
  const locale = useLocale();

  return (
    <Section
      label={m.dashboard_what_happened({}, { locale })}
      right={
        <span className="text-eyebrow text-muted-foreground">
          {m.dashboard_by_day({}, { locale })}
        </span>
      }
    >
      <Panel bodyClassName="flex flex-col gap-3">
        <Chart
          ariaLabel={m.dashboard_actions_per_day_by_outcome_over_the_last({}, { locale })}
          className="min-h-44"
          height="fill"
          kind="stacked"
          labels={model.days.map(day => day.date)}
          legend={false}
          series={SERIES(locale).map(item => ({
            label: item.label,
            color: item.fill,
            values: model.days.map(day => day[item.key]),
          }))}
        />
        <div className={HOME_OUTCOMES_LEGEND_CLASS}>
          {SERIES(locale).map(item => (
            <span className="inline-flex items-center gap-1.5" key={item.key}>
              <span
                aria-hidden="true"
                className="size-2 rounded-xs"
                style={{ background: item.fill }}
              />
              {item.label}
            </span>
          ))}
        </div>
      </Panel>
    </Section>
  );
}

function StartedBy({ row }: { row: ActivityRow }) {
  const locale = useLocale();

  if (row.starter === "unknown") {
    return (
      <span className="inline-flex items-center gap-1.5 text-subtle">
        <CircleHelp aria-hidden="true" className="size-3.5" />
        {m.dashboard_unknown({}, { locale })}
      </span>
    );
  }
  return (
    <span className="flex min-w-0 flex-col">
      <span className="wrap-anywhere">{STARTER_LABEL[row.starter]({}, { locale })}</span>
      {row.source ? (
        <span className="wrap-anywhere text-meta text-subtle">{row.source}</span>
      ) : null}
    </span>
  );
}

/** The action a log row records: its icon, its name and the exact detail. */
export function ActivityActionCell({
  icon: Icon,
  action,
  detail,
}: {
  icon: LucideIcon;
  action: string;
  detail: string;
}) {
  return (
    <TableCell className="w-2/5 min-w-48 whitespace-normal">
      <span className="flex min-w-0 items-start gap-2.5">
        <Icon aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-subtle" />
        <span className="flex min-w-0 flex-col">
          <span className="wrap-anywhere text-body text-fg">{action}</span>
          <span className="select-text whitespace-pre-wrap wrap-anywhere font-mono text-mono-id text-subtle">
            {detail}
          </span>
        </span>
      </span>
    </TableCell>
  );
}

export function ActivityLogHeader() {
  const locale = useLocale();

  return (
    <TableHeader>
      <TableRow>
        <TableHead>{m.dashboard_when({}, { locale })}</TableHead>
        <TableHead>{m.dashboard_what({}, { locale })}</TableHead>
        <TableHead>{m.dashboard_agent({}, { locale })}</TableHead>
        <TableHead>{m.dashboard_started_by({}, { locale })}</TableHead>
        <TableHead className="text-end">{m.dashboard_result({}, { locale })}</TableHead>
      </TableRow>
    </TableHeader>
  );
}

function Row({ row, agent }: { row: ActivityRow; agent: ActivityAgentMark }) {
  const locale = useLocale();

  const Icon = ACTION_ICON[row.action] ?? SquareTerminal;
  const result = RESULT(locale)[row.result];
  return (
    <TableRow>
      <TableCell className="w-16 font-mono text-mono-id text-subtle">{row.when}</TableCell>
      <ActivityActionCell action={row.action} detail={row.detail} icon={Icon} />
      <TableCell className="whitespace-normal">
        <span className="inline-flex items-center gap-2 wrap-anywhere">
          {agent.avatar}
          {agent.label}
        </span>
      </TableCell>
      <TableCell className="whitespace-normal">
        <StartedBy row={row} />
      </TableCell>
      <TableCell className="text-end">
        <Pill size="sm" tone={result.tone}>
          {result.label}
        </Pill>
      </TableCell>
    </TableRow>
  );
}

function Log({
  rows,
  agentMark,
}: {
  rows: readonly ActivityRow[];
  agentMark: (name: string, size: number) => ActivityAgentMark;
}) {
  const byDay = new Map<string, ActivityRow[]>();
  for (const row of rows) byDay.set(row.day, [...(byDay.get(row.day) ?? []), row]);
  return (
    <Panel bodyClassName="p-0">
      <Table className="min-w-[40rem]">
        <ActivityLogHeader />
        <TableBody>
          {[...byDay].map(([day, members]) => (
            <Fragment key={day}>
              <TableRow>
                <TableCell
                  className="bg-surface-2/40 py-1.5 text-eyebrow text-muted-foreground"
                  colSpan={5}
                >
                  {day}
                </TableCell>
              </TableRow>
              {members.map(row => (
                <Row agent={agentMark(row.agentName, 22)} key={row.id} row={row} />
              ))}
            </Fragment>
          ))}
        </TableBody>
      </Table>
    </Panel>
  );
}

export interface ActivityPageViewProps {
  filter: ActivityFilter;
  model: ActivityModel;
  rows: readonly ActivityRow[];
  truncated: boolean;
  workspaceName: string | null;
  agentMark: (name: string, size: number) => ActivityAgentMark;
}

export function ActivityPageView({
  filter,
  model,
  rows,
  truncated,
  workspaceName,
  agentMark,
}: ActivityPageViewProps) {
  const locale = useLocale();

  return (
    <div className="min-h-0 flex-1 overflow-y-auto" data-testid="activity-page">
      <div className={cn(PAGE_CONTENT_GUTTER, HOME_BODY_CLASS)}>
        <HomePageMeta workspaceName={workspaceName} />
        {model.total === 0 ? (
          <Panel>
            <Empty
              description={m.dashboard_when_a_heartbeat_automation_or_extension_does_something(
                {},
                { locale }
              )}
              icon={MoonStar}
              title={m.dashboard_nothing_ran_on_its_own_yet({}, { locale })}
            />
          </Panel>
        ) : (
          <div className={HOME_ZONE_STACK_CLASS}>
            <h2 className="text-detail-h1 font-medium text-fg-strong">{model.sentence}</h2>
            <Stats filter={filter} model={model} />
            <HomePulseHeatmap pulse={model.pulse} />
            <div className={HOME_ZONE_PAIR_CLASS}>
              <Outcomes model={model} />
              <div className="flex flex-col gap-5">
                <Section label={m.dashboard_who_started_it({}, { locale })}>
                  <Panel>
                    <StatusBreakdown
                      items={model.starters.map(item => ({
                        id: item.key,
                        label: item.label,
                        value: item.value,
                      }))}
                    />
                  </Panel>
                </Section>
                <Section label={m.dashboard_which_agents({}, { locale })}>
                  <Panel>
                    <StatusBreakdown
                      items={model.agents.map(({ name, value }) => {
                        const mark = agentMark(name, 18);
                        return { id: name, label: mark.label, swatch: mark.avatar, value };
                      })}
                    />
                  </Panel>
                </Section>
              </div>
            </div>
            <Section
              count={rows.length}
              label={m.dashboard_everything_it_did({}, { locale })}
              right={
                truncated ? (
                  <span className="text-eyebrow text-muted-foreground">
                    {m.dashboard_latest_1_000({}, { locale })}
                  </span>
                ) : undefined
              }
            >
              {rows.length > 0 ? (
                <Log agentMark={agentMark} rows={rows} />
              ) : (
                <Panel>
                  <Empty
                    description={m.dashboard_try_a_different_word({}, { locale })}
                    title={m.dashboard_nothing_matches_that({}, { locale })}
                  />
                </Panel>
              )}
            </Section>
          </div>
        )}
      </div>
    </div>
  );
}
