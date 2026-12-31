// Suite: session-folders
// Invariant: a single-pair list groups provenance threads by their root's folder
// in served order (children follow their parent, empty folders show unless a
// filter or the archive narrows the list), collapsed folders drop out of the
// visible row order (the session-cycle shortcut follows the same projection),
// optimistic layout edits only move what they name, and a selection moves only
// its thread roots, in on-screen order, writing only what would change.
// Project folders (#1044) arrange project groups the same way: folders first in
// their order, then placed root projects, then never-placed ones as served.
// Projects with no sessions in view — and folders holding only those — show only
// while the operator shows empty projects (#1085).
// Annotated child sessions (US-018) fold under their parent by default with one predicate that
// rows, the visible order and the cycle share; a stored choice wins and a search reveals them.
// The same predicate folds archive threads by default, opens a context row's thread while a Filter
// facet applies unless it was folded by hand, and folds subagents with their thread there.
// Owning layer: unit (systems/session/lib)
import { QueryClient } from "@tanstack/react-query";
import { createDeferred } from "@/test/event-recorder";
import { describe, expect, it, vi } from "vitest";

import { annotatedThreadBranches } from "../session-annotated-fold";
import { primarySessionFixture } from "../../testing";
import type { SessionCatalogPageResponse, SessionFolderPayload, SessionPayload } from "../../types";
import {
  applyFolderRemoval,
  applySessionMove,
  applySessionOrder,
  applySessionSlotOrder,
  applySessionsMovedFirst,
  buildSessionListSections,
  changedSlotSlice,
  patchCatalogPages,
  pinnedReorderBatches,
  placeId,
  sectionsVisibleOrder,
  getSessionBulkMoveDifferentComputers,
  sessionBulkMove,
  sessionBulkMoveBlockedReason,
  sessionBulkMoveIds,
  shiftId,
  visibleSessionOrder,
} from "../session-folders";
import { sessionListPairKey } from "../session-list-group-rows";
import { withSessionComputer, sessionDragComputerStore, sessionRowKey } from "../session-row-ref";
import {
  buildSessionListThreads,
  threadCollapsed,
  threadVisibleOrder,
} from "../session-list-threads";
import { sessionThreadFolds } from "../session-sidebar-scope";
import {
  sessionListVisibleOrder,
  type SessionListOrderSource,
} from "../session-list-visible-order";
import {
  projectSessionGroup,
  projectSessionGroups,
  sessionListGroupFilters,
} from "../session-list-groups";
import { sessionFoldersOptions } from "../session-catalog-options";
import { sessionCatalogScopedFilters } from "../session-catalog-scope";
import {
  SESSION_LIST_ROOT_FOLDER,
  sessionLayoutMutationKey,
  sessionListPartitionOptions,
} from "../session-list-partitions";
import {
  buildProjectGroupTree,
  projectGroupContainerIds,
  projectGroupsForView,
  withShownOrder,
} from "../workspace-folders";
import {
  applyWorkspaceFolderRemoval,
  applyWorkspaceMove,
  applyWorkspaceOrder,
} from "../workspace-layout-edits";

function session(id: string, folderId?: string, parentId?: string): SessionPayload {
  return {
    ...primarySessionFixture,
    id,
    name: id,
    archived_at: null,
    ...(folderId ? { folder_id: folderId } : {}),
    ...(parentId
      ? {
          lineage: {
            parent_session_id: parentId,
            root_session_id: parentId,
            spawn_depth: 1,
            auto_stop_on_parent: false,
            notify_creator: false,
            spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
            permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
          },
        }
      : {}),
  } as SessionPayload;
}

function subagent(id: string, parentId: string): SessionPayload {
  const base = session(id, undefined, parentId);
  return { ...base, lineage: { ...base.lineage!, spawn_role: "subagent" } };
}

function folder(id: string, name = id): SessionFolderPayload {
  return {
    id,
    name,
    workspace_id: "ws",
    profile_id: "default",
    position: 0,
    session_count: 0,
    created_at: "2026-10-17T00:00:00Z",
    updated_at: "2026-10-17T00:00:00Z",
  };
}

const ids = (sessions: readonly { session: SessionPayload }[]) => sessions.map(t => t.session.id);

describe("buildSessionListSections", () => {
  it("Should group threads by folder in served order and keep children with their parent", () => {
    const threads = buildSessionListThreads(
      [
        session("root-a"),
        session("in-b", "b"),
        session("child", undefined, "in-b"),
        session("in-a", "a"),
        session("in-b-2", "b"),
      ],
      ""
    );
    const sections = buildSessionListSections(threads, [folder("a"), folder("b"), folder("c")], {
      filtering: false,
      shelved: false,
    });
    expect(sections.folders.map(section => section.folder.id)).toEqual(["a", "b", "c"]);
    expect(ids(sections.folders[0]!.threads)).toEqual(["in-a"]);
    expect(ids(sections.folders[1]!.threads)).toEqual(["in-b", "in-b-2"]);
    expect(sections.folders[1]!.threads[0]!.childSessions.map(child => child.id)).toEqual([
      "child",
    ]);
    expect(sections.folders[2]!.threads).toEqual([]);
    expect(ids(sections.root)).toEqual(["root-a"]);
  });

  it("Should keep the thread of an unchanged session when another session changes", () => {
    const rows = [session("root-a"), session("child", undefined, "root-a"), session("root-b")];
    const [first, second] = buildSessionListThreads(rows, "");
    const renamed = { ...rows[2]!, name: "Renamed" };
    const next = buildSessionListThreads([rows[0]!, rows[1]!, renamed], "");
    expect(next[0]).toBe(first);
    expect(next[1]).not.toBe(second);
    expect(next[1]?.session).toBe(renamed);

    const child = { ...rows[1]!, name: "Renamed child" };
    const [changed] = buildSessionListThreads([rows[0]!, child, renamed], "");
    expect(changed?.childSessions).toEqual([child]);
  });

  it.each([
    { filtering: true, shelved: false },
    { filtering: false, shelved: true },
  ])("Should hide empty folders while narrowed (%o)", options => {
    const threads = buildSessionListThreads([session("in-a", "a")], "");
    const sections = buildSessionListSections(threads, [folder("a"), folder("empty")], options);
    expect(sections.folders.map(section => section.folder.id)).toEqual(["a"]);
  });

  it("Should leave a session in the root when its folder is not loaded", () => {
    const threads = buildSessionListThreads([session("stray", "gone")], "");
    const sections = buildSessionListSections(threads, [], { filtering: false, shelved: false });
    expect(ids(sections.root)).toEqual(["stray"]);
  });
});

