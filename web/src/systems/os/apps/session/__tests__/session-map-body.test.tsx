// Suite: the Map view of a session window
// Invariant: a character opens its own session, on its own computer, in the drawer of the window,
// and the focus goes back to that character. An agent without a session gets its main session
// first. The map leaves the drawer open while the composer holds text. An answer goes to the
// computer of the session, and a refusal comes back to the card. The button of a computer does what
// its link needs. A line shows a message between two computers, and a computer without the message
// list shows no error. A window keeps the room that it shows while the room has a session, and
// Previous and Next stay in it. The style of the map is one preference for all windows, and a reload
// keeps it.
// Owning layer: the OS session app's map window. The map itself is owned by the fleet suites, the
// drawer gestures by `session-board-window.test.tsx`, and the read by `query-options.test.ts`.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, render, renderHook, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { agentInstanceFixture } from "@/systems/agent/mocks/instance-fixtures";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import type { ComputerFixture } from "@/systems/computers/types";
import type { FleetAnswerResult, FleetMapProps } from "@/systems/fleet";
import type { SessionPayload } from "@/systems/session";
import type { AllComputersSessionCatalog, ComputerSessionCatalog } from "@/systems/session/catalog";
import { DEFAULT_SESSION_LIST_FILTERS } from "@/systems/session/lib/session-list-filter";
import { sessionStore } from "@/systems/session/stores/session-store";
import { primarySessionFixture } from "@/systems/session/testing";

const WINDOW_ID = "w-map";
const STUDIO = "cmp_studio";

interface TestWindow {
  id: string;
  app: string;
  instanceKey: string;
  route: { pathname: string; search: Record<string, unknown> };
}

const harness = vi.hoisted(() => ({
  desktop: { focusedId: "w-map", windows: {} as Record<string, unknown> },
  userRetarget: vi.fn(),
  ensureMain: vi.fn(),
  answer: vi.fn(),
  reconnect: vi.fn(),
  upgrade: vi.fn(),
  openSettings: vi.fn(),
  map: null as unknown,
}));

vi.mock("../../../hooks/use-desktop", () => ({
  useDesktop: (selector: (state: typeof harness.desktop) => unknown) => selector(harness.desktop),
}));
vi.mock("../../../hooks/use-os-shell", () => ({
  useOsShell: () => ({
    coordinator: { userRetarget: harness.userRetarget, userRetireSession: vi.fn() },
    manager: { getState: () => ({ ...harness.desktop, client: { focusOrder: [WINDOW_ID] } }) },
  }),
}));
vi.mock("../../../hooks/use-os-app-launcher", () => ({
  useOsAppLauncher: () => ({ openSettingsSection: harness.openSettings, openUsage: vi.fn() }),
}));
vi.mock("../../../hooks/use-attention-jump", () => ({ useAttentionJump: () => vi.fn() }));
vi.mock("../../../hooks/use-window-live-data-enabled", () => ({
  useWindowLiveDataEnabled: () => true,
}));
vi.mock("@/hooks/use-document-active", () => ({ useDocumentActive: () => true }));
vi.mock("../../../hooks/use-session-list-lifecycle-actions", () => ({
  useSessionListLifecycleActions: () => ({
    actions: { pendingAction: null, pendingSessionIds: [] },
    deleteDialog: { open: false, session: null },
    renameDialog: { open: false },
    laterDialog: { open: false },
    processDialog: { open: false },
  }),
}));
vi.mock("@/systems/workspace", async importOriginal => ({
  ...(await importOriginal<Record<string, unknown>>()),
  useDataScope: () => ({ kind: "project", workspaceId: "ws-1" }),
  useWindowDataWorkspace: () => ({ kind: "project", workspaceId: "ws-1" }),
}));
vi.mock("@/systems/agent/adapters/agent-instance-api", async importOriginal => ({
  ...(await importOriginal<Record<string, unknown>>()),
  ensureAgentInstanceMain: harness.ensureMain,
}));
vi.mock("@/systems/session/lib/session-ask-answer", async importOriginal => ({
  ...(await importOriginal<Record<string, unknown>>()),
  answerSessionAsk: harness.answer,
}));
vi.mock("@/systems/session/hooks/use-session-window-computer-controls", () => ({
  useSessionWindowComputerControls: () => ({
    handleReconnect: harness.reconnect,
    upgradeSheet: { open: false, openUpgradeSheet: harness.upgrade },
  }),
}));
// The page has no layout here, so the real map draws no characters.
vi.mock("@/systems/fleet", async importOriginal => ({
  ...(await importOriginal<Record<string, unknown>>()),
  usePlaceStyle: () => ({ style: {}, failed: false, retry: vi.fn() }),
  FleetMap: (props: FleetMapProps) => {
    harness.map = props;
    return (
      <div aria-label="Map" className="fv-stage" role="region" tabIndex={-1}>
        {props.snapshot.sessions.map(({ id, title, alwaysOn }) => (
          <button
            aria-current={id === props.selectedSessionId}
            className="fv-hit"
            data-seat={`seat:${alwaysOn?.agentId ?? id}`}
            key={id}
            onClick={() => props.onOpenSession(id)}
            type="button"
          >
            {title}
          </button>
        ))}
      </div>
    );
  },
}));

