import { createElement, useLayoutEffect, type ReactNode } from "react";
import { act, renderHook } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { primarySessionFixture } from "../../testing";
import type { SessionPayload } from "../../types";
import type { SessionListShelf } from "../../lib/session-list-shelf";
import { parseSessionRowKey, withSessionComputer, sessionRowKey } from "../../lib/session-row-ref";
import type { SubagentView } from "../../components/subagents/types";
import { SessionSubagentActionsContext } from "../../contexts/session-subagent-actions-context-value";
import { subagentSelectionKey, type SubagentSelectionEntry } from "../../lib/subagent-selection";
import { subagentSelectionRegistryLogic } from "../../stores/subagent-selection-registry-store";
import { sessionSelectionCounts, useSessionSelection } from "../use-session-selection";
import { useSubagentBranchVerbs } from "../use-subagent-branch-verbs";

// Invariant: selection belongs to one list identity and ranges use only rendered order.
// Owner: useSessionSelection; no existing hook suite owns this interaction state.
describe("useSessionSelection", () => {
  it("toggles an ordered set and leaves selection mode on the last uncheck", () => {
    const { result } = renderHook(() => useSessionSelection("workspace", "active"));
    act(() => result.current.toggle("b"));
    act(() => result.current.toggle("a"));
    expect(result.current.selectedIds).toEqual(["b", "a"]);
    act(() => result.current.toggle("b"));
    act(() => result.current.toggle("a"));
    expect(result.current.mode).toBe(false);
  });

  it("extends from the anchor across visible roots and children in either direction", () => {
    const { result } = renderHook(() => useSessionSelection("workspace", "active"));
    act(() => result.current.toggle("root-2"));
    act(() => result.current.toggleRange("child", ["root-1", "child", "root-2"]));
    expect(result.current.selectedIds).toEqual(["root-2", "child"]);
    expect(result.current.anchorId).toBe("root-2");
    act(() => result.current.toggleRange("root-1", ["root-1", "root-2"]));
    expect(result.current.selectedIds).toEqual(["root-2", "child", "root-1"]);
    act(() => result.current.toggleRange("absent", ["root-1", "root-2"]));
    expect(result.current.selectedIds).toHaveLength(3);
  });

  it("selects visible rows without losing hidden selection, prunes removed ids, and clears", () => {
    const { result } = renderHook(() => useSessionSelection("workspace", "active"));
    act(() => result.current.toggle("hidden"));
    act(() => result.current.selectAll(["a", "b", "a"]));
    expect(result.current.selectedIds).toEqual(["hidden", "a", "b"]);
    act(() => result.current.prune(["a", "b"]));
    expect(result.current.selectedIds).toEqual(["a", "b"]);
    expect(result.current.anchorId).toBeNull();
    act(() => result.current.clear());
    expect(result.current.selectedIds).toEqual([]);
  });

  it("exposes only current catalog members before passive pruning runs", () => {
    const onCommit = vi.fn();
    const sessions = [{ ...primarySessionFixture, id: "a" }];
    const { result, rerender } = renderHook(
      ({ catalog }) => {
        const selection = useSessionSelection("workspace", "active", catalog);
        useLayoutEffect(() => {
          onCommit({
            selectedIds: selection.selectedIds,
            anchorId: selection.anchorId,
            mode: selection.mode,
          });
        });
        return selection;
      },
      { initialProps: { catalog: sessions } }
    );
    act(() => result.current.toggle("a"));
    expect(result.current.mode).toBe(true);
    onCommit.mockClear();
    rerender({ catalog: [] });
    expect(onCommit).toHaveBeenCalled();
    for (const [snapshot] of onCommit.mock.calls) {
      expect(snapshot).toEqual({ selectedIds: [], anchorId: null, mode: false });
    }
  });

  it("clears on scope or shelf (archive, Later) changes and isolates list instances", () => {
    const { result, rerender } = renderHook(
      ({ scope, shelf }) => useSessionSelection(scope, shelf),
      { initialProps: { scope: "workspace", shelf: "active" as SessionListShelf } }
    );
    const other = renderHook(() => useSessionSelection("workspace", "active"));
    act(() => result.current.toggle("a"));
    rerender({ scope: "workspace", shelf: "active" as SessionListShelf });
    expect(result.current.mode).toBe(true);
    expect(other.result.current.mode).toBe(false);
    rerender({ scope: "all-workspaces", shelf: "active" });
    expect(result.current.mode).toBe(false);
    act(() => result.current.toggle("a"));
    rerender({ scope: "all-workspaces", shelf: "archive" });
    expect(result.current.mode).toBe(false);
    act(() => result.current.toggle("a"));
    rerender({ scope: "all-workspaces", shelf: "later" });
    expect(result.current.mode).toBe(false);
  });

  it("derives eligible subsets from runtime state and counts hidden selections", () => {
    const sessions = [
      { ...primarySessionFixture, id: "active", state: "active" as const, archived_at: null },
      { ...primarySessionFixture, id: "starting", state: "starting" as const, archived_at: null },
      { ...primarySessionFixture, id: "stopped", state: "stopped" as const, archived_at: null },
      {
        ...primarySessionFixture,
        id: "archived",
        state: "stopped" as const,
        archived_at: "2026-09-11",
      },
      {
        ...primarySessionFixture,
        id: "parked",
        state: "stopped" as const,
        archived_at: null,
        later: { parked_at: "2026-09-10T10:00:00Z", pending_messages: 0 },
      },
    ];
    expect(sessionSelectionCounts(sessions, ["active", "stopped"])).toEqual({
      stoppable: 2,
      // Live sessions archive too: the daemon stops them first.
      archivable: 4,
      archivableLive: 2,
      unarchivable: 1,
      // A parked session is already in Later; an archived one has left the flow.
      laterable: 3,
      backFromLaterable: 1,
      hiddenByFilter: 3,
    });
  });

  // Invariant: a settled subagent session archives on its own; a working or still starting one
  // follows its parent (the daemon refuses it); an archived one counts as unarchivable.
  // Owner: sessionSelectionCounts.
  it("Should count settled subagent sessions as archivable and archived ones as unarchivable", () => {
    const subagent = (id: string, patch: Partial<SessionPayload>): SessionPayload => ({
      ...primarySessionFixture,
      id,
      archived_at: null,
      lineage: { parent_session_id: "parent", spawn_role: "subagent" } as SessionPayload["lineage"],
      ...patch,
    });
    const sessions = [
      subagent("settled", { state: "stopped" }),
      subagent("working", {
        state: "active",
        activity: { turn_id: "turn-1" } as SessionPayload["activity"],
      }),
      subagent("archived", { state: "stopped", archived_at: "2026-12-01" }),
      subagent("starting", { state: "starting" }),
    ];
    expect(sessionSelectionCounts(sessions, [])).toMatchObject({
      archivable: 1,
      unarchivable: 1,
    });
  });

  // Invariant: subagent rows are not catalog sessions, so catalog pruning keeps a subagent key
  // while its row is still on the rail and drops it once the row leaves. Owner:
  // useSessionSelection.
  it("Should keep selected subagent keys past catalog pruning while their rows remain", () => {
    const subagentKey = "subagent\u0001local\u0001parent\u0001sub-1";
    const onRail = new Set([subagentKey]);
    const catalog = [{ ...primarySessionFixture, id: "a" }];
    const { result, rerender } = renderHook(
      ({ sessions }) =>
        useSessionSelection("workspace", "active", sessions, undefined, key => onRail.has(key)),
      { initialProps: { sessions: catalog } }
    );
    act(() => result.current.toggle(subagentKey));
    act(() => result.current.toggle("a"));
    rerender({ sessions: [] });
    expect(result.current.selectedIds).toEqual([subagentKey]);
    onRail.clear();
    rerender({ sessions: [] });
    expect(result.current.selectedIds).toEqual([]);
  });

  it("Should key selection by (computerId, sessionId) so identical session ids on two computers never collide (T-F2)", () => {
    const localSession = { ...primarySessionFixture, id: "sess-shared" };
    const remoteSession = withSessionComputer(
      { ...primarySessionFixture, id: "sess-shared" },
      "cmp_devbox"
    );
    const localKey = sessionRowKey({ computerId: "local", sessionId: "sess-shared" });
    const remoteKey = sessionRowKey({ computerId: "cmp_devbox", sessionId: "sess-shared" });
    expect(localKey).not.toBe(remoteKey);
    expect(parseSessionRowKey(localKey)).toEqual({ computerId: "local", sessionId: "sess-shared" });
    expect(parseSessionRowKey(remoteKey)).toEqual({
      computerId: "cmp_devbox",
      sessionId: "sess-shared",
    });

    const { result, rerender } = renderHook(
      ({ catalog }) => useSessionSelection("workspace", "active", catalog),
      { initialProps: { catalog: [localSession, remoteSession] } }
    );
    act(() => result.current.toggle(remoteKey));
    expect(result.current.selectedIds).toEqual([remoteKey]);
    rerender({ catalog: [localSession] });
    expect(result.current.selectedIds).toEqual([]);
  });
});

