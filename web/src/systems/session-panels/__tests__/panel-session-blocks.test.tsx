// Suite: session-bound panel blocks (US-031, US-020 AC-2, US-022; UT-045, UT-051)
// Invariant: a `list` row bound to a session draws the live state from the session read model
// and the program's state word only as secondary text; a deleted session reads "no longer
// exists" with no Open control; a session outside the panel's workspace reads unavailable and
// shows no session data. An `attention` block lists the pending asks of its sessions oldest
// first, then the program items; an ask answered elsewhere leaves; a failed answer stays with
// its cause and a live retry. Only the archived lead of the swarm in this workspace can come back.
// Boundary IN: lead recovery, list and attention renderers, the native clarification and permission docks.
// Boundary OUT: session reads (`use-sessions` hooks) and the clarification adapter, mocked at
// their I/O boundary. The registry and the transport have their own suites.

import { UIProvider } from "@compozy/ui";
import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { AgentIdentityCatalogContext } from "@/systems/agent/lib/agent-identity-context";
import { browserApi, type BrowserLoginRequest } from "@/systems/browser";
import { browserTabFixture } from "@/systems/browser/mocks/browser-wire-fixtures";
import { OsShellContext, type OsShellHandle } from "@/systems/os";
import {
  profileScopeParams,
  resetProfileViews,
  setProfileView,
  useProfileReadScopeParams,
  type ProfileScopeParams,
} from "@/systems/profiles";
import {
  SessionApiError,
  SessionNotFoundError,
} from "@/systems/session/adapters/session-api-errors";
import { useSession } from "@/systems/session/hooks/use-sessions";
import { sessionScopedDetailOptions } from "@/systems/session/lib/query-options";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import { pendingLoginsFixture } from "@/systems/session/mocks/session-browser-fixtures";
import { sessionQuestionnaireStore } from "@/systems/session/stores/session-questionnaire-store";
import type {
  ClarificationPending,
  SessionPayload,
  SessionPendingInteraction,
} from "@/systems/session/types";
import { createDeferred } from "@/test/event-recorder";

import { PanelBlockHostContext, type PanelBlockHost } from "../contexts/panel-block-context";
import { MemberGrid } from "../components/blocks/member-grid";
import { MemberRoster } from "../components/blocks/member-roster";
import { PanelBlockList } from "../components/blocks/panel-block-view";
import { SwarmPanelScope } from "../components/swarm-panel-scope";
import { LeadRecovery } from "../components/team/overview/lead-recovery";
import { OverviewTab } from "../components/team/overview/overview-tab";
import type { TeamRun } from "../lib/team-run/types";
import { FIXTURE_NAV } from "../mocks/team-run/host";
import { TEAM_NOW } from "../mocks/team-run/members";
import { CALM_RUN } from "../mocks/team-run/runs";
import { createPanelActionStore } from "../stores/panel-action-store";
import type { PanelBlock, PanelRow } from "../types";

interface SessionRead {
  data?: SessionPayload;
  error: unknown;
  fetchStatus: "fetching" | "paused" | "idle";
}

const io = vi.hoisted(() => ({
  sessions: new Map<string, SessionRead>(),
  verify: vi.fn<(id: string) => Promise<SessionPayload>>(),
  clarifications: vi.fn(async (): Promise<ClarificationPending[]> => []),
  answer: vi.fn(async () => ({}) as never),
  unarchive: vi.fn<() => Promise<SessionPayload>>(),
  transcript: vi.fn(async (): Promise<unknown> => ({ entries: [] })),
}));

function readOf(id: string): SessionRead {
  return io.sessions.get(id) ?? { error: undefined, fetchStatus: "fetching" };
}

vi.mock("@/systems/session/hooks/use-sessions", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/hooks/use-sessions")>()),
  useSession: vi.fn((id: string) => readOf(id)),
  useSessionDetails: (ids: readonly string[]) => ids.map(readOf),
}));

vi.mock("@/systems/session/adapters/session-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/session-api")>()),
  fetchSessionTranscript: io.transcript,
}));

vi.mock("@/systems/session/adapters/session-owner-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/session-owner-api")>()),
  fetchSessionById: io.verify,
}));

vi.mock("@/systems/session/adapters/session-clarification-api", async importOriginal => ({
  ...(await importOriginal<
    typeof import("@/systems/session/adapters/session-clarification-api")
  >()),
  fetchSessionClarifications: io.clarifications,
  answerSessionClarification: io.answer,
}));

vi.mock("@/systems/session/adapters/session-archive-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/session-archive-api")>()),
  unarchiveSession: io.unarchive,
}));

const WORKSPACE = "ws-alpha";

function session(id: string, overrides: Partial<SessionPayload> = {}): SessionPayload {
  return {
    ...primarySessionFixture,
    id,
    name: id.replace("sess-", ""),
    workspace_id: WORKSPACE,
    badge: "running",
    branch: "",
    pending_interactions: [],
    updated_at: "2026-12-09T15:04:00Z",
    ...overrides,
  };
}

