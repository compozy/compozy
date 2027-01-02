import {
  type AgentMessageIndex,
  type AgentMessageItem,
  type AgentMessageMark,
  type AgentMessageSection,
  toTimelineParts,
  transcriptRowKey,
} from "@compozy/client-core/transcript";
import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import {
  AssistantRuntimeProvider,
  MessageByIndexProvider,
  useExternalStoreRuntime,
  fromThreadMessageLike,
  type ThreadMessage,
  type ThreadMessageLike,
} from "@assistant-ui/react";
import { fireEvent, render, renderHook, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { act, createElement, Profiler, use, useEffect, useState, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { UIProvider } from "@compozy/ui";
import {
  formatMessageTimestamp,
  SESSION_FOCUS_TARGET,
  SubagentDrawerContext,
  sessionWindowDrawerLogic,
  TRANSCRIPT_KEEP_PAGES,
} from "@/systems/session";

const agentMessageMocks = vi.hoisted(() => ({
  index: null as AgentMessageIndex | null,
  indexReads: 0,
  lastSourcesById: undefined as ReadonlyMap<string, unknown> | undefined,
}));

vi.mock("@/components/assistant-ui/hooks/use-agent-message-index", () => ({
  useAgentMessageIndex: () => {
    agentMessageMocks.indexReads += 1;
    if (!agentMessageMocks.index) throw new Error("mock agent message index not set");
    return agentMessageMocks.index;
  },
}));
vi.mock("@/systems/session/components/agent-messages/agent-message-list", () => ({
  AgentMessageList: (props: {
    index: AgentMessageIndex;
    messages?: readonly ThreadMessage[];
    sourcesById?: ReadonlyMap<string, unknown>;
    replyIndex?: unknown;
    steerProvenance?: unknown;
    agentName: string;
    target: MessagesDrawerTarget;
    older: { available: boolean; loading: boolean; error: Error | null; onLoad: () => void };
    onTarget: (target: MessagesDrawerTargetRequest) => void;
    onView: (itemKey: string) => void;
  }) => {
    agentMessageMocks.lastSourcesById = props.sourcesById;
    return (
      <div data-testid="mock-agent-message-list" data-target-key={props.target.itemKey}>
        <span data-testid="mock-target-ring">{String(props.target.ring)}</span>
        {props.older.available ? (
          <button type="button" onClick={props.older.onLoad}>
            Load older
          </button>
        ) : null}
        {props.index.sections.flatMap(section =>
          section.items.map(item => (
            <button key={item.key} type="button" onClick={() => props.onView(item.key)}>
              View {item.key}
            </button>
          ))
        )}
      </div>
    );
  },
}));

vi.mock("sonner", () => ({ toast: { error: vi.fn(), success: vi.fn() } }));
vi.mock("@/systems/session/adapters/subagent-api", () => ({
  cancelSubagent: vi.fn(),
  fetchSessionSubagents: vi.fn(),
}));
vi.mock("@/systems/session/adapters/session-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/session-api")>()),
  fetchSession: vi.fn(),
}));

import { listSessionDescendants } from "@/systems/session/adapters/session-archive-api";
import { stopSession } from "@/systems/session/adapters/session-lifecycle-api";
import { fetchSessionSides } from "@/systems/session/adapters/session-side-api";
vi.mock("@/systems/session/adapters/session-archive-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/session-archive-api")>()),
  listSessionDescendants: vi.fn(),
}));
vi.mock("@/systems/session/adapters/session-side-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/session-side-api")>()),
  fetchSessionSides: vi.fn(),
}));
vi.mock("@/systems/session/adapters/session-lifecycle-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/session-lifecycle-api")>()),
  stopSession: vi.fn(),
}));
import { computerRegistryKeys } from "@/systems/computers/lib/query-keys";
import { DEFAULT_COMPUTERS_LIST } from "@/systems/computers/mocks/handlers";
import { fetchSession } from "@/systems/session/adapters/session-api";
import {
  cancelSubagent,
  fetchSessionSubagents,
  type SubagentPayload,
} from "@/systems/session/adapters/subagent-api";
import type { SubagentView } from "@/systems/session/components/subagents/types";
import {
  SubagentNavigationContext,
  type SubagentNavigation,
} from "@/systems/session/contexts/session-subagents-context-value";
import { SessionComposerSubagents } from "@/systems/session/components/session-composer-subagents";
import { SessionSubagentsProvider } from "@/systems/session/contexts/session-subagents-provider";
import { useSubagentOrigin } from "@/systems/session/hooks/use-subagent-origin";
import { useSessionSubagents } from "@/systems/session/hooks/use-session-subagents";
import { normalizeTranscriptMessages } from "@/systems/session/lib/message-schemas";
import { sessionSubagentRosterOptions } from "@/systems/session/lib/subagent-query-options";
import { sessionKeys } from "@/systems/session/lib/query-keys";
import { toThreadMessageLikes } from "@/systems/session/lib/session-thread-repository";
import { SessionActiveTurnContext } from "@/systems/session/lib/session-turn-outcomes-context-value";
import type { SubagentRoster } from "@/systems/session/lib/subagent-roster";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import type { SessionMessage, SessionPayload } from "@/systems/session/types";

import { SessionMessagesDrawer } from "@/systems/os/apps/session/session-messages-drawer";
import { SessionSubagentDrawer } from "@/systems/os/apps/session/session-subagent-drawer";
import { AgentMessagesDrawerContext } from "@/systems/session/contexts/agent-messages-context-value";
import {
  sessionWindowDrawerKind,
  type MessagesDrawerTarget,
  type MessagesDrawerTargetRequest,
  type SessionWindowDrawerStore,
} from "@/systems/session/contexts/session-window-drawer-store";
import { useTranscriptPageWindow } from "@/systems/session/hooks/use-transcript-page-window";
import type { SessionTranscriptData } from "@/systems/session/lib/session-transcript-query";
import { SessionNativeSubagentActivity } from "../session-native-subagent-activity";
import { SessionTranscriptThreadProvider } from "@/systems/session/lib/session-transcript-thread-context";
import { subagentViewFromPayload } from "@/systems/session/lib/subagent-payload";
import { SessionSubagentBanner } from "../session-subagent-banner";
import { useAssistantMessageTimeline } from "../hooks/use-assistant-message-timeline";
import { SessionSubagentRowView } from "../session-subagent-row";
import { deriveSessionRows, type SessionTimelinePart } from "../session-timeline.logic";

// Suite: subagent wiring between the parent roster, the transcript card, the composer banner and
// subagents control, the session window's navigation and the child's "Subagent of" origin.
// Invariant: cards, banner and composer control read state from the roster by id and act through
// the host's navigation and the cancel route; the origin names the parent only for delegated
// subagents.
// Owning layer: session view wiring (roster context → connected views). Boundary OUT: the
// cancel and session-detail adapters. Canonical suite: this file (no existing suite owns it).
const WORKSPACE_ID = "ws-01";
const SESSION_ID = "sess-parent";
const T0 = "2026-10-08T21:00:00.000Z";

function view(id: string, overrides: Partial<SubagentView> = {}): SubagentView {
  return {
    id,
    parent_session_id: SESSION_ID,
    child_session_id: `sess-${id}`,
    origin: "delegated",
    title: `Task ${id}`,
    status: "running",
    progress: "",
    result_preview: "",
    error: null,
    runtime: { agent: "codex", provider: "codex", model: "", reasoning_effort: "", speed: "" },
    started_at: T0,
    settled_at: null,
    created_at: T0,
    updated_at: T0,
    delivery: "none",
    ...overrides,
  };
}

function subagentPayload(id: string): SubagentPayload {
  return {
    subagent_id: id,
    workspace_id: WORKSPACE_ID,
    parent_session_id: SESSION_ID,
    parent_turn_id: "turn-1",
    child_session_id: `sess-${id}`,
    origin: "delegated",
    provider_tool_call_id: null,
    title: `Task ${id}`,
    role: "general",
    status: "running",
    work_state: "working",
    runtime: { agent: "codex", provider: "codex", model: "", reasoning_effort: "", speed: "" },
    depth: 1,
    progress: "",
    result: null,
    result_preview: "",
    result_truncated: false,
    error: null,
    wait_timed_out: false,
    archived_at: null,
    delivery: "none",
    isolation: "shared",
    created_at: T0,
    started_at: T0,
    settled_at: null,
    updated_at: T0,
  };
}

function cardPart(id: string, origin = "delegated"): SessionTimelinePart {
  return {
    kind: "data",
    id,
    name: "data-compozy-subagent",
    data: { subagent_id: id, tool_call_id: `call-${id}`, origin },
    turnId: "turn-1",
  };
}

function harness(
  rows: SubagentView[],
  navigation: SubagentNavigation | null = null,
  queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
) {
  queryClient.setQueryData(sessionKeys.detail(WORKSPACE_ID, SESSION_ID), {
    profile_name: "design",
  });
  queryClient.setQueryData<SubagentRoster>(sessionKeys.subagentRoster(WORKSPACE_ID, SESSION_ID), {
    rows,
    staleIds: new Set(),
  });
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>
      <UIProvider>
        <SubagentNavigationContext value={navigation}>
          <SessionSubagentsProvider workspaceId={WORKSPACE_ID} sessionId={SESSION_ID}>
            {children}
          </SessionSubagentsProvider>
        </SubagentNavigationContext>
      </UIProvider>
    </QueryClientProvider>
  );
}

function renderRow(parts: SessionTimelinePart[], wrapper: ReturnType<typeof harness>) {
  const [row] = deriveSessionRows(parts);
  if (row?.kind !== "subagents") throw new Error("expected a subagent row");
  return render(
    <SessionSubagentRowView row={row} renderNested={() => null} onGroupOpenChange={vi.fn()} />,
    { wrapper }
  );
}

beforeEach(() => {
  vi.mocked(cancelSubagent).mockReset();
  vi.mocked(fetchSessionSubagents).mockReset();
  vi.mocked(fetchSession).mockReset();
});

