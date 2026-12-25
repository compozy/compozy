import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
/** One group of the team, in cards or rows, and the first-run welcome. */
import { Infinity as InfinityIcon, MessageSquare, Plus } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Section, type ListingViewMode } from "@compozy/ui";

import { useAgentPulses } from "../../hooks/use-agent-pulse";
import type { AgentTeamMember } from "../../lib/agent-team";
import { FLEET_CARDS_CLASS, FLEET_ROWS_CLASS } from "../agent-fleet-classes";
import { AgentMark } from "../agent-mark";
import { AgentOnDemandCard, AgentAlwaysOnCard, type AgentTeamActions } from "./agent-team-card";
import { AgentTeamRow } from "./agent-team-row";

const GROUP = {
  always_on: { label: m.agent_always_on, icon: InfinityIcon, testId: "agents-section-always-on" },
  on_demand: { label: m.agent_on_demand, icon: MessageSquare, testId: "agents-section-on-demand" },
} as const;

export function AgentTeamSection({
  kind,
  members,
  view,
  actions,
  pageSize,
}: {
  kind: AgentTeamMember["kind"];
  members: readonly AgentTeamMember[];
  view: ListingViewMode;
  actions: AgentTeamActions;
  /** Agents shown before Load more; omit to show them all. */
  pageSize?: number;
}) {
  const locale = useLocale();

  const [limit, setLimit] = useState(pageSize ?? members.length);
  const visible = members.slice(0, pageSize ? limit : members.length);
  const pulses = useAgentPulses(visible);
  const group = GROUP[kind];
  return (
    <div data-testid={group.testId}>
      <Section count={members.length} icon={group.icon} label={group.label({}, { locale })}>
        {view === "cards" ? (
          <div className={FLEET_CARDS_CLASS}>
            {visible.map(member =>
              member.kind === "always_on" ? (
                <AgentAlwaysOnCard
                  actions={actions}
                  key={member.key}
                  member={member}
                  pulseRead={pulses.get(member.key)}
                />
              ) : (
                <AgentOnDemandCard actions={actions} key={member.key} member={member} />
              )
            )}
          </div>
        ) : (
          <div className={FLEET_ROWS_CLASS}>
            {visible.map(member => (
              <AgentTeamRow
                actions={actions}
                key={member.key}
                member={member}
                pulseRead={pulses.get(member.key)}
              />
            ))}
          </div>
        )}
        {visible.length < members.length ? (
          <div className="flex justify-center pt-4">
            <Button
              data-testid="agent-fleet-load-more"
              onClick={() => setLimit(limit + (pageSize ?? 0))}
              size="sm"
              type="button"
              variant="neutral"
            >
              {m.agent_load_more_agents({}, { locale })}
            </Button>
          </div>
        ) : null}
      </Section>
    </div>
  );
}

const SLEEPERS = ["night-owl", "morning-lark", "quiet-one"];

/** No always-on agents yet: shows what it would look like instead of explaining it. */
export function AgentAlwaysOnWelcome({ onCreate }: { onCreate: () => void }) {
  const locale = useLocale();

  return (
    <section
      className="flex flex-wrap items-center gap-6 rounded-lg bg-card p-6 shadow-card"
      data-testid="agents-always-on-welcome"
    >
      <div aria-hidden="true" className="flex shrink-0 -space-x-3">
        {SLEEPERS.map(seed => (
          <AgentMark
            appearance={{ avatar: "generated", seed }}
            key={seed}
            label=""
            quietIdle
            size={64}
            state="paused"
            surfaceClassName="ring-card"
          />
        ))}
      </div>
      <div className="flex min-w-56 flex-1 flex-col gap-1">
        <h2 className="text-heading font-medium text-fg-strong">
          {m.agent_give_someone_a_job_that_keeps_going({}, { locale })}
        </h2>
        <p className="text-small-body text-muted-foreground">
          {m.agent_an_always_on_agent_lives_in_your_project({}, { locale })}
        </p>
      </div>
      <Button onClick={onCreate} type="button" variant="secondary">
        <Plus aria-hidden="true" />
        {m.agent_new_always_on_agent({}, { locale })}
      </Button>
    </section>
  );
}
