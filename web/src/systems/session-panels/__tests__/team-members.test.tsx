// Suite: Team tab and member view of the team panel (US-013, US-014, UT-053, UT-054)
// Invariant: Team keeps the order of the plan, and a member view starts with what waits for the
// operator, offers only what can still reach the member, and returns to the control that opened it.
// The real panel body, navigation and mappers run. Session reads are replaced at their I/O boundary.
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { UIProvider } from "@compozy/ui";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState, type ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import { questionnairePendingFixture } from "@/systems/session/mocks/session-questionnaire-fixtures";
import type {
  ClarificationPending,
  SessionPayload,
  SessionPendingInteraction,
} from "@/systems/session/types";

import { fetchSessionTrace, type SessionTracePage } from "../adapters/session-trace-api";
import { TeamHeader } from "../components/team/team-header";
import { TeamPanel } from "../components/team/team-panel";
import { MemberSeen } from "../components/team/member-seen";
import { PanelBlockHostContext, type PanelBlockHost } from "../contexts/panel-block-context";
import { PanelDraftsContext } from "../contexts/panel-drafts-context";
import { TeamPartsContext } from "../contexts/team-parts-context";
import { useTeamNav } from "../hooks/use-team-nav";
import type { SessionTraceCall, SessionTraceTurn } from "../lib/session-trace";
import type { TeamRun, TeamTabId } from "../lib/team-run/types";
import { withActivity } from "../mocks/team-run/activity";
import { CLOSED_RUN } from "../mocks/team-run/closed-run";
import { HELPERS_RUN } from "../mocks/team-run/helpers-run";
import { fixtureHost } from "../mocks/team-run/host";
import { memberActions, memberSession, removeMember } from "../mocks/team-run/member-details";
import { MINUTE, TEAM_NOW } from "../mocks/team-run/members";
import { DELIVERED_RUN } from "../mocks/team-run/results";
import { STOPPED_RUN, WORKING_RUN } from "../mocks/team-run/runs";
import { teamGroupOf, teamList } from "../mocks/team-run/tree";
import { panelDraftsLogic } from "../stores/panel-drafts-store";
import { teamPartsLogic } from "../stores/team-parts-store";
import type { PanelBlock } from "../types";

interface SessionRead {
  data?: SessionPayload;
  error: unknown;
  fetchStatus: "fetching" | "paused" | "idle";
}

const io = vi.hoisted(() => ({
  sessions: new Map<string, SessionRead>(),
  clarifications: vi.fn<() => Promise<ClarificationPending[]>>(),
}));

function readOf(id: string): SessionRead {
  return io.sessions.get(id) ?? { error: undefined, fetchStatus: "fetching" };
}

vi.mock("@/systems/session/hooks/use-sessions", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/hooks/use-sessions")>()),
  useSession: (id: string) => readOf(id),
  useSessionDetails: (ids: readonly string[]) => ids.map(readOf),
}));

vi.mock("@/systems/settings/hooks/use-settings-runtime-catalog", () => ({
  useSettingsRuntimeCatalog: () => ({ providers: [], models: [], loading: false }),
}));

vi.mock("../adapters/session-trace-api", () => ({ fetchSessionTrace: vi.fn() }));

vi.mock("@/systems/session/adapters/session-clarification-api", async importOriginal => ({
  ...(await importOriginal<
    typeof import("@/systems/session/adapters/session-clarification-api")
  >()),
  fetchSessionClarifications: io.clarifications,
}));

const QUESTION = "Should a page stay signed in when you move it to another window?";

/** The session of a member, as this panel reads it. */
function seedSession(run: TeamRun, name: string, asks: SessionPendingInteraction[] = []) {
  const member = run.members.find(item => item.name === name);
  if (!member) throw new Error(`The run has no member ${name}`);
  const data = { ...memberSession(member), pending_interactions: asks };
  io.sessions.set(data.id, { data, error: undefined, fetchStatus: "idle" });
}

const isoOf = (at: number) => new Date(at).toISOString();