import { keepWindowMapRoom } from "../hooks/use-session-map-memory";
import { MAP_STYLE_STORAGE_KEY, mapStyleStore, useMapStyle } from "../hooks/use-map-style";
import { useSessionWindowRuntime } from "../hooks/use-session-window-runtime";
import { SessionMapBody } from "../session-map-body";

const mapProps = () => harness.map as FleetMapProps;

function session(id: string, overrides: Partial<SessionPayload> = {}): SessionPayload {
  return {
    ...primarySessionFixture,
    id,
    name: `Work on ${id}`,
    agent_name: "claude",
    workspace_id: "ws-1",
    lineage: null,
    pending_interactions: [],
    ...overrides,
  };
}

function place(
  computer: ComputerSessionCatalog["computer"],
  overrides: Partial<ComputerSessionCatalog> = {}
): ComputerSessionCatalog {
  return {
    computer,
    catalog: "ready",
    finishedBeyondLimit: 0,
    instances: [],
    workspaces: [],
    matchedWorkspaceIds: null,
    ...overrides,
  };
}

const studio = (overrides: Partial<ComputerFixture> = {}) =>
  makeComputerFixture({
    id: STUDIO,
    name: "studio",
    status: "connected",
    enabled: true,
    ...overrides,
  });

const retry = vi.fn();
const isOneOf = (...values: string[]) => ({ match: "is" as const, values });

function catalogOf(
  computers: ComputerSessionCatalog[],
  sessions: SessionPayload[],
  windowFilters: Partial<Pick<AllComputersSessionCatalog, "filters" | "search">> = {}
): AllComputersSessionCatalog {
  const part: Partial<AllComputersSessionCatalog> = {
    computers,
    sessions,
    retry,
    filters: DEFAULT_SESSION_LIST_FILTERS,
    search: "",
    ...windowFilters,
  };
  // The body reads only `hasFilters` of the label state. The head owns the label sources.
  return Object.assign(part, {
    labelState: { hasFilters: false },
    labelSources: null,
  }) as unknown as AllComputersSessionCatalog;
}

function setRoute(sessionId: string | null, open: boolean) {
  const shown: TestWindow = {
    id: WINDOW_ID,
    app: "session",
    instanceKey: sessionId ?? "",
    route: {
      pathname: sessionId ? `/agents/claude/sessions/${sessionId}` : "/sessions",
      search: open ? { drawer: "open" } : {},
    },
  };
  harness.desktop.windows = { [WINDOW_ID]: shown };
}

/** Puts the last target in the window, as the window manager does. */
function applyLastRetarget() {
  const [, target] = harness.userRetarget.mock.calls.at(-1)!;
  harness.desktop.windows = { [WINDOW_ID]: { id: WINDOW_ID, ...target } };
}

function MapHost({ catalog }: { catalog: AllComputersSessionCatalog }) {
  const { sessionId, computerId, drawerOpen } = useSessionWindowRuntime(WINDOW_ID);
  return (
    <SessionMapBody
      catalog={catalog}
      computerId={computerId}
      drawerOpen={drawerOpen && sessionId !== null}
      filters={null}
      onExpand={vi.fn()}
      onNewSession={vi.fn()}
      session={<textarea aria-label="Composer" />}
      sessionId={sessionId}
      styleId="offices"
      width={1600}
      windowId={WINDOW_ID}
    />
  );
}

function renderMap(catalog: AllComputersSessionCatalog) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const ui = (shown: AllComputersSessionCatalog) => (
    <QueryClientProvider client={client}>
      <MapHost catalog={shown} />
    </QueryClientProvider>
  );
  const view = render(ui(catalog));
  return (next = catalog) => view.rerender(ui(next));
}

const lastRoute = () => harness.userRetarget.mock.calls.at(-1)?.[1].route;

