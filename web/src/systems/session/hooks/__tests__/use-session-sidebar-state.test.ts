// Suite: session-window sessions rail state (open/closed, width, folder, thread branch, and group collapse)
// Invariant: rail state is owned per window scope — two session windows never
// share a toggle, a fold (thread, folder, or group-by group), or a width; a
// window without its own entry starts from the last-used (shell) state; a
// persisted entry survives a reload; a width stays
// within bounds and a reset follows the default again; closed windows' entries
// are pruned only by the workspace/profile snapshot that listed them, so a
// switch away and back keeps them; every older global blob (including one
// written before widths existed) upgrades into the shell scope without loss,
// and a pre-default blob's incidental `open: false` never masks the default.
// A thread branch shows one list: opening its subagents folds its children,
// and a stored blob without subagent flags reads as every subagent list closed.
// The List | Kanban view and the board's "Hide child sessions" filter are
// window-only (UT-067): they survive a reload but never seed another window.
// The board's column folds (#1075) are window-only too: one fold per column id
// survives a reload and an expand drops it.
// The board's session drawer width (#1052) is per window and survives a reload; the last
// width dragged seeds windows that never chose one, it clamps into bounds, and a blob
// written before drawers existed reads the default.
// Sort and Group by (#952) are one per-window choice shared by that window's
// List and Kanban: they survive the view toggle and a reload, two windows stay
// independent, and a window that never chose follows the daemon's
// `shell.sessions` value, which the web never writes.
// "Show empty projects" (#1085) is rail state: per window, survives a reload,
// seeds new windows with the last choice, and an entry stored before it existed
// reads as off.
// The list's shelf (active, archive, or Later; #1706) is per window and survives the remount a
// session selection causes, but is never persisted: a reload and a new window start active; a
// closed window's shelf is pruned with its rail entry.
// The Filter (type, agent, model, project, automation runs) is per window and survives a reload.
// An entry written before it existed keeps its "Show automation runs" choice as the Automation runs
// filter, and a facet saved without values reads as no facet.
// Boundary IN: useSessionSidebarState + its persisted store + window.localStorage.
// Boundary OUT: SessionSidebar layout, topbar toggle chrome, the session list query.

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { flushStorage, rehydrateStore } from "@xstate/store/persist";
import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi, type MockInstance } from "vitest";

import { WindowScopeContext } from "@/hooks/use-window-scope";

import { sessionLabelFoldKey, sessionLabelViewKey } from "../../lib/session-labels-view-state";
import { sessionListLabelFold } from "../../lib/session-list-label-sections-helpers";
import { sessionListShelfStore } from "../../lib/session-list-shelf";
import { sessionWindowSearchStore } from "../../lib/session-window-search";
import {
  pruneSessionSidebarScopes,
  resolveSessionWindowOrder,
  sessionSidebarStore,
  useSessionSidebarState,
} from "../use-session-sidebar-state";
import { useSessionWindowOrder } from "../use-session-window-order";
import {
  useSessionBoardColumnFolds,
  useSessionWindowViewState,
} from "../use-session-window-view-state";

const STORAGE_KEY = "compozy:session:sidebar:v1";
const WINDOW_ONE = "win_one";
const WINDOW_TWO = "win_two";
const PARTITION_A = "ws_a\u0000default";
const PARTITION_B = "ws_b\u0000default";

function resetSidebarStores() {
  cleanup();
  sessionSidebarStore.trigger.stateReset();
  const shelfScopes = Object.keys(sessionListShelfStore.getSnapshot().context.byScope);
  if (shelfScopes.length > 0) {
    sessionListShelfStore.trigger.scopesReleased({ scopeIds: shelfScopes });
  }
  const searchScopes = Object.keys(sessionWindowSearchStore.getSnapshot().context.byScope);
  sessionWindowSearchStore.trigger.scopesReleased({ scopeIds: searchScopes });
}

/** A reload: clears in-memory stores without wiping storage, then rehydrates from localStorage. */
async function reloadSidebarState() {
  void flushStorage(sessionSidebarStore);
  resetSidebarStores();
  await act(async () => {
    await rehydrateStore(sessionSidebarStore);
  });
}

/** Renders the hook as a component inside one window (or the shell when `null`). */
function renderInScopeMounted(scopeId: string | null) {
  const wrapper = ({ children }: { children: ReactNode }) =>
    createElement(WindowScopeContext, { value: scopeId }, children);
  return renderHook(() => useSessionSidebarState(), { wrapper });
}

function renderInScope(scopeId: string | null) {
  return renderInScopeMounted(scopeId).result;
}

function renderView(scopeId: string) {
  return renderHook(() => useSessionWindowViewState(), {
    wrapper: ({ children }: { children: ReactNode }) =>
      createElement(WindowScopeContext, { value: scopeId }, children),
  }).result;
}

function renderFolds(scopeId: string) {
  return renderHook(() => useSessionBoardColumnFolds(), {
    wrapper: ({ children }: { children: ReactNode }) =>
      createElement(WindowScopeContext, { value: scopeId }, children),
  }).result;
}

function persistedContext() {
  return JSON.parse(window.localStorage.getItem(STORAGE_KEY) ?? "{}").context;
}

beforeEach(() => {
  window.localStorage.clear();
  resetSidebarStores();
});

afterEach(() => {
  resetSidebarStores();
  window.localStorage.clear();
});

