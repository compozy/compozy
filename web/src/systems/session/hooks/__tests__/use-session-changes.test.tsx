import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  act,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createAtom } from "@xstate/store";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import type { DiffViewerHandle } from "@compozy/ui";

import { SessionChangedFilesRowView } from "@/components/assistant-ui/session-changed-files-row";
import type { SessionChangedFilesRow } from "@/components/assistant-ui/session-timeline.logic";
import { filesAppRequestTarget } from "@/systems/files";
import { OsShellContext, type OsShellHandle } from "@/systems/os";

import type { SessionChangesSummary } from "../../adapters/session-changes-api";
import { SessionChangesTab } from "../../components/session-changes/session-changes-tab";
import { sessionKeys } from "../../lib/query-keys";
import { sessionChangeItems } from "../../lib/session-changes";
import type { SessionTranscriptData } from "../../lib/session-transcript-query";
import { useRootTurnSettled, type SessionTurnRoot } from "../use-root-turn-settled";
import { useSessionChanges } from "../use-session-changes";
import { useSessionChangesLiveRefresh } from "../use-session-changes-live-refresh";
import { useSessionChangeSelection } from "../use-session-change-selection";
import { useSessionChangesView } from "../use-session-changes-view";
import { sessionRightRegion, sessionRightRegionStore } from "@/systems/session-panels/right-region";

import {
  requestSessionReviewChanges,
  useSessionReviewPanelState,
} from "../use-session-review-panel-state";

vi.mock("../../adapters/session-changes-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/session-changes-api")>()),
  getSessionChanges: vi.fn(),
  getSessionChangePatches: vi.fn(),
  getSessionChangeContents: vi.fn(),
  listSessionChangeBases: vi.fn(),
}));

import {
  SessionChangesApiError,
  getSessionChangeContents,
  getSessionChangePatches,
  getSessionChanges,
  listSessionChangeBases,
  type SessionChangeTarget,
} from "../../adapters/session-changes-api";

const WORKSPACE_ID = "ws_changes";

function changesSummary(
  paths: readonly string[],
  overrides: Partial<SessionChangesSummary> = {}
): SessionChangesSummary {
  return {
    scope: "branch",
    root: { kind: "worktree", workspace_id: WORKSPACE_ID, name: "compozy", branch: "feat/x" },
    head: { branch: "feat/x", sha: "c2d1da2e4f00" },
    base: { ref: "main", source: "default_branch", merge_base_sha: "8e7fa1af2000" },
    totals: { files: paths.length, additions: paths.length, deletions: 0 },
    files: paths.map(path => ({
      path,
      status: "modified",
      additions: 1,
      deletions: 0,
      fingerprint: `f:${path}`,
    })),
    truncated: false,
    revision: "sha256:r1",
    ...overrides,
  } as SessionChangesSummary;
}

function createWrapper(queryClient: QueryClient) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>;
  };
}

function newQueryClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } });
}

function transcriptWithSettledTools(count: number): SessionTranscriptData {
  const entries = Array.from({ length: count }, (_, index) => ({
    sequence: index + 1,
    start_sequence: index + 1,
    message: {
      id: `tool-${index}`,
      role: "assistant",
      parts: [
        {
          type: "dynamic-tool",
          toolName: "Edit",
          toolCallId: `call-${index}`,
          state: "output-available",
          input: {},
          output: "ok",
        },
      ],
    },
  }));
  return {
    pages: [{ entries, cursor: count }],
    pageParams: [null],
  } as unknown as SessionTranscriptData;
}

