import { useIntentPreload } from "@/hooks/use-intent-preload";
/** The dense reading of the team, for scanning 100 agents. */
import { ListingRow, Sparkline } from "@compozy/ui";

import { agentLastCheckIn } from "../../lib/agent-profile";
import { agentOverallState, agentUsageLine, type AgentTeamMember } from "../../lib/agent-team";
import { AgentFleetNewSessionButton } from "../agent-fleet-new-session-button";
import { AgentMark } from "../agent-mark";
import type { AgentPulseRead } from "../../hooks/use-agent-pulse";
import type { AgentTeamActions } from "./agent-team-card";
import { AgentAddPlaceButton, AgentFlags, AgentNowLine, AgentPlaceChips } from "./agent-team-parts";

/** Fixed width, so a column of them lines up however many chips sit beside each. */
function RowPulse({ member, pulseRead }: { member: AgentTeamMember; pulseRead?: AgentPulseRead }) {
  const pulse = pulseRead?.pulse;
  return (
    <span className="w-20 shrink-0 @max-2xl/listing-row:empty:hidden">
      {pulse?.values.some(value => value > 0) ? (
        <Sparkline
          ariaLabel={`${member.label}'s activity over the last 2 weeks`}
          className="gap-0.5"
          height={20}
          values={pulse.values}
        />
      ) : null}
    </span>
  );
}

export function AgentTeamRow({
  member,
  actions,
  pulseRead,
}: {
  member: AgentTeamMember;
  actions: AgentTeamActions;
  pulseRead?: AgentPulseRead;
}) {
  const alwaysOn = member.kind === "always_on";
  const preload = useIntentPreload(() => actions.onPreload?.(member), Boolean(actions.onPreload));
  return (
    <ListingRow data-testid={`agent-row-${member.name}`}>
      <ListingRow.Link
        className="text-left"
        render={
          <button
            {...preload}
            aria-label={`Open ${member.label}`}
            data-testid={`agent-fleet-row-link-${member.name}`}
            onClick={() => actions.onOpen(member)}
            type="button"
          />
        }
      >
        <ListingRow.Icon className="size-8 bg-transparent">
          <AgentMark
            appearance={member.appearance}
            label={member.label}
            provider={member.provider}
            quietIdle
            size={32}
            state={agentOverallState(member)}
            surfaceClassName="ring-card"
          />
        </ListingRow.Icon>
        <ListingRow.Main>
          <ListingRow.Name className="flex-wrap">
            <ListingRow.Title>{member.label}</ListingRow.Title>
            <AgentFlags member={member} />
          </ListingRow.Name>
          <ListingRow.Meta>
            {alwaysOn ? (
              <AgentNowLine lastCheckIn={agentLastCheckIn(member.places)} member={member} />
            ) : (
              <span className="min-w-0 truncate text-small-body text-muted-foreground">
                {member.description}
              </span>
            )}
          </ListingRow.Meta>
        </ListingRow.Main>
      </ListingRow.Link>
      <ListingRow.Trail className="gap-3 @max-2xl/listing-row:col-span-full @max-2xl/listing-row:justify-end @max-2xl/listing-row:gap-2">
        {alwaysOn ? (
          <>
            <AgentPlaceChips member={member} />
            <RowPulse member={member} pulseRead={pulseRead} />
            <AgentAddPlaceButton add={actions.add} member={member} />
          </>
        ) : (
          <>
            <span className="text-eyebrow text-muted-foreground tabular-nums">
              {agentUsageLine(member)}
            </span>
            <AgentFleetNewSessionButton
              agentName={member.name}
              disabled={actions.newSessionDisabled}
              onNewSession={actions.onNewSession}
            />
          </>
        )}
      </ListingRow.Trail>
    </ListingRow>
  );
}