describe("sectionsVisibleOrder", () => {
  it("Should skip a collapsed folder's rows unless a filter forces folders open", () => {
    const threads = buildSessionListThreads(
      [session("in-a", "a"), session("in-b", "b"), session("root")],
      ""
    );
    const sections = buildSessionListSections(threads, [folder("a"), folder("b")], {
      filtering: false,
      shelved: false,
    });
    expect(sectionsVisibleOrder(sections, new Set(), new Set(["a"]), false)).toEqual([
      "in-b",
      "root",
    ]);
    expect(sectionsVisibleOrder(sections, new Set(), new Set(["a"]), true)).toEqual([
      "in-a",
      "in-b",
      "root",
    ]);
  });
});

describe("layout order helpers", () => {
  it("Should shift one id and refuse moves past the edges", () => {
    expect(shiftId(["a", "b", "c"], "b", -1)).toEqual(["b", "a", "c"]);
    expect(shiftId(["a", "b", "c"], "b", 1)).toEqual(["a", "c", "b"]);
    expect(shiftId(["a", "b"], "a", -1)).toBeNull();
    expect(shiftId(["a", "b"], "b", 1)).toBeNull();
  });

  it("Should place an id before or after a target, from inside or outside the container", () => {
    expect(placeId(["a", "b", "c"], "c", "a", "before")).toEqual(["c", "a", "b"]);
    expect(placeId(["a", "b", "c"], "a", "c", "after")).toEqual(["b", "c", "a"]);
    expect(placeId(["a", "b"], "x", "a", "after")).toEqual(["a", "x", "b"]);
    expect(placeId(["a", "b", "c"], "a", "b", "before")).toBeNull();
    expect(placeId(["a", "b"], "a", "a", "after")).toBeNull();
  });

  it("Should reorder only the named sessions and give them the container's folder", () => {
    const page = [session("x"), session("a", "f"), session("y"), session("b")];
    const next = applySessionOrder(page, "f", ["b", "a"]);
    expect(next.map(item => item.id)).toEqual(["x", "b", "y", "a"]);
    expect(next.find(item => item.id === "b")?.folder_id).toBe("f");
    const root = applySessionOrder(next, null, ["a"]);
    expect(root.find(item => item.id === "a")?.folder_id).toBeUndefined();
  });

  it("Should trade pins' slots and keep the rows they carry nested under them", () => {
    const page = [
      session("p1"),
      session("c1", undefined, "p1"),
      session("p2"),
      session("c2", "f", "p2"),
    ];
    const next = applySessionSlotOrder(page, ["p2", "p1"]);
    expect(next.map(item => item.id)).toEqual(["p2", "c1", "p1", "c2"]);
    expect(next.find(item => item.id === "c2")?.folder_id).toBe("f");
    const threads = buildSessionListThreads(next, "");
    expect(threads.map(thread => [thread.session.id, thread.childSessions.map(c => c.id)])).toEqual(
      [
        ["p2", ["c2"]],
        ["p1", ["c1"]],
      ]
    );
  });

  it("Should move a session to the end of its new folder and clear a deleted folder", () => {
    const page = [session("m"), session("a", "f"), session("b", "f"), session("z")];
    expect(applySessionMove(page, "m", "f").map(item => [item.id, item.folder_id])).toEqual([
      ["a", "f"],
      ["b", "f"],
      ["m", "f"],
      ["z", undefined],
    ]);
    expect(applyFolderRemoval(page, "f").every(item => item.folder_id === undefined)).toBe(true);
  });

  it("Should trim unchanged prefix/suffix pins and batch moves above the daemon limit", () => {
    expect(changedSlotSlice(["p1", "p2", "p3", "p4"], ["p1", "p3", "p2", "p4"])).toEqual([
      "p3",
      "p2",
    ]);
    expect(changedSlotSlice(["p1", "p2"], ["p1", "p2"])).toEqual([]);

    const before = Array.from({ length: 8 }, (_, index) => `p${index}`);
    const applyAll = (batches: readonly (readonly string[])[]) =>
      batches.reduce(
        (current, batch) =>
          applySessionSlotOrder(
            current.map(id => session(id)),
            batch
          ).map(item => item.id),
        before
      );

    // Drag up across more than maxOrder slots (maxOrder = 4 -> step 3).
    const movedUp = ["p7", ...before.slice(0, 7)];
    const upBatches = pinnedReorderBatches(before, movedUp, 4);
    expect(upBatches.every(batch => batch.length <= 4)).toBe(true);
    expect(upBatches.length).toBeGreaterThan(1);
    expect(applyAll(upBatches)).toEqual(movedUp);

    // Drag down across more than maxOrder slots.
    const movedDown = [...before.slice(1), "p0"];
    const downBatches = pinnedReorderBatches(before, movedDown, 4);
    expect(downBatches.every(batch => batch.length <= 4)).toBe(true);
    expect(downBatches.length).toBeGreaterThan(1);
    expect(applyAll(downBatches)).toEqual(movedDown);

    // Arbitrary permutation above maxOrder.
    const reversed = [...before].reverse();
    const revBatches = pinnedReorderBatches(before, reversed, 4);
    expect(revBatches.every(batch => batch.length <= 4)).toBe(true);
    expect(applyAll(revBatches)).toEqual(reversed);
  });

  it("Should reorder accumulated catalog pages across page boundaries without keeping duplicate moved roots", () => {
    const pageOf = (ids: readonly string[]) =>
      ({
        sessions: ids.map(id => session(id)),
        page: { has_more: false, limit: 100 },
      }) as unknown as SessionCatalogPageResponse;

    const pages = [pageOf(["p1", "p2"]), pageOf(["p3", "p4"])];
    const reordered = patchCatalogPages(pages, rows => applySessionSlotOrder(rows, ["p3", "p2"]));
    expect(reordered[0]?.sessions.map(item => item.id)).toEqual(["p1", "p3"]);
    expect(reordered[1]?.sessions.map(item => item.id)).toEqual(["p2", "p4"]);

    // Duplicate ancestor copy in a later page must not shadow a moved root's new slot.
    const withDup = [
      {
        sessions: [session("a"), session("a-child", undefined, "a"), session("b")],
        page: { has_more: true, limit: 100 },
      } as unknown as SessionCatalogPageResponse,
      {
        sessions: [session("a"), session("a-child-2", undefined, "a"), session("c")],
        page: { has_more: false, limit: 100 },
      } as unknown as SessionCatalogPageResponse,
    ];
    const deduped = patchCatalogPages(withDup, rows => applySessionSlotOrder(rows, ["c", "a"]));
    expect(deduped.flatMap(page => page.sessions.map(item => item.id))).toEqual([
      "c",
      "a-child",
      "b",
      "a-child-2",
      "a",
    ]);
  });
});

