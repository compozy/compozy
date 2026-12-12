/** Small pieces every team card and row shares. */
import { Plus } from "@compozy/ui/icons";

import { Button, Pill, StatusDot, cn } from "@compozy/ui";

import {
  AGENT_STATE_DOT,
  agentAddablePlaces,
  agentNowLine,
  type AgentTeamMember,
  type AgentTeamPlace,
} from "../../lib/agent-team";
import type { AgentInstanceCapacity } from "../../lib/agent-instance";
import type { AgentPlaceOption } from "../agent-add-pickers";
import { AgentScopePicker } from "../agent-add-pickers";

const PLACES_SHOWN = 3;

function placeOrder(place: AgentTeamPlace) {
  return place.state === "needs-you" ? 0 : place.state === "working" ? 1 : 2;
}

function PlaceChip({ place }: { place: AgentTeamPlace }) {
  const tone = AGENT_STATE_DOT[place.state];
  return (
    <Pill
      className="max-w-40 min-w-0 shrink"
      size="sm"
      tone={place.state === "needs-you" ? "attn" : "neutral"}
    >
      {tone ? <StatusDot size="sm" tone={tone} /> : null}
      <span className="truncate" title={place.label}>
        {place.label}
      </span>
    </Pill>
  );
}

/** Where it works: the busiest places by name, then a count, however many there are. */
export function AgentPlaceChips({ member }: { member: AgentTeamMember }) {
  const places = [...member.places].sort((left, right) => placeOrder(left) - placeOrder(right));
  if (places.length === 0) {
    return (
      <span className="min-w-0 text-small-body text-pretty text-subtle">
        Not working anywhere yet
      </span>
    );
  }
  const rest = places.length - PLACES_SHOWN;
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-1.5 @min-2xl/listing-row:max-w-60 @min-4xl/listing-row:max-w-96">
      {places.slice(0, PLACES_SHOWN).map(place => (
        <PlaceChip key={place.scope} place={place} />
      ))}
      {rest > 0 ? (
        <Pill className="shrink-0" form="plain" size="sm">
          +{rest} more
        </Pill>
      ) : null}
    </div>
  );
}

export interface AgentAddPlaceActions {
  /** Every place an agent could work: Global, then each project. */
  places: readonly AgentPlaceOption[];
  capacity: AgentInstanceCapacity;
  /** Provider ids that aren't signed in, with their names. */
  signedOut: ReadonlyMap<string, string>;
  onAdd: (agent: string, place: string) => void;
  onSignIn: () => void;
}

export function AgentAddPlaceButton({
  member,
  add,
}: {
  member: AgentTeamMember;
  add: AgentAddPlaceActions;
}) {
  const taken = new Set(member.places.map(place => place.scope));
  return (
    <AgentScopePicker
      capacity={add.capacity}
      onPick={place => add.onAdd(member.name, place)}
      onSignIn={add.onSignIn}
      scopes={agentAddablePlaces(add.places, member.scopes).filter(place => !taken.has(place.id))}
      signedOut={add.signedOut.get(member.provider ?? "") ?? null}
      trigger={
        <Button
          aria-label={`Add ${member.label} to a project`}
          size="icon-sm"
          type="button"
          variant="quiet"
        >
          <Plus aria-hidden="true" />
        </Button>
      }
    />
  );
}

export function AgentNowLine({
  member,
  lastCheckIn,
  className,
}: {
  member: AgentTeamMember;
  lastCheckIn: string | null;
  className?: string;
}) {
  const { text, tone } = agentNowLine(member, lastCheckIn);
  const dot = AGENT_STATE_DOT[tone];
  const live = tone === "working" || tone === "needs-you";
  return (
    <span
      className={cn(
        "flex min-w-0 items-center gap-2 text-small-body",
        live ? "text-fg" : "text-muted-foreground",
        className
      )}
    >
      {dot ? <StatusDot className="shrink-0" size="sm" tone={dot} /> : null}
      <span
        className={
          tone === "needs-you" || tone === "paused" ? "wrap-anywhere" : "line-clamp-2 wrap-anywhere"
        }
        title={text}
      >
        {text}
      </span>
    </span>
  );
}

export function AgentFlags({ member }: { member: AgentTeamMember }) {
  return (
    <>
      {member.origin ? (
        <Pill
          className="h-auto min-h-(--height-pill-xs) min-w-0 max-w-full rounded-md py-0.5 text-start leading-tight whitespace-normal"
          size="xs"
        >
          <span className="min-w-0 wrap-anywhere" dir="auto">
            {member.origin}
          </span>
        </Pill>
      ) : null}
      {member.invalid ? (
        <Pill size="sm" tone="warning">
          Can't start
        </Pill>
      ) : null}
    </>
  );
}
