import { ListingPage, useTopbarSlot, type Filter } from "@compozy/ui";
import { useState } from "react";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse } from "msw";
import { expect, fn, within } from "storybook/test";

import { OsWindowSurface } from "@/systems/os";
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
  teamItemFixture,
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
        places: [{ id: "@user", name: "User" }, ...TEAM_WORKSPACES],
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

function NarrowTeam({
  definitionsFor,
  initialChips = [],
  ...props
}: AgentTeamPageProps & { definitionsFor?: string; initialChips?: Filter<string>[] }) {
  const [view, setView] = useState(props.view);
  const [query, setQuery] = useState("");
  const [chips, setChips] = useState(initialChips);
  const [focus, setFocus] = useState<AgentTeamFocus>("all");
  const searchInputRef = useListingSearchShortcut();
  const visible = props.members.filter(
    member =>
      matchesAgentFilters(member, query, chips, TEAM_WORKSPACES) && matchesAgentFocus(member, focus)
  );
  const statuses = [
    { value: "needs-you", label: "Needs you" },
    { value: "working", label: "Working" },
    { value: "paused", label: "Paused" },
  ] as const;
  const available = statuses
    .map(item => ({
      ...item,
      badge: props.members.filter(member => matchesAgentFocus(member, item.value)).length,
    }))
    .filter(item => item.badge > 0);
  useTopbarSlot({
    toolbar: (
      <AgentTeamToolbar
        chips={chips}
        definitionsFor={definitionsFor}
        draftQuery={query}
        fields={buildAgentTeamFilterFields(TEAM_WORKSPACES, [{ id: "claude", name: "Claude" }])}
        focus={focus}
        focusItems={[{ value: "all", label: "Everyone" }, ...available]}
        onChipsChange={setChips}
        onDraftQueryChange={setQuery}
        onFocusChange={setFocus}
        onViewChange={setView}
        searchInputRef={searchInputRef}
        showFacets
        view={view}
      />
    ),
  });
  return (
    <ListingPage>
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
    </ListingPage>
  );
}

export const NarrowWindow: Story = {
  parameters: { layout: "padded" },
  args: { view: "rows" },
  render: args => (
    <OsWindowSurface title="Agents" className="h-[min(42rem,calc(100dvh-2rem))] w-full max-w-lg">
      <NarrowTeam {...args} />
    </OsWindowSurface>
  ),
};

/** All profiles, four statuses and applied filters within a split pane. */
export const NarrowFiltered: Story = {
  tags: ["play-fn"],
  parameters: { ...ManyAlwaysOn.parameters, layout: "padded" },
  args: { view: "rows", members: crew },
  render: args => (
    <OsWindowSurface title="Agents" className="h-[min(34rem,calc(100dvh-2rem))] w-80 max-w-full">
      <NarrowTeam
        {...args}
        definitionsFor="production-infrastructure-maintainers"
        initialChips={[
          { id: "project", field: "project", operator: "is", values: ["ws-compozy"] },
          { id: "model", field: "model", operator: "is", values: ["claude"] },
        ]}
      />
    </OsWindowSurface>
  ),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const toolbar = await canvas.findByTestId("agent-fleet-toolbar");
    await expect(toolbar.scrollWidth).toBeLessThanOrEqual(toolbar.clientWidth);
    const strip = canvasElement.querySelector<HTMLElement>('[data-slot="os-window-toolbar"]');
    const body = canvasElement.querySelector<HTMLElement>('[data-slot="os-window-body"]');
    if (!strip || !body) throw new Error("Expected the Agents window toolbar and body");
    await expect(strip.scrollWidth).toBe(strip.clientWidth);
    await expect(body.clientHeight).toBeGreaterThan(0);
    await expect(canvas.getByRole("group", { name: "Agent status" })).toBeVisible();
    await expect(canvas.getByRole("button", { name: "Rows" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    await expect(canvas.getByRole("button", { name: "Remove Model filter" })).toBeVisible();
  },
};

const sameNameWorkspaces = ["production", "preview"].map(id => ({
  id,
  name: `internationalizationplatformoperations${id}`,
}));
const sameNameMembers = buildAgentTeam({
  items: sameNameWorkspaces.map(({ id }) =>
    teamItemFixture({ kind: "on_demand", definition_digest: id }, { scopes: [id] })
  ),
  instances: [],
  workspaces: sameNameWorkspaces,
});

/** Both definitions have the same label. Only the end of the workspace name distinguishes them. */
export const SameNameCards: Story = {
  tags: ["play-fn"],
  args: { members: sameNameMembers, unfiltered: false, view: "cards" },
  render: args => (
    <div className="w-64 max-w-full">
      <AgentTeamPage {...args} />
    </div>
  ),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const list = (await canvas.findByTestId("agent-fleet-list")).getBoundingClientRect();
    for (const workspace of sameNameWorkspaces) {
      const label = canvas.getByText(workspace.name);
      const pill = label.closest<HTMLElement>('[data-slot="pill"]');
      if (!pill) throw new Error("Expected the workspace origin pill");
      await expect(label).toBeVisible();
      await expect(label.scrollWidth).toBeLessThanOrEqual(label.clientWidth);
      await expect(pill.clientHeight).toBeGreaterThanOrEqual(label.clientHeight);
      const bounds = pill.getBoundingClientRect();
      await expect(bounds.left).toBeGreaterThanOrEqual(list.left);
      await expect(bounds.right).toBeLessThanOrEqual(list.right);
    }
  },
};

export const SameNameRows: Story = {
  ...SameNameCards,
  args: { ...SameNameCards.args, view: "rows" },
};