describe("visibleSessionOrder", () => {
  const base = { collapsedThreadIds: new Set<string>() };
  const order = (sessions: readonly SessionPayload[]) => sessions.map(item => item.id);

  // BR-10 (F-003): on the Always-on shelf a nested main is its own row, so a fold kept for the
  // outer main's thread elsewhere never hides it from the keyboard order.
  it("Should order a nested main as its own row on the Always-on shelf", () => {
    const outer = session("outer-main");
    const inner = session("inner-main", undefined, "outer-main");
    const folded = { collapsedThreadIds: new Set(["outer-main"]) };

    expect(order(visibleSessionOrder([outer, inner], { ...folded, shelf: "always_on" }))).toEqual([
      "outer-main",
      "inner-main",
    ]);
    expect(order(visibleSessionOrder([outer, inner], { ...folded, shelf: "active" }))).toEqual([
      "outer-main",
    ]);
  });

  it("Should match flat and grouped visible row order [UT-065]", () => {
    const rootA = session("sess-a");
    const childA = session("sess-a-child", undefined, "sess-a");
    const rootB = session("sess-b");

    expect(order(visibleSessionOrder([rootA, childA, rootB], base))).toEqual([
      "sess-a",
      "sess-a-child",
      "sess-b",
    ]);
    expect(
      order(
        visibleSessionOrder([rootA, childA, rootB], {
          ...base,
          collapsedThreadIds: new Set(["sess-a"]),
        })
      )
    ).toEqual(["sess-a", "sess-b"]);
    // A grouped list cycles each open group's own page; a collapsed group is skipped.
    expect(
      order(
        visibleSessionOrder([], {
          ...base,
          collapsedGroupKeys: new Set(["project:hidden"]),
          groups: [
            { key: "project:hidden", sessions: [rootA] },
            { key: "project:visible", sessions: [rootB] },
            { key: "user", sessions: [rootA, childA] },
          ],
        })
      )
    ).toEqual(["sess-b", "sess-a", "sess-a-child"]);
  });

  // Invariant (#1827): the keyboard cycle walks the Pinned section first while it is open (a
  // search opens it), then the list below; a folded Pinned section is skipped.
  it("Should cycle pinned rows before the list and skip them while Pinned is folded", () => {
    const pinned = session("pinned");
    const listed = session("listed");
    const source = (collapsed: readonly string[]): SessionListOrderSource => ({
      catalog: { sessions: [listed] },
      groups: [],
      groupBy: "none",
      groupFilters: {},
      sort: "last_activity",
      collapsedGroupKeys: new Set(collapsed),
      shelf: "active",
      pinned: { sessions: [pinned] },
    });
    const input = {
      queryClient: new QueryClient(),
      sessions: [],
      collapsedThreadIds: new Set<string>(),
      collapsedFolderIds: new Set<string>(),
    };

    expect(order(sessionListVisibleOrder(source([]), input))).toEqual(["pinned", "listed"]);
    const priority = { ...source([]), needsYou: { sessions: [session("asking"), listed] } };
    expect(order(sessionListVisibleOrder(priority, input))).toEqual(["asking", "listed"]);
    expect(order(sessionListVisibleOrder({ ...priority, topTab: "pinned" }, input))).toEqual([
      "pinned",
      "listed",
    ]);
    const child = { ...listed, tree_parent_session_id: "asking" };
    const folded = { ...priority, needsYou: { sessions: [session("asking"), child] } };
    expect(
      order(
        sessionListVisibleOrder(folded, {
          ...input,
          collapsedThreadIds: new Set(["asking"]),
        })
      )
    ).toEqual(["asking"]);
    expect(order(sessionListVisibleOrder(source(["pinned"]), input))).toEqual(["listed"]);
  });

  it("Should skip a grouped row optimistically moved into a collapsed folder", async () => {
    const queryClient = new QueryClient();
    const group = projectSessionGroup(
      "ws",
      { all: 1, working: 0, needs_you: 0 },
      { workspaces: [{ id: "ws", name: "Project" }], lens: { profile: "default" } },
      "en"
    );
    const view: SessionListOrderSource = {
      groups: [group],
      groupBy: "project",
      groupFilters: { limit: 100 },
      sort: "created",
      collapsedGroupKeys: new Set(),
      shelf: "active",
    };
    const input = {
      queryClient,
      sessions: [],
      ...base,
      collapsedFolderIds: new Set(["f"]),
    };
    queryClient.setQueryData(
      sessionFoldersOptions({ workspaceId: "ws", profile: "default" }).queryKey,
      [folder("f")]
    );
    const filters = sessionCatalogScopedFilters(
      group.scope,
      sessionListGroupFilters(view, group, true),
      group.lens
    );
    const root = sessionListPartitionOptions(filters, SESSION_LIST_ROOT_FOLDER, false);
    queryClient.setQueryData(root.queryKey, {
      pages: [{ sessions: [session("moving")], page: { has_more: false, limit: 100, total: 1 } }],
      pageParams: [undefined],
    });
    expect(order(sessionListVisibleOrder(view, input))).toEqual(["moving"]);

    const response = createDeferred<void>();
    const write = queryClient
      .getMutationCache()
      .build(queryClient, {
        mutationKey: sessionLayoutMutationKey("ws", "default"),
        mutationFn: () => response.promise,
      })
      .execute({
        partitionEdit: {
          update: (rows: readonly SessionPayload[]) => applySessionMove(rows, "moving", "f"),
        },
      });
    expect(order(sessionListVisibleOrder(view, input))).toEqual([]);
    expect(queryClient.getQueryData(root.queryKey)?.pages[0]?.page.total).toBe(1);
    response.resolve();
    await write;
  });

  // Invariant (#1732): the cycle walks a thread's children in the rows' order, active work first.
  it("Should cycle a thread's active children before the rest", () => {
    const root = session("root");
    const child = (id: string, badge: SessionPayload["badge"]) => ({
      ...session(id, undefined, "root"),
      badge,
    });

    expect(
      order(
        visibleSessionOrder(
          [
            root,
            child("done-a", "done"),
            child("idle-b", "idle"),
            child("running-c", "running"),
            child("waiting-d", "waiting-for-input"),
          ],
          base
        )
      )
    ).toEqual(["root", "running-c", "waiting-d", "done-a", "idle-b"]);
  });

  it("Should follow folder sections and skip sessions inside a collapsed folder", () => {
    const page = [session("r1"), session("a1", "fa"), session("b1", "fb"), session("a2", "fa")];
    const options = { ...base, folders: [folder("fa"), folder("fb")] };

    expect(order(visibleSessionOrder(page, options))).toEqual(["a1", "a2", "b1", "r1"]);
    expect(
      order(visibleSessionOrder(page, { ...options, collapsedFolderIds: new Set(["fa"]) }))
    ).toEqual(["b1", "r1"]);
  });

  it("Should apply folders only inside the group whose page is one pair", () => {
    const options = {
      ...base,
      collapsedFolderIds: new Set(["fa"]),
      groups: [
        // A pair group: its folders apply, so the collapsed folder hides a-filed.
        {
          key: "a",
          sessions: [session("a-filed", "fa"), session("a-root")],
          folders: [folder("fa")],
        },
        // No pair: folder members render as plain rows in served order.
        { key: "b", sessions: [session("b-filed", "fb"), session("b-root")] },
      ],
    };
    expect(order(visibleSessionOrder([], options))).toEqual(["a-root", "b-filed", "b-root"]);
    expect(order(visibleSessionOrder([], { ...options, filtering: true }))).toEqual([
      "a-filed",
      "a-root",
      "b-filed",
      "b-root",
    ]);
  });

  it("Should keep a search match inside a collapsed folder, as the list shows it", () => {
    const results = [session("a1", "fa"), session("r1")];
    const options = {
      ...base,
      folders: [folder("fa"), folder("fb")],
      collapsedFolderIds: new Set(["fa"]),
    };

    expect(order(visibleSessionOrder(results, { ...options, filtering: true }))).toEqual([
      "a1",
      "r1",
    ]);
    expect(order(visibleSessionOrder(results, options))).toEqual(["r1"]);
  });
});

