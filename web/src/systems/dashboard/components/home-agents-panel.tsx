import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { ChevronRight } from "@compozy/ui/icons";

import { Button, cn, Empty, Panel, Section, SkeletonRegion } from "@compozy/ui";

import type { HomeAgentRow } from "../hooks/use-home-agents";
import { HomeAgentsHeader } from "./home-zone-parts";
import {
  HOME_AGENTS_DETAIL,
  HOME_AGENTS_NAME_CLASS,
  HOME_AGENTS_ROW_CLASS,
} from "./home-zone-shape";
import { HomeAgentsPanelSkeleton } from "./home-zone-skeletons";
import { AgentIdentityChip } from "@/systems/agent/components/agent-identity-mark";

export interface HomeAgentsPanelProps {
  rows: HomeAgentRow[];
  /** The agent catalog has not answered yet: the zone shows its loading shape, never "no agents". */
  loading?: boolean;
}

function formatRuntimeHours(runtimeSeconds: number, locale: Locale): string {
  return m.dashboard_hours(
    {
      value: (runtimeSeconds / 3600).toLocaleString(locale, {
        minimumFractionDigits: 1,
        maximumFractionDigits: 1,
        useGrouping: false,
      }),
    },
    { locale }
  );
}

/**
 * Zone 5a — the agent fleet with exact lifetime session metrics; the runtime
 * bar normalizes against the busiest agent in neutral ink.
 */
export function HomeAgentsPanel({ rows, loading = false }: HomeAgentsPanelProps) {
  const locale = useLocale();

  if (loading && rows.length === 0) {
    return (
      <SkeletonRegion label={m.dashboard_loading_agents({}, { locale })}>
        <HomeAgentsPanelSkeleton />
      </SkeletonRegion>
    );
  }

  return (
    <Section
      bodyClassName="flex flex-1 flex-col"
      className="flex min-h-full flex-col"
      data-slot="home-agents"
      label={m.dashboard_agents({}, { locale })}
      right={
        <span className="text-eyebrow text-muted-foreground">
          {m.dashboard_runtime_all_time({}, { locale })}
        </span>
      }
    >
      <Panel
        bodyClassName="flex flex-1 flex-col p-0"
        className="flex-1"
        foot={
          <Button nativeButton={false} render={<Link to="/agents" />} size="sm" variant="link">
            {m.dashboard_view_agents({}, { locale })}
            <ChevronRight aria-hidden="true" />
          </Button>
        }
      >
        {rows.length === 0 ? (
          <Empty
            description={m.dashboard_create_an_agent_to_start_working_with_it({}, { locale })}
            title={m.dashboard_no_agents_in_this_project({}, { locale })}
          />
        ) : (
          <div className="@container/fleet flex flex-1 flex-col">
            <HomeAgentsHeader />
            <div className="flex flex-1 flex-col divide-y divide-line-soft">
              {rows.map(row => (
                <Link
                  className={cn(
                    HOME_AGENTS_ROW_CLASS,
                    "transition-colors duration-base hover:bg-surface-2 focus-visible:shadow-focus-inset focus-visible:outline-none"
                  )}
                  data-slot="home-agent-row"
                  key={row.name}
                  params={{ name: row.name }}
                  to="/agents/$name"
                >
                  <span className={HOME_AGENTS_NAME_CLASS}>
                    <AgentIdentityChip name={row.name} size={20} />
                  </span>
                  <AgentCount value={row.active} />
                  <AgentCount className={HOME_AGENTS_DETAIL} value={row.sessions} />
                  <AgentCount
                    className={HOME_AGENTS_DETAIL}
                    tone={row.failed > 0 ? "destructive" : undefined}
                    value={row.failed}
                  />
                  <span className="flex min-w-0 items-center gap-2.5">
                    <span className="h-1 min-w-0 flex-1 overflow-hidden rounded-pill bg-surface-2">
                      <span
                        className="block h-full rounded-pill bg-viz-bar"
                        style={{ width: `${Math.round(row.runtimeShare * 100)}%` }}
                      />
                    </span>
                    <span className="shrink-0 text-eyebrow tabular-nums text-subtle">
                      {formatRuntimeHours(row.runtimeSeconds, locale)}
                    </span>
                  </span>
                </Link>
              ))}
            </div>
          </div>
        )}
      </Panel>
    </Section>
  );
}

function AgentCount({
  value,
  tone,
  className,
  ...props
}: {
  value: number;
  tone?: "destructive";
} & React.ComponentProps<"span">) {
  const color =
    tone === "destructive"
      ? "text-destructive"
      : value === 0
        ? "text-faint"
        : "text-muted-foreground";
  return (
    <span className={cn("text-end text-small-body tabular-nums", color, className)} {...props}>
      {value}
    </span>
  );
}