/** A complete turn of one minute with one command. */
function tracedTurn(
  id: string,
  at: number,
  call: Partial<SessionTraceCall> = {}
): SessionTraceTurn {
  return {
    turn_id: id,
    sequence: at,
    changed_sequence: at,
    started_at: isoOf(at),
    ended_at: isoOf(at + MINUTE),
    end_reason: "completed",
    calls: [
      {
        id: `${id}.call`,
        sequence: at,
        changed_sequence: at,
        tool: "Bash",
        kind: "run",
        target: id,
        status: "done",
        started_at: isoOf(at + 1_000),
        ended_at: isoOf(at + MINUTE / 2),
        ...call,
      },
    ],
  };
}

const openSession = vi.fn<(sessionId: string) => void>();

type SelectTab = (tab: TeamTabId, item?: number) => void;

interface PanelProps {
  run: TeamRun;
  onSelectTab: SelectTab;
  firstTab: TeamTabId;
}

function Panel({ run, onSelectTab, firstTab }: PanelProps) {
  const [tab, setTab] = useState(firstTab);
  const { nav, member, focus, closeMember } = useTeamNav({
    selectTab: (next, item) => {
      setTab(next);
      onSelectTab(next, item);
    },
    openSession,
  });
  return (
    <>
      <button onClick={() => nav.openTab("members")} type="button">
        Team tab
      </button>
      <button onClick={() => nav.openTab("messages")} type="button">
        Conversation tab
      </button>
      <TeamPanel
        closeMember={closeMember}
        focus={focus}
        member={member}
        nav={nav}
        now={TEAM_NOW}
        run={run}
        tab={tab}
      />
    </>
  );
}

function renderInHost(children: ReactNode, overrides: Partial<PanelBlockHost> = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const parts = teamPartsLogic.createStore(undefined);
  const drafts = panelDraftsLogic.createStore();
  render(
    <QueryClientProvider client={client}>
      <UIProvider reducedMotion="always" skipAnimations>
        <PanelBlockHostContext
          value={fixtureHost({ workspaceId: primarySessionFixture.workspace_id, ...overrides })}
        >
          <TeamPartsContext value={parts}>
            <PanelDraftsContext value={drafts}>{children}</PanelDraftsContext>
          </TeamPartsContext>
        </PanelBlockHostContext>
      </UIProvider>
    </QueryClientProvider>
  );
  return { user: userEvent.setup(), parts };
}

function renderPanel(run: TeamRun, firstTab: TeamTabId, overrides?: Partial<PanelBlockHost>) {
  const selectTab = vi.fn<SelectTab>();
  const panel = <Panel firstTab={firstTab} onSelectTab={selectTab} run={run} />;
  return { ...renderInHost(panel, overrides), selectTab };
}

function renderTeam(run: TeamRun, overrides?: Partial<PanelBlockHost>) {
  const panel = renderPanel(run, "members", overrides);
  return { ...panel, groups: within(screen.getByRole("list", { name: "Team by group" })) };
}

/** The run with a conversation that has no message yet, and with the field that writes to it. */
function writableRun(run: TeamRun): TeamRun {
  const composer: PanelBlock = {
    type: "composer",
    id: "composer",
    role: "composer",
    mentions: run.members.map(member => member.name),
    submit: {
      field: "text",
      action: { id: "post", label: "Send", tool: "ext__swarm__post", input: {} },
    },
  };
  const conversation = { first: 0, last: 0, total: 0, hasEarlier: false };
  return { ...run, conversation: { feedId: "feed", entries: [], composer, ...conversation } };
}

beforeEach(() => {
  io.sessions.clear();
  openSession.mockReset();
  vi.mocked(fetchSessionTrace)
    .mockReset()
    .mockResolvedValue({ session_id: "", turns: [], has_more: false, next_after: "after-1" });
  io.clarifications.mockReset().mockResolvedValue([]);
});