describe("parent timeline activity across subagent updates (#835)", () => {
  it("Should keep a daemon-owned turn open between tools before and after delegation", () => {
    // Invariant: the active parent turn never folds or publishes final file counts
    // between tool calls. Owner: timeline hook wiring; canonical suite: this file.
    const Host = harness([view("sub-finished", { status: "completed", settled_at: T0 })]);
    let activeTurnId: string | undefined = "turn-1";
    let calls = 1;
    function Wrapper({ children }: { children: ReactNode }) {
      const runtime = useExternalStoreRuntime({
        messages: [
          {
            id: calls >= 3 ? "turn-1-4" : "turn-1",
            role: "assistant",
            content: [
              ...Array.from({ length: calls }, (_, index) => ({
                type: "tool-call",
                toolCallId: `edit-${index}`,
                toolName: "Edit",
                argsText: "{}",
                args: { file_path: `/src/${index}.ts`, old_string: "a", new_string: "b" },
                result: { ok: true },
                turnId: "turn-1",
              })),
              ...(calls >= 2
                ? [
                    {
                      type: "data",
                      name: "compozy-subagent",
                      data: {
                        subagent_id: "sub-finished",
                        tool_call_id: "delegate-finished",
                        turn_id: "turn-1",
                      },
                    },
                  ]
                : []),
              { type: "text", text: "Continuing the parent work", turnId: "turn-1" },
            ],
          } as ThreadMessageLike,
        ],
        convertMessage: value =>
          fromThreadMessageLike(value, "turn-1", { type: "complete", reason: "stop" }),
        onNew: async () => {},
      });
      return (
        <Host>
          <AssistantRuntimeProvider runtime={runtime}>
            <SessionActiveTurnContext value={activeTurnId}>
              <MessageByIndexProvider index={0}>{children}</MessageByIndexProvider>
            </SessionActiveTurnContext>
          </AssistantRuntimeProvider>
        </Host>
      );
    }
    const { result, rerender } = renderHook(useAssistantMessageTimeline, { wrapper: Wrapper });
    for (calls = 1; calls <= 4; calls++) {
      rerender();
      expect(result.current.rows.some(row => row.kind === "working")).toBe(true);
      expect(
        result.current.rows.some(row => row.kind === "turn-fold" || row.kind === "changed-files")
      ).toBe(false);
    }
    activeTurnId = undefined;
    rerender();
    expect(result.current.rows.some(row => row.kind === "working")).toBe(false);
    expect(result.current.rows.some(row => row.kind === "turn-fold")).toBe(true);
  });

  // Invariant: child/progress updates cannot move the parent's active identity;
  // roster settlement reveals its edited files once. Owner: timeline hook wiring.
  it.each(["progress", "child"])(
    "Should retain the parent turn across alternating %s turn IDs",
    async tail => {
      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const Host = harness([view("sub-live")], null, client);
      const edit = {
        type: "tool-call",
        toolCallId: "edit-1",
        toolName: "Edit",
        argsText: "{}",
        args: { file_path: "/src/a.ts", old_string: "a", new_string: "a\nb" },
        result: { ok: true },
        turnId: "turn-1",
      };
      let message: ThreadMessageLike;
      const update = (trailingTurnId: string, running = true): ThreadMessageLike => ({
        id: "turn-1",
        role: "assistant",
        status: running ? { type: "running" } : { type: "complete", reason: "stop" },
        content: [
          edit,
          {
            type: "data",
            name: "compozy-subagent",
            data: {
              subagent_id: "sub-live",
              tool_call_id: "delegate-1",
              turn_id: "turn-1",
              origin: "provider_native",
            },
          },
          tail === "progress"
            ? {
                type: "data",
                name: "compozy-event",
                state: "streaming",
                data: { type: "runtime_progress", turn_id: trailingTurnId },
              }
            : {
                type: "text",
                text: "Reviewing the change",
                state: "streaming",
                turnId: trailingTurnId,
                parentToolCallId: "delegate-1",
              },
        ] as ThreadMessageLike["content"],
      });
      message = update("turn-1");
      function Wrapper({ children }: { children: ReactNode }) {
        const runtime = useExternalStoreRuntime({
          messages: [message],
          convertMessage: value =>
            fromThreadMessageLike(value, "turn-1", { type: "complete", reason: "stop" }),
          onNew: async () => {},
        });
        return (
          <Host>
            <AssistantRuntimeProvider runtime={runtime}>
              <MessageByIndexProvider index={0}>{children}</MessageByIndexProvider>
            </AssistantRuntimeProvider>
          </Host>
        );
      }
      const { result, rerender } = renderHook(useAssistantMessageTimeline, { wrapper: Wrapper });
      for (const turnId of ["child-turn", "turn-1", "another-turn", "turn-1"]) {
        message = update(turnId);
        rerender();
        expect(result.current.rows.find(row => row.kind === "working")?.turnId).toBe("turn-1");
        expect(result.current.rows.some(row => row.kind === "changed-files")).toBe(false);
      }
      message = update("child-turn", false);
      rerender();
      expect(result.current.rows.some(row => row.kind === "working")).toBe(false);
      expect(result.current.rows.some(row => row.kind === "changed-files")).toBe(false);
      act(() => {
        client.setQueryData<SubagentRoster>(sessionKeys.subagentRoster(WORKSPACE_ID, SESSION_ID), {
          rows: [view("sub-live", { status: "completed", settled_at: T0 })],
          staleIds: new Set(),
        });
      });
      await waitFor(() =>
        expect(result.current.rows.filter(row => row.kind === "changed-files")).toHaveLength(1)
      );
    }
  );
});

describe("subagent card drill-in (UT-W16)", () => {
  // Invariant: a stale cached absence cannot close a newly selected drawer before confirmation.
  // Owner: roster-to-drawer wiring; canonical suite: UT-W16.
  it("Should keep inspection open while an older empty roster refetches", async () => {
    const queued = view("sub-1", { status: "queued", child_session_id: null });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData<SubagentRoster>(sessionKeys.subagentRoster(WORKSPACE_ID, SESSION_ID), {
      rows: [],
      staleIds: new Set(),
      snapshotPending: true,
    });
    client.setQueryData(
      sessionKeys.subagents(WORKSPACE_ID, SESSION_ID),
      { pages: [{ subagents: [], next_cursor: null }], pageParams: [""] },
      { updatedAt: Date.now() - 10_000 }
    );
    let confirm!: (page: Awaited<ReturnType<typeof fetchSessionSubagents>>) => void;
    vi.mocked(fetchSessionSubagents).mockReturnValueOnce(
      new Promise(resolve => {
        confirm = resolve;
      })
    );
    function OpenDrawer() {
      useQuery(sessionSubagentRosterOptions(WORKSPACE_ID, SESSION_ID));
      const drawer = use(SubagentDrawerContext);
      return (
        <button
          type="button"
          onClick={() => drawer?.open(queued, { newWindow: false }, WORKSPACE_ID)}
        >
          Inspect delegation
        </button>
      );
    }
    render(
      <QueryClientProvider client={client}>
        <UIProvider>
          <SessionSubagentDrawer openSession={vi.fn()}>
            <OpenDrawer />
          </SessionSubagentDrawer>
        </UIProvider>
      </QueryClientProvider>
    );
    fireEvent.click(screen.getByRole("button", { name: "Inspect delegation" }));
    expect(await screen.findByText("Waiting for the subagent session to start.")).toBeVisible();
    await act(async () => {
      confirm({ subagents: [], next_cursor: null });
    });
    await waitFor(() =>
      expect(
        screen.queryByText("Waiting for the subagent session to start.")
      ).not.toBeInTheDocument()
    );
  });

  // Invariant: a previous selection's list response cannot confirm absence for the next selection.
  // Owner: roster-to-drawer wiring; canonical suite: UT-W16.
  it("Should confirm a new selection after an earlier selection already fetched", async () => {
    const first = view("sub-a", { status: "queued", child_session_id: null });
    const next = view("sub-b", { status: "queued", child_session_id: null });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    vi.mocked(fetchSessionSubagents).mockResolvedValueOnce({
      subagents: [{ ...subagentPayload(first.id), status: "queued", child_session_id: null }],
      next_cursor: null,
    });
    let confirm!: (page: Awaited<ReturnType<typeof fetchSessionSubagents>>) => void;
    const { result } = renderHook(() => use(SubagentDrawerContext), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={client}>
          <UIProvider>
            <SessionSubagentDrawer openSession={vi.fn()}>{children}</SessionSubagentDrawer>
          </UIProvider>
        </QueryClientProvider>
      ),
    });
    act(() => result.current?.open(first, { newWindow: false }, WORKSPACE_ID));
    await waitFor(() => expect(screen.getByText(first.title)).toBeVisible());
    await waitFor(() => expect(client.isFetching()).toBe(0));
    vi.mocked(fetchSessionSubagents).mockReturnValueOnce(
      new Promise(resolve => {
        confirm = resolve;
      })
    );
    // The modal makes its background inert; another host can still select a new row.
    act(() => result.current?.open(next, { newWindow: false }, WORKSPACE_ID));
    expect(await screen.findByText(next.title)).toBeVisible();
    await act(async () => {
      confirm({ subagents: [], next_cursor: null });
    });
    await waitFor(() => expect(screen.queryByText(next.title)).not.toBeInTheDocument());
  });

  // Invariant: a complete authoritative roster removal closes inspection; partial loading does not.
  // Owner: roster-to-drawer wiring; canonical suite: UT-W16.
  it("Should close a selected drawer when the complete roster removes its row", async () => {
    const queued = view("sub-1", { status: "queued", child_session_id: null });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const Host = harness([queued], null, client);
    function OpenDrawer() {
      useQuery(sessionSubagentRosterOptions(WORKSPACE_ID, SESSION_ID));
      const drawer = use(SubagentDrawerContext);
      return (
        <button
          type="button"
          onClick={() => drawer?.open(queued, { newWindow: false }, WORKSPACE_ID)}
        >
          Inspect delegation
        </button>
      );
    }
    render(
      <SessionSubagentDrawer openSession={vi.fn()}>
        <OpenDrawer />
      </SessionSubagentDrawer>,
      { wrapper: Host }
    );
    fireEvent.click(screen.getByRole("button", { name: "Inspect delegation" }));
    expect(await screen.findByText("Waiting for the subagent session to start.")).toBeVisible();
    vi.mocked(fetchSessionSubagents).mockReturnValueOnce(new Promise(() => undefined));
    void act(() =>
      client.setQueryData<SubagentRoster>(sessionKeys.subagentRoster(WORKSPACE_ID, SESSION_ID), {
        rows: [queued],
        staleIds: new Set([queued.id]),
      })
    );
    expect(screen.getByText("Waiting for the subagent session to start.")).toBeVisible();
    void act(() =>
      client.setQueryData<SubagentRoster>(sessionKeys.subagentRoster(WORKSPACE_ID, SESSION_ID), {
        rows: [],
        staleIds: new Set(),
      })
    );
    await waitFor(() =>
      expect(
        screen.queryByText("Waiting for the subagent session to start.")
      ).not.toBeInTheDocument()
    );
  });

  // Invariant: inspection selects a queued delegation before a child session exists.
  // Owner/canonical suite: provider → card → window drawer store wiring, UT-W16.
  it("Should select a queued subagent in the drawer before its child session exists", () => {
    const queued = view("sub-1", { status: "queued", child_session_id: null });
    const store = sessionWindowDrawerLogic.createStore();
    const openSession = vi.fn();
    const Host = harness([queued], { openSession });
    function Wrapper({ children }: { children: ReactNode }) {
      return (
        <SubagentDrawerContext
          value={{
            store,
            content: () => null,
            open: (subagent, _options, workspaceId) =>
              store.trigger.opened({ subagent, workspaceId, trigger: null }),
          }}
        >
          <Host>{children}</Host>
        </SubagentDrawerContext>
      );
    }
    renderRow([cardPart("sub-1")], Wrapper);
    const card = screen.getByRole("button", { name: "Open Task sub-1" });
    fireEvent.click(card);
    expect(store.getSnapshot().context.selected).toEqual({
      subagent: queued,
      workspaceId: WORKSPACE_ID,
    });
    expect(card).toHaveAttribute("aria-current", "true");
    expect(openSession).not.toHaveBeenCalled();
  });

  it("Should become navigable from a live roster update, then open here or in a new window", async () => {
    // Invariant: a delegated card cannot navigate without a child; the live roster
    // supplies that child without a reload or remount. Owner: view wiring, UT-W16.
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const openSession = vi.fn();
    renderRow(
      [cardPart("sub-1")],
      harness(
        [view("sub-1", { status: "queued", child_session_id: null })],
        { openSession },
        queryClient
      )
    );
    fireEvent.click(screen.getByRole("button", { name: "Open Task sub-1" }));
    expect(openSession).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Open Task sub-1" })).toBeEnabled();

    act(() => {
      queryClient.setQueryData<SubagentRoster>(
        sessionKeys.subagentRoster(WORKSPACE_ID, SESSION_ID),
        { rows: [view("sub-1")], staleIds: new Set() }
      );
    });
    const card = await screen.findByRole("button", { name: "Open Task sub-1" });
    fireEvent.click(card);
    fireEvent.click(card, { metaKey: true });
    expect(openSession.mock.calls).toEqual([
      [
        { sessionId: "sess-sub-1", agentName: "codex", workspaceId: WORKSPACE_ID },
        { newWindow: false },
      ],
      [
        { sessionId: "sess-sub-1", agentName: "codex", workspaceId: WORKSPACE_ID },
        { newWindow: true },
      ],
    ]);
  });

  it("Should reveal native work in its parent and keep a roster-less card unconfirmed", () => {
    const native = view("sub-native", { origin: "provider_native", child_session_id: null });
    const openSession = vi.fn();
    const { container } = renderRow(
      [cardPart("sub-native", "provider_native")],
      harness([native], { openSession })
    );
    fireEvent.click(screen.getByRole("button", { name: "Open Task sub-native" }));
    expect(openSession).toHaveBeenCalledWith(
      { sessionId: SESSION_ID, agentName: "", workspaceId: WORKSPACE_ID, subagentId: "sub-native" },
      { newWindow: false }
    );
    expect(container.querySelector("[data-slot=subagent-card]")).toHaveAttribute(
      "data-origin",
      "provider_native"
    );

    const { container: unknown } = renderRow([cardPart("sub-unknown")], harness([]));
    const card = unknown.querySelector("[data-slot=subagent-card]");
    expect(card).toHaveAttribute("data-stale", "true");
    expect(card).toHaveAttribute("data-status", "running");
  });
});

