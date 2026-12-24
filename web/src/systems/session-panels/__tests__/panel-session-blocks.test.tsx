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
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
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
  NormalizedSessionTranscriptResponse,
  SessionPayload,
  SessionPendingInteraction,
} from "@/systems/session/types";
import { createDeferred } from "@/test/event-recorder";

import { PanelBlockHostContext, type PanelBlockHost } from "../contexts/panel-block-context";
import { MemberInspectorHost } from "../components/overview/member-inspector-host";
import { WorkProgressContext } from "../components/overview/work-views";
import { MemberGrid } from "../components/blocks/member-grid";
import { MemberRoster } from "../components/blocks/member-roster";
import { PanelBlockList } from "../components/blocks/panel-block-view";
import { SwarmPanelScope } from "../components/swarm-panel-scope";
import { LeadRecovery } from "../components/team/overview/lead-recovery";
import { OverviewTab } from "../components/team/overview/overview-tab";
import { panelReconnectDelay } from "../lib/panel-session";
import type { TeamRun } from "../lib/team-run/types";
import { FIXTURE_NAV } from "../mocks/team-run/host";
import { TEAM_NOW } from "../mocks/team-run/members";
import { CALM_RUN } from "../mocks/team-run/runs";
import { createPanelActionStore } from "../stores/panel-action-store";
import type { PanelBlock, PanelRow, PanelTab } from "../types";

interface SessionRead {
  data?: SessionPayload;
  error: unknown;
  fetchStatus: "fetching" | "paused" | "idle";
}

const io = vi.hoisted(() => ({
  sessions: new Map<string, SessionRead>(),
  verify: vi.fn<(id: string) => Promise<SessionPayload>>(),
  transcript: vi.fn<() => Promise<NormalizedSessionTranscriptResponse>>(),
  clarifications: vi.fn(async (): Promise<ClarificationPending[]> => []),
  answer: vi.fn(async () => ({}) as never),
  unarchive: vi.fn<() => Promise<SessionPayload>>(),
}));

function readOf(id: string): SessionRead {
  return io.sessions.get(id) ?? { error: undefined, fetchStatus: "fetching" };
}

vi.mock("@/systems/session/hooks/use-sessions", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/hooks/use-sessions")>()),
  useSession: vi.fn((id: string) => readOf(id)),
  useSessionDetails: (ids: readonly string[]) => ids.map(readOf),
}));

vi.mock("@/systems/session/adapters/session-owner-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/session-owner-api")>()),
  fetchSessionById: io.verify,
}));

