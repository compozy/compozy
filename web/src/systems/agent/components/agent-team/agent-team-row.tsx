import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { useIntentPreload } from "@/hooks/use-intent-preload";
/** The dense reading of the team, for scanning 100 agents. */
import { ListingRow, Sparkline, useRelativeTick } from "@compozy/ui";

import { agentLastCheckIn } from "../../lib/agent-profile";
import { agentOverallState, agentUsageLine, type AgentTeamMember } from "../../lib/agent-team";
import { AgentFleetNewSessionButton } from "../agent-fleet-new-session-button";
import { AgentMark } from "../agent-mark";
import type { AgentPulseRead } from "../../hooks/use-agent-pulse";
import type { AgentTeamActions } from "./agent-team-card";
import { AgentAddPlaceButton, AgentFlags, AgentNowLine, AgentPlaceChips } from "./agent-team-parts";

/** Fixed width, so a column of them lines up however many chips sit beside each. */
function RowPulse({ member, pulseRead }: { member: AgentTeamMember; pulseRead?: AgentPulseRead }) {
  const locale = useLocale();

  const pulse = pulseRead?.pulse;
  return (
    <span className="w-20 shrink-0 @max-2xl/listing-row:empty:hidden">
      {pulse?.values.some(value => value > 0) ? (
        <Sparkline
          ariaLabel={m.agent_label_s_activity_over_the_last_2_weeks_9(
            { label: member.label },
            { locale }
          )}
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
  const locale = useLocale();

  const alwaysOn = member.kind === "always_on";
  const checkIns = member.places.map(place => place.instance.last_wake_at);
  const now = useRelativeTick([member.lastActivityAt, ...checkIns].join());
  const preload = useIntentPreload(() => actions.onPreload?.(member), Boolean(actions.onPreload));
  return (
    <ListingRow className="flex flex-wrap" data-testid={`agent-row-${member.name}`}>
      <ListingRow.Link
        className="grow basis-64 text-start @max-sm/listing-row:basis-full"
        render={
          <button
            {...preload}
            aria-description={member.origin}
            aria-label={m.agent_open_label({ label: member.label }, { locale })}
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
              <AgentNowLine
                lastCheckIn={agentLastCheckIn(member.places, now, locale)}
                member={member}
              />
            ) : (
              <span className="min-w-0 truncate text-small-body text-muted-foreground">
                {member.description}
              </span>
            )}
          </ListingRow.Meta>
        </ListingRow.Main>
      </ListingRow.Link>
      <ListingRow.Trail className="ms-auto max-w-full justify-end gap-2 @max-md/listing-row:flex-nowrap @min-2xl/listing-row:gap-3">
        {alwaysOn ? (
          <>
            <div className="flex min-w-20 flex-col items-end gap-0.5 @min-2xl/listing-row:flex-row @min-2xl/listing-row:items-center @min-2xl/listing-row:gap-3">
              <AgentPlaceChips member={member} />
              <RowPulse member={member} pulseRead={pulseRead} />
            </div>
            <AgentAddPlaceButton add={actions.add} member={member} />
          </>
        ) : (
          <>
            <span className="min-w-0 text-end text-eyebrow wrap-anywhere text-muted-foreground tabular-nums">
              {agentUsageLine(member, now, locale)}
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