describe("roster updates re-render only the card they change (m19)", () => {
  it("Should leave another row untouched when one subagent reports progress", async () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const key = sessionKeys.subagentRoster(WORKSPACE_ID, SESSION_ID);
    queryClient.setQueryData<SubagentRoster>(key, {
      rows: [view("sub-a"), view("sub-b")],
      staleIds: new Set(),
    });
    const renders = { a: 0, b: 0 };
    const rowFor = (id: string) => {
      const [row] = deriveSessionRows([cardPart(id)]);
      if (row?.kind !== "subagents") throw new Error("expected a subagent row");
      return row;
    };
    const rowA = rowFor("sub-a");
    const rowB = rowFor("sub-b");
    render(
      <QueryClientProvider client={queryClient}>
        <UIProvider>
          <SessionSubagentsProvider workspaceId={WORKSPACE_ID} sessionId={SESSION_ID}>
            <Profiler id="a" onRender={() => (renders.a += 1)}>
              <SessionSubagentRowView
                row={rowA}
                renderNested={() => null}
                onGroupOpenChange={vi.fn()}
              />
            </Profiler>
            <Profiler id="b" onRender={() => (renders.b += 1)}>
              <SessionSubagentRowView
                row={rowB}
                renderNested={() => null}
                onGroupOpenChange={vi.fn()}
              />
            </Profiler>
          </SessionSubagentsProvider>
        </UIProvider>
      </QueryClientProvider>
    );
    const before = { ...renders };
    act(() => {
      queryClient.setQueryData<SubagentRoster>(key, {
        rows: [view("sub-a", { progress: "Reading webhook.go" }), view("sub-b")],
        staleIds: new Set(),
      });
    });
    expect(await screen.findByText("Reading webhook.go")).toBeInTheDocument();
    expect(renders.a).toBeGreaterThan(before.a);
    expect(renders.b).toBe(before.b);
  });
});

describe("computer of a remote subagent", () => {
  // Invariant: the card shows the recorded name, and its icon follows the computer registry.
  it("Should add the platform icon when the computer list names the computer", async () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const row = view("sub-far", {
      child_session_id: null,
      computer: {
        id: "cmp_devbox",
        name: "recorded name",
        session_id: "sess-far",
        workspace_id: "ws-far",
        connection: "connected",
        start: "confirmed",
        stop_requested: false,
        waiting_for: null,
        account_label: null,
        last_contact_at: null,
        absent: null,
      },
    });
    renderRow([cardPart("sub-far")], harness([row], null, queryClient));
    const icon = () => screen.getByText("recorded name").previousElementSibling;
    expect(icon()).toBeNull();

    act(() => {
      queryClient.setQueryData(computerRegistryKeys.list(), DEFAULT_COMPUTERS_LIST);
    });
    await waitFor(() => expect(icon()).toHaveAttribute("data-slot", "kind-icon"));
  });
});