beforeEach(() => {
  vi.mocked(listSessionChangeBases).mockResolvedValue({
    default: { ref: "main", kind: "local", is_default: true },
    resolvable: true,
    refs: [{ ref: "main", kind: "local", is_default: true }],
    truncated: false,
  });
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

/** A patch with unchanged lines above its hunk, so the diff offers to expand context. */
function contextPatch(path: string): string {
  return [
    `diff --git a/${path} b/${path}`,
    "index 1111111..2222222 100644",
    `--- a/${path}`,
    `+++ b/${path}`,
    "@@ -10,3 +10,4 @@",
    " a",
    "+b",
    " c",
    " d",
    "",
  ].join("\n");
}

function mockPatches({ staleRevision }: { staleRevision?: string } = {}) {
  vi.mocked(getSessionChangePatches).mockImplementation(
    async (request, targets: readonly SessionChangeTarget[]) => {
      if (request.revision === staleRevision) {
        throw new SessionChangesApiError("changes moved", 409, "changes_stale");
      }
      return {
        patches: targets.map(target => ({
          path: target.path,
          fingerprint: `f:${target.path}`,
          patch: contextPatch(target.path),
        })),
      } as Awaited<ReturnType<typeof getSessionChangePatches>>;
    }
  );
}

function ChangesTab({ sessionId }: { sessionId: string }) {
  const review = useSessionReviewPanelState(sessionId);
  return <SessionChangesTab workspaceId={WORKSPACE_ID} sessionId={sessionId} review={review} />;
}

function renderChangesTab(sessionId: string, wrap?: (children: ReactNode) => ReactNode) {
  const Wrapper = createWrapper(newQueryClient());
  const tab = <ChangesTab sessionId={sessionId} />;
  return render(<Wrapper>{wrap ? wrap(tab) : tab}</Wrapper>);
}

function reviewPreference(sessionId: string) {
  return sessionRightRegion(sessionId).review;
}

function expandControls(path: string): number {
  const header = document.querySelector(`[data-testid="changes-file-header"][data-path="${path}"]`);
  const host = header?.closest("diffs-container");
  return host?.shadowRoot?.querySelectorAll("[data-expand-button]").length ?? 0;
}

/** jsdom has no layout, so the diff list gets a height that keeps two loaded files in its window. */
function giveDiffListHeight() {
  const measure = Element.prototype.getBoundingClientRect;
  const spy = vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (
    this: Element
  ) {
    const list = this.parentElement?.getAttribute("data-testid") === "changes-diff-list";
    return list ? new DOMRect(0, 0, 800, 800) : measure.call(this);
  });
  onTestFinished(() => spy.mockRestore());
}

/** Reports the Changes tab as narrower than its split breakpoint; other observers stay idle. */
class NarrowResizeObserver {
  constructor(private readonly callback: ResizeObserverCallback) {}
  observe(target: Element) {
    if (target.getAttribute("data-testid") !== "session-changes-tab") return;
    this.callback(
      [{ contentRect: { width: 600 } } as ResizeObserverEntry],
      this as unknown as ResizeObserver
    );
  }
  unobserve() {}
  disconnect() {}
}

describe("useSessionChangesLiveRefresh", () => {
  // UT-057. Invariant: a burst of settled tool calls debounces into exactly one summary refresh.
  it("Should refresh the summary once for three tool calls completing within one second", async () => {
    vi.useFakeTimers();
    const queryClient = newQueryClient();
    const sessionId = "sess-live-refresh";
    const transcriptKey = sessionKeys.transcript(WORKSPACE_ID, sessionId);
    queryClient.setQueryData(transcriptKey, transcriptWithSettledTools(0));
    const onRefresh = vi.fn();
    renderHook(
      () =>
        useSessionChangesLiveRefresh({
          workspaceId: WORKSPACE_ID,
          sessionId,
          enabled: true,
          onRefresh,
        }),
      { wrapper: createWrapper(queryClient) }
    );

    for (const count of [1, 2, 3]) {
      act(() => {
        queryClient.setQueryData(transcriptKey, transcriptWithSettledTools(count));
      });
      await act(async () => {
        await vi.advanceTimersByTimeAsync(300);
      });
    }
    expect(onRefresh).not.toHaveBeenCalled();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(3_000);
    });
    expect(onRefresh).toHaveBeenCalledTimes(1);
  });

  // US-010.AC-2. Invariant: the session's OS window gaining focus refreshes the summary once;
  // a window that was already focused, or loses focus, does not.
  it("Should refresh the summary when the session window gains focus", () => {
    const onRefresh = vi.fn();
    const { rerender } = renderHook(
      ({ windowFocused }: { windowFocused: boolean }) =>
        useSessionChangesLiveRefresh({
          workspaceId: WORKSPACE_ID,
          sessionId: "sess-window-focus",
          enabled: true,
          windowFocused,
          onRefresh,
        }),
      { wrapper: createWrapper(newQueryClient()), initialProps: { windowFocused: true } }
    );
    expect(onRefresh).not.toHaveBeenCalled();
    rerender({ windowFocused: false });
    expect(onRefresh).not.toHaveBeenCalled();
    rerender({ windowFocused: true });
    expect(onRefresh).toHaveBeenCalledTimes(1);
  });

  // US-010.AC-2 (operator decision): switching between in-app OS windows counts as focusing
  // the session window, so the Changes tab rereads its summary.
  it("Should reread the summary when the shell focuses the session's window", async () => {
    const sessionId = "sess-shell-focus";
    const windows = {
      "w-session": {
        desktopId: "d1",
        shown: true,
        route: { pathname: `/agents/codex/sessions/${sessionId}` },
      },
      "w-files": {
        desktopId: "d1",
        shown: true,
        route: { pathname: "/files/ws_changes" },
      },
    };
    const projection = createAtom({ activeDesktopId: "d1", focusedId: "w-files", windows });
    const shell = { projection } as unknown as OsShellHandle;
    vi.mocked(getSessionChanges).mockResolvedValue(changesSummary(["a.go"]));
    mockPatches();
    renderChangesTab(sessionId, children => (
      <OsShellContext.Provider value={shell}>{children}</OsShellContext.Provider>
    ));
    await screen.findByTestId("changes-tree");
    expect(getSessionChanges).toHaveBeenCalledTimes(1);

    act(() => projection.set({ activeDesktopId: "d1", focusedId: "w-session", windows }));
    await waitFor(() => expect(getSessionChanges).toHaveBeenCalledTimes(2));
  });
});