describe("annotated child fold [UT-042]", () => {
  const order = (sessions: readonly SessionPayload[]) => sessions.map(item => item.id);
  const annotated = (row: SessionPayload, title: string, fold: boolean): SessionPayload => ({
    ...row,
    name: title,
    annotation: {
      namespace: "swarm",
      key: "sw_1",
      kind: fold ? "member" : "lead",
      name: row.id,
      fold,
    },
  });
  const lead = annotated(session("lead"), "Billing migration", false);
  const api = annotated(session("api", undefined, "lead"), "Invoice API", true);
  const schema = annotated(session("schema", undefined, "lead"), "Ledger schema", true);
  const backfill = annotated(session("backfill", undefined, "schema"), "Backfill helper", true);
  const swarm = [lead, api, schema, backfill];
  const folds = (input: { open?: string[]; collapsed?: string[]; filtering?: boolean } = {}) =>
    sessionThreadFolds({
      collapsedThreadIds: input.collapsed ?? [],
      openThreadIds: input.open ?? [],
      subagentThreadIds: [],
      foldAll: null,
      filtering: input.filtering ?? false,
    }).collapsedThreads;

  it("Should fold annotated members under their parent until the operator opens the branch", () => {
    const threads = buildSessionListThreads(swarm, "");

    expect(threadCollapsed(threads[0]!, folds())).toBe(true);
    expect(threadVisibleOrder(threads, folds())).toEqual(["lead"]);
    // The stored open wins; the helper stays folded under its member until that opens too.
    expect(threadCollapsed(threads[0]!, folds({ open: ["lead"] }))).toBe(false);
    expect(threadVisibleOrder(threads, folds({ open: ["lead"] }))).toEqual([
      "lead",
      "api",
      "schema",
    ]);
    expect(threadVisibleOrder(threads, folds({ open: ["lead", "schema"] }))).toEqual([
      "lead",
      "api",
      "schema",
      "backfill",
    ]);
    // A fold after an open is a stored choice too.
    expect(threadVisibleOrder(threads, folds({ collapsed: ["lead"] }))).toEqual(["lead"]);
  });

  it("Should show a matching folded member with its parent while a search is active", () => {
    const threads = buildSessionListThreads(swarm, "backfill");

    expect(threads[0]?.revealed).toBe(true);
    expect(threadVisibleOrder(threads, folds({ filtering: true }))).toEqual([
      "lead",
      "schema",
      "backfill",
    ]);
    // A server search (`q`) serves only matches and their ancestors: the list and the closed-rail
    // cycle build unfiltered threads, and the fold set's search flag reveals the served rows.
    const served = buildSessionListThreads([lead, schema, backfill], "");
    expect(served[0]?.revealed).toBeUndefined();
    expect(threadVisibleOrder(served, folds({ filtering: true }))).toEqual([
      "lead",
      "schema",
      "backfill",
    ]);
    expect(
      order(
        visibleSessionOrder([lead, schema, backfill], {
          collapsedThreadIds: folds({ filtering: true }),
          filtering: true,
        })
      )
    ).toEqual(["lead", "schema", "backfill"]);
    // The parent's own match reveals nothing: its members keep their default fold.
    expect(threadVisibleOrder(buildSessionListThreads(swarm, "billing"), folds())).toEqual([
      "lead",
    ]);
  });

  it("Should stop cyclic branches after one hop per input row", () => {
    const a = session("a", undefined, "b");
    const b = session("b", undefined, "a");
    const leaf = session("leaf", undefined, "a");

    const { top, nested } = annotatedThreadBranches([a, b, leaf]);

    expect(top).toEqual([]);
    expect([...nested]).toEqual([
      ["b", [a]],
      ["a", [b, leaf]],
    ]);
  });

  it("Should resolve duplicate rows separately and follow the last matching parent", () => {
    const first = session("same", undefined, "missing");
    const last = session("same", undefined, "api");
    const leaf = session("leaf", undefined, "same");
    const remote = withSessionComputer(session("leaf", undefined, "same"), "cmp_remote");

    const { top, nested } = annotatedThreadBranches([first, leaf, remote, last, api]);

    expect(top).toEqual([first, remote, api]);
    expect([...nested]).toEqual([["api", [leaf, last]]]);
  });

  it("Should nest every row of a deep helper chain under its top member in thread order", () => {
    const helpers = Array.from({ length: 40 }, (_, index) =>
      annotated(
        session(`h${index}`, undefined, index === 0 ? "api" : `h${index - 1}`),
        `Helper ${index}`,
        true
      )
    );
    const threads = buildSessionListThreads([lead, api, schema, ...helpers], "");

    expect(threadVisibleOrder(threads, folds({ open: ["lead"] }))).toEqual([
      "lead",
      "api",
      "schema",
    ]);
    expect(threadVisibleOrder(threads, folds({ open: ["lead", "api"] }))).toEqual([
      "lead",
      "api",
      ...helpers.map(helper => helper.id),
      "schema",
    ]);
  });

  it("Should keep children without an annotation unfolded as before", () => {
    const plain = [session("root"), session("child", undefined, "root")];
    const threads = buildSessionListThreads(plain, "");

    expect(threads[0]?.foldsByDefault).toBe(false);
    expect(threadVisibleOrder(threads, folds())).toEqual(["root", "child"]);
    expect(threadVisibleOrder(threads, folds({ collapsed: ["root"] }))).toEqual(["root"]);
  });
});