vi.mock("@/systems/session/adapters/session-transcript-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/session-transcript-api")>()),
  fetchSessionTranscript: io.transcript,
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
  io.transcript.mockReset().mockResolvedValue({
    entries: [],
    max_sequence: 0,
    epoch: 1,
    generation: 1,
    has_older: false,
    limit: 24,
  });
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

  it("Should keep assignment completion distinct from a running session while revealing diagnostics", async () => {
    const user = userEvent.setup();
    io.sessions.set("sess-api", live(session("sess-api", { branch: "swarm/review" })));
    const blocks: PanelBlock[] = [
      {
        type: "list",
        groups: [
          {
            title: "",
            count: 1,
            rows: [
              {
                id: "api",
                title: "api",
                session_id: "sess-api",
                subtitle: "Check the payment route",
                secondary_state: "Finished",
              },
            ],
          },
        ],
      },
    ];
    render(
      <WorkProgressContext value="assignment">
        <PanelBlockList blocks={blocks} />
      </WorkProgressContext>,
      { wrapper: Providers }
    );
    const row = screen.getByTestId("panel-list-row-api");
    expect(within(row).getByText("Finished")).toBeVisible();
    expect(within(row).getByText("Working")).toBeVisible();
    expect(within(row).queryByText("swarm/review")).toBeNull();
    const toggle = within(row).getByRole("button", { name: /Check the payment route/ });
    await user.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(within(row).getByText("swarm/review")).toBeVisible();
    await user.click(toggle);
    expect(within(row).queryByText("swarm/review")).toBeNull();
    await user.click(within(row).getByRole("button", { name: "Open api" }));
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

// The member inspector owns panel-local navigation. Only the two session adapters cross
// the I/O boundary. The mounted frame and the live roster are independent of each other.
describe("Swarm member inspection", () => {
  const row: PanelRow = {
    id: "api",
    title: "api",
    session_id: "sess-api",
    detail: [
      { type: "text", text: "Review the trace" },
      {
        type: "composer",
        title: "Message api",
        text: "@api ",
        placeholder: "Write a message",
        id: "run-1-post-api",
        submit: {
          field: "text",
          action: {
            id: "run-1-post-api",
            label: "Send",
            fields: ["text"],
            tool: "ext__swarm__post",
            input: { swarm_id: "run-1" },
          },
        },
      },
    ],
  };
  function roster(member: PanelRow, group = "Working", block = "swarm-members-2"): PanelTab {
    return {
      id: "members",
      title: "Members",
      blocks: [
        {
          type: "list",
          id: block,
          roster: true,
          groups: [{ title: group, count: 1, rows: [member] }],
        },
      ],
    };
  }
  const members = roster(row);
  const reducedMembers: PanelTab = {
    ...members,
    blocks: [{ type: "text", id: "swarm-size-limit-members", text: "Panel size limit" }],
  };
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

  function mountInspector(
    children: ReactNode,
    initial: PanelTab = members,
    swarmId = "run-1",
    computerId = "local"
  ) {
    const sendEvent = vi.fn();
    const trySendEvent = vi
      .fn<NonNullable<PanelBlockHost["trySendEvent"]>>()
      .mockResolvedValue(true);
    const escape = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const jump = vi.fn();
    const showMembers = vi.fn();
    const blockHost = {
      ...host(),
      sendEvent,
      trySendEvent,
      onTabLink: (id: string) => {
        if (id === "members") return showMembers;
        return id === "messages" ? jump : undefined;
      },
    };
    const panelScope = computerId === "local" ? scope : { ...scope, computerId };
    const view = (tabs: PanelTab[], viewSession: string | undefined, currentSwarm = swarmId) => (
      <QueryClientProvider client={client}>
        <ComputerScopeContext value={computerId}>
          <UIProvider reducedMotion="never" skipAnimations>
            <PanelBlockHostContext value={blockHost}>
              <div
                onKeyDown={event => {
                  if (event.key === "Escape") escape();
                }}
              >
                <SwarmPanelScope scope={panelScope} swarmId={currentSwarm}>
                  <MemberInspectorHost
                    scope={panelScope}
                    swarmId={currentSwarm}
                    viewSession={viewSession}
                    tabs={tabs}
                  >
                    {children}
                  </MemberInspectorHost>
                </SwarmPanelScope>
              </div>
            </PanelBlockHostContext>
          </UIProvider>
        </ComputerScopeContext>
      </QueryClientProvider>
    );
    const result = render(view([initial], "view-1"));
    return {
      panel: within(result.container),
      showMembers,
      sendEvent,
      trySendEvent,
      jump,
      unmount: result.unmount,
      escape,
      client,
      switchSwarm: (id: string) => result.rerender(view([initial], "view-1", id)),
      trim: () => result.rerender(view([], "view-1")),
      reconnecting: () => result.rerender(view([initial], undefined)),
      update: (next: PanelTab, viewSession = "view-1") =>
        result.rerender(view([next], viewSession)),
    };
  }

  function sessionLink(name = "api") {
    return (
      <PanelBlockList
        blocks={[
          { type: "text", spans: [{ type: "session", id: `sess-${name}`, text: `Open ${name}` }] },
        ]}
      />
    );
  }

  it.each(["history", "outside"])(
    "Should preserve %s focus when a history selection replaces the Swarm frame",
    async location => {
      const user = userEvent.setup();
      const { sendEvent, switchSwarm } = mountInspector(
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

  it("Should scope fallback roster selection and inline disclosure to the originating Swarm", async () => {
    const user = userEvent.setup();
    const fallback = roster({
      id: "api",
      title: "api",
      detail: [{ type: "text", text: "Report" }],
    });
    const { sendEvent } = mountInspector(<MemberRoster blocks={fallback.blocks} />, fallback);
    await user.click(screen.getByText("api"));
    await user.click(screen.getByRole("button", { name: "api", expanded: true }));
    await user.click(screen.getByRole("button", { name: "api", expanded: false }));
    await user.click(screen.getByRole("button", { name: "Members" }));
    expect(sendEvent.mock.calls).toEqual([
      ["focus", [{ block: "swarm-members-2", member: "api", swarm_id: "run-1" }]],
      ["focus", [{ block: "swarm-members-2", member: "", swarm_id: "run-1" }]],
      ["focus", [{ block: "swarm-members-2", member: "api", swarm_id: "run-1" }]],
      ["focus", [{ block: "swarm-members-2", member: "", swarm_id: "run-1" }]],
    ]);
  });

  it("Should preserve generic roster events even when its block ID looks like Swarm", async () => {
    const user = userEvent.setup();
    const sendEvent = vi.fn();
    const fallback = roster({
      id: "api",
      title: "api",
      detail: [{ type: "text", text: "Report" }],
    });
    render(
      <PanelBlockHostContext value={{ ...host(), extensionName: "other", sendEvent }}>
        <MemberRoster blocks={fallback.blocks} />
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

  it("Should keep the ask answerable but only offer inspection for its active roster session", async () => {
    const user = userEvent.setup();
    io.clarifications.mockResolvedValue([QUESTION]);
    io.sessions.set(
      "sess-api",
      live(session("sess-api", { name: "API worker", pending_interactions: [ask({})] }))
    );
    const { trim, update, reconnecting } = mountInspector(
      <PanelBlockList blocks={[attentionBlock()]} />
    );
    const inspect = () => screen.queryByRole("button", { name: "Inspect API worker" });
    expect(await screen.findByTestId("clarification-dock")).toBeVisible();
    expect(inspect()).toBeVisible();
    trim();
    expect(inspect()).toBeNull();
    expect(screen.getByTestId("clarification-dock")).toBeVisible();
    update(roster({ ...row, session_id: "sess-other" }));
    expect(inspect()).toBeNull();
    update(roster(row, "Previous members"));
    expect(inspect()).toBeNull();
    reconnecting();
    expect(inspect()).toBeNull();
    update(members, "view-2");
    await user.click(screen.getByRole("button", { name: "Inspect API worker" }));
    expect(await screen.findByText("Review the trace")).toBeVisible();
    expect(openSession).not.toHaveBeenCalled();
  });

  it("Should reject session clicks while disconnected and allow local inspection after recovery", async () => {
    const user = userEvent.setup();
    const { reconnecting, update, sendEvent, trySendEvent } = mountInspector(sessionLink());
    reconnecting();
    const link = screen.getByRole("button", { name: "Open api" });
    expect(link).toBeDisabled();
    await user.click(link);
    expect(screen.queryByRole("region", { name: "Member inspector" })).toBeNull();
    expect(sendEvent).not.toHaveBeenCalled();
    expect(trySendEvent).not.toHaveBeenCalled();
    update(members, "view-2");
    await user.click(screen.getByRole("button", { name: "Open api" }));
    expect(await screen.findByText("Review the trace")).toBeVisible();
    expect(openSession).not.toHaveBeenCalled();
  });

  it("Should isolate selection and focus between two panels showing the same Swarm", async () => {
    const user = userEvent.setup();
    const first = mountInspector(sessionLink());
    const second = mountInspector(sessionLink());
    const firstLink = first.panel.getByRole("button", { name: "Open api" });
    const secondLink = second.panel.getByRole("button", { name: "Open api" });

    await user.click(firstLink);
    expect(await first.panel.findByText("Review the trace")).toBeVisible();
    expect(second.panel.queryByRole("region", { name: "Member inspector" })).toBeNull();
    expect(second.trySendEvent).not.toHaveBeenCalled();

    await user.click(secondLink);
    expect(await second.panel.findByText("Review the trace")).toBeVisible();
    await user.click(first.panel.getByRole("button", { name: "Back" }));
    expect(firstLink).toHaveFocus();
    expect(first.panel.queryByRole("region", { name: "Member inspector" })).toBeNull();
    expect(second.panel.getByText("Review the trace")).toBeVisible();
    expect(second.trySendEvent).toHaveBeenCalledExactlyOnceWith("focus", [
      { block: "swarm-members-2", member: "api", swarm_id: "run-1" },
    ]);
    await user.click(second.panel.getByRole("button", { name: "Back" }));
    expect(secondLink).toHaveFocus();
  });

  it("Should focus the same binding once per backend view using its current roster block", async () => {
    const user = userEvent.setup();
    const { reconnecting, update, sendEvent, trySendEvent } = mountInspector(sessionLink());
    await user.click(screen.getByRole("button", { name: "Open api" }));
    expect(await screen.findByText("Review the trace")).toBeVisible();
    update(roster({ ...row, subtitle: "Working" }));
    reconnecting();
    expect(screen.queryByText("Review the trace")).toBeNull();
    expect(trySendEvent).toHaveBeenCalledTimes(1);
    update(roster(row, "Waiting", "swarm-members-3"), "view-2");
    expect(await screen.findByText("Review the trace")).toBeVisible();
    expect(trySendEvent).toHaveBeenLastCalledWith("focus", [
      { block: "swarm-members-3", member: "api", swarm_id: "run-1" },
    ]);
    update(roster(row), "view-2");
    expect(trySendEvent).toHaveBeenCalledTimes(2);
    await user.keyboard("{Escape}");
    expect(sendEvent).not.toHaveBeenCalled();
    expect(trySendEvent).toHaveBeenLastCalledWith("focus", [
      { block: "swarm-members-3", member: "", swarm_id: "run-1" },
    ]);
  });

  it.each([{ id: "another" }, { session_id: "sess-other" }])(
    "Should withhold focus and details when a reopened view changes the binding: %o",
    async change => {
      const user = userEvent.setup();
      const { reconnecting, update, sendEvent, trySendEvent } = mountInspector(sessionLink());
      await user.click(screen.getByRole("button", { name: "Open api" }));
      expect(await screen.findByText("Review the trace")).toBeVisible();
      reconnecting();
      io.verify.mockClear();
      update(roster({ ...row, ...change }), "view-2");
      expect(screen.getByText("Member details unavailable.")).toBeVisible();
      expect(io.verify).not.toHaveBeenCalled();
      await user.keyboard("{Escape}");
      expect(trySendEvent).toHaveBeenCalledTimes(1);
      expect(sendEvent).not.toHaveBeenCalled();
      expect(openSession).not.toHaveBeenCalled();
    }
  );

  describe("member focus delivery", () => {
    const delay = panelReconnectDelay(0);

    beforeEach(() => {
      vi.useFakeTimers();
    });
    afterEach(() => {
      vi.useRealTimers();
    });

    async function advance(ms: number) {
      await act(async () => {
        await vi.advanceTimersByTimeAsync(ms);
      });
    }

    function closeWithResponse(response: Promise<boolean>) {
      const inspector = mountInspector(sessionLink());
      fireEvent.click(screen.getByRole("button", { name: "Open api" }));
      inspector.trySendEvent.mockReturnValueOnce(response);
      fireEvent.click(screen.getByRole("button", { name: "Back" }));
      expect(inspector.trySendEvent).toHaveBeenNthCalledWith(2, "focus", [
        { block: "swarm-members-2", member: "", swarm_id: "run-1" },
      ]);
      return inspector;
    }

    it.each([
      { event: "focus", stage: "pending" },
      { event: "focus", stage: "scheduled" },
      { event: "clear", stage: "pending" },
      { event: "clear", stage: "scheduled" },
    ])(
      "Should retire a $stage $event when the same lead follows a new Swarm",
      async ({ event, stage }) => {
        const pending = createDeferred<boolean>();
        const { trySendEvent, switchSwarm } = mountInspector(
          sessionLink("lead"),
          historicalRoster("lead", "Lead")
        );
        const open = () => fireEvent.click(screen.getByRole("button", { name: "Open lead" }));
        if (event === "clear") trySendEvent.mockResolvedValueOnce(true);
        trySendEvent.mockReturnValueOnce(pending.promise);
        open();
        if (event === "clear") fireEvent.click(screen.getByRole("button", { name: "Back" }));
        expect(trySendEvent).toHaveBeenLastCalledWith("focus", [
          { block: "swarm-members-2", member: event === "focus" ? "lead" : "", swarm_id: "run-1" },
        ]);
        if (stage === "scheduled") {
          pending.resolve(false);
          await advance(0);
        }
        switchSwarm("run-2");
        expect(screen.queryByRole("region", { name: "Member inspector" })).toBeNull();
        open();
        if (stage === "pending") pending.resolve(false);
        await advance(delay * 2);
        expect(trySendEvent).toHaveBeenCalledTimes(event === "focus" ? 2 : 3);
        expect(trySendEvent).toHaveBeenLastCalledWith("focus", [
          { block: "swarm-members-2", member: "lead", swarm_id: "run-2" },
        ]);
        fireEvent.click(screen.getByRole("button", { name: "Back" }));
        expect(trySendEvent).toHaveBeenLastCalledWith("focus", [
          { block: "swarm-members-2", member: "", swarm_id: "run-2" },
        ]);
      }
    );

    it("Should retry a refused clear once against the latest frame after Back", async () => {
      const { trySendEvent, update } = closeWithResponse(Promise.resolve(false));
      await advance(0);
      update(roster(row, "Waiting", "swarm-members-3"));
      await advance(delay - 1);
      expect(trySendEvent).toHaveBeenCalledTimes(2);
      await advance(1);
      expect(trySendEvent).toHaveBeenNthCalledWith(3, "focus", [
        { block: "swarm-members-3", member: "", swarm_id: "run-1" },
      ]);
      update(members);
      await advance(delay * 3);
      expect(trySendEvent).toHaveBeenCalledTimes(3);
      expect(screen.queryByRole("region", { name: "Member inspector" })).toBeNull();
    });

    it("Should send one clear when admitted and stop after a second refusal", async () => {
      const { trySendEvent, update } = closeWithResponse(Promise.resolve(true));
      await advance(delay * 2);
      update(members);
      expect(trySendEvent).toHaveBeenCalledTimes(2);
      fireEvent.click(screen.getByRole("button", { name: "Open api" }));
      trySendEvent.mockResolvedValue(false);
      fireEvent.click(screen.getByRole("button", { name: "Back" }));
      await advance(delay * 5);
      expect(trySendEvent).toHaveBeenCalledTimes(5);
      expect(trySendEvent).toHaveBeenLastCalledWith("focus", [
        { block: "swarm-members-2", member: "", swarm_id: "run-1" },
      ]);
    });

    it("Should retry a refused clear without replaying a tab jump", async () => {
      const linked = roster({
        ...row,
        detail: [
          { type: "text", spans: [{ type: "tab", id: "messages", ref: "3", text: "Brief #3" }] },
        ],
      });
      const { trySendEvent, jump } = mountInspector(sessionLink(), linked);
      fireEvent.click(screen.getByRole("button", { name: "Open api" }));
      await advance(delay);
      trySendEvent.mockResolvedValueOnce(false);
      fireEvent.click(screen.getByRole("button", { name: "Brief #3" }));
      expect(jump).toHaveBeenCalledTimes(1);
      expect(screen.queryByRole("region", { name: "Member inspector" })).toBeNull();
      await advance(delay * 2);
      expect(trySendEvent).toHaveBeenNthCalledWith(3, "focus", [
        { block: "swarm-members-2", member: "", swarm_id: "run-1" },
      ]);
      expect(jump).toHaveBeenCalledTimes(1);
    });

    it.each(["new selection", "reconnect", "unmount", "rebind"])(
      "Should ignore late clear refusal after %s",
      async change => {
        const pending = createDeferred<boolean>();
        const { trySendEvent, update, reconnecting, unmount } = closeWithResponse(pending.promise);
        if (change === "new selection")
          fireEvent.click(screen.getByRole("button", { name: "Open api" }));
        if (change === "reconnect") {
          reconnecting();
          update(members, "view-2");
        }
        if (change === "unmount") unmount();
        if (change === "rebind") {
          update(roster({ ...row, session_id: "sess-other" }));
          update(members);
        }
        pending.resolve(false);
        await advance(delay * 2);
        expect(trySendEvent).toHaveBeenCalledTimes(change === "new selection" ? 3 : 2);
      }
    );

    it("Should cancel a scheduled clear before focusing a new selection", async () => {
      const { trySendEvent } = closeWithResponse(Promise.resolve(false));
      await advance(0);
      fireEvent.click(screen.getByRole("button", { name: "Open api" }));
      await advance(delay * 2);
      expect(trySendEvent).toHaveBeenCalledTimes(3);
      expect(trySendEvent).toHaveBeenLastCalledWith("focus", [
        { block: "swarm-members-2", member: "api", swarm_id: "run-1" },
      ]);
    });

    it("Should retry a refused focus on the live view once and stop after admission", async () => {
      const { trySendEvent, update } = mountInspector(sessionLink());
      trySendEvent.mockResolvedValueOnce(false);
      fireEvent.click(screen.getByRole("button", { name: "Open api" }));
      await advance(0);
      update(roster(row, "Waiting", "swarm-members-3"));
      await advance(delay - 1);
      expect(trySendEvent).toHaveBeenCalledTimes(1);
      await advance(1);
      expect(trySendEvent).toHaveBeenNthCalledWith(2, "focus", [
        { block: "swarm-members-3", member: "api", swarm_id: "run-1" },
      ]);
      update(members);
      await advance(delay * 3);
      expect(trySendEvent).toHaveBeenCalledTimes(2);
    });

    it("Should stop retrying after a second refusal", async () => {
      const { trySendEvent } = mountInspector(sessionLink());
      trySendEvent.mockResolvedValue(false);
      fireEvent.click(screen.getByRole("button", { name: "Open api" }));
      await advance(delay * 5);
      expect(trySendEvent).toHaveBeenCalledTimes(2);
    });

    it("Should clear pending focus on Back and ignore its late refusal", async () => {
      const pending = createDeferred<boolean>();
      const { trySendEvent, sendEvent, update } = mountInspector(sessionLink());
      trySendEvent.mockReturnValueOnce(pending.promise);
      fireEvent.click(screen.getByRole("button", { name: "Open api" }));
      update(roster(row, "Waiting", "swarm-members-3"));
      await advance(delay * 2);
      expect(trySendEvent).toHaveBeenCalledTimes(1);
      fireEvent.click(screen.getByRole("button", { name: "Back" }));
      expect(sendEvent).not.toHaveBeenCalled();
      expect(trySendEvent).toHaveBeenNthCalledWith(2, "focus", [
        { block: "swarm-members-2", member: "", swarm_id: "run-1" },
      ]);
      pending.resolve(false);
      await advance(delay * 2);
      expect(trySendEvent).toHaveBeenCalledTimes(2);
    });

    it("Should cancel a scheduled retry when the roster binding is replaced", async () => {
      const { trySendEvent, update } = mountInspector(sessionLink());
      trySendEvent.mockResolvedValueOnce(false);
      fireEvent.click(screen.getByRole("button", { name: "Open api" }));
      await advance(0);
      update(roster({ ...row, session_id: "sess-other" }));
      await advance(delay * 2);
      expect(trySendEvent).toHaveBeenCalledTimes(1);
      expect(screen.getByText("Member details unavailable.")).toBeVisible();
    });

    it("Should not retry a late refusal for a different session under the same name", async () => {
      const pending = createDeferred<boolean>();
      const { trySendEvent, update } = mountInspector(sessionLink());
      trySendEvent.mockReturnValueOnce(pending.promise);
      fireEvent.click(screen.getByRole("button", { name: "Open api" }));
      update(roster({ ...row, session_id: "sess-other" }));
      pending.resolve(false);
      await advance(delay * 2);
      expect(trySendEvent).toHaveBeenCalledTimes(1);
      expect(screen.getByText("Member details unavailable.")).toBeVisible();
    });

    it("Should ignore a pending view's late success after revalidation on another view", async () => {
      const pending = createDeferred<boolean>();
      const { trySendEvent, sendEvent, update, reconnecting } = mountInspector(sessionLink());
      trySendEvent.mockReturnValueOnce(pending.promise).mockResolvedValueOnce(false);
      fireEvent.click(screen.getByRole("button", { name: "Open api" }));
      reconnecting();
      update(roster(row, "Waiting", "swarm-members-3"), "view-2");
      await advance(0);
      pending.resolve(true);
      await advance(delay);
      expect(trySendEvent).toHaveBeenNthCalledWith(3, "focus", [
        { block: "swarm-members-3", member: "api", swarm_id: "run-1" },
      ]);
      fireEvent.click(screen.getByRole("button", { name: "Back" }));
      expect(sendEvent).not.toHaveBeenCalled();
      expect(trySendEvent).toHaveBeenNthCalledWith(4, "focus", [
        { block: "swarm-members-3", member: "", swarm_id: "run-1" },
      ]);
    });
  });

  it("Should inspect a waiting row by session, keep the original draft and consume Escape locally", async () => {
    const user = userEvent.setup();
    io.sessions.set("sess-api", live(session("sess-api")));
    const { sendEvent, trySendEvent, escape } = mountInspector(
      <>
        <input aria-label="Draft" />
        <PanelBlockList
          blocks={[
            {
              type: "list",
              id: "waiting-chain",
              groups: [
                {
                  title: "Waiting",
                  count: 1,
                  rows: [{ ...row, id: "waiting-api", detail: undefined }],
                },
              ],
            },
          ]}
        />
      </>
    );
    const draft = screen.getByRole("textbox", { name: "Draft" });
    await user.type(draft, "Still here");
    const origin = screen.getByRole("button", { name: "Inspect api" });
    await user.click(origin);
    const panel = screen.getByRole("region", { name: "Member inspector" });
    expect(await within(panel).findByText("Review the trace")).toBeInTheDocument();
    expect(within(panel).getByRole("button", { name: "Back" })).toHaveFocus();
    expect(trySendEvent).toHaveBeenCalledWith("focus", [
      { block: "swarm-members-2", member: "api", swarm_id: "run-1" },
    ]);
    expect(openSession).not.toHaveBeenCalled();
    await user.keyboard("{Escape}");
    expect(escape).not.toHaveBeenCalled();
    expect(panel).not.toBeInTheDocument();
    expect(origin).toHaveFocus();
    expect(draft).toHaveValue("Still here");
    expect(sendEvent).not.toHaveBeenCalled();
    expect(trySendEvent).toHaveBeenLastCalledWith("focus", [
      { block: "swarm-members-2", member: "", swarm_id: "run-1" },
    ]);
  });

  it("Should open the same inspector from roster and grid and only navigate on explicit request", async () => {
    const user = userEvent.setup();
    io.sessions.set("sess-api", live(session("sess-api")));
    mountInspector(<MemberRoster blocks={members.blocks} />);
    await user.click(screen.getByRole("button", { name: "Inspect api" }));
    await user.click(await screen.findByRole("button", { name: "Back" }));
    await user.click(screen.getByLabelText("Grid view"));
    const grid = screen.getByRole("region", { name: "Live members" });
    await user.click(within(grid).getByRole("button", { name: /api/ }));
    const open = await screen.findByRole("button", { name: "Open full session" });
    expect(openSession).not.toHaveBeenCalled();
    await user.click(open);
    expect(openSession).toHaveBeenCalledExactlyOnceWith("sess-api");
  });

  function historicalRoster(name: string, group: string): PanelTab {
    return roster(
      {
        id: name,
        title: name,
        session_id: `sess-${name}`,
        detail: [{ type: "text", text: "Original Swarm update" }],
      },
      group
    );
  }

  it("Should let Escape reach the panel after returning to an unpinned grid cell", async () => {
    const user = userEvent.setup();
    const history = historicalRoster("api", "Previous members");
    const { escape } = mountInspector(<MemberRoster blocks={history.blocks} />, history);
    await user.click(screen.getByLabelText("Grid view"));
    const cell = screen.getByRole("button", { name: "Previous member 1" });
    await user.click(cell);
    expect(screen.getByRole("button", { name: "Back" })).toHaveFocus();
    await user.keyboard("{Escape}");
    expect(cell).toHaveFocus();
    expect(escape).not.toHaveBeenCalled();
    await user.keyboard("{Escape}");
    expect(escape).toHaveBeenCalledTimes(1);
  });

  it("Should remove live activity on retirement while keeping the original report", async () => {
    const user = userEvent.setup();
    const { update } = mountInspector(sessionLink());
    await user.click(screen.getByRole("button", { name: "Open api" }));
    expect(await screen.findByRole("region", { name: "Recent activity" })).toBeInTheDocument();
    update(historicalRoster("api", "Previous members"));
    expect(screen.getByText("Original Swarm update")).toBeVisible();
    expect(screen.queryByRole("region", { name: "Recent activity" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Open full session" })).toBeNull();
  });

  it("Should reject a targeted composer issued by a different Swarm for the same session", async () => {
    const user = userEvent.setup();
    mountInspector(sessionLink(), members, "run-2");
    await user.click(screen.getByRole("button", { name: "Open api" }));
    expect(await screen.findByText("Review the trace")).toBeVisible();
    expect(screen.queryByRole("region", { name: "Recent activity" })).toBeNull();
    expect(screen.queryByRole("button", { name: "More actions for api" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Open full session" })).toBeNull();
    expect(io.transcript).not.toHaveBeenCalled();
  });

  it("Should keep the reused lead's current activity out of a finished Swarm", async () => {
    const user = userEvent.setup();
    io.verify.mockResolvedValue(session("sess-lead", { branch: "new-swarm" }));
    mountInspector(sessionLink("lead"), historicalRoster("lead", "Lead"));
    await user.click(screen.getByRole("button", { name: "Open lead" }));
    expect(await screen.findByText("Original Swarm update")).toBeVisible();
    expect(screen.queryByText("new-swarm")).toBeNull();
    expect(screen.queryByRole("region", { name: "Recent activity" })).toBeNull();
    expect(io.transcript).not.toHaveBeenCalled();
  });

  it("Should prioritize a reduced Members tab without reading or opening an unbound session", async () => {
    const user = userEvent.setup();
    const { showMembers, trySendEvent, update } = mountInspector(sessionLink(), reducedMembers);
    await user.click(screen.getByRole("button", { name: "Open api" }));
    expect(showMembers).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("region", { name: "Member inspector" })).toBeNull();
    update(members);
    expect(trySendEvent).not.toHaveBeenCalled();
    expect(io.verify).not.toHaveBeenCalled();
    expect(io.transcript).not.toHaveBeenCalled();
    expect(openSession).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Open api" }));
    expect(await screen.findByText("Review the trace")).toBeVisible();
  });

  it("Should offer a local return to Members if the roster exceeds the budget during inspection", async () => {
    const user = userEvent.setup();
    const { showMembers, update } = mountInspector(sessionLink());
    await user.click(screen.getByRole("button", { name: "Open api" }));
    expect(await screen.findByText("Review the trace")).toBeVisible();
    update(reducedMembers);
    expect(screen.queryByText("Review the trace")).toBeNull();
    await user.click(screen.getByRole("button", { name: "View members" }));
    expect(showMembers).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("region", { name: "Member inspector" })).toBeNull();
    expect(openSession).not.toHaveBeenCalled();
  });

  it("Should drop member content immediately when a live frame removes that binding", async () => {
    const user = userEvent.setup();
    const { trim } = mountInspector(sessionLink());
    await user.click(screen.getByRole("button", { name: "Open api" }));
    expect(await screen.findByText("Review the trace")).toBeInTheDocument();
    trim();
    expect(screen.queryByText("Review the trace")).toBeNull();
    expect(screen.queryByRole("button", { name: "Open full session" })).toBeNull();
    expect(screen.getByText("Member details unavailable.")).toBeInTheDocument();
  });

  it.each([{ workspace_id: "ws-beta" }, { profile_name: "marketing" }, { id: "sess-elsewhere" }])(
    "Should reject a mismatched session response before loading activity: %o",
    async mismatch => {
      io.verify.mockResolvedValue(session("sess-api", mismatch));
      const user = userEvent.setup();
      mountInspector(sessionLink());
      await user.click(screen.getByRole("button", { name: "Open api" }));
      expect(await screen.findByText("Member details unavailable.")).toBeInTheDocument();
      expect(screen.queryByText("Review the trace")).toBeNull();
      expect(io.transcript).not.toHaveBeenCalled();
      expect(screen.queryByRole("button", { name: "Open full session" })).toBeNull();
      expect(openSession).not.toHaveBeenCalled();
    }
  );

  it("Should keep a deleted member's retained report without exposing live controls or activity", async () => {
    const user = userEvent.setup();
    io.verify.mockRejectedValue(new SessionNotFoundError("sess-api"));
    const retired = roster(
      {
        ...row,
        actions: [
          {
            id: "stop",
            label: "Stop the turn",
            tool: "ext__swarm__stop_member",
            input: { name: "api" },
          },
        ],
        detail: [
          ...(row.detail ?? []),
          {
            type: "section",
            title: "Last messages",
            blocks: [
              {
                type: "text",
                spans: [
                  { type: "tab", id: "messages", ref: "42", text: "#42" },
                  { type: "text", text: " api · Release completed" },
                ],
              },
            ],
          },
          {
            type: "form",
            id: "edit",
            fields: [{ id: "name", label: "Name", type: "text", required: true }],
            submit: {
              action: {
                id: "rename",
                label: "Save",
                tool: "ext__swarm__rename",
                fields: ["name"],
                input: {},
              },
            },
          },
        ],
      },
      "Previous members"
    );
    mountInspector(sessionLink(), retired);
    await user.click(screen.getByRole("button", { name: "Open api" }));
    const panel = within(screen.getByRole("region", { name: "Member inspector" }));
    expect(await panel.findByText("This session no longer exists.")).toBeVisible();
    expect(panel.getByText(/Release completed/)).toBeVisible();
    expect(panel.queryByRole("region", { name: "Recent activity" })).toBeNull();
    expect(panel.queryByRole("button", { name: "Open full session" })).toBeNull();
    expect(panel.queryByRole("button", { name: "More actions for api" })).toBeNull();
    expect(panel.queryByRole("button", { name: "Stop the turn" })).toBeNull();
    expect(panel.queryByRole("textbox")).toBeNull();
    expect(io.transcript).not.toHaveBeenCalled();
  });

  it("Should remove stale live data on confirmed deletion and retain the Swarm report", async () => {
    const user = userEvent.setup();
    io.verify.mockResolvedValue(session("sess-api", { branch: "swarm/active" }));
    const { client } = mountInspector(sessionLink());
    await user.click(screen.getByRole("button", { name: "Open api" }));
    expect(await screen.findByText("swarm/active")).toBeVisible();
    expect(screen.getByRole("button", { name: "More actions for api" })).toBeVisible();
    io.verify.mockRejectedValue(new SessionNotFoundError("sess-api"));
    await act(async () => {
      await client.refetchQueries({ type: "active" });
    });
    expect(await screen.findByText("This session no longer exists.")).toBeInTheDocument();
    expect(screen.getByText("Review the trace")).toBeVisible();
    expect(screen.queryByText("swarm/active")).toBeNull();
    expect(screen.queryByRole("region", { name: "Recent activity" })).toBeNull();
    expect(screen.queryByRole("button", { name: "More actions for api" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Open full session" })).toBeNull();
  });

  it("Should show a matching branch once and keep distinct runtime and reported branches", async () => {
    const user = userEvent.setup();
    const withBranch = (branch: string) =>
      roster({
        ...row,
        detail: [{ type: "text", spans: [{ type: "code", text: branch }] }, ...(row.detail ?? [])],
      });
    io.verify.mockResolvedValue(session("sess-api", { branch: "swarm/active" }));
    const { update } = mountInspector(sessionLink(), withBranch("swarm/active"));
    await user.click(screen.getByRole("button", { name: "Open api" }));
    expect(await screen.findByText("Review the trace")).toBeVisible();
    expect(screen.getByText("swarm/active")).toBeVisible();
    update(withBranch("swarm/active-other"));
    expect(screen.getByText("swarm/active")).toBeVisible();
    expect(screen.getByText("swarm/active-other")).toBeVisible();
  });

  describe("grid session verification", () => {
    afterEach(() => act(() => resetProfileViews()));

    function mountGrid() {
      return mountInspector(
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
          expect(screen.queryByRole("region", { name: "Member inspector" })).toBeNull();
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
        expect(io.transcript).not.toHaveBeenCalled();
        unmount();
      });
    });
  });

  it.each([new SessionApiError("Unavailable", 503, "sess-api"), new TypeError("Network error")])(
    "Should retain the activity filter only while access remains verified after %s",
    async failure => {
      const user = userEvent.setup();
      io.transcript.mockResolvedValue({
        entries: [
          {
            sequence: 1,
            start_sequence: 1,
            message: { id: "reply", role: "assistant", parts: [{ type: "text", text: "Working" }] },
          },
        ],
        max_sequence: 1,
        epoch: 1,
        generation: 1,
        has_older: false,
        limit: 24,
      });
      const { client, update } = mountInspector(sessionLink());
      const refresh = async (error: Error, subtitle: string) => {
        await refreshMember(client, error);
        // Deliver the next frame after the failed read so the assertions see the current binding.
        update(roster({ ...row, subtitle }));
      };
      await user.click(screen.getByRole("button", { name: "Open api" }));
      await user.click(await screen.findByRole("button", { name: "Errors" }));
      await refresh(failure, "Reviewing logs");
      expect(screen.getByText("Reviewing logs")).toBeVisible();
      expect(screen.getByRole("region", { name: "Recent activity" })).toBeVisible();
      expect(screen.getByRole("button", { name: "Errors", pressed: true })).toBeVisible();

      await refresh(new SessionApiError("Forbidden", 403, "sess-api"), "Reviewing changes");
      expect(await screen.findByText("Member details unavailable.")).toBeVisible();
      io.transcript.mockClear();
      await refresh(failure, "Preparing report");
      expect(screen.getByText("Member details unavailable.")).toBeVisible();
      expect(screen.queryByText("Preparing report")).toBeNull();
      expect(screen.queryByRole("region", { name: "Recent activity" })).toBeNull();
      expect(io.transcript).not.toHaveBeenCalled();
    }
  );

  it("Should read a remote member's details and activity on its own computer", async () => {
    const user = userEvent.setup();
    void act(() => setProfileView({ kind: "profile", profile: "work" }));
    try {
      mountInspector(sessionLink(), members, "run-1", "mac-studio");
      await user.click(screen.getByRole("button", { name: "Open api" }));
      expect(await screen.findByText("Review the trace")).toBeInTheDocument();
      expect(await screen.findByRole("region", { name: "Recent activity" })).toBeVisible();
      expect(io.verify).toHaveBeenCalledWith(
        "sess-api",
        { profile: scope.profile },
        expect.any(AbortSignal),
        "mac-studio"
      );
      await waitFor(() =>
        expect(io.transcript).toHaveBeenCalledWith(
          WORKSPACE,
          "sess-api",
          { limit: 24 },
          expect.any(AbortSignal),
          "mac-studio"
        )
      );
    } finally {
      act(() => resetProfileViews());
    }
  });

  it("Should revalidate on re-entry before using cached member data after a transient failure", async () => {
    const user = userEvent.setup();
    mountInspector(sessionLink());
    await user.click(screen.getByRole("button", { name: "Open api" }));
    expect(await screen.findByRole("region", { name: "Recent activity" })).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Back" }));
    io.transcript.mockClear();
    io.verify.mockClear().mockRejectedValue(new SessionApiError("Unavailable", 503, "sess-api"));
    await user.click(screen.getByRole("button", { name: "Open api" }));
    expect(await screen.findByText("Member details unavailable.")).toBeVisible();
    expect(io.verify).toHaveBeenCalled();
    expect(screen.queryByText("Review the trace")).toBeNull();
    expect(io.transcript).not.toHaveBeenCalled();
  });

  it("Should discard stale access on a refused refresh and never refetch a trimmed member", async () => {
    const user = userEvent.setup();
    const { client, trim } = mountInspector(sessionLink());
    await user.click(screen.getByRole("button", { name: "Open api" }));
    expect(await screen.findByText("Review the trace")).toBeInTheDocument();
    io.verify.mockRejectedValue(new SessionApiError("Forbidden", 403, "sess-api"));
    await act(async () => {
      await client.refetchQueries({ type: "active" });
    });
    expect(await screen.findByText("Member details unavailable.")).toBeVisible();
    expect(screen.queryByText("Review the trace")).toBeNull();
    await user.click(screen.getByRole("button", { name: "Back" }));
    trim();
    io.verify.mockClear();
    await user.click(screen.getByRole("button", { name: "Open api" }));
    expect(screen.getByText("Member details unavailable.")).toBeInTheDocument();
    expect(io.verify).not.toHaveBeenCalled();
    expect(openSession).not.toHaveBeenCalled();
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
    expect(io.unarchive).toHaveBeenCalledWith(
      WORKSPACE,
      "sess-lead",
      lead.profile_name,
      expect.any(AbortSignal)
    );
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
