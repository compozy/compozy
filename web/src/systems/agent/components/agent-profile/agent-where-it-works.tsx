/** Where the agent works: the live cards, searchable once there are too many to scan. */
import { ChevronRight, Plus } from "@compozy/ui/icons";
import { useState } from "react";

import { Alert, AlertDescription, Button, Empty, SearchInput, Section, cn } from "@compozy/ui";

import {
  HOME_RUN_ROW_CLASS,
  HOME_RUN_SUBTITLE_CLASS,
  HOME_RUN_TITLE_CLASS,
} from "@/systems/dashboard/components/home-zone-shape";

import { agentCanResume, agentPlacesByAttention } from "../../lib/agent-profile";
import type { AgentTeamPlace } from "../../lib/agent-team";
import type { AgentInstanceCapacity } from "../../lib/agent-instance";
import { AgentScopePicker } from "../agent-add-pickers";
import type { AgentAddPlaceActions } from "../agent-team/agent-team-parts";
import { AgentPlaceCard, type AgentPlaceActions } from "./agent-place-card";

const HOME_CARDS = 4;

export function AgentAddPlace({
  name,
  provider,
  places,
  add,
  primary = false,
}: {
  name: string;
  provider: string | null;
  places: readonly AgentTeamPlace[];
  add: AgentAddPlaceActions;
  primary?: boolean;
}) {
  const taken = new Set(places.map(place => place.scope));
  return (
    <AgentScopePicker
      capacity={add.capacity}
      onPick={place => add.onAdd(name, place)}
      onSignIn={add.onSignIn}
      scopes={add.places.filter(place => !taken.has(place.id))}
      signedOut={add.signedOut.get(provider ?? "") ?? null}
      trigger={
        <Button
          // Optical: a link in a section head sits on the head's line and the panel's edge.
          className={primary ? undefined : "-my-1 -mr-2"}
          data-testid="agent-add-place"
          size="sm"
          type="button"
          variant={primary ? "default" : "link"}
        >
          <Plus aria-hidden="true" />
          Add to a project
        </Button>
      }
    />
  );
}

/** Secondary Setup row when an always-on agent runs in one place (or none yet). */
export function AgentAddAnotherProjectRow({
  name,
  provider,
  places,
  add,
}: {
  name: string;
  provider: string | null;
  places: readonly AgentTeamPlace[];
  add: AgentAddPlaceActions;
}) {
  const taken = new Set(places.map(place => place.scope));
  return (
    <AgentScopePicker
      capacity={add.capacity}
      onPick={place => add.onAdd(name, place)}
      onSignIn={add.onSignIn}
      scopes={add.places.filter(place => !taken.has(place.id))}
      signedOut={add.signedOut.get(provider ?? "") ?? null}
      trigger={
        <button
          className={cn(
            HOME_RUN_ROW_CLASS,
            "w-full text-start transition-colors duration-base hover:bg-surface-2 focus-visible:shadow-focus-inset focus-visible:outline-none"
          )}
          data-testid="agent-add-another-project"
          type="button"
        >
          <span className="min-w-0">
            <span className={HOME_RUN_TITLE_CLASS}>
              <Plus aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
              <span className="truncate">Add to another project</span>
            </span>
            <span className={HOME_RUN_SUBTITLE_CLASS}>
              <span className="wrap-anywhere ps-6">Run this agent in another workspace too</span>
            </span>
          </span>
          <ChevronRight aria-hidden="true" className="size-3.5 text-faint" />
        </button>
      }
    />
  );
}

/** The home's section: the few places that matter most, with the rest one click away. */
export function AgentWorkingNow({
  name,
  provider,
  places,
  actions,
  add,
  onSeeAll,
}: {
  name: string;
  provider: string | null;
  places: readonly AgentTeamPlace[];
  actions: AgentPlaceActions;
  add: AgentAddPlaceActions;
  onSeeAll: () => void;
}) {
  const shown = agentPlacesByAttention(places).slice(0, HOME_CARDS);
  const more = places.length - shown.length;
  const usable = places.some(place => agentCanResume(place.pauseReason));
  return (
    <Section
      count={places.length}
      label={usable ? "Where it's working" : "Where it worked"}
      right={
        !usable ? null : more > 0 ? (
          <Button className="-my-1 -mr-2" onClick={onSeeAll} size="sm" type="button" variant="link">
            See all {places.length}
            <ChevronRight aria-hidden="true" />
          </Button>
        ) : (
          <AgentAddPlace add={add} name={name} places={places} provider={provider} />
        )
      }
    >
      <div className="grid grid-cols-1 gap-3 @2xl:grid-cols-2">
        {shown.map(place => (
          <AgentPlaceCard key={place.scope} place={place} {...actions} />
        ))}
      </div>
    </Section>
  );
}

/** The full page: every place, searchable. */
export function AgentWhereItWorks({
  places,
  actions,
  capacity,
}: {
  places: readonly AgentTeamPlace[];
  actions: AgentPlaceActions;
  capacity: AgentInstanceCapacity;
}) {
  const [query, setQuery] = useState("");
  const needle = query.trim().toLowerCase();
  const shown = agentPlacesByAttention(places).filter(place =>
    place.label.toLowerCase().includes(needle)
  );
  return (
    <div className="@container flex flex-col gap-4 py-2">
      {capacity.reached ? (
        <Alert variant="warning">
          <AlertDescription>
            You already have {capacity.active} agents running, which is your limit. Pause one to
            start another.
          </AlertDescription>
        </Alert>
      ) : null}
      {places.length > 6 ? (
        <SearchInput
          aria-label="Search projects"
          onChange={setQuery}
          placeholder={`Search ${places.length} projects`}
          value={query}
        />
      ) : null}
      {places.length === 0 ? (
        <Empty
          description="Add it to a project and it starts checking in there by itself."
          icon={Plus}
          title="Not working anywhere yet"
        />
      ) : shown.length === 0 ? (
        <Empty description="Try another project name." title="No project matches" />
      ) : (
        <div className="grid grid-cols-1 gap-3 @2xl:grid-cols-2">
          {shown.map(place => (
            <AgentPlaceCard key={place.scope} place={place} {...actions} />
          ))}
        </div>
      )}
    </div>
  );
}