// Files app UX D4. Invariant: the end of a turn in a root's session is one signal for that root,
// read from the session reads the shell already holds; a session of another checkout, a turn that
// starts and a read that changes nothing are no signal. Owner: the shared turn signal.
describe("useRootTurnSettled", () => {
  const row = (id: string, turn: string | null, worktree?: string) => ({
    id,
    workspace_id: WORKSPACE_ID,
    worktree_id: worktree,
    activity: turn ? { turn_id: turn } : undefined,
  });

  async function settle(before: unknown[], after: unknown[], root: SessionTurnRoot) {
    vi.useFakeTimers();
    const queryClient = newQueryClient();
    const key = [...sessionKeys.lists(), "test"];
    queryClient.setQueryData(key, { sessions: before });
    const onSettled = vi.fn();
    renderHook(() => useRootTurnSettled(root, onSettled), {
      wrapper: createWrapper(queryClient),
    });
    act(() => {
      queryClient.setQueryData(key, { sessions: after });
      queryClient.setQueryData(key, { sessions: [...after] });
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5_000);
    });
    return onSettled;
  }

  const CHECKOUT: SessionTurnRoot = { kind: "workspace", workspaceId: WORKSPACE_ID };

  it("Should signal once when turns of the root end together", async () => {
    const onSettled = await settle(
      [row("s1", "t1"), row("s2", "t2")],
      [row("s1", null), row("s2", null)],
      CHECKOUT
    );
    expect(onSettled).toHaveBeenCalledTimes(1);
  });

  it.each([
    ["a session of another worktree ends", row("s1", "t1", "wt_1"), row("s1", null, "wt_1")],
    ["a turn starts", row("s1", null), row("s1", "t1")],
    ["a running turn is read again", row("s1", "t1"), row("s1", "t1")],
  ])("Should stay silent when %s", async (_case, before, after) => {
    const onSettled = await settle([before], [after], CHECKOUT);
    expect(onSettled).not.toHaveBeenCalled();
  });

  // Two reads hold one session, and their answers can arrive out of order. `second` is when the
  // daemon made the answer; turn `t1` starts at second 10 and turn `t2` at second 30.
  const STARTS: Record<string, number> = { t1: 10, t2: 30 };
  const at = (second: number) => `2026-11-07T12:00:${String(second).padStart(2, "0")}Z`;
  const answer = (turn: string | null, second: number) => ({
    ...row("s1", turn),
    activity: turn ? { turn_id: turn, turn_started_at: at(STARTS[turn] ?? 0) } : undefined,
    updated_at: at(second),
  });

  function twoReads() {
    vi.useFakeTimers();
    const queryClient = newQueryClient();
    const onSettled = vi.fn();
    const write = (key: readonly unknown[], data: unknown) =>
      act(async () => {
        queryClient.setQueryData(key, data);
        await vi.advanceTimersByTimeAsync(5_000);
      });
    return {
      onSettled,
      start: () =>
        renderHook(() => useRootTurnSettled(CHECKOUT, onSettled), {
          wrapper: createWrapper(queryClient),
        }),
      list: (turn: string | null, second: number) =>
        write([...sessionKeys.lists(), "test"], { sessions: [answer(turn, second)] }),
      detail: (turn: string | null, second: number) =>
        write(sessionKeys.detail(WORKSPACE_ID, "s1"), answer(turn, second)),
    };
  }

  it("Should signal the real end of a turn after a late idle answer of another read", async () => {
    const { onSettled, start, list, detail } = twoReads();
    await list(null, 5);
    await detail(null, 5);
    start();
    await detail("t1", 10);
    // The list was asked before the turn started, and answers now.
    await list(null, 5);
    expect(onSettled).not.toHaveBeenCalled();
    await detail(null, 20);
    expect(onSettled).toHaveBeenCalledTimes(1);
    // The list now reports the same end.
    await list(null, 20);
    expect(onSettled).toHaveBeenCalledTimes(1);
  });

  it("Should signal the end reported by a read that was idle before the turn and never held it", async () => {
    const { onSettled, start, list, detail } = twoReads();
    await list(null, 5);
    start();
    // The session's window closes after this answer: its own read reports no more.
    await detail("t1", 12);
    await list(null, 20);
    expect(onSettled).toHaveBeenCalledTimes(1);
  });

  it("Should signal a turn that another one replaced, and ignore a late answer of the first", async () => {
    const { onSettled, start, list, detail } = twoReads();
    await detail("t1", 12);
    start();
    await detail("t2", 30);
    expect(onSettled).toHaveBeenCalledTimes(1);
    await list("t1", 15);
    await list(null, 20);
    expect(onSettled).toHaveBeenCalledTimes(1);
    await list(null, 40);
    expect(onSettled).toHaveBeenCalledTimes(2);
  });

  it("Should signal one ended turn once when another read still shows it running", async () => {
    const { onSettled, start, list, detail } = twoReads();
    await list("t1", 12);
    await detail("t1", 12);
    start();
    await detail(null, 20);
    expect(onSettled).toHaveBeenCalledTimes(1);
    // The list was asked before the end, and answers now.
    await list("t1", 15);
    await list(null, 20);
    expect(onSettled).toHaveBeenCalledTimes(1);
    await list("t2", 30);
    await detail(null, 40);
    expect(onSettled).toHaveBeenCalledTimes(2);
  });

  it("Should signal the end that only a new read reports", async () => {
    const { onSettled, start, list, detail } = twoReads();
    await detail("t1", 12);
    start();
    await list(null, 20);
    expect(onSettled).toHaveBeenCalledTimes(1);
  });
});