describe("archive and Filter thread folds", () => {
  const folds = (input: {
    archive?: boolean;
    contextOpen?: boolean;
    collapsed?: string[];
    current?: string;
  }) =>
    sessionThreadFolds({
      collapsedThreadIds: input.collapsed ?? [],
      openThreadIds: [],
      subagentThreadIds: [],
      foldAll: null,
      filtering: false,
      archive: input.archive,
      contextOpen: input.contextOpen,
      currentRowKey: input.current,
    }).collapsedThreads;

  it("Should fold archive threads, but never their subagents, until the operator opens one", () => {
    const threads = buildSessionListThreads(
      [session("root"), session("child", undefined, "root"), subagent("sub", "root")],
      ""
    );

    expect(threadCollapsed(threads[0]!, folds({}))).toBe(false);
    expect(threadVisibleOrder(threads, folds({}))).toEqual(["root", "child", "sub"]);
    expect(threadCollapsed(threads[0]!, folds({ archive: true }))).toBe(true);
    // The archive lists a subagent only under a parent whose own list hides archived rows.
    expect(threadVisibleOrder(threads, folds({ archive: true }))).toEqual(["root", "sub"]);
    expect(threadVisibleOrder(threads, folds({ contextOpen: true, collapsed: ["root"] }))).toEqual([
      "root",
    ]);
  });

  it("Should open a context row's thread while a Filter applies, unless folded by hand", () => {
    const context = { ...session("parent"), listContext: true as const };
    const threads = buildSessionListThreads([context, session("match", undefined, "parent")], "");

    expect(threadCollapsed(threads[0]!, folds({ archive: true, contextOpen: true }))).toBe(false);
    expect(
      threadCollapsed(
        threads[0]!,
        folds({ archive: true, contextOpen: true, collapsed: ["parent"] })
      )
    ).toBe(true);
    // Without a Filter the archive rule decides, context row or not.
    expect(threadCollapsed(threads[0]!, folds({ archive: true }))).toBe(true);
  });

  it("Should open a nested context branch to its match while a Filter applies", () => {
    const helper = {
      ...session("helper", undefined, "member"),
      annotation: { namespace: "swarm", key: "sw_1", kind: "helper", name: "helper", fold: true },
    } as SessionPayload;
    const threads = buildSessionListThreads(
      [
        { ...session("root"), listContext: true as const },
        { ...session("member", undefined, "root"), listContext: true as const },
        helper,
      ],
      ""
    );

    expect(threadVisibleOrder(threads, folds({ contextOpen: true }))).toEqual([
      "root",
      "member",
      "helper",
    ]);
    // A fold by hand still closes the nested branch.
    expect(
      threadVisibleOrder(threads, folds({ contextOpen: true, collapsed: ["member"] }))
    ).toEqual(["root", "member"]);
  });

  it("Should keep the subagent on screen in a folded thread's visible order", () => {
    const plain = buildSessionListThreads(
      [session("root"), session("child", undefined, "root"), subagent("sub", "root")],
      ""
    );
    const lead = {
      ...session("lead"),
      annotation: { namespace: "swarm", key: "sw_1", kind: "lead", name: "lead", fold: false },
    } as SessionPayload;
    const member = {
      ...session("member", undefined, "lead"),
      annotation: { namespace: "swarm", key: "sw_1", kind: "member", name: "member", fold: true },
    } as SessionPayload;
    const annotated = buildSessionListThreads(
      [lead, member, subagent("helper", "lead"), subagent("viewed", "lead")],
      ""
    );

    expect(
      threadVisibleOrder(plain, folds({ contextOpen: true, collapsed: ["root"], current: "sub" }))
    ).toEqual(["root", "sub"]);
    expect(threadVisibleOrder(annotated, folds({ contextOpen: true, current: "viewed" }))).toEqual([
      "lead",
      "viewed",
    ]);
  });
});