describe("Team by group [UT-053]", () => {
  it("Should offer Mark seen for a member that needs an answer", () => {
    const member = WORKING_RUN.members.find(item => item.name === "s1-stream")!;
    const data = { ...memberSession(member), attention_acknowledgeable: true };
    io.sessions.set(data.id, { data, error: undefined, fetchStatus: "idle" });
    const { groups } = renderTeam(
      {
        ...WORKING_RUN,
        members: WORKING_RUN.members.map(row =>
          row === member ? { ...row, state: "needs_you" } : row
        ),
      },
      {
        memberReadScope: { owner: data.profile_name, params: { profile: data.profile_name } },
        renderMemberSeen: props => <MemberSeen {...props} />,
      }
    );
    expect(groups.getByRole("button", { name: "Mark seen" })).toBeVisible();
  });

  it.each([
    { state: "needs_you", cause: undefined, offered: true },
    { state: "failed", cause: { code: "crashed" }, offered: true },
    { state: "failed", cause: { code: "stopped_by_you" }, offered: false },
    { state: "working", cause: undefined, offered: false },
  ] as const)(
    "Should offer Mark all seen for the run only while a member has an alert: $state $cause.code",
    ({ state, cause, offered }) => {
      seedSession(WORKING_RUN, "lead");
      const lead = memberSession(WORKING_RUN.members.find(member => member.role === "lead")!);
      const members = WORKING_RUN.members.map(member => ({ ...member, state, cause }));
      renderInHost(<TeamHeader run={{ ...WORKING_RUN, members }} />, {
        memberReadScope: { owner: lead.profile_name, params: { profile: lead.profile_name } },
        renderMemberSeen: props => <MemberSeen {...props} />,
      });
      expect(screen.queryAllByRole("button", { name: "Mark all seen" })).toHaveLength(
        offered ? 1 : 0
      );
    }
  );

  it("Should show the lead first, then the groups in the order of the plan", () => {
    const plan = [...HELPERS_RUN.groups].reverse();
    const { groups } = renderTeam({ ...HELPERS_RUN, groups: plan });

    expect(groups.getAllByRole("button")[0]).toHaveAccessibleName("lead");
    expect(
      groups.getAllByRole("region").map(region => within(region).getByRole("heading").textContent)
    ).toEqual(plan.map(group => group.title));
  });

  it("Should show the words of the program for a state that this Web does not know", () => {
    const unknown = new Map([
      ["s1-stream", "In review"],
      ["s2-native", undefined],
    ]);
    const members = WORKING_RUN.members.map(member =>
      unknown.has(member.name)
        ? { ...member, state: "unknown" as const, stateText: unknown.get(member.name) }
        : member
    );
    const { groups } = renderTeam({ ...WORKING_RUN, members });
    const card = (name: string) => within(groups.getByRole("article", { name }));

    expect(card("s1-stream").getByText("In review")).toBeVisible();
    expect(card("s2-native").getByText("State not known")).toBeVisible();
  });

  it("Should put a helper under the member that added it, and not in a card of its own", () => {
    const { groups } = renderTeam(HELPERS_RUN);
    const phone = within(groups.getByRole("region", { name: "Phone" }));
    const helpers = within(phone.getByRole("list", { name: "Members that phone-tabs added" }));

    expect(helpers.getAllByRole("button").map(button => button.textContent)).toEqual([
      "phone-gestures",
      "phone-keyboard",
    ]);
    expect(phone.getByRole("article", { name: "phone-tabs" })).toBeInTheDocument();
    expect(phone.queryByRole("article", { name: "phone-gestures" })).not.toBeInTheDocument();
  });

  it("Should keep the finished members behind the fold of their group", async () => {
    const { user, groups } = renderTeam(HELPERS_RUN);
    const build = within(groups.getByRole("region", { name: "Build" }));

    expect(build.getByRole("article", { name: "s1-stream" })).toBeInTheDocument();
    expect(build.queryByRole("button", { name: "s3-contracts" })).not.toBeInTheDocument();

    await user.click(build.getByRole("button", { expanded: false }));
    expect(build.getByRole("button", { name: "s3-contracts" })).toBeVisible();
  });
});