describe("composer waiting banner (UT-W13 wiring)", () => {
  it("Should offer one Stop all after a turn stop and never target the parent", async () => {
    vi.mocked(listSessionDescendants).mockResolvedValue([
      { ...primarySessionFixture, id: "sess-sub-a", state: "active" },
      { ...primarySessionFixture, id: "member", state: "active" },
      { ...primarySessionFixture, id: "done", state: "stopped" },
    ]);
    vi.mocked(fetchSessionSides).mockResolvedValue({ sides: [] });
    vi.mocked(stopSession).mockResolvedValue({
      session_id: "member",
      state: "stopped",
      status: "stopped",
      verified: true,
      escalated: false,
      stop_cause: "user_requested",
    });
    vi.mocked(cancelSubagent).mockResolvedValue({
      subagent_id: "sub-a",
      status: "cancel_requested",
    });
    render(<SessionSubagentBanner parentTurnRunning={false} stoppedTurnProfile="design" />, {
      wrapper: harness([view("sub-a")]),
    });
    expect(await screen.findByText("Still active: 2 child sessions")).toBeInTheDocument();
    const previous = getLocalePreference();
    try {
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(screen.getByRole("button", { name: "Parar todos" })).toBeInTheDocument();
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
    expect(stopSession).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Stop all" }));
    await waitFor(() =>
      expect(stopSession).toHaveBeenCalledExactlyOnceWith(
        WORKSPACE_ID,
        "member",
        "design",
        { wait: true, includeChildren: true },
        "local"
      )
    );
    expect(cancelSubagent).toHaveBeenCalledExactlyOnceWith(
      WORKSPACE_ID,
      "sub-a",
      "design",
      "",
      "local"
    );
  });
  it("Should show live delegated subagents of an idle parent and stop each through the cancel route", async () => {
    vi.mocked(fetchSession).mockResolvedValue({
      ...primarySessionFixture,
      profile_name: "design-renamed",
    });
    vi.mocked(cancelSubagent).mockResolvedValue({ subagent_id: "x", status: "cancel_requested" });
    const rows = [
      view("sub-a"),
      view("sub-b", { status: "waiting" }),
      view("sub-native", { origin: "provider_native", child_session_id: null }),
      view("sub-done", { status: "completed", settled_at: T0 }),
    ];
    render(<SessionSubagentBanner parentTurnRunning={false} />, { wrapper: harness(rows) });
    expect(screen.getByText("Waiting on 2 subagents")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Stop" }));
    await waitFor(() => expect(cancelSubagent).toHaveBeenCalledTimes(2));
    expect(vi.mocked(cancelSubagent).mock.calls.map(call => call.slice(0, 3))).toEqual([
      [WORKSPACE_ID, "sub-a", "design-renamed"],
      [WORKSPACE_ID, "sub-b", "design-renamed"],
    ]);
  });

  it("Should breathe the delegated glyph only while a settled result waits to wake the parent", () => {
    const glyph = (container: HTMLElement) =>
      container.querySelector("[data-slot=subagent-waiting-banner] > :first-child");
    const { container: quiet } = render(<SessionSubagentBanner parentTurnRunning={false} />, {
      wrapper: harness([view("sub-a"), view("sub-done", { status: "completed", settled_at: T0 })]),
    });
    expect(glyph(quiet)?.getAttribute("class")).not.toContain("animate-pulse");
    const { container: waking } = render(<SessionSubagentBanner parentTurnRunning={false} />, {
      wrapper: harness([
        view("sub-a"),
        view("sub-done", { status: "completed", settled_at: T0, delivery: "pending" }),
      ]),
    });
    expect(glyph(waking)?.getAttribute("class")).toContain("animate-pulse");
  });

  it("Should stay hidden while the parent turn runs or when only provider-native rows are live", () => {
    const native = view("sub-native", { origin: "provider_native", child_session_id: null });
    const { container: running } = render(<SessionSubagentBanner parentTurnRunning />, {
      wrapper: harness([view("sub-a")]),
    });
    expect(running.querySelector("[data-slot=subagent-waiting-banner]")).toBeNull();
    const { container: nativeOnly } = render(<SessionSubagentBanner parentTurnRunning={false} />, {
      wrapper: harness([native]),
    });
    expect(nativeOnly.querySelector("[data-slot=subagent-waiting-banner]")).toBeNull();
  });
});

describe("composer subagents control (issue #766 wiring)", () => {
  it("Should refresh a renamed parent owner before stopping a roster row", async () => {
    // Invariant: the immutable owner may have a new name; cancellation must resolve it at dispatch.
    // Owner: roster action hook; canonical suite: this session/subagent wiring suite.
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData(sessionKeys.detail(WORKSPACE_ID, SESSION_ID), {
      ...primarySessionFixture,
      profile_name: "old-name",
    });
    vi.mocked(fetchSession).mockResolvedValue({
      ...primarySessionFixture,
      profile_name: "new-name",
    });
    vi.mocked(cancelSubagent).mockResolvedValue({
      subagent_id: "sub-a",
      status: "cancel_requested",
    });
    const { result } = renderHook(
      () => useSessionSubagents(WORKSPACE_ID, SESSION_ID, { coldRead: false }),
      {
        wrapper: ({ children }) => (
          <QueryClientProvider client={client}>{children}</QueryClientProvider>
        ),
      }
    );
    await act(async () => {
      await result.current.stop(view("sub-a"));
    });
    expect(cancelSubagent).toHaveBeenCalledExactlyOnceWith(WORKSPACE_ID, "sub-a", "new-name");
    client.clear();
  });

  const parent = (summary: SessionPayload["subagent_summary"] = null): SessionPayload => ({
    ...primarySessionFixture,
    id: SESSION_ID,
    workspace_id: WORKSPACE_ID,
    subagent_summary: summary,
  });
  // The banner observes the roster as the open thread does, so the control reads it live.
  const host = (session: SessionPayload) => (
    <>
      <SessionSubagentBanner parentTurnRunning />
      <SessionComposerSubagents session={session} />
    </>
  );

  it("Should count the parent's live roster and let a loaded empty roster beat a stale summary", () => {
    render(host(parent()), {
      wrapper: harness([
        view("sub-a"),
        view("sub-native", { origin: "provider_native", child_session_id: null }),
        view("sub-done", { status: "completed", settled_at: T0 }),
      ]),
    });
    expect(screen.getByRole("button", { name: "Subagents, 2 running" })).toBeInTheDocument();
    const stale = { live: 1, total: 3, failed: 0, attention: 0, most_urgent: "running" as const };
    render(host(parent(stale)), { wrapper: harness([]) });
    expect(screen.getByRole("button", { name: "Subagents, none yet" })).toBeInTheDocument();
  });

  it("Should hold the session summary until every page of a cold read is in", async () => {
    // The next page never answers: the first page alone must not stand in for the total.
    vi.mocked(fetchSessionSubagents).mockReturnValue(new Promise(() => undefined));
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    queryClient.setQueryData(sessionKeys.subagents(WORKSPACE_ID, SESSION_ID), {
      pages: [
        {
          subagents: [subagentPayload("sub-a"), subagentPayload("sub-b")],
          next_cursor: "page-2",
        },
      ],
      pageParams: [""],
    });
    const summary = {
      live: 3,
      total: 250,
      failed: 0,
      attention: 0,
      most_urgent: "running" as const,
    };
    render(
      <QueryClientProvider client={queryClient}>
        <UIProvider>
          <SessionComposerSubagents session={parent(summary)} />
        </UIProvider>
      </QueryClientProvider>
    );
    await waitFor(() => expect(fetchSessionSubagents).toHaveBeenCalled());
    expect(screen.getByRole("button", { name: "Subagents, 3 running" })).toBeInTheDocument();
  });

  it("Should hold the opened popover's place while the roster is read, never claim nothing was delegated", async () => {
    // Invariant: until the roster answers, the popover reads as loading rather than empty.
    // Owner: the composer control's cold read, reusing this suite's adapter boundary.
    vi.mocked(fetchSessionSubagents)
      .mockReset()
      .mockReturnValue(new Promise(() => undefined));
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={queryClient}>
        <UIProvider>
          <SessionComposerSubagents session={parent()} />
        </UIProvider>
      </QueryClientProvider>
    );

    fireEvent.click(screen.getByRole("button", { name: "Subagents, none yet" }));

    const popover = await screen.findByRole("dialog");
    await waitFor(() => expect(fetchSessionSubagents).toHaveBeenCalled());
    expect(within(popover).getByRole("status")).toHaveTextContent("Loading subagents");
    expect(within(popover).queryByText("Nothing delegated yet.")).not.toBeInTheDocument();
    queryClient.clear();
  });

  // Invariant: confirmation refreshes cached pages before following their continuation.
  // Owner: cold roster query orchestration; canonical suite: this wiring suite.
  it("Should finish the confirmation refetch before walking the current roster pages", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData(sessionKeys.subagents(WORKSPACE_ID, SESSION_ID), {
      pages: [{ subagents: [subagentPayload("deleted")], next_cursor: "old-page-2" }],
      pageParams: [""],
    });
    let confirm!: (page: Awaited<ReturnType<typeof fetchSessionSubagents>>) => void;
    vi.mocked(fetchSessionSubagents)
      .mockReturnValueOnce(
        new Promise(resolve => {
          confirm = resolve;
        })
      )
      .mockResolvedValueOnce({ subagents: [subagentPayload("last")], next_cursor: null });
    const { result } = renderHook(
      () => useSessionSubagents(WORKSPACE_ID, SESSION_ID, { confirmOnMount: true }),
      {
        wrapper: ({ children }) => (
          <QueryClientProvider client={client}>{children}</QueryClientProvider>
        ),
      }
    );
    await act(async () => {
      await Promise.resolve();
    });
    expect(fetchSessionSubagents).toHaveBeenCalledTimes(1);
    expect(vi.mocked(fetchSessionSubagents).mock.calls[0]?.[3]?.aborted).toBe(false);
    expect(result.current.confirmed).toBe(false);
    await act(async () => {
      confirm({ subagents: [subagentPayload("current")], next_cursor: "new-page-2" });
    });
    await waitFor(() => expect(result.current.confirmed).toBe(true));
    expect(result.current.subagents.map(row => row.id)).toEqual(["current", "last"]);
    expect(fetchSessionSubagents).toHaveBeenLastCalledWith(
      WORKSPACE_ID,
      SESSION_ID,
      { limit: 200, cursor: "new-page-2" },
      expect.any(AbortSignal)
    );
    client.clear();
  });

  it("Should stop a failed cold page walk until the operator retries", async () => {
    // Invariant: a failed continuation cannot spin requests; explicit retry can recover.
    // Owner: cold roster wiring, reusing this suite's real QueryClient and adapter boundary.
    vi.mocked(fetchSessionSubagents).mockReset().mockRejectedValue(new Error("Page unavailable"));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const firstPage = { subagents: [subagentPayload("sub-a")], next_cursor: "page-2" };
    client.setQueryData(sessionKeys.subagents(WORKSPACE_ID, SESSION_ID), {
      pages: [firstPage],
      pageParams: [""],
    });
    const { result } = renderHook(() => useSessionSubagents(WORKSPACE_ID, SESSION_ID), {
      wrapper: ({ children }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    });
    await waitFor(() => expect(result.current.failed).toBe(true));
    await act(async () => {
      await new Promise(resolve => setTimeout(resolve, 50));
    });
    expect(fetchSessionSubagents).toHaveBeenCalledTimes(1);
    expect(result.current.complete).toBe(false);
    vi.mocked(fetchSessionSubagents)
      .mockResolvedValueOnce(firstPage)
      .mockResolvedValueOnce({ subagents: [subagentPayload("sub-b")], next_cursor: null });
    act(() => result.current.retry());
    await waitFor(() => expect(result.current.complete).toBe(true));
    expect(result.current.subagents.map(row => row.id)).toEqual(["sub-a", "sub-b"]);
    client.clear();
  });
});

describe("subagent origin (UT-W12 wiring)", () => {
  const child = (spawnRole: string): SessionPayload => ({
    ...primarySessionFixture,
    id: "sess-child",
    lineage: {
      ...primarySessionFixture.lineage!,
      kind: "spawn",
      spawn_role: spawnRole,
      parent_session_id: SESSION_ID,
    },
  });
  const wrapper = ({ children }: { children: ReactNode }) =>
    createElement(
      QueryClientProvider,
      { client: new QueryClient({ defaultOptions: { queries: { retry: false } } }) },
      children
    );

  it("Should name the parent of a delegated subagent and report a deleted parent as gone", async () => {
    vi.mocked(fetchSession).mockResolvedValueOnce({
      ...primarySessionFixture,
      id: SESSION_ID,
      name: "Ship checkout v2",
    });
    const available = renderHook(() => useSubagentOrigin(child("subagent"), WORKSPACE_ID), {
      wrapper,
    });
    await waitFor(() =>
      expect(available.result.current?.parent).toMatchObject({
        id: SESSION_ID,
        title: "Ship checkout v2",
        agentName: primarySessionFixture.agent_name,
      })
    );

    vi.mocked(fetchSession).mockRejectedValueOnce(new Error("session_not_found"));
    const deleted = renderHook(() => useSubagentOrigin(child("subagent"), WORKSPACE_ID), {
      wrapper,
    });
    await waitFor(() => expect(deleted.result.current).toEqual({ parent: null }));
  });

  it("Should stay silent for a plain spawn child", () => {
    const plain = renderHook(() => useSubagentOrigin(child("worker"), WORKSPACE_ID), { wrapper });
    expect(plain.result.current).toBeNull();
    expect(fetchSession).not.toHaveBeenCalled();
  });
});

describe("provider-native attribution through the transcript adapters (UT-W11)", () => {
  // Regression: AI SDK validation dropped `parentToolCallId` from text parts, so a native
  // subagent's inner text joined the parent's own reply.
  it("Should keep inner text and tools attributed from the wire message to the card", async () => {
    const wire = {
      id: "msg-1",
      role: "assistant",
      parts: [
        { type: "tool-Agent", toolCallId: "toolu_agent", state: "input-available", input: {} },
        {
          type: "data-compozy-subagent",
          id: "sub-native",
          data: {
            subagent_id: "sub-native",
            tool_call_id: "toolu_agent",
            origin: "provider_native",
          },
        },
        { type: "text", text: "Inspecting the diff.", parentToolCallId: "toolu_agent" },
        {
          type: "tool-Read",
          toolCallId: "toolu_read",
          state: "input-available",
          input: { file_path: "/workspace/README.md" },
          parentToolCallId: "toolu_agent",
        },
        { type: "text", text: "The reviewer found no issues." },
      ],
    } as unknown as SessionMessage;
    const [normalized] = await normalizeTranscriptMessages([wire]);
    const [like] = toThreadMessageLikes([normalized!]);
    const rows = deriveSessionRows(toTimelineParts(like!));
    expect(rows.map(row => row.kind)).toEqual(["subagents", "text"]);
    const card = rows[0];
    if (card?.kind !== "subagents") throw new Error("expected the native card");
    expect(card.nested.get("sub-native")?.map(part => part.kind)).toEqual(["text", "tool"]);
    expect(rows[1]).toMatchObject({ part: { text: "The reviewer found no issues." } });
  });

  it("Should nest live prompt-stream parts by their provider metadata attribution", () => {
    const attributed = { compozy: { parentToolCallId: "toolu_agent" } };
    // The shape assistant-ui gives a streaming turn: data parts normalized, metadata kept.
    const parts = toTimelineParts({
      id: "turn-live",
      content: [
        {
          type: "data",
          name: "compozy-subagent",
          data: {
            subagent_id: "sub-native",
            tool_call_id: "toolu_agent",
            origin: "provider_native",
            turn_id: "turn-live",
          },
        },
        { type: "text", text: "Inspecting the diff.", providerMetadata: attributed },
        {
          type: "tool-call",
          toolCallId: "toolu_read",
          toolName: "Read",
          args: { file_path: "/workspace/README.md" },
          providerMetadata: attributed,
        },
        { type: "text", text: "Still working." },
      ],
    });
    const rows = deriveSessionRows(parts);
    expect(rows.map(row => row.kind)).toEqual(["subagents", "text"]);
    const card = rows[0];
    if (card?.kind !== "subagents") throw new Error("expected the native card");
    expect(card.nested.get("sub-native")?.map(part => part.kind)).toEqual(["text", "tool"]);
  });

  it("Should place a card in its own turn_id and never in the message's turn", () => {
    const card = (data: Record<string, unknown>) =>
      toTimelineParts({
        id: "msg-turn",
        content: [{ type: "data", name: "compozy-subagent", data }],
      })[0];
    expect(card({ subagent_id: "sub-1", tool_call_id: "c1", turn_id: "turn-spawn" })?.turnId).toBe(
      "turn-spawn"
    );
    expect(card({ subagent_id: "sub-1", tool_call_id: "c1" })?.turnId).toBeUndefined();
    const text = toTimelineParts({ id: "msg-turn", content: [{ type: "text", text: "hi" }] })[0];
    expect(text?.turnId).toBe("msg-turn");
  });
});

// Invariant: native background answers/errors survive the wire-to-view mapping even with no transcript parts.
// Owner: session drawer wiring; canonical suite: this file. No mocked internal hooks.
it("Should update native background results and errors independently of transcript tool parts", () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const renderActivity = (payload: SubagentPayload) => (
    <QueryClientProvider client={client}>
      <UIProvider>
        <SessionTranscriptThreadProvider
          messages={[]}
          status="success"
          error={null}
          retry={() => {}}
        >
          <SessionNativeSubagentActivity
            subagent={subagentViewFromPayload(payload)}
            workspaceId={WORKSPACE_ID}
          />
        </SessionTranscriptThreadProvider>
      </UIProvider>
    </QueryClientProvider>
  );
  const payload = {
    ...subagentPayload("native-background"),
    origin: "provider_native",
    child_session_id: null,
  };
  const rendered = render(renderActivity(payload));
  rendered.rerender(
    renderActivity({
      ...payload,
      status: "completed",
      result: "Complete background answer",
      result_preview: "Preview only",
    })
  );
  expect(screen.getByText("Complete background answer")).toBeVisible();
  expect(screen.queryByText("Preview only")).not.toBeInTheDocument();
  rendered.rerender(
    renderActivity({ ...payload, status: "failed", error: "Background task failed" })
  );
  expect(screen.getByRole("alert")).toHaveTextContent("Background task failed");
});