describe("applySessionsMovedFirst", () => {
  const order = (sessions: readonly SessionPayload[]) =>
    sessions.map(entry => [entry.id, entry.folder_id ?? null]);

  it("Should lead the folder's members with the moved sessions in listed order", () => {
    const page = [session("r1"), session("f1", "fa"), session("f2", "fa"), session("r2")];

    expect(order(applySessionsMovedFirst(page, "fa", ["r2", "r1"]))).toEqual([
      ["r2", "fa"],
      ["r1", "fa"],
      ["f1", "fa"],
      ["f2", "fa"],
    ]);
    expect(order(applySessionsMovedFirst(page, "fb", ["f2", "r1"]))).toEqual([
      ["f2", "fb"],
      ["r1", "fb"],
      ["f1", "fa"],
      ["r2", null],
    ]);
  });

  it("Should keep slots for a move to the root, whose unplaced sessions lead", () => {
    const page = [session("r1"), session("f1", "fa"), session("r2")];

    expect(order(applySessionsMovedFirst(page, null, ["f1"]))).toEqual([
      ["r1", null],
      ["f1", null],
      ["r2", null],
    ]);
  });
});

describe("sessionBulkMove", () => {
  it("Should skip the catalog when no rows are selected", () => {
    const root = session("r1");
    const catalog = [root];
    const readRow = vi.fn(() => root);
    Object.defineProperty(catalog, 0, { get: readRow });

    expect(sessionBulkMove(catalog, new Set(), ["r1"])).toEqual({
      sessions: [],
      computerIds: [],
      profileIds: [],
    });
    expect(readRow).not.toHaveBeenCalled();
  });

  it("Should move selected thread roots in on-screen order, hidden ones last in catalog order", () => {
    const catalog = [
      session("r1"),
      session("child", undefined, "r1"),
      session("hidden-b"),
      session("f1", "fa"),
      session("hidden-a"),
    ];
    const move = sessionBulkMove(catalog, new Set(["hidden-a", "r1", "child", "f1", "hidden-b"]), [
      "f1",
      "r1",
      "child",
    ]);

    expect(move.sessions.map(entry => entry.id)).toEqual(["f1", "r1", "hidden-b", "hidden-a"]);
    expect(move.profileIds).toEqual([primarySessionFixture.profile_id ?? ""]);
    expect(sessionBulkMoveBlockedReason(move)).toBeNull();
  });

  // BR-10 (F-003): on the Always-on shelf a nested main is a row of its own, so it moves alone.
  it("Should move a nested main on its own from the Always-on shelf", () => {
    const catalog = [session("outer-main"), session("inner-main", undefined, "outer-main")];
    const selected = new Set(["inner-main"]);

    const shelf = sessionBulkMove(
      catalog,
      selected,
      ["outer-main", "inner-main"],
      "en",
      "always_on"
    );
    expect(shelf.sessions.map(entry => entry.id)).toEqual(["inner-main"]);
    expect(sessionBulkMoveBlockedReason(shelf)).toBeNull();
    // The active list keeps the hierarchy: a child moves with its parent.
    expect(sessionBulkMove(catalog, selected, ["outer-main", "inner-main"]).sessions).toEqual([]);
  });

  // CodeRabbit round 4: an earlier label section can hold an agent as a context ancestor; that
  // copy must not shadow the agent's listed row in an Always-on move.
  it("Should move an agent once from the Always-on shelf when a context copy precedes its row", () => {
    const catalog = [{ ...session("agent"), listContext: true as const }, session("agent")];

    const move = sessionBulkMove(catalog, new Set(["agent"]), ["agent"], "en", "always_on");
    expect(move.sessions.map(entry => entry.id)).toEqual(["agent"]);
    expect(move.sessions[0]?.listContext).toBeUndefined();
  });

  it("Should write only sessions outside the target container", () => {
    const sessions = [session("f1", "fa"), session("r1"), session("f2", "fb")];

    expect(sessionBulkMoveIds(sessions, "fa")).toEqual(["r1", "f2"]);
    expect(sessionBulkMoveIds(sessions, null)).toEqual(["f1", "f2"]);
    expect(sessionBulkMoveIds([session("f1", "fa")], "fa")).toEqual([]);
  });

  it("Should block a selection of child rows or one spanning profiles", () => {
    const children = sessionBulkMove(
      [session("r1"), session("child", undefined, "r1"), subagent("orphan", "gone")],
      new Set(["child", "orphan"]),
      []
    );
    expect(children.sessions).toEqual([]);
    expect(sessionBulkMoveBlockedReason(children)).toBe("Child sessions move with their parent.");

    const profiles = sessionBulkMove(
      [
        { ...session("a"), profile_id: "p1" },
        { ...session("b"), profile_id: "p2" },
      ],
      new Set(["a", "b"]),
      ["a", "b"]
    );
    expect(sessionBulkMoveBlockedReason(profiles)).toBe(
      "Select sessions from one profile to move them."
    );
  });
});

