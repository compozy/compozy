import type { Filter } from "@compozy/ui";
import { useState } from "react";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse } from "msw";
import { fn } from "storybook/test";

import { useListingSearchShortcut } from "@/hooks/use-listing-search-shortcut";
import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";

import {
  agentAlwaysOn,
  buildAgentTeam,
  buildAgentTeamFilterFields,
  matchesAgentFilters,
  matchesAgentFocus,
  type AgentTeamFocus,
} from "../../lib/agent-team";
import {
  TEAM_WORKSPACES,
  activityFixture,
  crewInstances,
  crewItems,
  teamInstances,
  teamItems,
} from "../../mocks/team-fixtures";
import { AgentTeamToolbar } from "../agent-team/agent-team-toolbar";
import { AgentTeamPage, type AgentTeamPageProps } from "../agent-team/agent-team-page";

const members = buildAgentTeam({
  items: teamItems(),
  instances: teamInstances(),
  workspaces: TEAM_WORKSPACES,
});

const meta: Meta<typeof AgentTeamPage> = {
  title: "systems/agent/components/AgentTeamPage",
  component: AgentTeamPage,
  args: {
    actions: {
      add: {
        capacity: { limit: 10, active: 2, reached: false },
        onAdd: fn(),
        onSignIn: fn(),
        places: [{ id: "@user", name: "Global" }, ...TEAM_WORKSPACES],
        signedOut: new Map(),
      },
      newSessionDisabled: false,
      onNewSession: fn(),
      onOpen: fn(),
    },
    members,
    onClearFilters: fn(),
    onCreate: fn(),
    status: "ready",
    unfiltered: true,
    view: "cards",
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Cards: Story = {};

export const Rows: Story = { args: { view: "rows" } };

const crew = buildAgentTeam({
  items: crewItems(),
  instances: crewInstances(),
  workspaces: TEAM_WORKSPACES,
});

/** Twenty always-on agents: the section has to stay scannable at this size. */
export const ManyAlwaysOn: Story = {
  args: { members: crew },
  parameters: {
    ...storybookMswParameters({
      agent: [
        compozyApiMock.post("/api/agents/activity", async ({ request }) => {
          const body = (await request.json()) as { items: unknown[] };
          return HttpResponse.json({ activities: body.items.map(() => activityFixture()) });
        }),
      ],
    }),
  },
};

export const ManyAlwaysOnRows: Story = { ...ManyAlwaysOn, args: { members: crew, view: "rows" } };

export const NobodyAlwaysOn: Story = {
  args: { members: members.filter(member => !agentAlwaysOn(member)) },
};

export const NothingMatches: Story = { args: { status: "filtered-empty", unfiltered: false } };

export const FirstRun: Story = { args: { members: [], status: "first-run-empty" } };

function NarrowTeam(props: AgentTeamPageProps) {
  const [view, setView] = useState(props.view);
  const [query, setQuery] = useState("");
  const [chips, setChips] = useState<Filter<string>[]>([]);
  const [focus, setFocus] = useState<AgentTeamFocus>("all");
  const searchInputRef = useListingSearchShortcut();
  const visible = props.members.filter(
    member =>
      matchesAgentFilters(member, query, chips, TEAM_WORKSPACES) && matchesAgentFocus(member, focus)
  );
  const needsYou = props.members.filter(member => matchesAgentFocus(member, "needs-you")).length;
  return (
    <div className="flex w-full max-w-lg flex-col gap-4">
      <div className="overflow-x-auto p-1 [&_[data-slot=listing-toolbar]]:flex-nowrap">
        <AgentTeamToolbar
          chips={chips}
          draftQuery={query}
          fields={buildAgentTeamFilterFields(TEAM_WORKSPACES, [{ id: "claude", name: "Claude" }])}
          focus={focus}
          focusItems={[
            { value: "all", label: "Everyone" },
            { value: "needs-you", label: "Needs you", badge: needsYou },
          ]}
          onChipsChange={setChips}
          onDraftQueryChange={setQuery}
          onFocusChange={setFocus}
          onViewChange={setView}
          searchInputRef={searchInputRef}
          showFacets
          view={view}
        />
      </div>
      <AgentTeamPage
        {...props}
        members={visible}
        onClearFilters={() => {
          setQuery("");
          setChips([]);
          setFocus("all");
        }}
        status={visible.length ? "ready" : "filtered-empty"}
        unfiltered={!query && !chips.length && focus === "all"}
        view={view}
      />
    </div>
  );
}

export const NarrowWindow: Story = {
  parameters: { layout: "padded" },
  args: { view: "rows" },
  render: args => <NarrowTeam {...args} />,
};
