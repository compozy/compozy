import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";

import type { AgentInstancePayload } from "@/systems/agent";
import { agentInstanceFixture } from "@/systems/agent/mocks";

import { groupAlwaysOnDrawerTarget } from "../../../lib/always-on-drawer-target";
import { projectSessionGroup } from "../../../lib/session-list-groups";
import type { SessionListAlwaysOnPlacement } from "../../../lib/session-list-preferences";
import { AlwaysOnScopeRow } from "../always-on-signals";

const mockInstances = vi.hoisted(() => vi.fn(async () => [] as AgentInstancePayload[]));
// Profiles the next instance read could not reach, as the per-profile read reports them.
const mockUnread = vi.hoisted(() => ({ profiles: [] as string[] }));

vi.mock("@/systems/agent/adapters/agent-instance-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/agent/adapters/agent-instance-api")>()),
  fetchAgentInstances: async () => ({
    instances: await mockInstances(),
    capacity: {},
    ...(mockUnread.profiles.length > 0 ? { unreadProfiles: mockUnread.profiles } : {}),
  }),
}));

function wrapper({ children }: { children: ReactNode }) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return (
    <QueryClientProvider client={client}>
      <UIProvider reducedMotion="never" skipAnimations>
        {children}
      </UIProvider>
    </QueryClientProvider>
  );
}

const facets = {
  terminal_approvals: 0,
  instances_needing_attention: 0,
  all: 1,
  working: 0,
  needs_you: 0,
  finished: 0,
  idle: 1,
  board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: 0 },
};

function group(workspaceId: string) {
  return projectSessionGroup(
    workspaceId,
    facets,
    { workspaces: [{ id: "ws-compozy", name: "compozy" }], lens: { profile: "default" } },
    "en"
  );
}

function renderStrip(workspaceId: string, placement: SessionListAlwaysOnPlacement = "strip") {
  return render(
    <AlwaysOnScopeRow
      onOpenSession={vi.fn()}
      scopeName="scope"
      target={groupAlwaysOnDrawerTarget(group(workspaceId))}
      view={{ alwaysOnPlacement: placement }}
    />,
    { wrapper }
  );
}

const USER_AGENT = agentInstanceFixture({
  id: "user-agent",
  workspace_id: "",
  scope: "@user",
  label: "Secretary",
});
const PROJECT_AGENT = agentInstanceFixture({ id: "project-agent" });

// #2471 US-005: one strip per group; the pre-#2352 Global row is gone, so User-scope agents sit in
// the User group's strip, and each project's strip holds only its own agents.
describe("AlwaysOnScopeRow", () => {
  beforeEach(() => {
    mockInstances.mockReset().mockResolvedValue([]);
    mockUnread.profiles = [];
  });

  it("Should report a profile the read could not reach beside the agents it did, and reread", async () => {
    mockInstances.mockResolvedValue([PROJECT_AGENT]);
    mockUnread.profiles = ["default"];
    const user = userEvent.setup();
    renderStrip("ws-compozy");

    const prefix = "always-on-strip-project:ws-compozy-read";
    await waitFor(() =>
      expect(screen.getByTestId(`${prefix}-status`)).toHaveTextContent(
        "Couldn’t load always-on agents"
      )
    );
    // The agents the read reached keep their seats.
    const strip = screen.getByRole("toolbar", { name: "Always-on agents" });
    expect(within(strip).getByTestId("always-on-seat-project-agent")).toBeInTheDocument();

    const reads = mockInstances.mock.calls.length;
    mockUnread.profiles = [];
    await user.click(screen.getByTestId(`${prefix}-retry`));
    await waitFor(() => expect(mockInstances.mock.calls.length).toBeGreaterThan(reads));
    await waitFor(() => expect(screen.getByTestId(`${prefix}-status`)).toBeEmptyDOMElement());
  });

  it("Should keep the loaded agents seated while an unread profile's retry reads", async () => {
    mockInstances.mockResolvedValue([PROJECT_AGENT]);
    mockUnread.profiles = ["default"];
    const user = userEvent.setup();
    renderStrip("ws-compozy");

    const prefix = "always-on-strip-project:ws-compozy-read";
    const retry = await screen.findByTestId(`${prefix}-retry`);
    let recover: (rows: AgentInstancePayload[]) => void = () => undefined;
    mockInstances.mockImplementation(() => new Promise(resolve => (recover = resolve)));
    await user.click(retry);
    await waitFor(() => expect(mockInstances).toHaveBeenCalledTimes(2));

    // The reread is in flight: the seats and the notice stay.
    const strip = screen.getByRole("toolbar", { name: "Always-on agents" });
    expect(within(strip).getByTestId("always-on-seat-project-agent")).toBeInTheDocument();
    expect(screen.getByTestId(`${prefix}-status`)).toHaveTextContent(
      "Couldn’t load always-on agents"
    );

    mockUnread.profiles = [];
    recover([PROJECT_AGENT]);
    await waitFor(() => expect(screen.getByTestId(`${prefix}-status`)).toBeEmptyDOMElement());
  });

  it("Should not report an unread profile outside the strip's profile", async () => {
    mockInstances.mockResolvedValue([PROJECT_AGENT]);
    mockUnread.profiles = ["other"];
    renderStrip("ws-compozy");

    await screen.findByRole("toolbar", { name: "Always-on agents" });
    expect(
      screen.getByTestId("always-on-strip-project:ws-compozy-read-status")
    ).toBeEmptyDOMElement();
  });

  it("Should seat User-scope agents in the User group's strip [US-005 AC-5]", async () => {
    mockInstances.mockResolvedValue([USER_AGENT, PROJECT_AGENT]);
    renderStrip("");

    const strip = await screen.findByRole("toolbar", { name: "Always-on agents" });
    expect(within(strip).getByTestId("always-on-seat-user-agent")).toBeInTheDocument();
    expect(within(strip).queryByTestId("always-on-seat-project-agent")).toBeNull();
  });

  it("Should seat only the project's own agents, never archived ones [US-005 AC-1]", async () => {
    mockInstances.mockResolvedValue([
      USER_AGENT,
      PROJECT_AGENT,
      agentInstanceFixture({
        id: "archived-agent",
        state: "archived" as AgentInstancePayload["state"],
      }),
    ]);
    renderStrip("ws-compozy");

    const strip = await screen.findByRole("toolbar", { name: "Always-on agents" });
    expect(
      within(strip)
        .getAllByRole("button")
        .map(seat => seat.dataset.testid)
    ).toEqual(["always-on-seat-project-agent"]);
  });

  it.each(["inline", "drawer"] as const)("Should render no strip under %s placement", placement => {
    mockInstances.mockResolvedValue([PROJECT_AGENT]);
    renderStrip("ws-compozy", placement);

    // Another placement reads no instances for the strip.
    expect(mockInstances).not.toHaveBeenCalled();
    expect(screen.queryByTestId("always-on-row")).toBeNull();
  });
});