function live(value: SessionPayload): SessionRead {
  return { data: value, error: undefined, fetchStatus: "idle" };
}

function ask(overrides: Partial<SessionPendingInteraction>): SessionPendingInteraction {
  return {
    session_id: "sess-api",
    interaction_id: "int-1",
    kind: "clarify",
    provider_request_id: "clar-1",
    title: "Which schema?",
    decisions: [],
    status: "pending",
    created_at: "2026-12-09T15:00:00Z",
    ...overrides,
  } as SessionPendingInteraction;
}

const openSession = vi.fn();

function host(): PanelBlockHost {
  return {
    extensionName: "swarm",
    workspaceId: WORKSPACE,
    actions: createPanelActionStore(),
    runAction: vi.fn(async () => true),
    renderBlocks: blocks => <PanelBlockList blocks={blocks} />,
    headerCondensed: false,
    onOpenSession: openSession,
  };
}

function Providers({ children }: { children: ReactNode }) {
  const [client] = useState(
    () => new QueryClient({ defaultOptions: { queries: { retry: false } } })
  );
  const [blockHost] = useState(host);
  return (
    <QueryClientProvider client={client}>
      <UIProvider reducedMotion="never" skipAnimations>
        <PanelBlockHostContext value={blockHost}>{children}</PanelBlockHostContext>
      </UIProvider>
    </QueryClientProvider>
  );
}

function renderBlocks(blocks: PanelBlock[]) {
  return render(<PanelBlockList blocks={blocks} />, { wrapper: Providers });
}

beforeEach(() => {
  io.sessions.clear();
  io.verify.mockReset().mockImplementation(async id => session(id));
  io.clarifications.mockReset();
  io.clarifications.mockResolvedValue([]);
  io.answer.mockReset();
  io.unarchive.mockReset();
  openSession.mockReset();
  sessionQuestionnaireStore.trigger.reset();
});