describe("useSessionChanges", () => {
  // UT-058. Invariant: a stale detail read refetches the summary once and redraws; a second
  // consecutive stale read stops at "Couldn't refresh · Retry" without looping.
  it("Should refetch once on a stale patch and stop at a retry state on the second", async () => {
    const sessionId = "sess-stale-fence";
    vi.mocked(getSessionChanges)
      .mockResolvedValueOnce(changesSummary(["a.go"]))
      .mockResolvedValue(changesSummary(["a.go"], { revision: "sha256:r2" }));
    vi.mocked(getSessionChangePatches).mockRejectedValue(
      new SessionChangesApiError("changes moved", 409, "changes_stale")
    );
    const reloadItems = vi.fn();
    const { result } = renderHook(
      () =>
        useSessionChanges({
          workspaceId: WORKSPACE_ID,
          sessionId,
          revealed: new Set(),
          reloadItems,
        }),
      { wrapper: createWrapper(newQueryClient()) }
    );
    await waitFor(() => expect(result.current.summary?.revision).toBe("sha256:r1"));

    const first = sessionChangeItems(result.current.summary!, {
      revealed: new Set(),
      collapsed: {},
    });
    await expect(result.current.loadPatch(first[0]!)).rejects.toThrow("changes moved");
    await waitFor(() => expect(result.current.summary?.revision).toBe("sha256:r2"));
    expect(getSessionChanges).toHaveBeenCalledTimes(2);
    await waitFor(() => expect(reloadItems).toHaveBeenCalledWith(["a.go"]));
    expect(result.current.refreshFailed).toBe(false);

    const second = sessionChangeItems(result.current.summary!, {
      revealed: new Set(),
      collapsed: {},
    });
    await expect(result.current.loadPatch(second[0]!)).rejects.toThrow("changes moved");
    await waitFor(() => expect(result.current.refreshFailed).toBe(true));
    expect(getSessionChanges).toHaveBeenCalledTimes(2);
  });
});