// Invariant: nested native rows read and navigate through the owning parent roster.
// Owner/canonical suite: session-subagent wiring, using the real provider and query cache.
it("Should resolve nested native activity rows from the parent roster", () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const nested = view("nested", {
    title: "Nested review",
    status: "failed",
    error: "Review failed",
  });
  client.setQueryData<SubagentRoster>(sessionKeys.subagentRoster(WORKSPACE_ID, SESSION_ID), {
    rows: [nested],
    staleIds: new Set(),
  });
  const openSession = vi.fn();
  // Provider attribution extends assistant-ui's generic data-part shape.
  const nestedPart = {
    type: "data" as const,
    name: "compozy-subagent",
    data: { subagent_id: "nested", tool_call_id: "call-nested", origin: "delegated" },
    providerMetadata: { compozy: { parentToolCallId: "call-root" } },
  };
  const message = fromThreadMessageLike(
    {
      role: "assistant",
      content: [
        {
          type: "data",
          name: "compozy-subagent",
          data: {
            subagent_id: "root",
            tool_call_id: "call-root",
            origin: "provider_native",
          },
        },
        nestedPart,
      ],
    },
    "nested-activity",
    { type: "complete", reason: "stop" }
  );
  render(
    <QueryClientProvider client={client}>
      <UIProvider>
        <SubagentNavigationContext value={{ openSession }}>
          <SessionTranscriptThreadProvider
            messages={[message]}
            status="success"
            error={null}
            retry={() => {}}
          >
            <SessionNativeSubagentActivity
              workspaceId={WORKSPACE_ID}
              subagent={view("root", { origin: "provider_native", child_session_id: null })}
            />
          </SessionTranscriptThreadProvider>
        </SubagentNavigationContext>
      </UIProvider>
    </QueryClientProvider>
  );
  expect(screen.getByText("Nested review")).toBeVisible();
  expect(screen.getByText("Failed")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Open Nested review" }));
  expect(openSession).toHaveBeenCalledWith(
    expect.objectContaining({ workspaceId: WORKSPACE_ID, sessionId: "sess-nested" }),
    { newWindow: false }
  );
});

// Invariant: native activity includes deep descendants but never sibling or cyclic branches.
// Owner/canonical suite: session drawer wiring, rendered through the actual timeline.
it("Should include deep native descendants and exclude unrelated activity", () => {
  const attributed = (parentToolCallId: string) => ({ compozy: { parentToolCallId } });
  const messages: ThreadMessageLike[] = [
    {
      role: "assistant",
      content: [
        {
          type: "data",
          name: "compozy-subagent",
          data: {
            subagent_id: "root",
            tool_call_id: "root-call",
            origin: "provider_native",
          },
        },
        {
          type: "tool-call",
          toolCallId: "child-call",
          toolName: "Read",
          args: {},
          result: "Child result",
          providerMetadata: attributed("root-call"),
        },
        {
          type: "tool-call",
          toolCallId: "deep-call",
          toolName: "Read",
          args: {},
          result: "Deep result",
          providerMetadata: attributed("child-call"),
        },
        {
          type: "text",
          text: "Deep inspection completed",
          providerMetadata: attributed("deep-call"),
        },
        {
          type: "text",
          text: "Sibling private activity",
          providerMetadata: attributed("sibling-call"),
        },
        {
          type: "tool-call",
          toolCallId: "cycle-call",
          toolName: "Read",
          args: {},
          result: "Cycle result",
          providerMetadata: attributed("cycle-call"),
        },
        {
          type: "text",
          text: "Cyclic unrelated activity",
          providerMetadata: attributed("cycle-call"),
        },
      ],
    },
  ];
  function Activity() {
    const runtime = useExternalStoreRuntime({
      messages,
      convertMessage: message => message,
      isRunning: false,
      onNew: async () => {},
    });
    return (
      <AssistantRuntimeProvider runtime={runtime}>
        <SessionTranscriptThreadProvider
          messages={messages.map((message, index) =>
            fromThreadMessageLike(message, `activity-${index}`, {
              type: "complete",
              reason: "stop",
            })
          )}
          status="success"
          error={null}
          retry={() => {}}
        >
          <SessionNativeSubagentActivity
            workspaceId={WORKSPACE_ID}
            subagent={view("root", { origin: "provider_native", child_session_id: null })}
          />
        </SessionTranscriptThreadProvider>
      </AssistantRuntimeProvider>
    );
  }
  render(<Activity />, { wrapper: harness([]) });
  expect(screen.getByText("Deep inspection completed")).toBeVisible();
  expect(screen.queryByText("Sibling private activity")).not.toBeInTheDocument();
  expect(screen.queryByText("Cyclic unrelated activity")).not.toBeInTheDocument();
});

function buildAgentItem(
  key: string,
  threadMessageId: string,
  timestampMs: number,
  overrides: Partial<AgentMessageItem> = {}
): AgentMessageItem {
  return {
    key,
    source: "received",
    direction: "in",
    verb: "asks",
    peers: [
      {
        sessionId: `sess-${key}`,
        workspaceId: WORKSPACE_ID,
        agentName: "Coder",
        titleAtSend: "Coder",
      },
    ],
    timestampMs,
    row: transcriptRowKey(threadMessageId, null),
    answers: [],
    wait: null,
    interim: false,
    held: false,
    send: null,
    receipt: null,
    ...overrides,
  };
}

function buildAgentIndex(
  sections: readonly AgentMessageSection[],
  marks: readonly AgentMessageMark[]
): AgentMessageIndex {
  const itemByKey = new Map<string, AgentMessageItem>();
  for (const section of sections) {
    for (const item of section.items) {
      itemByKey.set(item.key, item);
    }
  }
  const markByAnchor = new Map<AgentMessageMark["anchor"], AgentMessageMark>();
  const markOfItem = new Map<string, AgentMessageMark>();
  const hidden = new Set<AgentMessageMark["anchor"]>();
  for (const mark of marks) {
    markByAnchor.set(mark.anchor, mark);
    for (const itemKey of mark.itemKeys) {
      markOfItem.set(itemKey, mark);
      const item = itemByKey.get(itemKey);
      if (item && item.row !== mark.anchor) hidden.add(item.row);
    }
  }
  return { marks, sections, markByAnchor, hidden, markOfItem, itemByKey, textByRow: new Map() };
}

function buildTranscriptPages(pageCount: number, size = 10): SessionTranscriptData {
  return {
    pages: Array.from({ length: pageCount }, (_, index) => {
      const base = 10_000 - index * size;
      return {
        cursor: base,
        entries: Array.from({ length: size }, (_, offset) => {
          const sequence = base - offset;
          return {
            message: {
              id: `msg-${index}-${offset}`,
              role: "assistant",
              parts: [{ type: "text", text: `entry ${sequence}` }],
            } as SessionMessage,
            sequence,
            start_sequence: sequence,
          };
        }),
        epoch: 1,
        generation: 1,
        has_older: true,
        limit: size,
        max_sequence: base,
        next_before_sequence: base - size,
      };
    }),
    pageParams: Array.from({ length: pageCount }, (_, index) =>
      index === 0 ? undefined : { beforeSequence: 10_000 - index * size, epoch: 1, generation: 1 }
    ),
  };
}

const noopCallback = () => {};

function MessagesDrawerTestHost({
  agentName = "General",
  sessionId = SESSION_ID,
  store,
  readOnly = false,
  hasOlder = false,
  loadOlder = noopCallback,
  status = "success",
  children,
}: {
  agentName?: string;
  sessionId?: string;
  store: SessionWindowDrawerStore;
  readOnly?: boolean;
  hasOlder?: boolean;
  loadOlder?: () => void;
  status?: "pending" | "error" | "success";
  children: ReactNode;
}) {
  const [client] = useState(
    () => new QueryClient({ defaultOptions: { queries: { retry: false } } })
  );
  return (
    <QueryClientProvider client={client}>
      <UIProvider>
        <SessionTranscriptThreadProvider
          messages={[]}
          status={status}
          error={null}
          hasOlder={hasOlder}
          loadOlder={loadOlder}
          retry={noopCallback}
        >
          <SessionMessagesDrawer
            agentName={agentName}
            openSession={noopCallback}
            readOnly={readOnly}
            sessionId={sessionId}
            store={store}
          >
            {children}
          </SessionMessagesDrawer>
        </SessionTranscriptThreadProvider>
      </UIProvider>
    </QueryClientProvider>
  );
}