describe("list block session-bound rows [UT-045]", () => {
  it("Should fill the live state and keep the program state word secondary", async () => {
    io.sessions.set(
      "sess-api",
      live(
        session("sess-api", {
          badge: "waiting-for-input",
          branch: "swarm/api",
          runtime: {
            ...primarySessionFixture.runtime,
            effective: { provider: "claude", model: "opus-5.5" },
          },
        })
      )
    );
    renderBlocks([
      {
        type: "list",
        groups: [
          {
            title: "Active",
            count: 1,
            rows: [
              {
                id: "api",
                title: "api",
                session_id: "sess-api",
                secondary_state: "Waiting on schema",
              },
            ],
          },
        ],
      },
    ]);

    const row = screen.getByTestId("panel-list-row-api");
    expect(within(row).getByTestId("panel-list-row-api-state")).toHaveTextContent(
      "Needs your answer"
    );
    expect(within(row).getByRole("img", { name: /waiting-for-input/ })).toBeInTheDocument();
    expect(within(row).getByTestId("panel-list-row-api-secondary")).toHaveTextContent(
      "Waiting on schema"
    );
    expect(row).toHaveTextContent("opus-5.5");
    expect(row).toHaveTextContent("swarm/api");

    await userEvent.click(within(row).getByTestId("panel-list-row-api-open"));
    expect(openSession).toHaveBeenCalledWith("sess-api");
  });

  it("Should preview the focused member, inspect diagnostics and restore focus on return", async () => {
    const user = userEvent.setup();
    io.sessions.set("sess-api", live(session("sess-api")));
    io.sessions.set("sess-web", live(session("sess-web", { badge: "failed" })));
    const blocks: PanelBlock[] = [
      {
        type: "list",
        id: "crew",
        roster: true,
        groups: [
          {
            title: "Working",
            count: 1,
            rows: [{ id: "api", title: "api", session_id: "sess-api" }],
          },
          {
            title: "Failed",
            count: 1,
            rows: [
              {
                id: "web",
                title: "web",
                session_id: "sess-web",
                subtitle: "Repair checkout",
                detail: [{ type: "text", text: "Failed to read cart" }],
              },
            ],
          },
        ],
      },
    ];
    render(<MemberRoster blocks={blocks} />, { wrapper: Providers });
    await user.click(screen.getByLabelText("Grid view"));
    const first = screen.getByRole("button", { name: "api: Working" });
    await user.tab();
    expect(first).toHaveFocus();
    await user.keyboard("{ArrowRight}");
    expect(screen.getByRole("button", { name: "web: Failed" })).toHaveFocus();
    const preview = screen.getByRole("region", { name: "Member preview" });
    expect(preview).toHaveTextContent("Repair checkout");
    const inspect = within(preview).getByRole("button", { name: "Inspect" });
    await user.click(inspect);
    expect(screen.getByTestId("panel-list-row-web-detail")).toHaveTextContent(
      "Failed to read cart"
    );
    const back = screen.getByRole("button", { name: "Members" });
    expect(back).toHaveFocus();
    await user.click(back);
    expect(inspect).toHaveFocus();

    const filters = screen.getByRole("group", { name: "Filter members by state" });
    await user.click(within(filters).getByRole("button", { name: /^Failed/ }));
    expect(screen.queryByRole("button", { name: "api: Working" })).toBeNull();
    await user.click(screen.getByLabelText("List view"));
    expect(screen.queryByTestId("panel-list-row-api")).toBeNull();
    expect(screen.getByTestId("panel-list-row-web")).toBeVisible();
    await user.click(within(filters).getByRole("button", { name: "All" }));
    expect(screen.getByTestId("panel-list-row-api")).toBeVisible();
  });

  it("Should retain sibling blocks and return focus to filters after a member changes groups", async () => {
    const user = userEvent.setup();
    const view = (title: string) => (
      <MemberRoster
        blocks={[
          {
            type: "list",
            id: "roster",
            roster: true,
            groups: [
              {
                title,
                count: 1,
                rows: [
                  { id: "api", title: "api", detail: [{ type: "text", text: "In progress" }] },
                ],
              },
            ],
          },
          { type: "text", text: "Release notes" },
        ]}
      />
    );
    const result = render(view("Working"), { wrapper: Providers });
    const filters = screen.getByRole("group", { name: "Filter members by state" });
    await user.click(within(filters).getByRole("button", { name: /^Working/ }));
    const notes = screen.getByText("Release notes");
    await user.click(screen.getByText("api"));
    result.rerender(view("Failed"));
    await user.click(screen.getByRole("button", { name: "Members" }));
    expect(filters).toHaveFocus();
    expect(notes).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Show all members" }));
    expect(screen.getByText("api")).toBeVisible();
    expect(notes).toBeVisible();
  });

  it("Should recover focus when a refreshed row can no longer expand", async () => {
    const user = userEvent.setup();
    const view = (detail: PanelBlock[]) => (
      <MemberRoster
        blocks={[
          {
            type: "list",
            id: "roster",
            roster: true,
            groups: [
              {
                title: "Working",
                count: 1,
                rows: [{ id: "api", title: "api", detail }],
              },
            ],
          },
        ]}
      />
    );
    const result = render(view([{ type: "text", text: "In progress" }]), { wrapper: Providers });
    await user.click(screen.getByText("api"));
    result.rerender(view([]));
    await user.click(screen.getByRole("button", { name: "Members" }));
    expect(screen.getByRole("group", { name: "Filter members by state" })).toHaveFocus();
  });

  it("Should inspect the pinned member when the pointer crosses another cell", async () => {
    const user = userEvent.setup();
    const rows = ["api", "web"].map((title): PanelRow => {
      const id = `sess-${title}`;
      io.sessions.set(id, live(session(id)));
      return {
        id: title,
        title,
        session_id: id,
        detail: [{ type: "text", text: `${title} logs` }],
      };
    });
    const blocks: PanelBlock[] = [
      { type: "list", id: "crew", roster: true, groups: [{ title: "Working", count: 2, rows }] },
    ];
    render(<MemberRoster blocks={blocks} />, { wrapper: Providers });
    await user.click(screen.getByLabelText("Grid view"));
    const api = screen.getByRole("button", { name: "api: Working" });
    const web = screen.getByRole("button", { name: "web: Working" });
    const preview = screen.getByRole("region", { name: "Member preview" });
    expect(api).toHaveAttribute("aria-pressed", "false");
    await user.hover(web);
    expect(preview).toHaveTextContent("web");
    await user.click(api);
    expect(api).toHaveAttribute("aria-pressed", "true");
    await user.hover(web);
    expect(preview).toHaveTextContent("api");
    await user.click(within(preview).getByRole("button", { name: "Inspect" }));
    expect(screen.getByTestId("panel-list-row-api-detail")).toHaveTextContent("api logs");
  });

  it("Should suppress identity, branch and inspection for unavailable grid sessions", async () => {
    io.sessions.set(
      "sess-other",
      live(session("sess-other", { workspace_id: "ws-other", branch: "secret/branch" }))
    );
    const blocks: PanelBlock[] = [
      {
        type: "list",
        id: "crew",
        roster: true,
        groups: [
          {
            title: "Working",
            count: 1,
            rows: [
              {
                id: "other",
                title: "billing",
                session_id: "sess-other",
                subtitle: "Private assignment",
              },
            ],
          },
        ],
      },
    ];
    render(<MemberRoster blocks={blocks} />, { wrapper: Providers });
    await userEvent.click(screen.getByLabelText("Grid view"));
    expect(screen.getByRole("button", { name: "Session unavailable" })).toBeVisible();
    expect(screen.queryByRole("button", { name: "Inspect" })).toBeNull();
    expect(screen.queryByText(/billing|secret\/branch|Private assignment/)).toBeNull();
  });

  it("Should send the focus of a roster member under its block and clear it on return", async () => {
    const user = userEvent.setup();
    const sendEvent = vi.fn();
    render(
      <PanelBlockHostContext value={{ ...host(), extensionName: "other", sendEvent }}>
        <MemberRoster
          blocks={[
            {
              type: "list",
              id: "swarm-members-2",
              roster: true,
              groups: [
                {
                  title: "Working",
                  count: 1,
                  rows: [{ id: "api", title: "api", detail: [{ type: "text", text: "Report" }] }],
                },
              ],
            },
          ]}
        />
      </PanelBlockHostContext>,
      { wrapper: Providers }
    );
    await user.click(screen.getByText("api"));
    await user.click(screen.getByRole("button", { name: "Members" }));
    expect(sendEvent.mock.calls).toEqual([
      ["focus", [{ block: "swarm-members-2", member: "api" }]],
      ["focus", [{ block: "swarm-members-2", member: "" }]],
    ]);
  });

  it.each([
    new SessionApiError("Starting", 503, "sess-one", { code: "daemon_starting" }),
    new SessionApiError("404 page not found", 404, "sess-one"),
  ])("Should show an unavailable binding during %s without reporting deletion", error => {
    io.sessions.set("sess-one", { error, fetchStatus: "idle" });
    renderBlocks([
      {
        type: "list",
        groups: [
          {
            title: "Active",
            count: 1,
            rows: [{ id: "one", title: "docs", session_id: "sess-one" }],
          },
        ],
      },
    ]);
    const row = screen.getByTestId("panel-list-row-one");
    expect(row).toHaveAttribute("data-session-access", "unavailable");
    expect(row).not.toHaveTextContent("No longer exists");
  });

  it("Should show a deleted session as no longer existing with no Open control", () => {
    io.sessions.set("sess-gone", {
      error: new SessionNotFoundError("sess-gone"),
      fetchStatus: "idle",
    });
    renderBlocks([
      {
        type: "list",
        groups: [
          {
            title: "Previous",
            count: 1,
            rows: [{ id: "gone", title: "docs", session_id: "sess-gone" }],
          },
        ],
      },
    ]);

    const row = screen.getByTestId("panel-list-row-gone");
    expect(row).toHaveAttribute("data-session-access", "deleted");
    expect(row).toHaveTextContent("docs");
    expect(row).toHaveTextContent("No longer exists");
    expect(screen.queryByTestId("panel-list-row-gone-open")).toBeNull();
  });

  it("Should show a session outside the workspace as unavailable with no session data", () => {
    io.sessions.set(
      "sess-other",
      live(session("sess-other", { workspace_id: "ws-beta", branch: "secret/branch" }))
    );
    renderBlocks([
      {
        type: "list",
        groups: [
          {
            title: "Active",
            count: 1,
            rows: [{ id: "other", title: "billing", session_id: "sess-other" }],
          },
        ],
      },
    ]);

    const row = screen.getByTestId("panel-list-row-other");
    expect(row).toHaveAttribute("data-session-access", "unavailable");
    expect(row).toHaveTextContent("Session unavailable");
    expect(row).not.toHaveTextContent("billing");
    expect(row).not.toHaveTextContent("secret/branch");
  });

  it("Should fold a collapsed group behind its count and nest children and detail", async () => {
    renderBlocks([
      {
        type: "list",
        groups: [
          {
            title: "Active",
            count: 1,
            rows: [
              {
                id: "lead",
                title: "lead",
                children: [{ id: "helper", title: "helper of lead" }],
                detail: [{ type: "text", text: "Brief: migrate billing" }],
              },
            ],
          },
          {
            title: "Previous members",
            count: 82,
            collapsed: true,
            rows: [{ id: "old", title: "old" }],
          },
        ],
      },
    ]);

    expect(screen.getByText("helper of lead")).toBeInTheDocument();
    expect(screen.queryByTestId("panel-list-row-old")).toBeNull();
    expect(screen.getByRole("button", { name: /Previous members/ })).toHaveTextContent("82");

    await userEvent.click(screen.getByRole("button", { name: "Show details for lead" }));
    expect(screen.getByTestId("panel-list-row-lead-detail")).toHaveTextContent(
      "Brief: migrate billing"
    );

    await userEvent.click(screen.getByRole("button", { name: /Previous members/ }));
    expect(screen.getByTestId("panel-list-row-old")).toBeInTheDocument();
  });
});