describe("changed-file routing", () => {
  it("Should distinguish matching filenames and target the correct list in each window", async () => {
    const user = userEvent.setup();
    const onOpenFile = vi.fn();
    const name = "session-environment-materialization.integration.test.tsx";
    const row: SessionChangedFilesRow = {
      kind: "changed-files",
      id: "turn-1",
      expanded: true,
      additions: 12,
      deletions: 2,
      files: [
        { path: `session/${name}`, additions: 1, deletions: 0 },
        { path: `worktree/${name}`, additions: 4, deletions: 2 },
        ...Array.from({ length: 7 }, (_, index) => ({
          path: `file-${index}.ts`,
          additions: 1,
          deletions: 0,
        })),
      ],
    };
    render(
      <>
        <SessionChangedFilesRowView row={row} onToggle={vi.fn()} onOpenFile={onOpenFile} />
        <SessionChangedFilesRowView row={row} onToggle={vi.fn()} />
      </>
    );

    const windows = screen.getAllByTestId("changed-files-row");
    for (const rollup of windows) {
      const view = within(rollup);
      const trigger = view.getByRole("button", { name: /Edited 9 files/ });
      const list = view.getByTestId("changed-files-list");
      expect(document.getElementById(trigger.getAttribute("aria-controls")!)).toBe(list);
      const rows = view.getAllByTestId("changed-file-row");
      expect(rows).toHaveLength(8);
      expect(rows[0]).toHaveTextContent(`session/${name}`);
      expect(rows[1]).toHaveTextContent(`worktree/${name}`);
      expect(view.getByText("+1 more")).toBeVisible();
    }
    const first = within(windows[0]!);
    const session = first.getByRole("button", { name: `Review changes in ${name} (session/)` });
    const worktree = first.getByRole("button", { name: `Review changes in ${name} (worktree/)` });
    expect(worktree).toHaveAccessibleDescription(/\+4\s*−2/);
    session.focus();
    await user.tab();
    expect(worktree).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(onOpenFile).toHaveBeenCalledWith(`worktree/${name}`);
    expect(within(windows[1]!).getAllByRole("button")).toHaveLength(1);
  });

  // UT-053. Invariant: a turn's changed-file row opens Changes focused on a listed file, and
  // falls back to the project's Files window at the path when the summary doesn't list it.
  it("Should focus a listed file in Changes and open the Files window for an unlisted one", async () => {
    const sessionId = "sess-changed-file-route";
    vi.mocked(getSessionChanges).mockResolvedValue(changesSummary(["a.go", "b.go"]));
    const onOpenFile = (path: string) => requestSessionReviewChanges(sessionId, { path });
    const files = [
      { path: "b.go", additions: 1, deletions: 0 },
      { path: "missing.go", additions: 2, deletions: 0 },
    ];
    render(
      <SessionChangedFilesRowView
        row={
          {
            kind: "changed-files",
            id: "turn-1",
            files,
            additions: 3,
            deletions: 0,
            expanded: true,
          } as never
        }
        onToggle={() => undefined}
        onOpenFile={onOpenFile}
      />
    );
    fireEvent.click(screen.getByRole("button", { name: "Review changes in b.go" }));

    expect(sessionRightRegion(sessionId).kind).toBe("review");
    const userOpen = vi.fn(async () => undefined);
    const shell = { coordinator: { userOpen } } as unknown as OsShellHandle;
    const queryClient = newQueryClient();
    queryClient.setQueryData(sessionKeys.detail(WORKSPACE_ID, sessionId), {
      id: sessionId,
      workspace_id: WORKSPACE_ID,
      working_dir: "/repo",
    });
    const { result } = renderHook(
      () => {
        const review = useSessionReviewPanelState(sessionId);
        return useSessionChangesView({
          workspaceId: WORKSPACE_ID,
          sessionId,
          review,
          rootRef: { current: null },
          diffRef: { current: null },
        });
      },
      {
        wrapper: ({ children }) => (
          <QueryClientProvider client={queryClient}>
            <OsShellContext value={shell}>{children}</OsShellContext>
          </QueryClientProvider>
        ),
      }
    );
    await waitFor(() => expect(result.current.selectedPath).toBe("b.go"));

    fireEvent.click(screen.getByRole("button", { name: "Review changes in missing.go" }));
    await waitFor(() =>
      expect(userOpen).toHaveBeenCalledWith(
        expect.objectContaining({ app: "files", instanceKey: WORKSPACE_ID })
      )
    );
    expect(filesAppRequestTarget(WORKSPACE_ID)).toMatchObject({
      kind: "file",
      path: "missing.go",
    });
  });
});