describe("agent messages drawer", () => {
  beforeEach(() => {
    agentMessageMocks.index = null;
    agentMessageMocks.indexReads = 0;
    agentMessageMocks.lastSourcesById = undefined;
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  // UT-020: Face opens the first message of that session with the ring; Escape closes the drawer
  // and returns focus to that face, or to the composer when the row scrolled away. Below 960 px
  // the drawer covers the window as an overlay.
  it("Should open from a face with the ring, return focus on Escape or fall back to composer, and overlay below 960px (UT-020)", async () => {
    const widthSpy = vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1200);
    const t1 = Date.parse("2026-10-08T10:00:00.000Z");
    const item1 = buildAgentItem("item-1", "msg-1", t1);
    const mark1: AgentMessageMark = { anchor: item1.row, itemKeys: [item1.key] };
    agentMessageMocks.index = buildAgentIndex([{ moment: null, items: [item1] }], [mark1]);

    const store = sessionWindowDrawerLogic.createStore();
    const user = userEvent.setup();
    const renderHost = (showMarkRow: boolean) => (
      <MessagesDrawerTestHost store={store}>
        <div data-session-transcript="">
          {showMarkRow ? (
            <div data-testid="agent-message-mark" data-anchor={mark1.anchor}>
              <button
                type="button"
                data-testid="agent-message-face"
                data-item-key={item1.key}
                onClick={() => store.trigger.messagesShown({ itemKey: item1.key, ring: true })}
              >
                Coder face
              </button>
            </div>
          ) : null}
          <div data-focus-target={SESSION_FOCUS_TARGET.composer} tabIndex={0}>
            Composer
          </div>
        </div>
      </MessagesDrawerTestHost>
    );

    const { rerender, unmount } = render(renderHost(true));
    const face = screen.getByTestId("agent-message-face");
    await user.click(face);

    const dialog = await screen.findByRole("dialog", { name: /General and agents/ });
    expect(dialog).toHaveAttribute("data-mode", "inline");
    expect(screen.getByTestId("mock-agent-message-list")).toHaveAttribute(
      "data-target-key",
      item1.key
    );
    expect(screen.getByTestId("mock-target-ring")).toHaveTextContent("true");

    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    await waitFor(() => expect(face).toHaveFocus());

    // When the mark row scrolled away before Escape, focus falls back to the composer.
    await user.click(face);
    await screen.findByRole("dialog", { name: /General and agents/ });
    rerender(renderHost(false));
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    await waitFor(() => expect(screen.getByText("Composer")).toHaveFocus());
    unmount();

    // Narrow host (< 960 px) opens as an edge-to-edge overlay.
    widthSpy.mockReturnValue(390);
    const narrowStore = sessionWindowDrawerLogic.createStore();
    render(
      <MessagesDrawerTestHost store={narrowStore}>
        <button
          type="button"
          onClick={() => narrowStore.trigger.messagesShown({ itemKey: item1.key, ring: true })}
        >
          Open narrow
        </button>
      </MessagesDrawerTestHost>
    );
    await user.click(screen.getByRole("button", { name: "Open narrow" }));
    const overlay = await screen.findByRole("dialog", { name: /General and agents/ });
    expect(overlay).toHaveAttribute("data-mode", "overlay");
    expect(overlay.style.width).toBe("100%");
  });

  // UT-021: One drawer per window; opening messages closes subagent and hides side chat without
  // stopping it; opening either hides messages; switching sessions starts with no drawer.
  it("Should keep one drawer open per window, preserve side chat state, and close on session switch (UT-021)", async () => {
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1200);
    const store = sessionWindowDrawerLogic.createStore();
    const subagent = view("sub-1");

    store.trigger.opened({ subagent, workspaceId: WORKSPACE_ID, trigger: null });
    expect(sessionWindowDrawerKind(store.getSnapshot().context)).toBe("subagent");

    store.trigger.messagesShown({ itemKey: "item-1", ring: false });
    expect(sessionWindowDrawerKind(store.getSnapshot().context)).toBe("messages");
    expect(store.getSnapshot().context.selected).toBeNull();
    expect(store.getSnapshot().context.side.open).toBe(false);

    store.trigger.sideShown({ view: { kind: "side", id: "side-1" } });
    expect(sessionWindowDrawerKind(store.getSnapshot().context)).toBe("side");
    expect(store.getSnapshot().context.messages.target).toBeNull();
    expect(store.getSnapshot().context.side.view).toEqual({ kind: "side", id: "side-1" });

    // Showing messages hides the side panel while keeping its running side-chat view intact.
    store.trigger.messagesShown({ itemKey: "item-1", ring: true });
    expect(sessionWindowDrawerKind(store.getSnapshot().context)).toBe("messages");
    expect(store.getSnapshot().context.side.open).toBe(false);
    expect(store.getSnapshot().context.side.view).toEqual({ kind: "side", id: "side-1" });

    // Restoring a failed side draft never steals the drawer from open agent messages.
    store.trigger.sideDraftRestored({
      draft: {
        id: "draft-1",
        text: "unsent question",
        agentName: "codex",
        runtime: null,
        attachments: [],
        opening: null,
        returned: null,
      },
    });
    expect(sessionWindowDrawerKind(store.getSnapshot().context)).toBe("messages");
    expect(store.getSnapshot().context.side.open).toBe(false);

    store.trigger.opened({ subagent, workspaceId: WORKSPACE_ID, trigger: null });
    expect(sessionWindowDrawerKind(store.getSnapshot().context)).toBe("subagent");
    expect(store.getSnapshot().context.messages.target).toBeNull();

    // Switching sessions starts with no messages drawer.
    const item1 = buildAgentItem("item-1", "msg-1", Date.parse("2026-10-08T10:00:00.000Z"));
    const mark1: AgentMessageMark = { anchor: item1.row, itemKeys: [item1.key] };
    agentMessageMocks.index = buildAgentIndex([{ moment: null, items: [item1] }], [mark1]);
    store.trigger.messagesShown({ itemKey: item1.key, ring: false });

    const { rerender } = render(
      <MessagesDrawerTestHost sessionId="sess-1" store={store}>
        <div>Host pane</div>
      </MessagesDrawerTestHost>
    );
    expect(await screen.findByRole("dialog", { name: /General and agents/ })).toBeVisible();

    rerender(
      <MessagesDrawerTestHost sessionId="sess-2" store={store}>
        <div>Host pane</div>
      </MessagesDrawerTestHost>
    );
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(sessionWindowDrawerKind(store.getSnapshot().context)).toBe("none");
  });

  // UT-024: Target survives older messages joining its mark, startLoaded flipping true, and a
  // steer receipt becoming a received message; moves to nearest in time when gone; closes if empty.
  it("Should keep target across index updates, move to nearest in time when removed, and close when empty (UT-024)", async () => {
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1200);
    const t0 = Date.parse("2026-10-08T09:55:00.000Z");
    const t1 = Date.parse("2026-10-08T10:00:00.000Z");
    const t2 = Date.parse("2026-10-08T10:02:00.000Z");
    const t3 = Date.parse("2026-10-08T10:02:10.000Z");
    const item0 = buildAgentItem("item-0", "msg-0", t0);
    const item1 = buildAgentItem("item-1", "msg-1", t1);
    const item2Steer = buildAgentItem("item-2", "msg-2", t2, { source: "steer" });
    const item2Received = buildAgentItem("item-2", "msg-2", t2, { source: "received" });
    const item3 = buildAgentItem("item-3", "msg-3", t3);

    const store = sessionWindowDrawerLogic.createStore();
    agentMessageMocks.index = buildAgentIndex(
      [{ moment: null, items: [item1, item2Steer, item3] }],
      [{ anchor: item1.row, itemKeys: [item1.key, item2Steer.key, item3.key] }]
    );
    store.trigger.messagesShown({ itemKey: item2Steer.key, ring: true });

    const { rerender } = render(
      <MessagesDrawerTestHost store={store}>
        <div>Host pane</div>
      </MessagesDrawerTestHost>
    );
    expect(await screen.findByTestId("mock-agent-message-list")).toHaveAttribute(
      "data-target-key",
      "item-2"
    );
    expect(screen.getByTestId("mock-target-ring")).toHaveTextContent("true");

    // Older message joins the same mark (anchor shifts to item0): target stays on item-2.
    agentMessageMocks.index = buildAgentIndex(
      [{ moment: null, items: [item0, item1, item2Steer, item3] }],
      [{ anchor: item0.row, itemKeys: [item0.key, item1.key, item2Steer.key, item3.key] }]
    );
    rerender(
      <MessagesDrawerTestHost store={store}>
        <div>Host pane</div>
      </MessagesDrawerTestHost>
    );
    expect(screen.getByTestId("mock-agent-message-list")).toHaveAttribute(
      "data-target-key",
      "item-2"
    );

    // startLoaded becomes true (item0 leaves the mark) and steer receipt becomes received (same key).
    agentMessageMocks.index = buildAgentIndex(
      [{ moment: null, items: [item0, item1, item2Received, item3] }],
      [{ anchor: item1.row, itemKeys: [item1.key, item2Received.key, item3.key] }]
    );
    rerender(
      <MessagesDrawerTestHost store={store}>
        <div>Host pane</div>
      </MessagesDrawerTestHost>
    );
    expect(screen.getByTestId("mock-agent-message-list")).toHaveAttribute(
      "data-target-key",
      "item-2"
    );
    expect(screen.getByTestId("mock-target-ring")).toHaveTextContent("true");

    // Target item leaves the index: reconcile to item-3 (10s away vs item-1 120s away) without ring.
    agentMessageMocks.index = buildAgentIndex(
      [{ moment: null, items: [item1, item3] }],
      [{ anchor: item1.row, itemKeys: [item1.key, item3.key] }]
    );
    rerender(
      <MessagesDrawerTestHost store={store}>
        <div>Host pane</div>
      </MessagesDrawerTestHost>
    );
    await waitFor(() =>
      expect(screen.getByTestId("mock-agent-message-list")).toHaveAttribute(
        "data-target-key",
        "item-3"
      )
    );
    expect(screen.getByTestId("mock-target-ring")).toHaveTextContent("false");

    // Empty index closes the drawer cleanly.
    agentMessageMocks.index = buildAgentIndex([], []);
    rerender(
      <MessagesDrawerTestHost store={store}>
        <div>Host pane</div>
      </MessagesDrawerTestHost>
    );
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(store.getSnapshot().context.messages.target).toBeNull();
  });

  // UT-025: Previous/Next mark disable at the ends, scroll the transcript when out of view, move
  // across marks (including from an answer item outside marks), and honor locale switches.
  it("Should navigate marks, scroll off-screen marks into view, and localize drawer copy (UT-025)", async () => {
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1200);
    const t1 = Date.parse("2026-10-08T10:00:00.000Z");
    const t2 = Date.parse("2026-10-08T10:05:00.000Z");
    const tAns = Date.parse("2026-10-08T10:06:00.000Z");
    const t3 = Date.parse("2026-10-08T10:12:00.000Z");
    const item1 = buildAgentItem("item-1", "msg-1", t1);
    const item2 = buildAgentItem("item-2", "msg-2", t2);
    const itemAns = buildAgentItem("item-ans", "msg-ans", tAns, {
      source: "answer",
      direction: "out",
      verb: "answers",
    });
    const item3 = buildAgentItem("item-3", "msg-3", t3);
    const mark1: AgentMessageMark = { anchor: item1.row, itemKeys: [item1.key, item2.key] };
    const mark2: AgentMessageMark = { anchor: item3.row, itemKeys: [item3.key] };
    agentMessageMocks.index = buildAgentIndex(
      [
        { moment: null, items: [item1, item2, itemAns] },
        { moment: { row: transcriptRowKey("msg-turn", null), writer: "agent" }, items: [item3] },
      ],
      [mark1, mark2]
    );

    const store = sessionWindowDrawerLogic.createStore();
    store.trigger.messagesShown({ itemKey: item1.key, ring: false });

    const { container } = render(
      <MessagesDrawerTestHost store={store}>
        <div data-session-transcript="">
          <div data-testid="agent-message-mark" data-anchor={mark1.anchor} />
          <div data-testid="agent-message-mark" data-anchor={mark2.anchor} />
        </div>
      </MessagesDrawerTestHost>
    );

    const dialog = await screen.findByRole("dialog", { name: /General and agents/ });
    const expectedEnRange = `${formatMessageTimestamp(t1, "en")} to ${formatMessageTimestamp(tAns, "en")}`;
    expect(dialog).toHaveTextContent(expectedEnRange);

    const prevButton = within(dialog).getByRole("button", { name: "Previous mark" });
    const nextButton = within(dialog).getByRole("button", { name: "Next mark" });
    expect(prevButton).toBeDisabled();
    expect(nextButton).toBeEnabled();

    // Mark 2 sits below the transcript viewport, so Next mark scrolls it into view and emits reveal.
    const viewport = container.querySelector<HTMLElement>("[data-session-transcript]")!;
    const markNodes = container.querySelectorAll<HTMLElement>('[data-testid="agent-message-mark"]');
    const mark2Node = markNodes[1]!;
    vi.spyOn(viewport, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 600, 400));
    vi.spyOn(mark2Node, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 900, 600, 32));
    const scrollIntoView = vi.spyOn(mark2Node, "scrollIntoView").mockImplementation(() => {});

    fireEvent.click(nextButton);
    expect(screen.getByTestId("mock-agent-message-list")).toHaveAttribute(
      "data-target-key",
      item3.key
    );
    expect(scrollIntoView).toHaveBeenCalledOnce();
    expect(store.getSnapshot().context.messages.transcriptReveal?.row).toBe(mark2.anchor);
    expect(prevButton).toBeEnabled();
    expect(nextButton).toBeDisabled();

    // Scrolling onto an answer item outside any mark still resolves surrounding marks.
    fireEvent.click(screen.getByRole("button", { name: "View item-ans" }));
    expect(store.getSnapshot().context.messages.visibleKey).toBe(itemAns.key);
    expect(prevButton).toBeEnabled();
    expect(nextButton).toBeEnabled();

    fireEvent.click(prevButton);
    expect(screen.getByTestId("mock-agent-message-list")).toHaveAttribute(
      "data-target-key",
      item1.key
    );

    const previousLocale = getLocalePreference();
    try {
      act(() => {
        setLocalePreference("pt-BR");
      });
      const expectedPtRange = `${formatMessageTimestamp(t1, "pt-BR")} a ${formatMessageTimestamp(tAns, "pt-BR")}`;
      expect(dialog).toHaveTextContent("General e agentes");
      expect(dialog).toHaveTextContent(expectedPtRange);
      expect(within(dialog).getByRole("button", { name: "Marca anterior" })).toBeDisabled();
      expect(within(dialog).getByRole("button", { name: "Próxima marca" })).toBeEnabled();
    } finally {
      act(() => {
        setLocalePreference(previousLocale);
      });
    }
  });

  // UT-027: Page release pauses while the messages drawer is open and resumes when it closes;
  // Load older loads one page and keeps the active message.
  it("Should pause transcript page release while open, resume on close, and keep active item on Load older (UT-027)", async () => {
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1200);
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const queryKey = sessionKeys.forComputer("local").transcript(WORKSPACE_ID, SESSION_ID);
    queryClient.setQueryData<SessionTranscriptData>(queryKey, buildTranscriptPages(10));

    const store = sessionWindowDrawerLogic.createStore();
    store.trigger.messagesShown({ itemKey: "item-2", ring: true });

    const viewportElement = document.createElement("div");
    const viewportRef = { current: viewportElement };
    const onBeforeRelease = vi.fn();

    renderHook(
      () =>
        useTranscriptPageWindow({
          workspaceId: WORKSPACE_ID,
          sessionId: SESSION_ID,
          viewport: viewportRef,
          readVisibleMessageId: () => "msg-0-0",
          onBeforeRelease,
          paused: false,
        }),
      {
        wrapper: ({ children }: { children: ReactNode }) => (
          <QueryClientProvider client={queryClient}>
            <AgentMessagesDrawerContext value={store}>{children}</AgentMessagesDrawerContext>
          </QueryClientProvider>
        ),
      }
    );

    fireEvent.scroll(viewportElement);
    expect(queryClient.getQueryData<SessionTranscriptData>(queryKey)?.pages).toHaveLength(10);
    expect(onBeforeRelease).not.toHaveBeenCalled();

    act(() => {
      store.trigger.messagesHidden();
    });
    await waitFor(() =>
      expect(queryClient.getQueryData<SessionTranscriptData>(queryKey)?.pages).toHaveLength(
        TRANSCRIPT_KEEP_PAGES
      )
    );
    expect(onBeforeRelease).toHaveBeenCalledOnce();
    queryClient.clear();

    // Load older invokes transcript pagination and keeps the active message when older items arrive.
    const t0 = Date.parse("2026-10-08T09:50:00.000Z");
    const t2 = Date.parse("2026-10-08T10:00:00.000Z");
    const item0 = buildAgentItem("item-0", "msg-0", t0);
    const item2 = buildAgentItem("item-2", "msg-2", t2);
    const loadOlder = vi.fn();
    agentMessageMocks.index = buildAgentIndex(
      [{ moment: null, items: [item2] }],
      [{ anchor: item2.row, itemKeys: [item2.key] }]
    );
    store.trigger.messagesShown({ itemKey: item2.key, ring: true });

    const { rerender } = render(
      <MessagesDrawerTestHost hasOlder loadOlder={loadOlder} store={store}>
        <div>Host pane</div>
      </MessagesDrawerTestHost>
    );
    fireEvent.click(await screen.findByRole("button", { name: "Load older" }));
    expect(loadOlder).toHaveBeenCalledOnce();

    agentMessageMocks.index = buildAgentIndex(
      [{ moment: null, items: [item0, item2] }],
      [{ anchor: item0.row, itemKeys: [item0.key, item2.key] }]
    );
    rerender(
      <MessagesDrawerTestHost hasOlder={false} loadOlder={loadOlder} store={store}>
        <div>Host pane</div>
      </MessagesDrawerTestHost>
    );
    expect(screen.getByTestId("mock-agent-message-list")).toHaveAttribute(
      "data-target-key",
      item2.key
    );
    expect(store.getSnapshot().context.messages.target?.itemKey).toBe(item2.key);
  });

  // AM-07: switching to read-only clears any open messages target and disables drawer context
  // without remounting the window subtree.
  it("Should disable the drawer and context without remounting children when switching to read-only (AM-07)", async () => {
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1200);
    const t1 = Date.parse("2026-10-08T10:00:00.000Z");
    const item1 = buildAgentItem("item-1", "msg-1", t1);
    const mark1: AgentMessageMark = { anchor: item1.row, itemKeys: [item1.key] };
    agentMessageMocks.index = buildAgentIndex([{ moment: null, items: [item1] }], [mark1]);

    let mountCount = 0;
    function SubtreeSentinel() {
      const drawer = use(AgentMessagesDrawerContext);
      useEffect(() => {
        mountCount += 1;
      }, []);
      return <div data-testid="subtree-sentinel">{drawer ? "has-drawer" : "no-drawer"}</div>;
    }

    const store = sessionWindowDrawerLogic.createStore();
    store.trigger.messagesShown({ itemKey: item1.key, ring: true });

    const { rerender } = render(
      <MessagesDrawerTestHost readOnly={false} store={store}>
        <SubtreeSentinel />
      </MessagesDrawerTestHost>
    );

    expect(await screen.findByRole("dialog", { name: /General and agents/ })).toBeVisible();
    expect(screen.getByTestId("subtree-sentinel")).toHaveTextContent("has-drawer");
    expect(mountCount).toBe(1);

    rerender(
      <MessagesDrawerTestHost readOnly={true} store={store}>
        <SubtreeSentinel />
      </MessagesDrawerTestHost>
    );

    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(store.getSnapshot().context.messages.target).toBeNull();
    expect(screen.getByTestId("subtree-sentinel")).toHaveTextContent("no-drawer");
    expect(mountCount).toBe(1);
  });

  // AM-09: midpoint scroll sync updates visibleKey without overwriting the opening Escape target.
  it("Should return focus to the opening control on Escape even after midpoint scroll sync changes visibleKey (AM-09)", async () => {
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1200);
    const t1 = Date.parse("2026-10-08T10:00:00.000Z");
    const t2 = Date.parse("2026-10-08T10:05:00.000Z");
    const item1 = buildAgentItem("item-1", "msg-1", t1);
    const item2 = buildAgentItem("item-2", "msg-2", t2);
    const mark1: AgentMessageMark = { anchor: item1.row, itemKeys: [item1.key] };
    const mark2: AgentMessageMark = { anchor: item2.row, itemKeys: [item2.key] };
    agentMessageMocks.index = buildAgentIndex(
      [{ moment: null, items: [item1, item2] }],
      [mark1, mark2]
    );

    const store = sessionWindowDrawerLogic.createStore();
    const user = userEvent.setup();
    render(
      <MessagesDrawerTestHost store={store}>
        <div data-session-transcript="">
          <div data-testid="agent-message-mark" data-anchor={mark1.anchor}>
            <button
              type="button"
              data-testid="agent-message-face"
              data-item-key={item1.key}
              onClick={() => store.trigger.messagesShown({ itemKey: item1.key, ring: true })}
            >
              Opening face
            </button>
          </div>
          <div data-testid="agent-message-mark" data-anchor={mark2.anchor}>
            <button
              type="button"
              data-testid="agent-message-face"
              data-item-key={item2.key}
              onClick={() => store.trigger.messagesShown({ itemKey: item2.key, ring: true })}
            >
              Second face
            </button>
          </div>
          <div data-focus-target={SESSION_FOCUS_TARGET.composer} tabIndex={0}>
            Composer
          </div>
        </div>
      </MessagesDrawerTestHost>
    );

    const openingFace = screen.getByRole("button", { name: "Opening face" });
    await user.click(openingFace);
    await screen.findByRole("dialog", { name: /General and agents/ });

    // Simulate automatic midpoint scroll sync moving visibleKey to item-2.
    fireEvent.click(screen.getByRole("button", { name: "View item-2" }));
    expect(store.getSnapshot().context.messages.visibleKey).toBe(item2.key);

    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    await waitFor(() => expect(openingFace).toHaveFocus());
  });

  // AM-10 (drawer side): Previous/Next mark emits the full TranscriptRowKey so two marks inside
  // one tall assistant message stay distinguishable.
  it("Should emit the full TranscriptRowKey on Next mark for two marks inside one assistant message (AM-10)", async () => {
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1200);
    const t1 = Date.parse("2026-10-08T10:00:00.000Z");
    const t2 = Date.parse("2026-10-08T10:02:00.000Z");
    const anchor1 = transcriptRowKey("msg-tall", "send:1");
    const anchor2 = transcriptRowKey("msg-tall", "send:2");
    const item1 = buildAgentItem("item-1", "msg-tall", t1, { row: anchor1 });
    const item2 = buildAgentItem("item-2", "msg-tall", t2, { row: anchor2 });
    const mark1: AgentMessageMark = { anchor: anchor1, itemKeys: [item1.key] };
    const mark2: AgentMessageMark = { anchor: anchor2, itemKeys: [item2.key] };
    agentMessageMocks.index = buildAgentIndex(
      [{ moment: null, items: [item1, item2] }],
      [mark1, mark2]
    );

    const store = sessionWindowDrawerLogic.createStore();
    store.trigger.messagesShown({ itemKey: item1.key, ring: false });

    const { container } = render(
      <MessagesDrawerTestHost store={store}>
        <div data-session-transcript="">
          <div data-testid="agent-message-mark" data-anchor={anchor1} />
          <div data-testid="agent-message-mark" data-anchor={anchor2} />
        </div>
      </MessagesDrawerTestHost>
    );

    const dialog = await screen.findByRole("dialog", { name: /General and agents/ });
    const viewport = container.querySelector<HTMLElement>("[data-session-transcript]")!;
    const markNodes = container.querySelectorAll<HTMLElement>('[data-testid="agent-message-mark"]');
    vi.spyOn(viewport, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 600, 400));
    vi.spyOn(markNodes[1]!, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 1200, 600, 32));

    fireEvent.click(within(dialog).getByRole("button", { name: "Next mark" }));
    expect(store.getSnapshot().context.messages.transcriptReveal?.row).toBe(anchor2);
  });

  // AM-11: Find keeps keyboard focus when opening inline (>= 960 px), while narrow overlay
  // (< 960 px) takes focus and returns it to Find on Escape.
  it("Should keep focus in Find when opening inline and return focus to Find from narrow overlay (AM-11)", async () => {
    const widthSpy = vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1200);
    const t1 = Date.parse("2026-10-08T10:00:00.000Z");
    const item1 = buildAgentItem("item-1", "msg-1", t1);
    const mark1: AgentMessageMark = { anchor: item1.row, itemKeys: [item1.key] };
    agentMessageMocks.index = buildAgentIndex([{ moment: null, items: [item1] }], [mark1]);

    const user = userEvent.setup();
    const wideStore = sessionWindowDrawerLogic.createStore();
    const { unmount } = render(
      <MessagesDrawerTestHost store={wideStore}>
        <input
          aria-label="Find in session"
          onKeyDown={event => {
            if (event.key === "Enter") {
              wideStore.trigger.messagesShown({
                itemKey: item1.key,
                ring: true,
                needles: ["match"],
              });
            }
          }}
        />
      </MessagesDrawerTestHost>
    );

    const wideInput = screen.getByRole("textbox", { name: "Find in session" });
    await user.click(wideInput);
    expect(wideInput).toHaveFocus();
    await user.keyboard("{Enter}");

    const inlineDialog = await screen.findByRole("dialog", { name: /General and agents/ });
    expect(inlineDialog).toHaveAttribute("data-mode", "inline");
    // Wait past Base UI's post-mount initialFocus pass to verify focus is not stolen from Find.
    await act(async () => {
      await new Promise(resolve => window.setTimeout(resolve, 30));
    });
    expect(wideInput).toHaveFocus();
    // Live needle sync/clear while open must keep the original opener for Escape focus return.
    act(() => {
      wideStore.trigger.messagesShown({ itemKey: item1.key, ring: false });
    });
    expect(wideStore.getSnapshot().context.messages.returnFocus?.element).toBe(wideInput);
    unmount();

    // Narrow window (< 960 px): overlay Sheet takes focus and Escape returns it to Find rather
    // than jumping to the mark button or composer.
    widthSpy.mockReturnValue(390);
    const narrowStore = sessionWindowDrawerLogic.createStore();
    render(
      <MessagesDrawerTestHost store={narrowStore}>
        <input
          aria-label="Find in session narrow"
          onKeyDown={event => {
            if (event.key === "Enter") {
              narrowStore.trigger.messagesShown({
                itemKey: item1.key,
                ring: true,
                needles: ["match"],
              });
            }
          }}
        />
        <button
          type="button"
          data-testid="agent-message-face"
          data-item-key={item1.key}
          onClick={() => narrowStore.trigger.messagesShown({ itemKey: item1.key, ring: true })}
        >
          Mark face
        </button>
        <div data-focus-target={SESSION_FOCUS_TARGET.composer} tabIndex={0}>
          Composer
        </div>
      </MessagesDrawerTestHost>
    );

    const narrowInput = screen.getByRole("textbox", { name: "Find in session narrow" });
    await user.click(narrowInput);
    expect(narrowInput).toHaveFocus();
    await user.keyboard("{Enter}");

    const overlayDialog = await screen.findByRole("dialog", { name: /General and agents/ });
    expect(overlayDialog).toHaveAttribute("data-mode", "overlay");
    await waitFor(() => expect(narrowInput).not.toHaveFocus());

    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    await waitFor(() => expect(narrowInput).toHaveFocus());
  });

  // AM-15: live text deltas do not wake the closed drawer or build index state; while open,
  // sourcesById stays referentially stable across unrelated streaming deltas.
  it("Should not subscribe to live text deltas while closed and pass a stable sourcesById map while open (AM-15)", async () => {
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1200);
    const t1 = Date.parse("2026-10-08T10:00:00.000Z");
    const item1 = buildAgentItem("item-1", "msg-1", t1);
    const mark1: AgentMessageMark = { anchor: item1.row, itemKeys: [item1.key] };
    agentMessageMocks.index = buildAgentIndex([{ moment: null, items: [item1] }], [mark1]);

    const msg1 = fromThreadMessageLike(
      { id: "msg-1", role: "user", content: [{ type: "text", text: "from peer" }] },
      "msg-1",
      { type: "complete", reason: "stop" }
    );
    const makeStreamMsg = (text: string) =>
      fromThreadMessageLike(
        { id: "msg-stream", role: "assistant", content: [{ type: "text", text }] },
        "msg-stream",
        { type: "running" }
      );

    let drawerRenders = 0;
    const store = sessionWindowDrawerLogic.createStore();

    function LiveTranscriptHarness({ children }: { children: ReactNode }) {
      const [client] = useState(
        () => new QueryClient({ defaultOptions: { queries: { retry: false } } })
      );
      const [deltaSeq, setDeltaSeq] = useState(1);
      const liveMessages: readonly ThreadMessage[] = [msg1, makeStreamMsg(`delta ${deltaSeq}`)];
      return (
        <QueryClientProvider client={client}>
          <UIProvider>
            <button type="button" onClick={() => setDeltaSeq(seq => seq + 1)}>
              Push delta
            </button>
            <SessionTranscriptThreadProvider
              messages={liveMessages}
              status="success"
              error={null}
              hasOlder={false}
              loadOlder={noopCallback}
              retry={noopCallback}
            >
              {children}
            </SessionTranscriptThreadProvider>
          </UIProvider>
        </QueryClientProvider>
      );
    }

    render(
      <LiveTranscriptHarness>
        <Profiler
          id="messages-drawer"
          onRender={() => {
            drawerRenders += 1;
          }}
        >
          <SessionMessagesDrawer
            agentName="General"
            openSession={noopCallback}
            sessionId={SESSION_ID}
            store={store}
          >
            <div>Closed host</div>
          </SessionMessagesDrawer>
        </Profiler>
      </LiveTranscriptHarness>
    );

    const pushDeltaButton = screen.getByRole("button", { name: "Push delta" });
    drawerRenders = 0;
    agentMessageMocks.indexReads = 0;

    // Push live text deltas while the drawer is closed: zero extra drawer renders or index reads.
    for (let step = 0; step < 3; step += 1) {
      fireEvent.click(pushDeltaButton);
    }
    expect(agentMessageMocks.indexReads).toBe(0);
    expect(drawerRenders).toBe(0);

    // Open the drawer: sourcesById includes msg-1 and keeps identity across unrelated text deltas.
    act(() => {
      store.trigger.messagesShown({ itemKey: item1.key, ring: false });
    });
    await screen.findByRole("dialog", { name: /General and agents/ });
    const firstSources = agentMessageMocks.lastSourcesById;
    expect(firstSources).toBeDefined();
    expect(firstSources?.get("msg-1")).toBe(msg1);
    expect(firstSources?.has("msg-stream")).toBe(false);

    fireEvent.click(pushDeltaButton);
    expect(agentMessageMocks.lastSourcesById).toBe(firstSources);
  });

  // AM-21: only the active open target's timestamp is retained; closing releases it so stale
  // timestamps from previous opens are not kept across page releases.
  it("Should retain only the active target timestamp and release it on close (AM-21)", async () => {
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1200);
    const t1 = Date.parse("2026-10-08T10:00:00.000Z");
    const t2 = Date.parse("2026-10-08T10:10:00.000Z");
    const t3 = Date.parse("2026-10-08T10:11:00.000Z");
    const item1 = buildAgentItem("item-1", "msg-1", t1);
    const item2 = buildAgentItem("item-2", "msg-2", t2);
    const item3 = buildAgentItem("item-3", "msg-3", t3);

    const store = sessionWindowDrawerLogic.createStore();
    agentMessageMocks.index = buildAgentIndex(
      [{ moment: null, items: [item1, item2, item3] }],
      [{ anchor: item1.row, itemKeys: [item1.key, item2.key, item3.key] }]
    );

    const { rerender } = render(
      <MessagesDrawerTestHost store={store}>
        <div>Host pane</div>
      </MessagesDrawerTestHost>
    );

    // Open on item-2 (10:10), then close: its timestamp must be released on close.
    act(() => {
      store.trigger.messagesShown({ itemKey: item2.key, ring: false });
    });
    expect(await screen.findByTestId("mock-agent-message-list")).toHaveAttribute(
      "data-target-key",
      item2.key
    );
    act(() => {
      store.trigger.messagesHidden();
    });
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());

    // Now item-2 is evicted before reopening on item-2: without a stale Map entry, recovery has no
    // reference timestamp and lands on the first loaded item (item-1), not item-3 (10:11).
    agentMessageMocks.index = buildAgentIndex(
      [{ moment: null, items: [item1, item3] }],
      [{ anchor: item1.row, itemKeys: [item1.key, item3.key] }]
    );
    rerender(
      <MessagesDrawerTestHost store={store}>
        <div>Host pane</div>
      </MessagesDrawerTestHost>
    );
    act(() => {
      store.trigger.messagesShown({ itemKey: item2.key, ring: false });
    });
    await waitFor(() =>
      expect(screen.getByTestId("mock-agent-message-list")).toHaveAttribute(
        "data-target-key",
        item1.key
      )
    );
  });
});