const QUESTION: ClarificationPending = {
  agent_name: "api",
  asked_at: "2026-12-09T15:00:00Z",
  choices: ["Keep the column", "Drop the column"],
  choices_only: true,
  deadline: null,
  multiple: false,
  question: "Which schema?",
  request_id: "clar-1",
  session_id: "sess-api",
  truncated_choices: 0,
};

function attentionBlock(): PanelBlock {
  return {
    type: "attention",
    sessions: ["sess-api", "sess-web"],
    items: [
      { id: "stall", text: "The swarm stalled.", since: "2026-12-09T14:00:00Z", actions: [] },
    ],
  };
}

describe("attention block [UT-051]", () => {
  beforeEach(() => {
    io.clarifications.mockResolvedValue([QUESTION]);
    io.sessions.set(
      "sess-api",
      live(
        session("sess-api", { pending_interactions: [ask({ created_at: "2026-12-09T15:00:00Z" })] })
      )
    );
    io.sessions.set(
      "sess-web",
      live(
        session("sess-web", {
          pending_interactions: [
            ask({
              session_id: "sess-web",
              interaction_id: "int-2",
              kind: "permission",
              provider_request_id: "perm-1",
              title: "make migrate",
              decisions: ["allow-once", "reject-once"],
              action_complete: true,
              created_at: "2026-12-09T14:30:00Z",
            }),
          ],
        })
      )
    );
  });

  it("Should list the asks of the bound sessions oldest first, then the program items", async () => {
    renderBlocks([attentionBlock()]);

    await screen.findByTestId("clarification-dock");
    const order = [
      screen.getByTestId("panel-attention-ask-int-2"),
      screen.getByTestId("panel-attention-ask-int-1"),
      screen.getByTestId("panel-attention-item-stall"),
    ];
    for (let index = 1; index < order.length; index += 1) {
      expect(order[index - 1]!.compareDocumentPosition(order[index]!)).toBe(
        Node.DOCUMENT_POSITION_FOLLOWING
      );
    }
    expect(screen.getByTestId("panel-attention-ask-int-2")).toHaveAttribute(
      "data-kind",
      "permission"
    );
    expect(screen.getByTestId("permission-dock")).toBeInTheDocument();
    expect(screen.getByTestId("permission-allow-once")).toBeInTheDocument();
  });

  it("Should answer a question from before a restart, which the clarification read does not have", async () => {
    io.clarifications.mockResolvedValue([]);
    io.answer.mockResolvedValueOnce({} as never);
    const earlier = ask({ status: "orphaned", choices: ["Keep the column", "Drop the column"] });
    io.sessions.set("sess-api", live(session("sess-api", { pending_interactions: [earlier] })));
    renderBlocks([attentionBlock()]);

    expect(await screen.findByTestId("clarification-dock-origin")).toBeInTheDocument();
    await userEvent.click(screen.getByText("Keep the column"));
    await userEvent.click(screen.getByTestId("clarification-dock-submit"));
    await waitFor(() => expect(io.answer).toHaveBeenCalledTimes(1));
    expect(io.clarifications).not.toHaveBeenCalled();
  });

  it("Should only reject a permission whose action the computer does not send completely", async () => {
    const read = io.sessions.get("sess-web")!.data!;
    const asks = read.pending_interactions!.map(item => ({
      ...item,
      action: { command: "make migrate" },
      action_complete: false,
      action_hidden_fields: ["env"],
    }));
    io.sessions.set("sess-web", live({ ...read, pending_interactions: asks }));
    renderBlocks([attentionBlock()]);

    expect(await screen.findByTestId("permission-dock-incomplete")).toHaveTextContent("env");
    expect(screen.queryByTestId("permission-allow-once")).toBeNull();
    expect(screen.getByTestId("permission-reject-once")).toBeInTheDocument();
  });

  it("Should show an always-on agent with its own face, and a named member with the member face", async () => {
    const agents = [
      {
        name: "reviewer",
        label: "Reviewer",
        resolved_appearance: { version: 1, avatar: "emoji", emoji: "🔍", color: "#22a06b" },
      },
    ];
    const asks = (id: string, overrides: Partial<SessionPayload>) => {
      const read = io.sessions.get(id)!.data!;
      io.sessions.set(id, live({ ...read, agent_name: "reviewer", ...overrides }));
    };
    asks("sess-api", { instance_id: "ain-reviewer" });
    asks("sess-web", { instance_id: undefined });
    render(
      <AgentIdentityCatalogContext value={() => agents}>
        <PanelBlockList blocks={[attentionBlock()]} />
      </AgentIdentityCatalogContext>,
      { wrapper: Providers }
    );

    await screen.findByTestId("clarification-dock");
    const alwaysOn = within(screen.getByTestId("panel-attention-ask-int-1"));
    const member = within(screen.getByTestId("panel-attention-ask-int-2"));
    expect(alwaysOn.getByText("🔍")).toBeInTheDocument();
    expect(member.queryByText("🔍")).toBeNull();
  });

  it("Should drop an ask that was answered elsewhere on the next session update", async () => {
    const view = renderBlocks([attentionBlock()]);
    await screen.findByTestId("clarification-dock");

    io.sessions.set("sess-api", live(session("sess-api", { pending_interactions: [] })));
    view.rerender(<PanelBlockList blocks={[attentionBlock()]} />);

    await waitFor(() => expect(screen.queryByTestId("panel-attention-ask-int-1")).toBeNull());
    expect(screen.getByTestId("panel-attention-ask-int-2")).toBeInTheDocument();
  });

  it("Should keep a failed answer with its cause and answer on retry", async () => {
    io.answer.mockRejectedValueOnce(new Error("broker down"));
    io.answer.mockResolvedValueOnce({} as never);
    renderBlocks([attentionBlock()]);

    const [first] = await screen.findAllByTestId("clarification-dock-choice");
    await userEvent.click(first!);
    // A choice is a draft; the explicit send answers.
    expect(io.answer).not.toHaveBeenCalled();
    await userEvent.click(screen.getByTestId("clarification-dock-submit"));

    expect(await screen.findByTestId("clarification-dock-error")).toHaveTextContent(
      "Couldn't send your answer. Try again."
    );
    expect(screen.getByTestId("panel-attention-ask-int-1")).toBeInTheDocument();
    // The draft survives the failure: the retry sends the same choice.
    expect(screen.getAllByTestId("clarification-dock-choice")[0]).toHaveAttribute(
      "aria-pressed",
      "true"
    );

    const retry = screen.getByTestId("clarification-dock-submit");
    await waitFor(() => expect(retry).toBeEnabled());
    await userEvent.click(retry);

    await waitFor(() => expect(screen.queryByTestId("panel-attention-ask-int-1")).toBeNull());
    expect(io.answer).toHaveBeenCalledTimes(2);
    expect(io.answer.mock.calls[1]).toEqual(
      expect.arrayContaining([WORKSPACE, "sess-api", "clar-1", { choice_index: 0 }])
    );
  });

  // A browser sign-in has the clarification kind but no clarification row, so a lookup never ends.
  it("Should show a browser sign-in as a card that opens its page or declines", async () => {
    const login = {
      request_id: "login-1",
      tab_id: "brw_staging",
      session_id: "sess-api",
      status: "pending",
      url: "https://staging.shop.example/login",
      title: "Sign in",
      reason: "It compares the staging checkout.",
      expected_url_pattern: "",
      timeout_seconds: 900,
      deadline_at: "2099-12-09T15:15:00Z",
      delivery_mode: "session",
      delivery_state: "sent",
    } satisfies BrowserLoginRequest;
    const tab = browserTabFixture({
      tab_id: login.tab_id,
      url: login.url,
      home_session_id: "sess-api",
    });
    const agents = [
      {
        name: "reviewer",
        label: "Reviewer",
        resolved_appearance: { version: 1, avatar: "emoji", emoji: "🔍", color: "#22a06b" },
      },
    ];
    const page = createDeferred<ReturnType<typeof pendingLoginsFixture>>();
    vi.spyOn(browserApi, "get").mockResolvedValue(tab);
    vi.spyOn(browserApi, "pendingLogins").mockReturnValue(page.promise);
    const resolve = vi
      .spyOn(browserApi, "resolveLogin")
      .mockResolvedValue({ ...login, status: "canceled" });
    const userOpen = vi.fn().mockResolvedValue("browser-window");
    io.clarifications.mockResolvedValue([]);
    io.sessions.set(
      "sess-api",
      live(
        session("sess-api", {
          agent_name: "reviewer",
          pending_interactions: [
            ask({
              provider_request_id: login.request_id,
              tool_id: "compozy__browser_request_login",
              title: "Browser sign-in requested",
              description: login.reason,
              expires_at: login.deadline_at,
            }),
          ],
        })
      )
    );
    render(
      <OsShellContext
        value={
          {
            coordinator: { userOpen },
            projection: { get: () => ({ windows: {}, client: { workspaceId: WORKSPACE } }) },
          } as unknown as OsShellHandle
        }
      >
        <AgentIdentityCatalogContext value={() => agents}>
          <PanelBlockList blocks={[{ type: "attention", sessions: ["sess-api"], items: [] }]} />
        </AgentIdentityCatalogContext>
      </OsShellContext>,
      { wrapper: Providers }
    );

    // The ask alone names the agent, its face and the reason. The actions wait for the page.
    expect(screen.getByRole("region", { name: "api needs you to sign in" })).toHaveTextContent(
      "🔍"
    );
    expect(screen.getByText("api needs you to sign in")).toBeInTheDocument();
    expect(screen.getByText(/It compares the staging checkout\./)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Decline" })).toBeDisabled();

    page.resolve(pendingLoginsFixture({ login, tab, agent: "api" }));
    expect(
      await screen.findByText("api needs you to sign in to staging.shop.example")
    ).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Open tab" }));
    await waitFor(() =>
      expect(userOpen).toHaveBeenCalledWith(
        expect.objectContaining({
          app: "browser",
          route: expect.objectContaining({ pathname: "/browser/brw_staging" }),
        })
      )
    );
    await userEvent.click(screen.getByRole("button", { name: "Decline" }));
    await waitFor(() => expect(screen.queryByTestId("panel-attention-ask-int-1")).toBeNull());
    expect(resolve).toHaveBeenCalledWith(
      expect.objectContaining({ workspaceId: WORKSPACE }),
      login.tab_id,
      login.request_id,
      { outcome: "canceled" }
    );
    expect(io.clarifications).not.toHaveBeenCalled();
  });

  it("Should say so in one line when nothing waits", () => {
    io.sessions.set("sess-api", live(session("sess-api")));
    io.sessions.set("sess-web", live(session("sess-web")));
    renderBlocks([{ type: "attention", sessions: ["sess-api", "sess-web"], items: [] }]);

    expect(screen.getByText("Nothing needs your input right now.")).toBeInTheDocument();
  });
});

// `SwarmPanelScope` gives a member read its verified owner and keeps the focus of the history menu.
describe("Swarm panel scope", () => {
  const row: PanelRow = { id: "api", title: "api", session_id: "sess-api" };
  const scope = { workspaceId: WORKSPACE, sessionId: "sess-lead", profile: "default" };

  function useScopedSession(id: string) {
    const params = useProfileReadScopeParams();
    return useQuery(sessionScopedDetailOptions(id, params));
  }

  async function refreshMember(
    client: QueryClient,
    error: Error,
    params: ProfileScopeParams = { profile: scope.profile }
  ) {
    const { queryKey } = sessionScopedDetailOptions("sess-api", params);
    io.verify.mockRejectedValue(error);
    await act(async () => {
      await client.refetchQueries({ queryKey, exact: true, type: "active" });
    });
    expect(client.getQueryState(queryKey)?.error).toBe(error);
  }

  function mountScope(children: ReactNode) {
    const sendEvent = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const blockHost = { ...host(), sendEvent };
    const view = (swarmId: string) => (
      <QueryClientProvider client={client}>
        <ComputerScopeContext value="local">
          <UIProvider reducedMotion="never" skipAnimations>
            <PanelBlockHostContext value={blockHost}>
              <SwarmPanelScope scope={scope} swarmId={swarmId}>
                {children}
              </SwarmPanelScope>
            </PanelBlockHostContext>
          </UIProvider>
        </ComputerScopeContext>
      </QueryClientProvider>
    );
    const result = render(view("run-1"));
    return {
      sendEvent,
      client,
      unmount: result.unmount,
      switchSwarm: (id: string) => result.rerender(view(id)),
    };
  }

  it.each(["history", "outside"])(
    "Should preserve %s focus when a history selection replaces the Swarm frame",
    async location => {
      const user = userEvent.setup();
      const { sendEvent, switchSwarm } = mountScope(
        <PanelBlockList
          blocks={[
            {
              type: "header",
              id: "run-1",
              title: "Swarm",
              filters: [
                { id: "run-2", label: "Prior run" },
                { id: "run-1", label: "Current run" },
              ],
            },
          ]}
        />
      );
      render(<button type="button">Outside panel</button>);
      const outside = screen.getByRole("button", { name: "Outside panel" });
      const history = () => screen.getByRole("button", { name: "Swarm history" });
      const original = history();
      original.focus();
      await user.keyboard("{ArrowDown}");
      const option = await screen.findByRole("menuitem", { name: "Prior run" });
      await waitFor(() => expect(option).toHaveFocus());
      await user.keyboard("{Enter}");
      expect(sendEvent).toHaveBeenCalledWith("filter", ["history", "run-2"]);
      await waitFor(() => expect(original).toHaveFocus());
      if (location === "outside") await user.click(outside);

      switchSwarm("run-2");
      expect(original).not.toBeInTheDocument();
      expect(location === "history" ? history() : outside).toHaveFocus();
    }
  );

  describe("grid session verification", () => {
    afterEach(() => act(() => resetProfileViews()));

    function mountGrid() {
      return mountScope(
        <MemberGrid
          cells={[{ row, group: "Working", blockId: "swarm-members-2" }]}
          filter={null}
          onInspect={vi.fn()}
        />
      );
    }

    it.each([{ kind: "profile", profile: scope.profile }, { kind: "aggregate" }] as const)(
      "Should keep a verified $kind grid preview through a transient error but lock it after refusal",
      async view => {
        const params = profileScopeParams(view);
        setProfileView(view);
        await vi.mocked(useSession).withImplementation(useScopedSession, async () => {
          const user = userEvent.setup();
          const { client, unmount } = mountGrid();
          const cell = await screen.findByRole("button", { name: "api: Working" });
          await refreshMember(client, new SessionApiError("Unavailable", 503, "sess-api"), params);
          await user.hover(cell);
          expect(cell).toHaveAccessibleName("api: Working");
          expect(screen.getByRole("button", { name: "Inspect" })).toBeVisible();
          await refreshMember(client, new SessionApiError("Forbidden", 403, "sess-api"), params);
          const locked = await screen.findByRole("button", { name: "Session unavailable" });
          await refreshMember(client, new TypeError("Network error"), params);
          await user.click(locked);
          expect(locked).toHaveAccessibleName("Session unavailable");
          expect(screen.queryByRole("region", { name: "Member preview" })).toBeNull();
          unmount();
        });
      }
    );

    it("Should not transfer an All profiles grant to the same cached session in a single profile", async () => {
      setProfileView({ kind: "aggregate" });
      await vi.mocked(useSession).withImplementation(useScopedSession, async () => {
        const { client, unmount } = mountGrid();
        expect(await screen.findByRole("button", { name: "api: Working" })).toBeVisible();
        const aggregate = sessionScopedDetailOptions("sess-api", { all_profiles: true });
        const single = sessionScopedDetailOptions("sess-api", { profile: scope.profile });
        const data = client.getQueryData(aggregate.queryKey);
        expect(data).toBeDefined();
        client.setQueryData(single.queryKey, data, { updatedAt: 1 });
        io.verify.mockRejectedValue(new TypeError("Network error"));
        act(() => {
          setProfileView({ kind: "profile", profile: scope.profile });
        });
        expect(await screen.findByRole("button", { name: "Session unavailable" })).toBeVisible();
        expect(screen.queryByRole("button", { name: "Inspect" })).toBeNull();
        unmount();
      });
    });
  });
});

function archivedLead(overrides: Partial<SessionPayload> = {}): SessionPayload {
  return session("sess-lead", {
    archived_at: "2026-12-09T15:30:00Z",
    annotation: { namespace: "swarm", key: "sw_1", kind: "lead", name: "lead", fold: false },
    ...overrides,
  });
}

function renderLeadRecovery(lead: SessionPayload) {
  io.sessions.set("sess-lead", live(lead));
  render(<LeadRecovery sessionId="sess-lead" swarmId="sw_1" />, { wrapper: Providers });
}

describe("team requests of a session that the panel cannot read", () => {
  it("Should keep the count of the program and not say that nothing waits", () => {
    io.sessions.set("sess-api", {
      error: new SessionApiError("Forbidden", 403, "sess-api"),
      fetchStatus: "idle",
    });
    const { overview } = CALM_RUN;
    const run: TeamRun = {
      ...CALM_RUN,
      overview: overview && { ...overview, askSessions: ["sess-api"] },
      tabs: CALM_RUN.tabs.map(tab => (tab.id === "overview" ? { ...tab, badge: 1 } : tab)),
    };
    render(<OverviewTab nav={FIXTURE_NAV} now={TEAM_NOW} run={run} />, { wrapper: Providers });

    const progress = screen.getByTestId("team-progress");
    expect(progress).toHaveTextContent("1 item needs you.");
    expect(progress).not.toHaveTextContent("Nothing needs your input right now.");
    expect(screen.getByTestId("panel-attention-unavailable")).toBeVisible();
  });
});

describe("team lead recovery [UT-059]", () => {
  it("Should bring back the archived lead of this swarm with the unarchive operation", async () => {
    const lead = archivedLead();
    io.unarchive.mockResolvedValue({ ...lead, archived_at: null });
    renderLeadRecovery(lead);

    await userEvent.click(screen.getByRole("button", { name: "Bring the lead back" }));

    await waitFor(() => expect(io.unarchive).toHaveBeenCalledTimes(1));
    expect(io.unarchive).toHaveBeenCalledWith(WORKSPACE, "sess-lead", lead.profile_name);
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("Should show the error of a refused unarchive and let the operator try again", async () => {
    io.unarchive.mockRejectedValue(new Error("The working copy of this session is gone."));
    renderLeadRecovery(archivedLead());

    await userEvent.click(screen.getByRole("button", { name: "Bring the lead back" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "The working copy of this session is gone."
    );
    expect(screen.getByRole("button", { name: "Bring the lead back" })).toBeEnabled();
  });

  it.each<[string, Partial<SessionPayload>]>([
    ["a session that is not archived", { archived_at: null }],
    [
      "a member of the swarm",
      { annotation: { namespace: "swarm", key: "sw_1", kind: "member", name: "api", fold: true } },
    ],
    [
      "the lead of another swarm",
      { annotation: { namespace: "swarm", key: "sw_2", kind: "lead", name: "lead", fold: false } },
    ],
    ["a session of another workspace", { workspace_id: "ws-beta" }],
  ])("Should show no button for %s", (_case, overrides) => {
    renderLeadRecovery(archivedLead(overrides));

    expect(screen.queryByRole("button")).toBeNull();
  });
});