describe("useSessionChangeSelection", () => {
  // Invariant: a changed-file click's focus scrolls the diff to that file even when the owner
  // re-renders (a fresh Files-window callback) before the scroll's animation frame runs.
  it("Should still scroll to the focused file when it re-renders before the next frame", async () => {
    const summary = changesSummary(["a.go", "b.go"]);
    const items = sessionChangeItems(summary, { revealed: new Set(), collapsed: {} });
    const scrollToItem = vi.fn();
    const diffRef = { current: { scrollToItem } as unknown as DiffViewerHandle };
    const focus = { path: "b.go", nonce: 1 };
    const { rerender } = renderHook(
      ({ openInFiles }) =>
        useSessionChangeSelection({ summary, items, large: false, focus, diffRef, openInFiles }),
      { initialProps: { openInFiles: vi.fn() } }
    );
    rerender({ openInFiles: vi.fn() });
    await waitFor(() => expect(scrollToItem).toHaveBeenCalledWith("b.go"));
  });
});

describe("SessionChangesTab", () => {
  it("Should explain partial counts by keyboard and touch without leaving Changes", async () => {
    const user = userEvent.setup();
    vi.mocked(getSessionChanges).mockResolvedValue(
      changesSummary(["a.go"], {
        totals: { files: 1, additions: 12, deletions: 3, partial: true },
      })
    );
    mockPatches();
    renderChangesTab("sess-partial-totals");
    const help = await screen.findByRole("button", { name: "About partial totals" });
    expect(screen.getByTestId("changes-totals")).toHaveTextContent("+12+−3+");
    const caveat = /these totals are a lower bound/i;
    screen.getByTestId("changes-scope").focus();
    await user.tab();
    expect(help).toHaveFocus();
    await waitFor(() => expect(screen.getByText(caveat)).toBeVisible());
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByText(caveat)).not.toBeInTheDocument());
    expect(help).toHaveFocus();

    await user.tab();
    await user.pointer({ keys: "[TouchA]", target: help });
    await waitFor(() => expect(screen.getByText(caveat)).toBeVisible());
    await user.click(screen.getByTestId("changes-totals"));
    await waitFor(() => expect(screen.queryByText(caveat)).not.toBeInTheDocument());
    expect(screen.getByTestId("session-changes-tab")).toBeInTheDocument();
  });

  it("Should skip the totals when every file was counted", async () => {
    const user = userEvent.setup();
    vi.mocked(getSessionChanges).mockResolvedValue(changesSummary(["a.go"]));
    mockPatches();
    renderChangesTab("sess-complete-totals");
    await screen.findByTestId("changes-totals");
    screen.getByTestId("changes-scope").focus();
    await user.tab();
    expect(screen.getByTestId("changes-base-selector")).toHaveFocus();
  });

  // US-009.AC-1/EC-2. Invariant: `]` steps to the next file, `[` back, and on the last file
  // Next is disabled and `]` stays put.
  it("Should step files with the bracket keys and stop at the last file", async () => {
    const sessionId = "sess-bracket-step";
    vi.mocked(getSessionChanges).mockResolvedValue(
      changesSummary(["a.go", "b.go", "c.go"], {
        totals: { files: 3, additions: 20_001, deletions: 0 },
      })
    );
    mockPatches();
    renderChangesTab(sessionId);
    const position = await screen.findByTestId("changes-large-position");
    const tab = screen.getByTestId("session-changes-tab");
    expect(position).toHaveTextContent("1 of 3");

    fireEvent.keyDown(tab, { key: "]" });
    expect(position).toHaveTextContent("2 of 3");
    fireEvent.keyDown(tab, { key: "[" });
    expect(position).toHaveTextContent("1 of 3");
    fireEvent.keyDown(tab, { key: "]" });
    fireEvent.keyDown(tab, { key: "]" });
    expect(position).toHaveTextContent("3 of 3");
    expect(screen.getByTestId("changes-next-file")).toBeDisabled();
    fireEvent.keyDown(tab, { key: "]" });
    expect(position).toHaveTextContent("3 of 3");
  });

  // US-007.AC-5. Invariant: Alt+S flips the persisted split/unified mode, except while typing
  // in a text field.
  it("Should toggle the persisted diff mode with Alt+S outside text fields", async () => {
    const sessionId = "sess-alt-s";
    vi.mocked(getSessionChanges).mockResolvedValue(changesSummary(["a.go"]));
    mockPatches();
    renderChangesTab(sessionId);
    const viewer = await screen.findByTestId("changes-diff-list");
    const tab = screen.getByTestId("session-changes-tab");

    fireEvent.keyDown(tab, { altKey: true, code: "KeyS" });
    expect(reviewPreference(sessionId)?.diffMode).toBe("split");
    expect(viewer).toHaveAttribute("data-mode", "split");

    fireEvent.keyDown(screen.getByLabelText("Filter changed files"), {
      altKey: true,
      code: "KeyS",
    });
    expect(reviewPreference(sessionId)?.diffMode).toBe("split");

    fireEvent.keyDown(tab, { altKey: true, code: "KeyS" });
    expect(reviewPreference(sessionId)?.diffMode).toBe("unified");
  });

  // US-007.AC-5. Invariant: a narrow session window is always unified; Alt+S leaves the
  // persisted mode alone there.
  it("Should ignore Alt+S in a narrow session window", async () => {
    vi.stubGlobal("ResizeObserver", NarrowResizeObserver);
    const sessionId = "sess-alt-s-narrow";
    vi.mocked(getSessionChanges).mockResolvedValue(changesSummary(["a.go"]));
    mockPatches();
    renderChangesTab(sessionId);
    const viewer = await screen.findByTestId("changes-diff-list");

    fireEvent.keyDown(screen.getByTestId("session-changes-tab"), { altKey: true, code: "KeyS" });
    expect(reviewPreference(sessionId)?.diffMode).toBeUndefined();
    expect(viewer).toHaveAttribute("data-mode", "unified");
  });

  // Invariant: a refresh loads the patches that can be different. A commit moves HEAD and the
  // summary revision, not the diff of a file against the merge base.
  it("Should keep the diff of an unchanged file when a commit moves the revision", async () => {
    giveDiffListHeight();
    vi.mocked(getSessionChanges)
      .mockResolvedValueOnce(changesSummary(["a.go"]))
      .mockResolvedValue(
        changesSummary(["a.go", "b.go"], {
          head: { branch: "feat/x", sha: "99aa00bb11cc" },
          revision: "sha256:r2",
        })
      );
    mockPatches();
    renderChangesTab("sess-commit-refresh");
    await waitFor(() => expect(expandControls("a.go")).toBeGreaterThan(0));

    fireEvent.click(screen.getByTestId("changes-refresh"));
    await waitFor(() => expect(expandControls("b.go")).toBeGreaterThan(0));
    const requested = vi
      .mocked(getSessionChangePatches)
      .mock.calls.flatMap(([, targets]) => targets.map(target => target.path));
    expect(requested).toEqual(["a.go", "b.go"]);
  });

  // Invariant: a diff on screen belongs to the comparison that the header names. The cached summary
  // of another scope draws at once, and the diff of the old scope does not wait under it.
  it("Should drop the diff of the previous scope while the new one loads", async () => {
    const sessionId = "sess-scope-switch";
    const showScope = (scope: "branch" | "uncommitted") =>
      sessionRightRegionStore.trigger.reviewPreferenceChanged({ sessionId, patch: { scope } });
    showScope("branch");
    vi.mocked(getSessionChanges).mockImplementation(async request =>
      request.scope === "uncommitted"
        ? changesSummary(["a.go"], {
            scope: "uncommitted",
            base: { ref: "", source: "", merge_base_sha: "c2d1da2e4f00" },
            revision: "sha256:u1",
          })
        : changesSummary(["a.go"])
    );
    mockPatches();
    renderChangesTab(sessionId);
    await waitFor(() => expect(expandControls("a.go")).toBeGreaterThan(0));
    act(() => showScope("uncommitted"));
    await waitFor(() => expect(getSessionChangePatches).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(expandControls("a.go")).toBeGreaterThan(0));

    vi.mocked(getSessionChangePatches).mockReturnValue(new Promise(() => undefined));
    act(() => showScope("branch"));
    await waitFor(() => expect(getSessionChangePatches).toHaveBeenCalledTimes(3));
    expect(await screen.findByTestId("changes-file-header")).toHaveAttribute("data-path", "a.go");
    expect(expandControls("a.go")).toBe(0);
  });

  // US-010.AC-3. Invariant: one stale read heals by itself. The files that failed are read again
  // under the fresh summary, never under the revision that was refused.
  it("Should draw a file whose first read was stale without a refresh warning", async () => {
    vi.mocked(getSessionChanges)
      .mockResolvedValueOnce(changesSummary(["a.go"]))
      .mockResolvedValue(changesSummary(["a.go"], { revision: "sha256:r2" }));
    mockPatches({ staleRevision: "sha256:r1" });
    renderChangesTab("sess-stale-heals");

    await waitFor(() => expect(expandControls("a.go")).toBeGreaterThan(0));
    expect(screen.queryByTestId("changes-refresh-failed")).not.toBeInTheDocument();
    expect(getSessionChanges).toHaveBeenCalledTimes(2);
    expect(getSessionChangePatches).toHaveBeenCalledTimes(2);
  });

  // US-007.EC-5. Invariant: when the daemon refuses a file's full contents as too large, the
  // expand control goes away and the header says "File too large to expand".
  it("Should drop the expand control and say why when a file is too large to expand", async () => {
    const sessionId = "sess-too-large-expand";
    vi.mocked(getSessionChanges).mockResolvedValue(changesSummary(["big.go"]));
    mockPatches();
    vi.mocked(getSessionChangeContents).mockRejectedValue(
      new SessionChangesApiError("file is too large to expand", 422, "too_large_to_expand")
    );
    vi.spyOn(console, "error").mockImplementation(() => undefined);
    renderChangesTab(sessionId);
    await waitFor(() => expect(expandControls("big.go")).toBeGreaterThan(0));

    const header = screen.getByTestId("changes-file-header");
    const expand = header
      .closest("diffs-container")!
      .shadowRoot!.querySelector<HTMLElement>("[data-expand-button]")!;
    fireEvent.click(expand);

    await waitFor(() => expect(getSessionChangeContents).toHaveBeenCalledTimes(1));
    expect(await screen.findByText("File too large to expand")).toBeInTheDocument();
    await waitFor(() => expect(expandControls("big.go")).toBe(0));
  });

  // US-008.EC-1. Invariant: a persisted base that no longer exists is dropped back to the
  // default base with a notice, so later reads stop asking for it.
  it("Should fall back to the default base when the persisted base is gone", async () => {
    const sessionId = "sess-missing-base";
    sessionRightRegionStore.trigger.reviewPreferenceChanged({
      sessionId,
      patch: { scope: "branch", base: "origin/release-1" },
    });
    vi.mocked(getSessionChanges).mockImplementation(async request => {
      if (request.base === "origin/release-1") {
        throw new SessionChangesApiError("base ref not found", 409, "base_not_found");
      }
      return changesSummary(["a.go"]);
    });
    mockPatches();
    renderChangesTab(sessionId);

    expect(await screen.findByTestId("changes-base-fallback")).toHaveTextContent(
      "Base origin/release-1 no longer exists. Showing changes against the default base."
    );
    expect(reviewPreference(sessionId)?.base).toBeUndefined();
    expect(vi.mocked(getSessionChanges).mock.lastCall?.[0].base).toBeUndefined();
    expect(await screen.findByTestId("changes-tree")).toHaveAttribute("data-file-count", "1");
  });
});