describe("member view [UT-054]", () => {
  it("Should put the question of the member before everything else", async () => {
    seedSession(WORKING_RUN, "s2-native", [
      {
        session_id: "sess-s2-native",
        interaction_id: "int-sign-in",
        kind: "clarify",
        provider_request_id: "ask-sign-in",
        title: QUESTION,
        decisions: [],
        status: "pending",
        created_at: "2026-12-09T16:22:00Z",
      } as SessionPendingInteraction,
    ]);
    io.clarifications.mockResolvedValue([
      questionnairePendingFixture({
        requestId: "ask-sign-in",
        questions: [{ question: QUESTION, choices: ["Yes", "No"] }],
      }),
    ]);
    const { user, groups } = renderTeam(WORKING_RUN);
    await user.click(groups.getByRole("button", { name: "s2-native" }));

    const view = within(screen.getByTestId("team-member"));
    const needs = view.getByRole("region", { name: "Needs you" });
    expect(await within(needs).findByRole("heading", { name: QUESTION })).toBeVisible();
    expect(view.getAllByRole("region")[0]).toBe(needs);
    expect(view.getByRole("region", { name: "What s2-native does now" })).toBeVisible();
  });

  it("Should offer the recovery that the program sends for the stop", async () => {
    const runAction = vi.fn(async () => true);
    const { user, groups } = renderTeam(STOPPED_RUN, { runAction });
    await user.click(groups.getByRole("button", { name: "s4-media-journal" }));

    const view = within(screen.getByTestId("team-member"));
    expect(view.queryByRole("region", { name: "Needs you" })).not.toBeInTheDocument();
    await user.click(view.getByRole("button", { name: "Try again" }));
    expect(runAction).toHaveBeenCalledExactlyOnceWith(
      STOPPED_RUN.attention[0]?.actions[0],
      expect.anything()
    );
    await user.click(view.getByRole("button", { name: "Dismiss" }));
    expect(runAction).toHaveBeenLastCalledWith(
      expect.objectContaining({
        tool: "ext__swarm__dismiss_need",
        input: { key: "stopped-s4-media-journal", occurrence: "s4-first-stop" },
      }),
      expect.anything()
    );
  });

  it("Should give no length to a step without a result", async () => {
    seedSession(WORKING_RUN, "s1-stream");
    const unknown = { status: "unknown", ended_at: undefined } as const;
    const turn = tracedTurn("lost-command", TEAM_NOW - 10 * MINUTE, unknown);
    vi.mocked(fetchSessionTrace).mockResolvedValue({
      session_id: "sess-s1-stream",
      turns: [turn],
      has_more: false,
      next_after: "after-1",
    });
    const { user, groups } = renderTeam(WORKING_RUN);
    await user.click(groups.getByRole("button", { name: "s1-stream" }));

    const card = within(screen.getByRole("region", { name: "What s1-stream does now" }));
    const steps = within(await card.findByRole("list", { name: "Steps" }));
    expect(steps.getByRole("listitem")).toHaveTextContent(/lost-command.*, no result recorded$/);
  });

  it("Should save the model with the form that the program sends for the member", async () => {
    const runAction = vi.fn(async () => true);
    const runtime = { provider: "codex", model: "gpt-6-astra", reasoning_effort: "high" };
    const form: PanelBlock = {
      type: "form",
      id: "set_runtime-s1-stream",
      fields: [
        { id: "runtime", label: "Model", type: "runtime", required: true, default: runtime },
      ],
      submit: {
        action: {
          id: "set_runtime-s1-stream",
          label: "Save model",
          tool: "ext__swarm__set_runtime",
          input: { name: "s1-stream" },
          fields: ["runtime"],
        },
      },
    };
    const { user, groups, parts } = renderTeam(WORKING_RUN, { runAction });
    await user.click(groups.getByRole("button", { name: "s1-stream" }));
    const view = within(screen.getByTestId("team-member"));
    await user.click(view.getByRole("button", { name: /^Details/ }));
    expect(view.queryByRole("button", { name: "Save model" })).not.toBeInTheDocument();

    const ref = WORKING_RUN.members.find(member => member.name === "s1-stream")?.part ?? "";
    const row = { id: "s1-stream", title: "s1-stream", status: "working", detail: [form] };
    act(() => {
      parts.trigger.treeArrived({
        detail: { ref, blocks: [{ ...teamList(teamGroupOf("build", [row])), role: "member" }] },
      });
    });
    await user.click(view.getByRole("button", { name: "Save model" }));
    expect(runAction).toHaveBeenCalledExactlyOnceWith(form.submit?.action, { fields: { runtime } });
  });

  it("Should show the images of a message of the member, and open that message", async () => {
    const { user, groups, parts, selectTab } = renderTeam(writableRun(WORKING_RUN));
    await user.click(groups.getByRole("button", { name: "s1-stream" }));
    const said = { kind: "message", author: "s1-stream", to: ["lead"] };
    const feed: PanelBlock = {
      type: "feed",
      id: "member-messages",
      role: "messages",
      items: [
        { ...said, number: 41, headline: "The stream starts" },
        {
          ...said,
          number: 42,
          headline: "The text is sharp now",
          media: [{ asset: "sharp", caption: "Text on a Retina screen" }],
        },
      ],
    };
    const ref = WORKING_RUN.members.find(member => member.name === "s1-stream")?.part ?? "";
    const row = { id: "s1-stream", title: "s1-stream", status: "working" };
    act(() => {
      parts.trigger.treeArrived({
        detail: {
          ref,
          blocks: [{ ...teamList(teamGroupOf("build", [row])), role: "member" }, feed],
        },
      });
    });

    const view = within(screen.getByRole("region", { name: "What s1-stream said" }));
    const [newest, first] = view.getAllByRole("listitem");
    expect(
      within(first as HTMLElement).queryByRole("button", { name: /^Open the image/ })
    ).not.toBeInTheDocument();
    await user.click(
      within(newest as HTMLElement).getByRole("button", {
        name: "Open the image Text on a Retina screen",
      })
    );
    expect(selectTab).toHaveBeenCalledExactlyOnceWith("messages", 42);
    expect(screen.queryByTestId("team-member")).not.toBeInTheDocument();
  });

  it("Should list the earlier sessions of a member, and open one", async () => {
    const { user, groups, parts } = renderTeam(WORKING_RUN);
    await user.click(groups.getByRole("button", { name: "s1-stream" }));
    const ref = WORKING_RUN.members.find(member => member.name === "s1-stream")?.part ?? "";
    const row = { id: "s1-stream", title: "s1-stream", status: "working" };
    const member: PanelBlock = { ...teamList(teamGroupOf("build", [row])), role: "member" };
    const arrive = (...blocks: PanelBlock[]) =>
      act(() => {
        parts.trigger.treeArrived({ detail: { ref, blocks: [member, ...blocks] } });
      });
    arrive();
    expect(screen.queryByRole("region", { name: "Earlier sessions" })).not.toBeInTheDocument();

    const rows = [
      { id: "old-2", title: "Second end", session_id: "old-2", tokens: 1_200 },
      { id: "old-1", title: "First end" },
    ];
    arrive({
      ...teamList({ title: "", count: 3, rows }),
      id: "member-sessions",
      role: "sessions",
      title: "Earlier sessions",
      text: "Restarts: 3",
    });
    const view = within(screen.getByRole("region", { name: "Earlier sessions" }));
    expect(view.getByText("Restarts: 3")).toBeVisible();
    expect(view.getAllByRole("listitem").map(item => item.textContent)).toEqual([
      "Second end1.2K tokensOpen session",
      "First endNot reported",
    ]);

    await user.click(view.getByRole("button", { name: "Open session Second end" }));
    expect(openSession).toHaveBeenCalledExactlyOnceWith("old-2");
  });

  it("Should show the words of a restart in the active language while the member stays open", async () => {
    const previous = getLocalePreference();
    const { user, groups, parts } = renderTeam(WORKING_RUN);
    await user.click(groups.getByRole("button", { name: "s1-stream" }));
    const ref = WORKING_RUN.members.find(member => member.name === "s1-stream")?.part ?? "";
    const row = {
      id: "s1-stream",
      title: "s1-stream",
      status: "restarting",
      secondary_state: "Restarting",
    };
    act(() => {
      parts.trigger.treeArrived({
        detail: {
          ref,
          blocks: [
            { ...teamList(teamGroupOf("build", [row])), role: "member" },
            {
              ...teamList({ title: "", count: 1, rows: [{ id: "old-1", title: "First end" }] }),
              id: "member-sessions",
              role: "sessions",
              title: "Earlier sessions",
              text: "Restarts: 1",
            },
          ],
        },
      });
    });
    expect(screen.getAllByText("Restarting").length).toBeGreaterThan(0);
    try {
      act(() => {
        setLocalePreference("pt-BR");
      });
      const view = within(screen.getByRole("region", { name: "Sessões anteriores" }));
      expect(view.getByText("Reinícios: 1")).toBeVisible();
      expect(screen.getAllByText("Reiniciando").length).toBeGreaterThan(0);
      expect(screen.queryByText("Restarting")).not.toBeInTheDocument();
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should name the tab of Back in the active language while the member stays open", async () => {
    const previous = getLocalePreference();
    const { user, groups } = renderTeam(WORKING_RUN);
    await user.click(groups.getByRole("button", { name: "s2-native" }));
    expect(screen.getByRole("button", { name: "Back to Team" })).toBeVisible();
    try {
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(screen.getByRole("button", { name: "Voltar para Equipe" })).toBeVisible();
      expect(screen.getByRole("heading", { name: "s2-native" })).toBeVisible();
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should write to the member in Conversation from its view", async () => {
    const { user, groups } = renderTeam(writableRun(WORKING_RUN));
    await user.click(groups.getByRole("button", { name: "s1-stream" }));
    await user.click(screen.getByRole("button", { name: "Message" }));

    expect(screen.queryByTestId("team-member")).not.toBeInTheDocument();
    const field = within(screen.getByTestId("team-composer")).getByRole("textbox");
    expect(field).toHaveValue("@s1-stream ");
    expect(field).toHaveFocus();
  });

  it("Should show the general text again when the operator leaves a member without own text", async () => {
    const { user } = renderPanel(writableRun(WORKING_RUN), "messages");
    const field = () => within(screen.getByTestId("team-composer")).getByRole("textbox");
    const writeToMember = async () => {
      await user.click(screen.getByRole("button", { name: "Team tab" }));
      const groups = within(screen.getByRole("list", { name: "Team by group" }));
      await user.click(groups.getByRole("button", { name: "s1-stream" }));
      await user.click(screen.getByRole("button", { name: "Message" }));
    };
    await user.type(field(), "Stop the migration");

    await writeToMember();
    expect(field()).toHaveValue("@s1-stream ");
    await user.click(screen.getByRole("button", { name: "Conversation tab" }));
    expect(field()).toHaveValue("Stop the migration");

    // Own text keeps the member.
    await writeToMember();
    await user.type(field(), "Look");
    await user.click(screen.getByRole("button", { name: "Conversation tab" }));
    expect(field()).toHaveValue("@s1-stream Look");
  });

  it("Should tell once that an action of the member failed", async () => {
    const run: TeamRun = {
      ...WORKING_RUN,
      members: WORKING_RUN.members.map(member => ({ ...member, actions: memberActions(member) })),
    };
    const { actions } = fixtureHost();
    actions.trigger.failed({
      actionId: removeMember("s1-stream").id,
      failure: { kind: "failed", message: "The action failed." },
    });
    const { user, groups } = renderTeam(run, { actions });
    await user.click(groups.getByRole("button", { name: "s1-stream" }));
    const view = within(screen.getByTestId("team-member"));
    expect(view.getAllByRole("alert")).toHaveLength(1);
    expect(view.getByRole("alert")).toHaveTextContent("The action failed.");
  });

  it("Should offer no live action for a member that left", async () => {
    const run: TeamRun = {
      ...CLOSED_RUN,
      members: CLOSED_RUN.members.map(member => ({ ...member, actions: memberActions(member) })),
    };
    const { user, groups } = renderTeam(run);
    const build = within(groups.getByRole("region", { name: "Build" }));

    await user.click(build.getByRole("button", { name: "s1-stream" }));
    expect(screen.getByRole("button", { name: "Message" })).toBeVisible();
    expect(screen.getByRole("button", { name: "More actions for s1-stream" })).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Back to Team" }));

    await user.click(build.getByRole("button", { expanded: false }));
    await user.click(build.getByRole("button", { name: "s3-contracts" }));
    const view = within(screen.getByTestId("team-member"));
    expect(view.getByText(/^This member left the swarm/)).toBeVisible();
    expect(view.queryByRole("button", { name: "Message" })).not.toBeInTheDocument();
    expect(view.queryByRole("button", { name: /^More actions/ })).not.toBeInTheDocument();
  });

  it.each([
    { way: "Back", key: "{Enter}" },
    { way: "Escape", key: "{Escape}" },
  ])("Should return to the tab and to the member that opened it with $way", async ({ key }) => {
    const { user, groups } = renderTeam(WORKING_RUN);
    const opener = groups.getByRole("button", { name: "s5-window" });
    await user.click(opener);

    expect(screen.getByRole("button", { name: "Back to Team" })).toHaveFocus();
    expect(opener).not.toBeVisible();

    await user.keyboard(key);
    expect(screen.queryByTestId("team-member")).not.toBeInTheDocument();
    expect(opener).toBeVisible();
    await waitFor(() => expect(opener).toHaveFocus());
  });
});

describe("traces of the member sessions [UT-056]", () => {
  function pageOf(
    turns: SessionTraceTurn[],
    fields: Partial<SessionTracePage> = {}
  ): SessionTracePage {
    return { session_id: "", turns, has_more: false, next_after: "after-1", ...fields };
  }

  it("Should load an earlier page again when the reader asks after a failure", async () => {
    const run = withActivity(WORKING_RUN);
    seedSession(run, "s1-stream");
    const older = vi.fn(async (): Promise<SessionTracePage> => {
      throw new TypeError("Network error");
    });
    vi.mocked(fetchSessionTrace).mockImplementation(async (_workspace, _session, query) =>
      query?.before
        ? older()
        : pageOf([tracedTurn("s1-stream:1", TEAM_NOW - 10 * MINUTE)], { next_before: "before-1" })
    );
    const { user } = renderPanel(run, "activity");
    await user.click(screen.getByRole("button", { name: "Trace" }));

    const retry = await screen.findByRole("button", { name: "Load the earlier calls" });
    expect(older).toHaveBeenCalledTimes(1);
    older.mockResolvedValueOnce(pageOf([tracedTurn("s1-stream:0", TEAM_NOW - 100 * MINUTE)]));
    await user.click(retry);

    await waitFor(() => expect(older).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(retry).not.toBeInTheDocument());
  });

  it.each([
    { when: "the lead has a later run", name: "lead", leftEarly: 0 },
    { when: "a member left before the end", name: "s1-stream", leftEarly: 30 * MINUTE },
  ])("Should show only the turns of the run when $when", async ({ name, leftEarly }) => {
    const { startedAt = 0, endedAt = 0 } = DELIVERED_RUN;
    const end = endedAt - leftEarly;
    const run: TeamRun = {
      ...DELIVERED_RUN,
      members: DELIVERED_RUN.members.map(member =>
        member.name === name && leftEarly > 0 ? { ...member, leftAt: end } : member
      ),
    };
    seedSession(run, name);
    const turns = [
      tracedTurn("before-the-run", startedAt - 5 * MINUTE),
      tracedTurn("in-the-run", end - 5 * MINUTE),
      tracedTurn("after-the-run", end + 5 * MINUTE),
    ];
    // The daemon keeps the calls that start in the range.
    vi.mocked(fetchSessionTrace).mockImplementation(async (_workspace, _session, query) => {
      const since = Date.parse(query?.since ?? isoOf(0));
      const until = Date.parse(query?.until ?? isoOf(TEAM_NOW * 2));
      return pageOf(
        turns.filter(({ calls: [call] }) => {
          const at = Date.parse(call?.started_at ?? "");
          return at >= since && at < until;
        })
      );
    });
    const { user } = renderPanel(run, "members");
    // A finished run shows Team over time.
    const timeline = within(screen.getByTestId("team-timeline"));
    await user.click(timeline.getByRole("button", { name }));

    const card = within(screen.getByRole("region", { name: `What ${name} does now` }));
    expect(await card.findByRole("listitem")).toHaveTextContent(/in-the-run/);
    const trace = within(screen.getByTestId("team-member-trace"));
    expect(trace.getAllByRole("treeitem", { name: /^Turn at / })).toHaveLength(1);
  });
});