// Invariant: the registry holds what the rail shows. A row an open branch stops showing left its
// roster from outside this window, so it leaves the selection; a folded branch keeps its rows.
// Owner: the rail's subagent selection registry, read by useSessionSelection's `keepSubagent`.
describe("subagentSelectionRegistryLogic", () => {
  const entry = (id: string): SubagentSelectionEntry => ({
    key: `subagent\u0001local\u0001parent\u0001${id}`,
    subagent: { id, status: "completed" } as SubagentView,
    scope: { workspaceId: "ws", sessionId: "parent", profile: "default" },
  });

  it("Should drop a row its open branch stops showing and keep a folded branch's rows", () => {
    const registry = subagentSelectionRegistryLogic.createStore();
    const [first, second] = [entry("sub-1"), entry("sub-2")];
    registry.trigger.published({ parentKey: "parent", entries: [first, second], complete: true });
    const { result, rerender } = renderHook(() =>
      useSessionSelection(
        "workspace",
        "active",
        [],
        undefined,
        key => key in registry.getSnapshot().context.entries
      )
    );
    act(() => result.current.toggle(first.key));
    act(() => result.current.toggle(second.key));

    registry.trigger.published({ parentKey: "parent", entries: [second], complete: true });
    rerender();
    expect(Object.keys(registry.getSnapshot().context.entries)).toEqual([second.key]);
    expect(result.current.selectedIds).toEqual([second.key]);

    // A fold withdraws the branch; a remount that shows fewer rows drops nothing.
    registry.trigger.left({ parentKey: "parent" });
    registry.trigger.published({ parentKey: "parent", entries: [], complete: true });
    rerender();
    expect(result.current.selectedIds).toEqual([second.key]);
  });

  // Invariant: only a branch with its whole roster read drops a row it stops showing. Rows a
  // partial or failed read omits stay selected until a complete roster read settles them.
  it("Should keep rows a partial branch read omits and drop them once the read is complete", () => {
    const registry = subagentSelectionRegistryLogic.createStore();
    const [first, second] = [entry("sub-1"), entry("sub-2")];
    registry.trigger.published({ parentKey: "parent", entries: [first, second], complete: true });

    registry.trigger.published({ parentKey: "parent", entries: [second], complete: false });
    expect(Object.keys(registry.getSnapshot().context.entries)).toEqual([first.key, second.key]);
    // The complete read that follows names what the parent still holds.
    registry.trigger.published({ parentKey: "parent", entries: [second], complete: true });
    registry.trigger.rosterRead({ parentKey: "parent", keys: [second.key] });
    expect(Object.keys(registry.getSnapshot().context.entries)).toEqual([second.key]);
  });

  // Invariant: a complete roster read is authoritative. A retained row it no longer names was
  // deleted or archived elsewhere (even while folded), so it leaves the selection; another
  // parent's read drops nothing.
  it("Should drop a retained row that a complete roster read no longer names", () => {
    const registry = subagentSelectionRegistryLogic.createStore();
    const [first, second] = [entry("sub-1"), entry("sub-2")];
    registry.trigger.published({ parentKey: "parent", entries: [first, second], complete: true });
    registry.trigger.left({ parentKey: "parent" });

    registry.trigger.rosterRead({ parentKey: "other", keys: [] });
    expect(Object.keys(registry.getSnapshot().context.entries)).toEqual([first.key, second.key]);
    registry.trigger.rosterRead({ parentKey: "parent", keys: [first.key] });
    expect(Object.keys(registry.getSnapshot().context.entries)).toEqual([first.key]);
  });

  // Invariant: a branch's complete roster read reaches the registry with whole selection keys. A
  // selected subagent the roster still lists stays selected; one it no longer lists leaves.
  // Owner: useSubagentBranchVerbs over the registry, read back through useSessionSelection.
  it("Should keep a listed subagent selected and drop an unlisted one after a complete roster read", () => {
    const registry = subagentSelectionRegistryLogic.createStore();
    const view = (id: string) => ({ id, status: "completed", origin: "delegated" }) as SubagentView;
    const rows = [view("sub-1"), view("sub-2")];
    const [listed, unlisted] = ["sub-1", "sub-2"].map(id =>
      subagentSelectionKey({ sessionId: "parent" }, id)
    );
    const actions = { openDelete: vi.fn(), stop: vi.fn(), openRename: vi.fn(), act: vi.fn() };
    const wrapper = ({ children }: { children: ReactNode }) =>
      createElement(SessionSubagentActionsContext.Provider, { value: actions }, children);
    const { result, rerender } = renderHook(
      ({ roster }: { roster: readonly SubagentView[] | null }) => {
        const selection = useSessionSelection(
          "workspace",
          "active",
          [],
          undefined,
          key => key in registry.getSnapshot().context.entries
        );
        useSubagentBranchVerbs({
          workspaceId: "ws",
          sessionId: "parent",
          profile: "default",
          canOperate: true,
          rows,
          roster,
          selection: {
            selectedIds: new Set(selection.selectedIds),
            mode: selection.mode,
            toggle: selection.toggle,
            toggleRange: id => selection.toggleRange(id, []),
            selectOnly: selection.selectOnly,
            subagentRegistry: registry,
          },
        });
        return selection;
      },
      { initialProps: { roster: null as readonly SubagentView[] | null }, wrapper }
    );
    act(() => result.current.toggle(listed!));
    act(() => result.current.toggle(unlisted!));
    expect(result.current.selectedIds).toEqual([listed, unlisted]);

    rerender({ roster: [rows[0]!] });
    rerender({ roster: [rows[0]!] });
    expect(Object.keys(registry.getSnapshot().context.entries)).toEqual([listed]);
    expect(result.current.selectedIds).toEqual([listed]);
  });
});