describe("useSessionSidebarState", () => {
  it("Should open the rail when no preference is stored", () => {
    const result = renderInScope(WINDOW_ONE);
    expect(result.current.open).toBe(true);
    expect(result.current.collapsedThreadIds).toEqual([]);
    expect(result.current.collapsedFolderIds).toEqual([]);
  });

  it("Should show one branch list at a time and remember it across a reload", async () => {
    const result = renderInScope(WINDOW_ONE);
    expect(result.current.subagentThreadIds).toEqual([]);

    act(() => {
      result.current.setThreadBranch("sess_root", "subagents");
    });
    expect(result.current).toMatchObject({
      collapsedThreadIds: ["sess_root"],
      subagentThreadIds: ["sess_root"],
    });

    act(() => {
      result.current.setThreadBranch("sess_root", "children");
    });
    expect(result.current).toMatchObject({ collapsedThreadIds: [], subagentThreadIds: [] });
    // A closed subagent list is the default, so nothing of it is stored.
    expect(persistedContext().byScope[WINDOW_ONE].subagentThreads).toEqual({});

    act(() => {
      result.current.setThreadBranch("sess_other", "subagents");
      result.current.setThreadBranch("sess_root", null);
    });
    await reloadSidebarState();
    expect(renderInScope(WINDOW_ONE).current).toMatchObject({
      collapsedThreadIds: ["sess_root", "sess_other"],
      subagentThreadIds: ["sess_other"],
    });
  });

  it("Should keep a closed rail closed across a reload once the operator closed it", async () => {
    const result = renderInScope(WINDOW_ONE);
    act(() => {
      result.current.toggle();
    });
    expect(result.current.open).toBe(false);
    expect(persistedContext()).toMatchObject({ byScope: { [WINDOW_ONE]: { open: false } } });

    await reloadSidebarState();
    expect(renderInScope(WINDOW_ONE).current.open).toBe(false);
  });

  it("Should keep each window's rail, folders, threads, and groups independent", async () => {
    const one = renderInScope(WINDOW_ONE);
    const two = renderInScope(WINDOW_TWO);

    act(() => {
      one.current.toggle();
      one.current.toggleFolder("sfold-a");
      one.current.setThreadBranch("sess_root", null);
      one.current.toggleGroup("project:ws_a");
    });

    expect(one.current).toMatchObject({
      open: false,
      collapsedFolderIds: ["sfold-a"],
      collapsedThreadIds: ["sess_root"],
      collapsedGroupIds: ["project:ws_a"],
    });
    expect(two.current).toMatchObject({
      open: true,
      collapsedFolderIds: [],
      collapsedThreadIds: [],
      collapsedGroupIds: [],
    });

    act(() => {
      two.current.toggleFolder("sfold-b");
    });
    expect(one.current.collapsedFolderIds).toEqual(["sfold-a"]);
    expect(two.current.collapsedFolderIds).toEqual(["sfold-b"]);

    await reloadSidebarState();
    expect(renderInScope(WINDOW_ONE).current).toMatchObject({
      open: false,
      collapsedFolderIds: ["sfold-a"],
      collapsedGroupIds: ["project:ws_a"],
    });
    expect(renderInScope(WINDOW_TWO).current).toMatchObject({
      open: true,
      collapsedFolderIds: ["sfold-b"],
    });

    // Reopening a group drops its entry instead of storing `false`: only folds persist.
    const afterReload = renderInScope(WINDOW_ONE);
    act(() => {
      afterReload.current.toggleGroup("project:ws_a");
    });
    expect(afterReload.current.collapsedGroupIds).toEqual([]);
    expect(persistedContext().byScope[WINDOW_ONE].collapsedGroups).toEqual({});
  });

  it("Should open a new window with the last-used rail state, then let it diverge", () => {
    const one = renderInScope(WINDOW_ONE);
    act(() => {
      one.current.toggle();
      one.current.toggleFolder("sfold-a");
    });

    const two = renderInScope(WINDOW_TWO);
    expect(two.current).toMatchObject({ open: false, collapsedFolderIds: ["sfold-a"] });

    act(() => {
      one.current.toggle();
    });
    expect(one.current.open).toBe(true);
    expect(two.current.open).toBe(false);
  });

  it("Should keep Show empty projects per window across a reload, off for entries stored before it", async () => {
    window.localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({
        context: { byScope: { [WINDOW_ONE]: { open: true } }, partitionByScope: {} },
        version: 3,
      })
    );
    await reloadSidebarState();
    const one = renderInScope(WINDOW_ONE);
    expect(one.current.showEmptyProjects).toBe(false);
    act(() => one.current.setShowEmptyProjects(true));
    const two = renderInScope(WINDOW_TWO);
    expect(two.current.showEmptyProjects).toBe(true);
    act(() => two.current.setShowEmptyProjects(false));
    expect(one.current.showEmptyProjects).toBe(true);

    await reloadSidebarState();
    await waitFor(() => expect(renderInScope(WINDOW_ONE).current.showEmptyProjects).toBe(true));
    expect(renderInScope(WINDOW_TWO).current.showEmptyProjects).toBe(false);
  });

  it("Should keep Show automation runs per window across a reload, off for older entries and new windows", async () => {
    window.localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({
        context: { byScope: { [WINDOW_ONE]: { open: true } }, partitionByScope: {} },
        version: 3,
      })
    );
    await reloadSidebarState();
    const one = renderInScope(WINDOW_ONE);
    expect(one.current.showAutomation).toBe(false);
    act(() => one.current.setShowAutomation(true));
    expect(one.current.showAutomation).toBe(true);
    expect(renderInScope(WINDOW_TWO).current.showAutomation).toBe(false);

    await reloadSidebarState();
    await waitFor(() => expect(renderInScope(WINDOW_ONE).current.showAutomation).toBe(true));
    expect(renderInScope(WINDOW_TWO).current.showAutomation).toBe(false);
  });

  it("Should carry an older entry's Show automation runs into the Filter, and keep a Filter across a reload", async () => {
    window.localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({
        context: {
          byScope: { [WINDOW_ONE]: { open: true, showAutomation: true } },
          partitionByScope: {},
        },
        version: 3,
      })
    );
    await reloadSidebarState();
    const one = renderInScope(WINDOW_ONE);
    expect(one.current.filters).toMatchObject({ automation: true, type: null, model: null });
    expect(one.current.showAutomation).toBe(true);

    act(() =>
      one.current.setFilters({
        ...one.current.filters,
        model: { match: "is_not", values: ["codex/*"] },
        // A chip still waiting on its first value stays on screen, never on disk.
        agent: { match: "is", values: [] },
      })
    );
    expect(one.current.filters.agent).toEqual({ match: "is", values: [] });
    expect(renderInScope(WINDOW_TWO).current.filters.model).toBeNull();

    await reloadSidebarState();
    await waitFor(() =>
      expect(renderInScope(WINDOW_ONE).current.filters).toMatchObject({
        automation: true,
        model: { match: "is_not", values: ["codex/*"] },
        agent: null,
      })
    );
  });

  it("Should keep each window's Archived or Later shelf across a session selection, never across a reload", async () => {
    const one = renderInScopeMounted(WINDOW_ONE);
    const two = renderInScope(WINDOW_TWO);
    expect(one.result.current.shelf).toBe("active");

    act(() => one.result.current.setShelf("archive"));
    act(() => two.current.setShelf("later"));
    // Selecting a session remounts the window's content: the shelf must still be the one chosen.
    one.unmount();
    const remounted = renderInScope(WINDOW_ONE);
    expect(remounted.current.shelf).toBe("archive");
    expect(two.current.shelf).toBe("later");
    expect(renderInScope("win_three").current.shelf).toBe("active");

    act(() => remounted.current.setShelf("active"));
    expect(remounted.current.shelf).toBe("active");
    expect(two.current.shelf).toBe("later");

    // Flush persistence and import a fresh module graph so this check fails if
    // sessionListShelfStore ever adds persistence and restores "later" on startup.
    void flushStorage(sessionSidebarStore);
    cleanup();
    vi.resetModules();
    const [freshSidebar, { WindowScopeContext: FreshWindowScopeContext }] = await Promise.all([
      import("../use-session-sidebar-state"),
      import("@/hooks/use-window-scope"),
    ]);
    const reloadedTwo = renderHook(() => freshSidebar.useSessionSidebarState(), {
      wrapper: ({ children }: { children: ReactNode }) =>
        createElement(FreshWindowScopeContext, { value: WINDOW_TWO }, children),
    });
    expect(reloadedTwo.result.current.shelf).toBe("active");
  });

  it("UT-067: Should restore a window's Kanban view and child filter after a reload, never seeding a new window", async () => {
    const one = renderView(WINDOW_ONE);
    expect(one.current).toMatchObject({ view: "list", hideChildren: true });
    act(() => {
      one.current.setView("kanban");
      one.current.setHideChildren(false);
    });
    expect(renderView(WINDOW_TWO).current).toMatchObject({
      view: "list",
      hideChildren: true,
    });

    await reloadSidebarState();
    await waitFor(() =>
      expect(renderView(WINDOW_ONE).current).toMatchObject({
        view: "kanban",
        hideChildren: false,
      })
    );
    expect(renderView(WINDOW_TWO).current).toMatchObject({
      view: "list",
      hideChildren: true,
    });
  });

  it("Should restore a window's Map view after a reload", async () => {
    const one = renderView(WINDOW_ONE);
    act(() => one.current.setView("map"));
    await reloadSidebarState();
    await waitFor(() => expect(renderView(WINDOW_ONE).current.view).toBe("map"));
    expect(renderView(WINDOW_TWO).current.view).toBe("list");
  });

  it("Should upgrade stored child filters: a missing key defaults on, a stored value stays, and the shell's never seeds", async () => {
    window.localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({
        context: {
          byScope: {
            shell: { open: true, hideChildren: false },
            [WINDOW_ONE]: { open: true, view: "kanban" },
            [WINDOW_TWO]: { open: true, view: "kanban", hideChildren: false },
            win_three: { open: true, view: "kanban", hideChildren: true },
          },
          partitionByScope: {},
        },
        version: 3,
      })
    );
    await reloadSidebarState();

    await waitFor(() => expect(renderView(WINDOW_ONE).current.view).toBe("kanban"));
    expect(renderView(WINDOW_ONE).current.hideChildren).toBe(true);
    expect(renderView(WINDOW_TWO).current.hideChildren).toBe(false);
    expect(renderView("win_three").current.hideChildren).toBe(true);
    expect(renderView("win_new").current.hideChildren).toBe(true);

    act(() =>
      sessionSidebarStore.trigger.hideChildrenChanged({
        scopeId: "shell",
        hideChildren: false,
      })
    );
    expect(renderView("win_later").current.hideChildren).toBe(true);
  });

  it("Should restore a window's board column folds after a reload, never seeding a new window", async () => {
    const one = renderFolds(WINDOW_ONE);
    expect(one.current.collapsed).toEqual({});
    act(() => {
      one.current.setCollapsed("done", true);
      one.current.setCollapsed("waiting", true);
    });
    act(() => one.current.setCollapsed("waiting", false));
    expect(one.current.collapsed).toEqual({ done: true });
    expect(renderFolds(WINDOW_TWO).current.collapsed).toEqual({});

    await reloadSidebarState();
    await waitFor(() => expect(renderFolds(WINDOW_ONE).current.collapsed).toEqual({ done: true }));
    expect(renderFolds(WINDOW_TWO).current.collapsed).toEqual({});
  });

  it("Should restore a window's drawer width, seed new windows with the last one, and clamp it", async () => {
    const one = renderView(WINDOW_ONE);
    expect(one.current.drawerWidth).toBe(640);
    act(() => one.current.setDrawerWidth(812.4));
    expect(one.current.drawerWidth).toBe(812);
    expect(renderView(WINDOW_TWO).current.drawerWidth).toBe(812);

    // Another window's unrelated gesture never replaces the width new windows start from.
    const two = renderView(WINDOW_TWO);
    act(() => two.current.setHideChildren(false));
    expect(renderView("win_three").current.drawerWidth).toBe(812);

    // Each window keeps its own width once it chose one.
    act(() => two.current.setDrawerWidth(500));
    act(() => one.current.setDrawerWidth(900));
    expect(two.current.drawerWidth).toBe(500);
    expect(one.current.drawerWidth).toBe(900);
    expect(renderView("win_four").current.drawerWidth).toBe(900);
    // Dragging window two to the width it already holds makes it the seed again.
    act(() => two.current.setDrawerWidth(500));
    expect(renderView("win_five").current.drawerWidth).toBe(500);

    act(() => one.current.setDrawerWidth(5000));
    expect(one.current.drawerWidth).toBe(1200);

    await reloadSidebarState();
    await waitFor(() => expect(renderView(WINDOW_ONE).current.drawerWidth).toBe(1200));
  });

  it("Should read the default drawer width from a window entry stored before drawers existed", async () => {
    window.localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({
        context: {
          byScope: { [WINDOW_ONE]: { open: true, view: "kanban" } },
          partitionByScope: {},
        },
        version: 3,
      })
    );
    await reloadSidebarState();
    const result = renderView(WINDOW_ONE);
    await waitFor(() => expect(result.current.view).toBe("kanban"));
    expect(result.current.drawerWidth).toBe(640);
  });

  describe("per-window Sort and Group by", () => {
    let daemonSessions: { sort?: string; group_by?: string } = {};
    let fetcher: MockInstance<typeof globalThis.fetch>;

    beforeEach(() => {
      daemonSessions = {};
      fetcher = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
        const request = input as Request;
        if (new URL(request.url).pathname !== "/api/settings/shell") {
          return new Response(null, { status: 404 });
        }
        return new Response(JSON.stringify({ config: { sessions: { ...daemonSessions } } }), {
          headers: { "content-type": "application/json" },
        });
      });
    });

    afterEach(() => {
      cleanup();
      fetcher.mockRestore();
    });

    /** One window's view toggle and order, as its List and its Kanban read them. */
    function renderWindow(scopeId: string) {
      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      return renderHook(
        () => ({ view: useSessionWindowViewState(), order: useSessionWindowOrder() }),
        {
          wrapper: ({ children }: { children: ReactNode }) =>
            createElement(
              QueryClientProvider,
              { client },
              createElement(WindowScopeContext, { value: scopeId }, children)
            ),
        }
      ).result;
    }

    it("Should keep a window's choice across the List | Kanban toggle and a reload", async () => {
      const one = renderWindow(WINDOW_ONE);
      act(() => {
        one.current.order.setSort("name");
        one.current.order.setGroupBy("project");
      });
      act(() => one.current.view.setView("kanban"));
      expect(one.current.order).toMatchObject({ sort: "name", groupBy: "project" });
      act(() => one.current.view.setView("list"));
      expect(one.current.order).toMatchObject({ sort: "name", groupBy: "project" });

      await reloadSidebarState();
      expect(renderWindow(WINDOW_ONE).current.order).toMatchObject({
        sort: "name",
        groupBy: "project",
      });
    });

    it("Should seed a window that never chose from the daemon and keep windows independent", async () => {
      daemonSessions = { sort: "attention", group_by: "profile" };
      const one = renderWindow(WINDOW_ONE);
      const two = renderWindow(WINDOW_TWO);
      await waitFor(() =>
        expect(one.current.order).toMatchObject({ sort: "attention", groupBy: "profile" })
      );

      act(() => one.current.order.setSort("name"));
      expect(one.current.order.sort).toBe("name");
      await waitFor(() => expect(two.current.order.sort).toBe("attention"));
      // A window opened after another chose still starts from the daemon, not the last choice.
      const three = renderWindow("win_three");
      await waitFor(() =>
        expect(three.current.order).toMatchObject({ sort: "attention", groupBy: "profile" })
      );
      expect(
        fetcher.mock.calls.filter(([input]) => (input as Request).method === "PATCH")
      ).toHaveLength(0);
    });
  });

  // #2471: the always-on placement is a per-window choice seeded by `shell.sessions.always_on`, like
  // `computers`; drawers are open flags keyed like group folds that only their own toggle moves.
  describe("per-window always-on placement and drawers", () => {
    let daemonSessions: { always_on?: string } = {};
    let fetcher: MockInstance<typeof globalThis.fetch>;

    beforeEach(() => {
      daemonSessions = {};
      fetcher = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
        const request = input as Request;
        if (new URL(request.url).pathname !== "/api/settings/shell") {
          return new Response(null, { status: 404 });
        }
        return new Response(JSON.stringify({ config: { sessions: { ...daemonSessions } } }), {
          headers: { "content-type": "application/json" },
        });
      });
    });

    afterEach(() => {
      cleanup();
      fetcher.mockRestore();
    });

    function renderOrder(scopeId: string) {
      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      return renderHook(() => useSessionWindowOrder(), {
        wrapper: ({ children }: { children: ReactNode }) =>
          createElement(
            QueryClientProvider,
            { client },
            createElement(WindowScopeContext, { value: scopeId }, children)
          ),
      }).result;
    }

    it("UT-011/UT-012: Should keep a window's placement across a reload and over the daemon seed", async () => {
      daemonSessions = { always_on: "drawer" };
      const one = renderOrder(WINDOW_ONE);
      await waitFor(() => expect(one.current.alwaysOn).toBe("drawer"));
      act(() => one.current.setAlwaysOn("strip"));
      expect(one.current.alwaysOn).toBe("strip");
      expect(persistedContext().byScope[WINDOW_ONE].alwaysOn).toBe("strip");

      await reloadSidebarState();
      expect(renderOrder(WINDOW_ONE).current.alwaysOn).toBe("strip");
      expect(
        fetcher.mock.calls.filter(([input]) => (input as Request).method === "PATCH")
      ).toHaveLength(0);
    });

    it("UT-013: Should read an unknown stored placement as the daemon seed, and no seed as inline", async () => {
      window.localStorage.setItem(
        STORAGE_KEY,
        JSON.stringify({
          context: { byScope: { [WINDOW_ONE]: { alwaysOn: "sideways" } }, partitionByScope: {} },
          version: 3,
        })
      );
      await reloadSidebarState();
      expect(sessionSidebarStore.getSnapshot().context.byScope[WINDOW_ONE]!.alwaysOn).toBeNull();
      // The settings read has not answered yet: the list renders inline meanwhile (EC-4).
      const pending = renderOrder(WINDOW_ONE);
      expect(pending.current.alwaysOn).toBe("inline");
      cleanup();

      daemonSessions = { always_on: "drawer" };
      const seeded = renderOrder(WINDOW_ONE);
      await waitFor(() => expect(seeded.current.alwaysOn).toBe("drawer"));
    });

    it("UT-015: Should open a new window on the daemon seed, never on another window's placement", async () => {
      const one = renderOrder(WINDOW_ONE);
      act(() => one.current.setAlwaysOn("strip"));
      expect(sessionSidebarStore.getSnapshot().context.byScope.shell?.alwaysOn ?? null).toBeNull();
      expect(
        resolveSessionWindowOrder(sessionSidebarStore.getSnapshot().context.byScope, WINDOW_TWO)
          .alwaysOn
      ).toBeNull();
      expect(renderOrder(WINDOW_TWO).current.alwaysOn).toBe("inline");
    });

    it("UT-023/UT-024: Should store an open drawer under its own id, leave others closed, and ignore fold-all", async () => {
      const result = renderInScope(WINDOW_ONE);
      expect(result.current.drawerOpen("lens\u0000project:ws_a")).toBe(false);

      act(() => result.current.toggleDrawer("lens\u0000project:ws_a"));
      expect(result.current.drawerOpen("lens\u0000project:ws_a")).toBe(true);
      expect(result.current.drawerOpen("lens\u0000project:ws_b")).toBe(false);

      act(() => result.current.setFoldAll("collapsed"));
      act(() => result.current.setFoldAll("expanded"));
      expect(result.current.drawerOpen("lens\u0000project:ws_a")).toBe(true);

      await reloadSidebarState();
      expect(renderInScope(WINDOW_ONE).current.drawerOpen("lens\u0000project:ws_a")).toBe(true);

      // Closing drops the flag: drawers start closed, so only an open one is stored.
      const reloaded = renderInScope(WINDOW_ONE);
      act(() => reloaded.current.toggleDrawer("lens\u0000project:ws_a"));
      expect(
        sessionSidebarStore.getSnapshot().context.byScope[WINDOW_ONE]!.alwaysOnDrawers
      ).toEqual({});
    });

    it("UT-016: Should drop remote drawer flags on computer removal and account eviction, keeping local ones", () => {
      act(() => {
        for (const drawerId of [
          "lens\u0000project:ws_local",
          "lens\u0000project:cmp_devbox:ws_1",
          "lens\u0000project:cmp_studio:ws_2",
        ]) {
          sessionSidebarStore.trigger.alwaysOnDrawerToggled({ scopeId: WINDOW_ONE, drawerId });
        }
        sessionSidebarStore.trigger.remoteComputerRemoved({ computerId: "cmp_devbox" });
      });
      expect(
        sessionSidebarStore.getSnapshot().context.byScope[WINDOW_ONE]!.alwaysOnDrawers
      ).toEqual({
        "lens\u0000project:ws_local": true,
        "lens\u0000project:cmp_studio:ws_2": true,
      });

      act(() => sessionSidebarStore.trigger.remoteAccountEvicted());
      expect(
        sessionSidebarStore.getSnapshot().context.byScope[WINDOW_ONE]!.alwaysOnDrawers
      ).toEqual({ "lens\u0000project:ws_local": true });
    });
    it("Should keep open drawers with their window and start a new window with them closed [US-003]", async () => {
      const drawerId = "lens\u0000project:ws_a";
      const one = renderInScope(WINDOW_ONE);
      act(() => one.current.toggleDrawer(drawerId));
      expect(one.current.drawerOpen(drawerId)).toBe(true);
      const shell = () => sessionSidebarStore.getSnapshot().context.byScope.shell;
      expect(shell()?.alwaysOnDrawers ?? {}).toEqual({});

      // A new window, even one whose first gesture is another fold, opens with the drawer closed.
      const two = renderInScope(WINDOW_TWO);
      expect(two.current.drawerOpen(drawerId)).toBe(false);
      act(() => two.current.toggleFolder("folder-a"));
      expect(two.current.drawerOpen(drawerId)).toBe(false);
      expect(renderInScope(WINDOW_ONE).current.drawerOpen(drawerId)).toBe(true);

      // A shell entry an earlier build stored with open drawers seeds none.
      window.localStorage.setItem(
        STORAGE_KEY,
        JSON.stringify({
          context: {
            byScope: { shell: { alwaysOnDrawers: { [drawerId]: true } } },
            partitionByScope: {},
          },
          version: 3,
        })
      );
      await reloadSidebarState();
      expect(shell()?.alwaysOnDrawers).toEqual({});
    });
  });

  // #1132: the fold is a window default, so ids it has never seen follow it and a reload keeps it.
  describe("Collapse all / Expand all", () => {
    it("Should fold ids it never saw, keep one-off exceptions, and restart them on the next choice", () => {
      const result = renderInScope(WINDOW_ONE);

      act(() => {
        result.current.toggleFolder("open-then-closed");
        result.current.setThreadBranch("sess_a", "subagents");
        result.current.setFoldAll("collapsed");
      });
      expect(result.current).toMatchObject({
        foldAll: "collapsed",
        collapsedThreadIds: [],
        subagentThreadIds: [],
        collapsedFolderIds: [],
      });
      expect(result.current.folderFolds.has("unseen")).toBe(true);
      expect(result.current.groupFolds.has("unseen")).toBe(true);

      act(() => {
        result.current.toggleFolder("sfold-a");
        result.current.toggleGroup("group-a");
        result.current.setThreadBranch("sess_a", "children");
      });
      expect(result.current.folderFolds.has("sfold-a")).toBe(false);
      expect(result.current.groupFolds.has("group-a")).toBe(false);
      expect(result.current.openThreadIds).toEqual(["sess_a"]);

      act(() => result.current.toggleGroup("group-a"));
      expect(result.current.groupFolds.has("group-a")).toBe(true);
      expect(result.current.collapsedGroupIds).toEqual([]);

      act(() => result.current.setFoldAll("expanded"));
      expect(result.current.folderFolds.has("sfold-a")).toBe(false);
      expect(result.current.folderFolds.has("unseen")).toBe(false);
      expect(result.current.openThreadIds).toEqual([]);
      // #1846: Expand groups opens folders and groups like Expand all and restarts exceptions too.
      act(() => {
        result.current.toggleFolder("sfold-b");
        result.current.setFoldAll("groups");
      });
      expect(result.current).toMatchObject({ foldAll: "groups", collapsedFolderIds: [] });
      expect(result.current.folderFolds.has("sfold-b")).toBe(false);
      expect(result.current.groupFolds.has("unseen")).toBe(false);
    });

    it("Should apply each group command to label sections, reset exceptions and preserve board columns", () => {
      const { trigger } = sessionSidebarStore;
      const group = { computerId: "local", profileId: "default", id: "priority" };
      const owner = { scopeId: WINDOW_ONE, viewKey: sessionLabelViewKey("all", "default") };
      const column = sessionLabelFoldKey("board-column", group, "urgent");
      const section = (id: string | null) => {
        const state = sessionSidebarStore.getSnapshot().context.byScope[WINDOW_ONE]!;
        return sessionListLabelFold(
          { foldAll: state.foldAll, labelView: state.labelViews[owner.viewKey] },
          group,
          id
        );
      };
      trigger.labelFoldToggled({ ...owner, foldKey: column, defaultCollapsed: false });
      trigger.foldAllChanged({ scopeId: WINDOW_ONE, foldAll: "collapsed" });
      expect(section("urgent").collapsed).toBe(true);
      trigger.labelFoldToggled({ ...owner, foldKey: section("urgent").foldKey });
      expect(section("urgent").collapsed).toBe(false);
      expect(section(null).collapsed).toBe(true);
      trigger.foldAllChanged({ scopeId: WINDOW_ONE, foldAll: "groups" });
      expect(section(null).collapsed).toBe(false);
      trigger.labelFoldToggled({ ...owner, foldKey: section("urgent").foldKey });
      expect(section("urgent").collapsed).toBe(true);
      trigger.foldAllChanged({ scopeId: WINDOW_ONE, foldAll: "expanded" });
      expect(section("urgent").collapsed).toBe(false);
      const state = sessionSidebarStore.getSnapshot().context.byScope[WINDOW_ONE]!;
      expect(state.labelViews[owner.viewKey]?.folds).toEqual({ [column]: true });
    });

    it("Should keep the choice per window across a reload without touching column folds", async () => {
      const one = renderInScope(WINDOW_ONE);
      const two = renderInScope(WINDOW_TWO);
      act(() => {
        sessionSidebarStore.trigger.boardColumnCollapsedChanged({
          scopeId: WINDOW_ONE,
          columnId: "done",
          collapsed: true,
        });
        one.current.setFoldAll("groups");
      });
      expect(two.current.foldAll).toBeNull();

      await reloadSidebarState();
      const reloaded = renderInScope(WINDOW_ONE);
      expect(reloaded.current.foldAll).toBe("groups");
      const stored = JSON.parse(window.localStorage.getItem(STORAGE_KEY) ?? "{}");
      expect(stored.context.byScope[WINDOW_ONE].collapsedBoardColumns).toEqual({ done: true });
    });

    it("Should load a window stored before Collapse all with its folds as they were", async () => {
      window.localStorage.setItem(
        STORAGE_KEY,
        JSON.stringify({
          version: 3,
          context: {
            byScope: { [WINDOW_ONE]: { collapsedFolders: { "sfold-a": true } } },
            partitionByScope: {},
          },
        })
      );
      await reloadSidebarState();
      const result = renderInScope(WINDOW_ONE);
      expect(result.current.foldAll).toBeNull();
      expect(result.current.folderFolds.has("sfold-a")).toBe(true);
      expect(result.current.folderFolds.has("sfold-b")).toBe(false);
    });
  });

  it("Should prune closed windows and keep live windows and the shell", () => {
    const one = renderInScopeMounted(WINDOW_ONE);
    const two = renderInScope(WINDOW_TWO);
    act(() => {
      one.result.current.toggleFolder("sfold-a");
      two.current.toggleFolder("sfold-b");
      one.result.current.setShelf("archive");
      two.current.setShelf("later");
      for (const scopeId of [WINDOW_ONE, WINDOW_TWO]) {
        sessionWindowSearchStore.trigger.searchChanged({ scopeId, search: scopeId });
      }
    });

    act(() => {
      pruneSessionSidebarScopes(PARTITION_A, [WINDOW_ONE, WINDOW_TWO]);
    });
    // Closing a window unmounts its rail before the shell sees the new window set.
    one.unmount();
    act(() => {
      pruneSessionSidebarScopes(PARTITION_A, [WINDOW_TWO]);
    });

    const byScope = sessionSidebarStore.getSnapshot().context.byScope;
    expect(Object.keys(byScope).sort()).toEqual(["shell", WINDOW_TWO].sort());
    expect(byScope[WINDOW_TWO]?.collapsedFolders).toEqual({ "sfold-b": true });
    // A closed window's shelf goes with it; a live window keeps its own.
    expect(sessionListShelfStore.getSnapshot().context.byScope).toEqual({
      [WINDOW_TWO]: "later",
    });
    // So does its search text.
    expect(sessionWindowSearchStore.getSnapshot().context.byScope).toEqual({
      [WINDOW_TWO]: WINDOW_TWO,
    });
  });

  it("Should drop a window closed after a reload that preceded any other gesture", async () => {
    const one = renderInScopeMounted(WINDOW_ONE);
    renderInScope(WINDOW_TWO);
    act(() => {
      one.result.current.toggleFolder("sfold-a");
    });
    // The snapshot claims both windows; no gesture follows before the reload.
    act(() => {
      pruneSessionSidebarScopes(PARTITION_A, [WINDOW_ONE, WINDOW_TWO]);
    });

    await reloadSidebarState();
    act(() => {
      pruneSessionSidebarScopes(PARTITION_A, [WINDOW_TWO]);
    });
    expect(Object.keys(sessionSidebarStore.getSnapshot().context.byScope)).not.toContain(
      WINDOW_ONE
    );

    // The cleanup itself survives the next reload too.
    await reloadSidebarState();
    expect(Object.keys(sessionSidebarStore.getSnapshot().context.byScope)).not.toContain(
      WINDOW_ONE
    );
    expect(persistedContext().partitionByScope).toEqual({ [WINDOW_TWO]: PARTITION_A });
  });

  it("Should keep another workspace's windows when switching away and back", async () => {
    const one = renderInScopeMounted(WINDOW_ONE);
    act(() => {
      one.result.current.toggle();
      one.result.current.toggleFolder("sfold-a");
    });
    act(() => {
      pruneSessionSidebarScopes(PARTITION_A, [WINDOW_ONE]);
    });

    // Switching to workspace B unmounts A's windows and lists only B's.
    one.unmount();
    const two = renderInScope(WINDOW_TWO);
    act(() => {
      pruneSessionSidebarScopes(PARTITION_B, [WINDOW_TWO]);
      two.current.toggle();
    });

    // Back in A after a reload: window one keeps its own rail, not the last-used one.
    await reloadSidebarState();
    act(() => {
      pruneSessionSidebarScopes(PARTITION_A, [WINDOW_ONE]);
    });
    expect(renderInScope(WINDOW_ONE).current).toMatchObject({
      open: false,
      collapsedFolderIds: ["sfold-a"],
    });
  });

  it("Should move the old global rail into the shell scope without loss", async () => {
    window.localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({
        context: {
          open: false,
          collapsedThreads: { sess_root: true, sess_open: false },
          collapsedFolders: { "sfold-a": true },
        },
        version: 2,
      })
    );

    await reloadSidebarState();
    for (const scopeId of [null, WINDOW_ONE]) {
      expect(renderInScope(scopeId).current).toMatchObject({
        open: false,
        collapsedThreadIds: ["sess_root"],
        collapsedFolderIds: ["sfold-a"],
      });
    }
  });

  it("Should open the rail and keep collapsed threads when upgrading a pre-default blob", async () => {
    // Written before the rail opened by default: collapsing a thread persisted
    // the whole context, including the old closed default.
    window.localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({
        context: { open: false, collapsedThreads: { sess_root: true } },
        version: 0,
      })
    );

    await reloadSidebarState();
    const result = renderInScope(WINDOW_ONE);
    expect(result.current.open).toBe(true);
    expect(result.current.collapsedThreadIds).toEqual(["sess_root"]);

    act(() => {
      result.current.toggle();
    });
    await reloadSidebarState();
    const afterReload = renderInScope(WINDOW_ONE);
    expect(afterReload.current.open).toBe(false);
    expect(afterReload.current.collapsedThreadIds).toEqual(["sess_root"]);
  });

  it("Should restore a dragged width per window across a reload and follow the default after a reset", async () => {
    const result = renderInScope(WINDOW_ONE);
    const other = renderInScope(WINDOW_TWO);
    expect(result.current.width).toBe(360);
    act(() => {
      result.current.setWidth(361.6);
    });
    expect(result.current.width).toBe(362);
    expect(other.current.width).toBe(360);

    await reloadSidebarState();
    const afterReload = renderInScope(WINDOW_ONE);
    expect(afterReload.current.width).toBe(362);
    act(() => {
      afterReload.current.resetWidth();
    });
    expect(afterReload.current.width).toBe(360);
    expect(persistedContext()).toMatchObject({ byScope: { [WINDOW_ONE]: { width: null } } });
  });

  it("Should follow a width reset made in another tab", async () => {
    const result = renderInScope(WINDOW_ONE);
    act(() => {
      result.current.setWidth(400);
    });
    const stored = JSON.parse(window.localStorage.getItem(STORAGE_KEY) ?? "{}");
    stored.context.byScope[WINDOW_ONE].width = null;
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(stored));
    await act(async () => {
      window.dispatchEvent(new StorageEvent("storage", { key: STORAGE_KEY }));
      await Promise.resolve();
    });
    await waitFor(() => expect(result.current.width).toBe(360));
  });

  it.each([
    { name: "below the floor", stored: 40, expected: 200 },
    { name: "past the ceiling", stored: 4000, expected: 480 },
    { name: "not a number", stored: "wide", expected: 360 },
    { name: "reset to the default", stored: null, expected: 360 },
  ])("Should keep a stored width $name within bounds", async ({ stored, expected }) => {
    window.localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({
        context: { byScope: { [WINDOW_ONE]: { open: true, width: stored } }, partitionByScope: {} },
        version: 3,
      })
    );
    await reloadSidebarState();
    const result = renderInScope(WINDOW_ONE);
    expect(result.current.width).toBe(expected);
  });

  it("Should clamp a width set past the bounds", () => {
    const result = renderInScope(WINDOW_ONE);
    act(() => {
      result.current.setWidth(10_000);
    });
    expect(result.current.width).toBe(480);
    act(() => {
      result.current.setWidth(Number.NaN);
    });
    expect(result.current.width).toBe(480);
  });

  it("Should keep the open state and folds of a global blob written before widths existed", async () => {
    window.localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({
        context: { open: false, collapsedThreads: {}, collapsedFolders: { "sfold-a": true } },
        version: 2,
      })
    );
    await reloadSidebarState();
    const result = renderInScope(WINDOW_ONE);
    expect(result.current.open).toBe(false);
    expect(result.current.collapsedFolderIds).toEqual(["sfold-a"]);
    expect(result.current.width).toBe(360);
  });

  it("Should start folders expanded and remember a collapsed folder across a reload", async () => {
    const result = renderInScope(WINDOW_ONE);
    expect(result.current.collapsedFolderIds).toEqual([]);
    act(() => {
      result.current.toggleFolder("sfold-a");
    });
    expect(result.current.collapsedFolderIds).toEqual(["sfold-a"]);

    await reloadSidebarState();
    const afterReload = renderInScope(WINDOW_ONE);
    expect(afterReload.current.collapsedFolderIds).toEqual(["sfold-a"]);
    act(() => {
      afterReload.current.toggleFolder("sfold-a");
    });
    expect(afterReload.current.collapsedFolderIds).toEqual([]);
  });

  it("Should keep computers layer and scope per window, never seed new windows with scope, normalize unknown values, and reset on eviction or removal (T-F3)", async () => {
    window.localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({
        context: {
          byScope: {
            [WINDOW_ONE]: {
              computers: "bogus",
              computerScope: "   ",
              collapsedGroups: {
                "lens\u0000computer:cmp_devbox": true,
                "lens\u0000project:cmp_devbox:ws_1": true,
                "lens\u0000project:ws_local": true,
              },
            },
          },
          partitionByScope: {},
        },
        version: 3,
      })
    );
    await reloadSidebarState();
    expect(
      resolveSessionWindowOrder(sessionSidebarStore.getSnapshot().context.byScope, WINDOW_ONE)
    ).toEqual({
      sort: null,
      groupBy: null,
      computers: null,
      alwaysOn: null,
      computerScope: "all",
    });

    act(() => {
      sessionSidebarStore.trigger.computersChanged({
        scopeId: WINDOW_ONE,
        computers: "together",
      });
      sessionSidebarStore.trigger.computerScopeChanged({
        scopeId: WINDOW_ONE,
        computerScope: "cmp_devbox",
      });
    });

    // Window two never inherits window one's computer scope or computers layer (Q6).
    expect(
      resolveSessionWindowOrder(sessionSidebarStore.getSnapshot().context.byScope, WINDOW_ONE)
    ).toMatchObject({ computers: "together", computerScope: "cmp_devbox" });
    expect(
      resolveSessionWindowOrder(sessionSidebarStore.getSnapshot().context.byScope, WINDOW_TWO)
    ).toMatchObject({ computers: null, computerScope: "all" });

    // Removing the scoped computer falls back to "all" and removes its folds, keeping local folds.
    act(() => {
      sessionSidebarStore.trigger.remoteComputerRemoved({ computerId: "cmp_devbox" });
    });
    const afterRemove = sessionSidebarStore.getSnapshot().context.byScope[WINDOW_ONE]!;
    expect(afterRemove.computerScope).toBe("all");
    expect(afterRemove.collapsedGroups).toEqual({ "lens\u0000project:ws_local": true });

    // Account eviction resets remote scope and drops remote folds across every window (C3).
    act(() => {
      sessionSidebarStore.trigger.computerScopeChanged({
        scopeId: WINDOW_ONE,
        computerScope: "cmp_studio",
      });
      sessionSidebarStore.trigger.groupToggled({
        scopeId: WINDOW_ONE,
        groupId: "lens\u0000computer:cmp_studio",
      });
      sessionSidebarStore.trigger.remoteAccountEvicted();
    });
    const afterEvict = sessionSidebarStore.getSnapshot().context.byScope[WINDOW_ONE]!;
    expect(afterEvict.computerScope).toBe("all");
    expect(afterEvict.collapsedGroups).toEqual({ "lens\u0000project:ws_local": true });
  });

  // UT-006: Load a pre-feature saved window with manual order and folds; override label sort and
  // grouping independently across two windows; reload; evict remote refs without losing local views.
  it("Should decode pre-feature windows cleanly, persist per-window labelViews independently, and evict only remote refs (UT-006)", async () => {
    const legacyPayload = {
      context: {
        byScope: {
          [WINDOW_ONE]: {
            open: true,
            sort: "manual",
            groupBy: "project",
            computers: "separate",
            computerScope: "all",
            collapsedGroups: { "lens\u0000project:ws_local": true },
          },
        },
        partitionByScope: {},
      },
      version: 3,
    };
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(legacyPayload));
    vi.resetModules();
    const loaded = await import("../use-session-sidebar-state");
    const initial = loaded.resolveSessionSidebarScope(
      loaded.sessionSidebarStore.getSnapshot().context.byScope,
      WINDOW_ONE
    );
    expect(initial.sort).toBe("manual");
    expect(initial.collapsedGroups).toEqual({ "lens\u0000project:ws_local": true });
    expect(initial.labelViews).toEqual({});

    const localKey = "local\u0000default";
    const allKey = "all\u0000default";
    act(() => {
      loaded.sessionSidebarStore.trigger.labelViewChanged({
        scopeId: WINDOW_ONE,
        viewKey: localKey,
        view: {
          include: [],
          exclude: [],
          withoutGroups: [],
          unlabeled: false,
          sortGroup: { computerId: "local", profileId: "default", id: "sg-prio" },
          groupBy: { computerId: "local", profileId: "default", id: "sg-prio" },
          columnGroup: null,
          folds: {},
        },
      });
      loaded.sessionSidebarStore.trigger.labelViewChanged({
        scopeId: WINDOW_TWO,
        viewKey: allKey,
        view: {
          include: [{ computerId: "cmp_omarchy", profileId: "default", id: "sl-remote" }],
          exclude: [],
          withoutGroups: [],
          unlabeled: false,
          sortGroup: null,
          groupBy: null,
          columnGroup: { computerId: "cmp_omarchy", profileId: "default", id: "sg-remote" },
          folds: {},
        },
      });
    });

    // Reload module from localStorage and verify independent window state survived.
    vi.resetModules();
    const reloaded = await import("../use-session-sidebar-state");
    const win1 = reloaded.resolveSessionSidebarScope(
      reloaded.sessionSidebarStore.getSnapshot().context.byScope,
      WINDOW_ONE
    );
    const win2 = reloaded.resolveSessionSidebarScope(
      reloaded.sessionSidebarStore.getSnapshot().context.byScope,
      WINDOW_TWO
    );
    expect(win1.labelViews[localKey]?.groupBy?.id).toBe("sg-prio");
    expect(win2.labelViews[allKey]?.columnGroup?.computerId).toBe("cmp_omarchy");

    // Evicting remote account removes cmp_omarchy references while keeping local views intact.
    act(() => {
      reloaded.sessionSidebarStore.trigger.remoteAccountEvicted();
    });
    const win1After = reloaded.resolveSessionSidebarScope(
      reloaded.sessionSidebarStore.getSnapshot().context.byScope,
      WINDOW_ONE
    );
    const win2After = reloaded.resolveSessionSidebarScope(
      reloaded.sessionSidebarStore.getSnapshot().context.byScope,
      WINDOW_TWO
    );
    expect(win1After.labelViews[localKey]?.groupBy?.id).toBe("sg-prio");
    expect(win2After.labelViews[allKey]).toBeUndefined();
  });

  it("Should hydrate persisted rail state on a cold module import", async () => {
    window.localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({
        context: {
          byScope: {
            [WINDOW_ONE]: {
              open: false,
              collapsedFolders: { "sfold-cold": true },
              width: 410,
            },
          },
          partitionByScope: {},
        },
        version: 3,
      })
    );
    vi.resetModules();
    const [sidebar, { WindowScopeContext: FreshWindowScopeContext }] = await Promise.all([
      import("../use-session-sidebar-state"),
      import("@/hooks/use-window-scope"),
    ]);
    const { result } = renderHook(() => sidebar.useSessionSidebarState(), {
      wrapper: ({ children }: { children: ReactNode }) =>
        createElement(FreshWindowScopeContext, { value: WINDOW_ONE }, children),
    });
    expect(result.current).toMatchObject({
      open: false,
      collapsedFolderIds: ["sfold-cold"],
      width: 410,
    });
  });
});