beforeEach(() => {
  setRoute(null, false);
  vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1600);
  vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(900);
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response(null, { status: 404 }))
  );
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  for (const mock of [
    harness.userRetarget,
    harness.ensureMain,
    harness.answer,
    harness.reconnect,
    harness.upgrade,
    harness.openSettings,
    retry,
  ]) {
    mock.mockReset();
  }
  sessionStore.trigger.composerDraftChanged({ sessionId: "one", text: "" });
  keepWindowMapRoom(WINDOW_ID, null);
});

describe("SessionMapBody", () => {
  it("Should open a character on its own computer beside the map and give the focus back", async () => {
    const user = userEvent.setup();
    // Both computers have a session with this id.
    const rerender = renderMap(
      catalogOf(
        [place(LOCAL_COMPUTER), place(studio())],
        [session("one"), session("one", { name: "Work on studio", computerId: STUDIO })]
      )
    );

    await user.click(screen.getByRole("button", { name: "Work on studio" }));
    expect(lastRoute()).toMatchObject({
      pathname: "/agents/claude/sessions/one",
      search: { computer: STUDIO, drawer: "open" },
    });
    applyLastRetarget();
    rerender();
    const drawer = await screen.findByRole("dialog");
    expect(within(drawer).getByLabelText("Composer")).toBeVisible();
    expect(screen.getByRole("button", { name: "Work on studio" })).toHaveAttribute(
      "aria-current",
      "true"
    );
    expect(screen.getByRole("button", { name: "Work on one" })).toHaveAttribute(
      "aria-current",
      "false"
    );

    await user.click(within(drawer).getByTestId("session-board-drawer-close"));
    expect(lastRoute().search).toEqual({ computer: STUDIO, workspace: "ws-1" });
    applyLastRetarget();
    rerender();
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Work on studio" })).toHaveFocus()
    );
  });

  it("Should start the main session of an agent that has none, then open it", async () => {
    const agent = agentInstanceFixture({
      id: "ainst-new",
      agent_name: "triage",
      label: "Triage",
      workspace_id: "ws-1",
      main_session_id: "",
    });
    harness.ensureMain.mockResolvedValue({ ...agent, main_session_id: "sess-main" });
    renderMap(catalogOf([place(LOCAL_COMPUTER), place(studio(), { instances: [agent] })], []));

    await userEvent.click(screen.getByRole("button", { name: "Triage" }));
    await waitFor(() =>
      expect(lastRoute()).toMatchObject({
        pathname: "/agents/triage/sessions/sess-main",
        search: { computer: STUDIO, drawer: "open" },
      })
    );
    expect(harness.ensureMain).toHaveBeenCalledExactlyOnceWith(agent, STUDIO);
  });

  it("Should keep the panel closed when an agent starts after the owner closed it", async () => {
    const user = userEvent.setup();
    const agent = agentInstanceFixture({
      id: "ainst-new",
      agent_name: "triage",
      label: "Triage",
      workspace_id: "ws-1",
      main_session_id: "",
    });
    let started: (value: typeof agent) => void = () => {};
    harness.ensureMain.mockReturnValue(
      new Promise<typeof agent>(resolve => {
        started = resolve;
      })
    );
    const rerender = renderMap(
      catalogOf([place(LOCAL_COMPUTER, { instances: [agent] })], [session("one")])
    );
    await user.click(screen.getByRole("button", { name: "Work on one" }));
    applyLastRetarget();
    rerender();
    await user.click(screen.getByRole("button", { name: "Triage" }));
    const drawer = await screen.findByRole("dialog");
    await user.click(within(drawer).getByTestId("session-board-drawer-close"));
    const calls = harness.userRetarget.mock.calls.length;

    await act(async () => started({ ...agent, main_session_id: "sess-main" }));
    expect(harness.userRetarget).toHaveBeenCalledTimes(calls);
    expect(lastRoute().search).not.toHaveProperty("drawer");
  });

  it.each([
    { name: "no filter", is: true, windowFilters: {} },
    { name: "a search for its name", is: true, windowFilters: { search: "tri" } },
    { name: "another search", is: false, windowFilters: { search: "release" } },
    { name: "its agent", is: true, filter: { agent: isOneOf("triage") } },
    { name: "another agent", is: false, filter: { agent: isOneOf("claude") } },
    { name: "its project", is: true, filter: { project: isOneOf("ws-1") } },
    { name: "another project", is: false, filter: { project: isOneOf("ws-2") } },
    { name: "always-on agents only", is: true, filter: { type: isOneOf("always_on") } },
    { name: "subagents only", is: false, filter: { type: isOneOf("subagent") } },
    { name: "a model", is: false, filter: { model: isOneOf("openai/*") } },
  ])(
    "Should show an agent without a session only when it matches: $name",
    ({ is, filter, windowFilters }) => {
      const agent = agentInstanceFixture({
        id: "ainst-new",
        agent_name: "triage",
        label: "Triage",
        workspace_id: "ws-1",
        main_session_id: "",
      });
      renderMap(
        catalogOf([place(LOCAL_COMPUTER, { instances: [agent] })], [session("one")], {
          filters: { ...DEFAULT_SESSION_LIST_FILTERS, ...filter },
          ...windowFilters,
        })
      );
      expect(screen.queryAllByRole("button", { name: "Triage" })).toHaveLength(is ? 1 : 0);
      // The daemon already applied the filters to the sessions.
      expect(screen.getByRole("button", { name: "Work on one" })).toBeVisible();
    }
  );

  it("Should keep the drawer open while the composer holds text that nobody sent", () => {
    setRoute("one", true);
    renderMap(catalogOf([place(LOCAL_COMPUTER)], [session("one")]));

    act(() => sessionStore.trigger.composerDraftChanged({ sessionId: "one", text: "half done" }));
    act(() => mapProps().onOpenSession(null));
    expect(harness.userRetarget).not.toHaveBeenCalled();

    act(() => sessionStore.trigger.composerDraftChanged({ sessionId: "one", text: "" }));
    act(() => mapProps().onOpenSession(null));
    expect(lastRoute().search).toEqual({});
  });

  it("Should step through the sessions of all computers and pass an agent without one", async () => {
    const user = userEvent.setup();
    setRoute("one", true);
    const agent = agentInstanceFixture({ id: "ainst-new", main_session_id: "" });
    const rerender = renderMap(
      catalogOf(
        [place(LOCAL_COMPUTER, { instances: [agent] }), place(studio())],
        [session("one"), session("two", { computerId: STUDIO })]
      )
    );
    const next = () => screen.getByRole("button", { name: "Next session" });

    await user.click(next());
    expect(lastRoute()).toMatchObject({
      pathname: "/agents/claude/sessions/two",
      search: { computer: STUDIO },
    });
    applyLastRetarget();
    rerender();
    await user.click(next());
    expect(lastRoute()).toEqual({
      pathname: "/agents/claude/sessions/one",
      search: { drawer: "open" },
    });
  });

  it("Should stay in the room of a team until its last session goes away", async () => {
    const room = { kind: "team", sessionId: "one" } as const;
    const other = session("other");
    const catalog = catalogOf(
      [place(LOCAL_COMPUTER)],
      [session("one"), session("two", { tree_parent_session_id: "one" }), other]
    );
    setRoute("two", true);
    renderMap(catalog);
    expect(mapProps().room).toBeNull();
    act(() => mapProps().onOpenRoom(room));
    expect(mapProps().room).toEqual(room);

    // The third session is not in the room, so the step goes from the last one to the first.
    await userEvent.click(screen.getByRole("button", { name: "Next session" }));
    expect(lastRoute().pathname).toBe("/agents/claude/sessions/one");

    // List and Kanban take the map off the window.
    cleanup();
    const rerender = renderMap(catalog);
    expect(mapProps().room).toEqual(room);

    // A new filter reads every computer again, and the team can be on a slow one.
    const reads = (state: ComputerSessionCatalog["catalog"]) => [
      place(LOCAL_COMPUTER),
      place(studio(), { catalog: state }),
    ];
    rerender(catalogOf(reads("loading"), [other]));
    expect(mapProps().room).toBeNull();
    rerender(catalogOf(reads("ready"), [...catalog.sessions]));
    expect(mapProps().room).toEqual(room);

    rerender(catalogOf(reads("ready"), [other]));
    expect(mapProps().room).toBeNull();
    rerender(catalog);
    expect(mapProps().room).toBeNull();
  });

  it("Should answer on the computer of the session and give the card the reason of a refusal", async () => {
    harness.answer.mockResolvedValue({
      outcome: "failed",
      reason: "not_sent",
      message: "The queue is full.",
    });
    renderMap(
      catalogOf(
        [place(LOCAL_COMPUTER), place(studio())],
        [
          session("one", {
            computerId: STUDIO,
            badge: "waiting-for-input",
            pending_interactions: [
              {
                interaction_id: "int-1",
                provider_request_id: "request-1",
                session_id: "one",
                kind: "permission",
                status: "pending",
                title: "Run the migration?",
                decisions: ["allow-once", "reject-once"],
                action_complete: true,
                created_at: "2026-12-28T16:00:00Z",
              },
            ],
          }),
        ]
      )
    );
    const { snapshot, onAnswer } = mapProps();
    let result: FleetAnswerResult | undefined;
    await act(async () => {
      result = await onAnswer(snapshot.sessions[0]!, "allow-once");
    });
    expect(harness.answer).toHaveBeenCalledExactlyOnceWith(expect.any(QueryClient), {
      computerId: STUDIO,
      sessionId: "one",
      interactionId: "int-1",
      choiceId: "allow-once",
    });
    expect(result).toEqual({ outcome: "failed", message: "The queue is full." });
  });

  it("Should draw a message from this computer on another one, and none for an older version", async () => {
    const messages = [
      {
        id: "msg-1",
        kind: "message",
        created_at: new Date().toISOString(),
        // The other computer names this one by its account ID.
        from: { computer_id: "cmp_mbp", session_id: "one", title: "Work on one" },
        to: { session_id: "two", workspace_id: "ws-1" },
      },
    ];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = new URL(
          input instanceof Request ? input.url : String(input),
          "http://localhost"
        );
        return url.pathname === `/c/${STUDIO}/api/sessions/messages`
          ? Response.json({ messages })
          : new Response(null, { status: 404 });
      })
    );
    renderMap(
      catalogOf(
        [place({ ...LOCAL_COMPUTER, accountId: "cmp_mbp" }), place(studio())],
        [session("one"), session("two", { computerId: STUDIO })]
      )
    );
    await waitFor(() =>
      expect(mapProps().snapshot.messages).toMatchObject([
        { from: "one", to: `${STUDIO}/two`, kind: "message" },
      ])
    );
    expect(mapProps().snapshot.computers.map(({ catalogFailed }) => catalogFailed)).toEqual([
      undefined,
      undefined,
    ]);
  });

  it.each([
    { link: "a failed catalog", computer: studio(), catalog: "failed", acts: retry },
    {
      link: "no link",
      computer: studio({ status: "offline" }),
      catalog: "ready",
      acts: harness.reconnect,
    },
    {
      link: "a plan that ended",
      computer: studio({ status: "needs_pro" }),
      catalog: "ready",
      acts: harness.upgrade,
    },
    {
      link: "an old version",
      computer: studio({ status: "incompatible" }),
      catalog: "ready",
      acts: harness.openSettings,
    },
  ] as const)("Should do what a computer with $link needs", ({ computer, catalog, acts }) => {
    renderMap(catalogOf([place(LOCAL_COMPUTER), place(computer, { catalog })], []));
    act(() => mapProps().onRetryComputer(STUDIO));
    for (const mock of [retry, harness.reconnect, harness.upgrade, harness.openSettings]) {
      expect(mock).toHaveBeenCalledTimes(mock === acts ? 1 : 0);
    }
  });

  it("Should give the map one snapshot until something on it changes", () => {
    const rerender = renderMap(catalogOf([place(LOCAL_COMPUTER)], [session("one")]));
    const { snapshot } = mapProps();
    rerender();
    expect(mapProps().snapshot).toBe(snapshot);
  });
});

describe("useMapStyle", () => {
  afterEach(() => mapStyleStore.trigger.styleChosen({ styleId: "offices" }));

  it("Should give one saved style to all windows, and follow another tab", async () => {
    const one = renderHook(() => useMapStyle());
    const other = renderHook(() => useMapStyle());
    expect(one.result.current[0]).toBe("offices");

    act(() => one.result.current[1]("city"));
    expect(other.result.current[0]).toBe("city");
    const saved = localStorage.getItem(MAP_STYLE_STORAGE_KEY) ?? "";
    expect(saved).toContain("city");

    const savedElsewhere = (styleId: string) => {
      localStorage.setItem(MAP_STYLE_STORAGE_KEY, saved.replace("city", styleId));
      act(() => {
        window.dispatchEvent(new StorageEvent("storage", { key: MAP_STYLE_STORAGE_KEY }));
      });
    };
    savedElsewhere("islands");
    await waitFor(() => expect(other.result.current[0]).toBe("islands"));

    // A style that this version does not have changes nothing.
    savedElsewhere("a-later-style");
    expect(other.result.current[0]).toBe("islands");
  });
});