describe("project folders", () => {
  const facet = (all: number) => ({
    all,
    working: 0,
    needs_you: 0,
    idle: all,
    finished: 0,
    terminal_approvals: 0,
    instances_needing_attention: 0,
    board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: 0 },
  });
  const groups = projectSessionGroups(
    {
      by_workspace: ["ws-a", "ws-b", "ws-c", ""].map(id => ({
        workspace_id: id,
        facets: facet(1),
      })),
    },
    {
      workspaces: [
        { id: "ws-a", name: "A" },
        { id: "ws-b", name: "B" },
        { id: "ws-c", name: "C" },
      ],
      lens: { profile: "default" },
    },
    "en"
  );
  const folder = (id: string, position: number) => ({
    id,
    name: id,
    position,
    profile_id: "default",
    workspace_count: 0,
    created_at: "2026-10-29T00:00:00Z",
    updated_at: "2026-10-29T00:00:00Z",
  });
  const layout = {
    folders: [folder("f2", 1), folder("f1", 0)],
    placements: [
      { workspace_id: "ws-c", folder_id: "f1", position: 1 },
      { workspace_id: "ws-a", folder_id: "f1", position: 0 },
      { workspace_id: "@user", position: 0 },
      // A placement into a folder the read no longer lists falls back to the root.
      { workspace_id: "ws-b", folder_id: "gone", position: 0 },
    ],
  };

  it("Should put folders first, then placed root projects, then the rest as served", () => {
    const tree = buildProjectGroupTree(groups, layout);
    expect(tree.folders.map(node => [node.folder.id, node.groups.map(group => group.key)])).toEqual(
      [
        ["f1", ["project:ws-a", "project:ws-c"]],
        ["f2", []],
      ]
    );
    expect(tree.root.map(group => group.key)).toEqual(["user", "project:ws-b"]);
    expect(projectGroupContainerIds(tree, null)).toEqual(["@user", "ws-b"]);
  });

  it("Should hide projects with no sessions in view, and their folder, unless empty projects show", () => {
    const workspaces = [
      { id: "ws-a", name: "A" },
      { id: "ws-b", name: "B" },
      { id: "ws-c", name: "C" },
      { id: "ws-d", name: "D" },
    ];
    // Only B has sessions in this view; A and C are filed in f1, D was never placed.
    const served = groups.filter(group => group.key === "project:ws-b");
    const input = { workspaces, lens: { profile: "default" }, placements: layout.placements };

    const hidden = projectGroupsForView(served, { ...input, showEmpty: false }, "en");
    const calm = buildProjectGroupTree(hidden, layout, { hideEmptyFolders: true });
    // f1 holds only empty projects and hides with them; f2 holds none and stays for a drop.
    expect(calm.folders.map(node => [node.folder.id, node.groups.length])).toEqual([["f2", 0]]);
    expect(calm.root.map(group => group.key)).toEqual(["project:ws-b"]);

    const shown = projectGroupsForView(served, { ...input, showEmpty: true }, "en");
    const full = buildProjectGroupTree(shown, layout);
    expect(full.folders[0]!.groups.map(group => [group.key, group.total])).toEqual([
      ["project:ws-a", 0],
      ["project:ws-c", 0],
    ]);
    // Placed User leads the root; never-placed D follows in switcher order.
    expect(full.root.map(group => [group.key, group.total])).toEqual([
      ["user", 0],
      ["project:ws-b", 1],
      ["project:ws-d", 0],
    ]);
    // Without a placed User or with nothing registered, nothing extra joins.
    expect(
      projectGroupsForView(served, { workspaces: [], lens: input.lens, showEmpty: true }, "en")
    ).toEqual(served);
  });

  it("Should keep hidden folders and projects in their slots when what shows is reordered", () => {
    const verbs = {
      folders: [folder("f1", 0), folder("f2", 1), folder("f3", 2)],
      placements: [
        { workspace_id: "ws-x", position: 0 },
        { workspace_id: "ws-a", position: 1 },
        { workspace_id: "ws-b", position: 2 },
        // An unregistered placement is never written back.
        { workspace_id: "ws-gone", position: 3 },
        { workspace_id: "ws-c", folder_id: "f2", position: 0 },
      ],
      moveFolder: vi.fn(),
      reorderFolders: vi.fn(),
      reorderWorkspaces: vi.fn(),
    };
    // f1 hides (its projects are empty); f2 and f3 show.
    const tree = {
      folders: [
        { folder: verbs.folders[1]!, groups: [] },
        { folder: verbs.folders[2]!, groups: [] },
      ],
      root: [],
    };
    const shown = withShownOrder(verbs, tree, new Set(["ws-x", "ws-a", "ws-b", "ws-c", "ws-new"]));

    shown.reorderFolders(["f3", "f2"]);
    expect(verbs.reorderFolders).toHaveBeenLastCalledWith(["f1", "f3", "f2"]);
    shown.moveFolder("f3", -1);
    expect(verbs.reorderFolders).toHaveBeenLastCalledWith(["f1", "f3", "f2"]);
    expect(verbs.moveFolder).not.toHaveBeenCalled();

    // Hidden ws-x keeps the root's first slot when the shown A and B swap.
    shown.reorderWorkspaces(null, ["ws-b", "ws-a"]);
    expect(verbs.reorderWorkspaces).toHaveBeenLastCalledWith(null, ["ws-x", "ws-b", "ws-a"]);
    // A project just moved into a folder takes a slot after its members.
    shown.reorderWorkspaces("f2", ["ws-new", "ws-c"]);
    expect(verbs.reorderWorkspaces).toHaveBeenLastCalledWith("f2", ["ws-new", "ws-c"]);
  });

  it("Should move, order, and unfile projects optimistically without touching others", () => {
    const moved = applyWorkspaceMove(layout, "@user", "f1");
    expect(moved.placements).toContainEqual({
      workspace_id: "@user",
      folder_id: "f1",
      position: 2,
    });

    const ordered = applyWorkspaceOrder(layout, "f1", ["ws-c"]);
    expect(
      ordered.placements
        .filter(row => row.folder_id === "f1")
        .sort((l, r) => l.position - r.position)
    ).toEqual([
      { workspace_id: "ws-c", folder_id: "f1", position: 0 },
      { workspace_id: "ws-a", folder_id: "f1", position: 1 },
    ]);
    expect(ordered.placements).toContainEqual({ workspace_id: "@user", position: 0 });

    const removed = applyWorkspaceFolderRemoval(layout, "f1");
    expect(removed.folders.map(row => row.id)).toEqual(["f2"]);
    expect(removed.placements.map(row => row.workspace_id)).toEqual(["@user", "ws-b"]);
  });
});

