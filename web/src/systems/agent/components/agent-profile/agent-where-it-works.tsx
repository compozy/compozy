import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
/** Where the agent works: the live cards, searchable once there are too many to scan. */
import { ChevronRight, Plus } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Alert,
  AlertDescription,
  Button,
  Empty,
  foldSearchText,
  searchTextIncludes,
  SearchInput,
  Section,
  cn,
} from "@compozy/ui";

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
import { AgentPlaceCard, AgentPlaceMove, type AgentPlaceActions } from "./agent-place-card";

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
  const locale = useLocale();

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
          {m.agent_add_to_a_project({}, { locale })}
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
  const locale = useLocale();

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
              <span className="truncate">{m.agent_add_to_another_project({}, { locale })}</span>
            </span>
            <span className={HOME_RUN_SUBTITLE_CLASS}>
              <span className="wrap-anywhere ps-6">
                {m.agent_run_this_agent_in_another_workspace_too({}, { locale })}
              </span>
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
  const locale = useLocale();

  const shown = agentPlacesByAttention(places).slice(0, HOME_CARDS);
  const more = places.length - shown.length;
  const usable = places.some(place => agentCanResume(place.pauseReason));
  return (
    <Section
      count={places.length}
      label={
        usable ? m.agent_where_its_working({}, { locale }) : m.agent_where_it_worked({}, { locale })
      }
      right={
        !usable ? null : more > 0 ? (
          <Button className="-my-1 -mr-2" onClick={onSeeAll} size="sm" type="button" variant="link">
            {m.agent_see_all({}, { locale })}
            {places.length}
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
  const locale = useLocale();

  const [query, setQuery] = useState("");
  const needle = foldSearchText(query.trim());
  const shown = agentPlacesByAttention(places).filter(place =>
    searchTextIncludes(place.label, needle)
  );
  return (
    <div className="@container flex flex-col gap-4 py-2">
      {capacity.reached ? (
        <Alert variant="warning">
          <AlertDescription>
            {m.agent_you_already_have({}, { locale })}
            {capacity.active}
            {m.agent_agents_running_which_is_your_limit_pause_one({}, { locale })}
          </AlertDescription>
        </Alert>
      ) : null}
      {places.length > 6 ? (
        <SearchInput
          aria-label={m.agent_search_projects_9({}, { locale })}
          onChange={setQuery}
          placeholder={m.agent_search_length_projects({ length: places.length }, { locale })}
          value={query}
        />
      ) : null}
      {places.length === 0 ? (
        <Empty
          description={m.agent_add_it_to_a_project_and_it_starts({}, { locale })}
          icon={Plus}
          title={m.agent_not_working_anywhere_yet({}, { locale })}
        />
      ) : shown.length === 0 ? (
        <Empty
          description={m.agent_try_another_project_name({}, { locale })}
          title={m.agent_no_project_matches({}, { locale })}
        />
      ) : (
        <div className="grid grid-cols-1 gap-3 @2xl:grid-cols-2">
          {shown.map(place => (
            <AgentPlaceCard key={place.scope} place={place} {...actions} />
          ))}
        </div>
      )}
      <AgentPlaceMove held={actions.held} />
    </div>
  );
}
