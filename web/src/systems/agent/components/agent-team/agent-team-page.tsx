import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
/** S2: the Agents window's body. A team to meet first, a catalog to search second. */
import { Users2 } from "@compozy/ui/icons";

import { Button, Empty, type ListingViewMode } from "@compozy/ui";

import { agentAlwaysOn, agentsByAttention, type AgentTeamMember } from "../../lib/agent-team";
import { AgentFleetSkeleton } from "../agent-fleet-skeleton";
import type { AgentTeamActions } from "./agent-team-card";
import { AgentAlwaysOnWelcome, AgentTeamSection } from "./agent-team-section";

const ON_DEMAND_PAGE = 12;
/** Always-on cards are compact, so a page holds a few full rows of them. */
const ALWAYS_ON_PAGE = 30;

export type AgentTeamStatus = "loading" | "first-run-empty" | "filtered-empty" | "ready";

export interface AgentTeamPageProps {
  status: AgentTeamStatus;
  members: readonly AgentTeamMember[];
  view: ListingViewMode;
  /** True when no search, filter or tab narrows the page. */
  unfiltered: boolean;
  actions: AgentTeamActions;
  onCreate: (options?: { alwaysOn?: boolean }) => void;
  onClearFilters: () => void;
}

export function AgentTeamPage({
  status,
  members,
  view,
  unfiltered,
  actions,
  onCreate,
  onClearFilters,
}: AgentTeamPageProps) {
  const locale = useLocale();

  if (status === "loading") return <AgentFleetSkeleton view={view} />;
  if (status === "first-run-empty") {
    return (
      <div
        className="flex min-h-0 flex-1 items-center justify-center px-6 py-10"
        data-testid="agent-fleet-empty"
      >
        <Empty
          action={
            <Button
              data-testid="agent-fleet-empty-create"
              onClick={() => onCreate()}
              size="sm"
              type="button"
            >
              {m.agent_new_agent({}, { locale })}
            </Button>
          }
          description={m.agent_an_agent_is_an_assistant_with_its_own({}, { locale })}
          icon={Users2}
          title={m.agent_no_agents_yet({}, { locale })}
        />
      </div>
    );
  }
  if (status === "filtered-empty") {
    return (
      <div
        className="flex min-h-0 flex-1 items-center justify-center px-6 py-10"
        data-testid="agent-fleet-filtered-empty"
      >
        <Empty
          action={
            <Button
              data-testid="agent-fleet-clear-filters"
              onClick={onClearFilters}
              size="sm"
              type="button"
              variant="ghost"
            >
              {m.agent_clear_filters({}, { locale })}
            </Button>
          }
          description={m.agent_try_a_different_search_or_clear_the_active({}, { locale })}
          icon={Users2}
          title={m.agent_no_agents_match({}, { locale })}
        />
      </div>
    );
  }
  const alwaysOn = members.filter(agentAlwaysOn).sort(agentsByAttention);
  const onDemand = members.filter(member => !agentAlwaysOn(member));
  return (
    <div className="flex flex-col gap-8" data-testid="agent-fleet-list">
      {alwaysOn.length > 0 ? (
        <AgentTeamSection
          actions={actions}
          label={m.agent_always_on({}, { locale })}
          members={alwaysOn}
          pageSize={ALWAYS_ON_PAGE}
          view={view}
        />
      ) : unfiltered ? (
        <AgentAlwaysOnWelcome onCreate={() => onCreate({ alwaysOn: true })} />
      ) : null}
      {onDemand.length > 0 ? (
        <AgentTeamSection
          actions={actions}
          label={m.agent_on_demand({}, { locale })}
          members={onDemand}
          pageSize={ON_DEMAND_PAGE}
          view={view}
        />
      ) : null}
    </div>
  );
}