describe("cross-computer folder move and drag refusal (T-F2)", () => {
  it("Should distinguish pairs by computer and refuse bulk folder moves across computers", () => {
    expect(
      sessionListPairKey({ computerId: "local", workspaceId: "ws", profile: "default" })
    ).not.toBe(
      sessionListPairKey({ computerId: "cmp_devbox", workspaceId: "ws", profile: "default" })
    );

    const localRow = session("s-local");
    const remoteRow = withSessionComputer(session("s-remote"), "cmp_devbox");
    const localKey = sessionRowKey({ computerId: "local", sessionId: "s-local" });
    const remoteKey = sessionRowKey({ computerId: "cmp_devbox", sessionId: "s-remote" });

    const move = sessionBulkMove([localRow, remoteRow], new Set([localKey, remoteKey]), [
      localKey,
      remoteKey,
    ]);
    expect(move.computerIds).toEqual(["local", "cmp_devbox"]);
    expect(sessionBulkMoveBlockedReason(move)).toBe(getSessionBulkMoveDifferentComputers());
  });

  it("Should flag another computer as refused while dragging across computers", () => {
    sessionDragComputerStore.trigger.started({ computerId: "cmp_devbox" });
    sessionDragComputerStore.trigger.hoveredComputer({ computerId: "cmp_studio" });
    expect(sessionDragComputerStore.getSnapshot().context.refusedComputerId).toBe("cmp_studio");

    sessionDragComputerStore.trigger.hoveredComputer({ computerId: "cmp_devbox" });
    expect(sessionDragComputerStore.getSnapshot().context.refusedComputerId).toBeNull();

    sessionDragComputerStore.trigger.ended();
    expect(sessionDragComputerStore.getSnapshot().context.sourceComputerId).toBeNull();
  });
});
