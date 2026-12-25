import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { CatalogCard, Sparkline, cn, useRelativeTick } from "@compozy/ui";

import { useIntentPreload } from "@/hooks/use-intent-preload";

import type { AgentPulseRead } from "../../hooks/use-agent-pulse";
import { agentLastCheckIn } from "../../lib/agent-profile";
import {
  PULSE_DAYS,
  agentOverallState,
  agentUsageLine,
  type AgentTeamMember,
} from "../../lib/agent-team";
import { AgentFleetNewSessionButton } from "../agent-fleet-new-session-button";
import { AgentMark } from "../agent-mark";
import {
  AgentAddPlaceButton,
  AgentFlags,
  AgentNowLine,
  AgentPlaceChips,
  type AgentAddPlaceActions,
} from "./agent-team-parts";

export interface AgentTeamActions {
  onOpen: (member: AgentTeamMember) => void;
  onPreload?: (member: AgentTeamMember) => void | Promise<unknown>;
  onNewSession: (name: string) => void;
  newSessionDisabled: boolean;
  add: AgentAddPlaceActions;
}

/** The name is the card's link; its hit area stretches over the card, under the controls. */
function CardName({
  member,
  onOpen,
  onPreload,
}: {
  member: AgentTeamMember;
  onOpen: (member: AgentTeamMember) => void;
  onPreload?: (member: AgentTeamMember) => void | Promise<unknown>;
}) {
  const preload = useIntentPreload(() => onPreload?.(member), Boolean(onPreload));
  return (
    <button
      {...preload}
      aria-description={member.origin}
      className="min-w-0 max-w-full text-start outline-none after:absolute after:inset-0 after:rounded-lg focus-visible:after:shadow-focus-ring"
      data-testid={`agent-fleet-row-link-${member.name}`}
      onClick={() => onOpen(member)}
      title={member.description || undefined}
      type="button"
    >
      <CatalogCard.Title className="line-clamp-2 text-heading font-semibold whitespace-normal wrap-anywhere">
        {member.label}
      </CatalogCard.Title>
    </button>
  );
}

// Each grid row shares a divider, including when another card has several projects.
const CARD_CLASS = "relative row-span-2 grid grid-cols-1 grid-rows-subgrid gap-0 p-0";
const FOOTER_CLASS =
  "mt-0 justify-between gap-x-3 gap-y-2 rounded-b-lg border-line bg-sunken/50 px-4 py-3";

function CardPulse({ member, pulseRead }: { member: AgentTeamMember; pulseRead?: AgentPulseRead }) {
  const locale = useLocale();

  const pulse = pulseRead?.pulse;
  if (!pulse) return null;

  const reports = (pulse.reports === 1 ? m.agent_reports_count_one : m.agent_reports_count_many)(
    { count: pulse.reports.toLocaleString(locale) },
    { locale }
  );
  const recap = m.agent_reports_in_2_weeks({ reports }, { locale });
  const active = pulse.reports > 0;
  return (
    <div className="flex max-w-full shrink-0 flex-col gap-1.5">
      <Sparkline
        aria-hidden={!active}
        ariaLabel={
          active
            ? m.agent_label_s_activity_over_the_last_2_weeks(
                { label: member.label, recap },
                { locale }
              )
            : undefined
        }
        className={cn("w-24 max-w-full gap-0.5", active ? "relative z-1" : "*:min-h-1")}
        height={active ? 24 : 4}
        title={active ? recap : undefined}
        values={pulse.dailyReports}
      />
      <span
        aria-hidden="true"
        className="text-eyebrow text-muted-foreground tabular-nums"
        dir="auto"
      >
        <span className="font-medium text-fg">{reports}</span> · {PULSE_DAYS}d
      </span>
      {!active ? <span className="sr-only">{recap}</span> : null}
    </div>
  );
}

function CardBody({ member, actions }: { member: AgentTeamMember; actions: AgentTeamActions }) {
  const locale = useLocale();
  const now = useRelativeTick(member.places.map(place => place.instance.last_wake_at).join());

  return (
    <div className="flex min-w-0 flex-col gap-3 p-4">
      <div className="flex min-w-0 items-center gap-3">
        <AgentMark
          appearance={member.appearance}
          label={member.label}
          provider={member.provider}
          quietIdle
          size={40}
          state={agentOverallState(member)}
          surfaceClassName="ring-card"
        />
        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
            <CardName member={member} onOpen={actions.onOpen} onPreload={actions.onPreload} />
            <AgentFlags member={member} />
          </div>
          {member.places.length > 0 ? (
            <AgentNowLine
              inCard
              lastCheckIn={agentLastCheckIn(member.places, now, locale)}
              member={member}
            />
          ) : null}
        </div>
      </div>
      {member.description ? (
        <CatalogCard.Description className="line-clamp-2 text-fg-2">
          {member.description}
        </CatalogCard.Description>
      ) : null}
    </div>
  );
}

export function AgentAlwaysOnCard({
  member,
  actions,
  pulseRead,
}: {
  member: AgentTeamMember;
  actions: AgentTeamActions;
  pulseRead?: AgentPulseRead;
}) {
  const placed = member.places.length > 0;
  return (
    <CatalogCard actionable className={CARD_CLASS} data-testid={`agent-card-${member.name}`}>
      <CardBody actions={actions} member={member} />
      <CatalogCard.Actions className={cn(FOOTER_CLASS, "min-h-18")}>
        <CardPulse member={member} pulseRead={pulseRead} />
        <div
          className={cn(
            "ms-auto flex max-w-full items-center gap-2",
            placed && "min-w-0 flex-1 basis-24 justify-end"
          )}
        >
          {placed ? <AgentPlaceChips inCard member={member} /> : null}
          <AgentAddPlaceButton add={actions.add} inCard member={member} />
        </div>
      </CatalogCard.Actions>
    </CatalogCard>
  );
}

export function AgentOnDemandCard({
  member,
  actions,
}: {
  member: AgentTeamMember;
  actions: AgentTeamActions;
}) {
  const locale = useLocale();
  const now = useRelativeTick(member.lastActivityAt ?? "");

  return (
    <CatalogCard actionable className={CARD_CLASS} data-testid={`agent-card-${member.name}`}>
      <CardBody actions={actions} member={member} />
      <CatalogCard.Actions className={FOOTER_CLASS}>
        <span
          className={cn(
            "min-w-0 flex-1 text-meta text-pretty wrap-anywhere tabular-nums",
            member.active > 0 ? "text-success" : "text-fg-2"
          )}
        >
          <bdi>{agentUsageLine(member, now, locale)}</bdi>
        </span>
        <AgentFleetNewSessionButton
          agentName={member.name}
          disabled={actions.newSessionDisabled}
          inCard
          onNewSession={actions.onNewSession}
        />
      </CatalogCard.Actions>
    </CatalogCard>
  );
}
