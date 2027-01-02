// Suite: session-hierarchy
// Invariant: sessions nest under their loaded hierarchy parent (orphans stay roots;
// forked sessions and continuations of top-level sessions are top-level, while a
// continuation takes its predecessor's place under the catalog-resolved tree parent),
// thread collection flattens descendants in list order, and collapsed-thread
// signals surface the most urgent child state. A subagent of a session on another computer nests
// under that session when the list has it, and stays a root when it does not. Only a subagent whose named parent has no
// catalog title reads as orphaned: a parent outside the page keeps its title.
// Owning layer: unit (systems/session/lib)
import { describe, expect, it } from "vitest";

import { sessionRuntime } from "../../mocks/fixtures";
import type { SessionPayload } from "../../types";
import {
  buildSessionTree,
  childSessionSignalState,
  collectThreadSessions,
  filterThreadSessions,
  isOrphanedSubagentSession,
} from "../session-hierarchy";
import { sessionCatalogPageRows } from "../session-catalog-ancestors";
import { sessionRowKeyFor } from "../session-row-ref";
import { subagentContextRequests, withSubagentContext } from "../session-subagent-context";
import { sessionPermissionDefaults } from "@/systems/session/mocks/fixtures";

function treeSession(
  id: string,
  options: {
    parent?: string;
    kind?: NonNullable<SessionPayload["lineage"]>["kind"];
    badge?: SessionPayload["badge"];
    sessionType?: SessionPayload["type"];
    treeParent?: string;
  } = {}
): SessionPayload {
  return {
    ...(options.treeParent ? { tree_parent_session_id: options.treeParent } : {}),
    supervision: null,
    profile_id: "00000000000000000000000000",
    profile_name: "default",
    scope: "workspace",
    ...sessionPermissionDefaults,
    effective_workspace_access: "",
    id,
    name: `Session ${id}`,
    agent_name: "coder",
    runtime: sessionRuntime("claude"),
    workspace_id: "ws-1",
    state: "active",
    type: options.sessionType ?? "user",
    badge: options.badge ?? "running",
    board_column: "working",
    pull_request: null,
    pull_request_lookup: null,
    attachable: true,
    archived_at: null,
    available_commands: [],
    pending_interactions: [],
    ...(options.parent
      ? {
          lineage: {
            parent_session_id: options.parent,
            root_session_id: options.parent,
            ...(options.kind ? { kind: options.kind } : {}),
            spawn_depth: 1,
            auto_stop_on_parent: false,
            notify_creator: true,
            spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
            permission_policy: {
              tools: [],
              skills: [],
              mcp_servers: [],
              workspace_paths: [],
            },
          },
        }
      : {}),
    created_at: "2026-04-17T12:00:00Z",
    updated_at: "2026-04-17T18:00:00Z",
  };
}

describe("buildSessionTree", () => {
  it("Should nest children under a loaded parent and keep orphans as roots", () => {
    const root = treeSession("sess-root");
    const child = treeSession("sess-child", { parent: "sess-root" });
    const orphan = treeSession("sess-orphan", { parent: "sess-unloaded" });

    const tree = buildSessionTree([root, child, orphan]);

    expect(tree.roots.map(session => session.id)).toEqual(["sess-root", "sess-orphan"]);
    expect(tree.childrenByParent.get("sess-root")?.map(session => session.id)).toEqual([
      "sess-child",
    ]);
  });

  it("Should nest a subagent under its parent on another computer", () => {
    const remoteChild = (id: string, parentComputer: string, computerId?: string) => {
      const session = treeSession(id, { parent: "unused", kind: "spawn" });
      return {
        ...session,
        ...(computerId ? { computerId } : {}),
        lineage: {
          ...session.lineage!,
          parent_session_id: undefined,
          root_session_id: id,
          spawn_role: "subagent",
        },
        started_by: {
          kind: "computer",
          computer_id: parentComputer,
          session_id: "sess-lead",
        },
      } satisfies SessionPayload;
    };
    const local = treeSession("sess-lead");
    const remoteLead = { ...local, computerId: "cmp_studio" };
    // This computer has no account ID in its rows.
    const childThere = remoteChild("sess-there", "cmp_here", "cmp_studio");
    const childHere = remoteChild("sess-here", "cmp_studio");

    const tree = buildSessionTree([local, remoteLead, childThere, childHere]);
    expect(tree.roots).toEqual([local, remoteLead]);
    expect(tree.childrenByParent.get(sessionRowKeyFor(local))).toEqual([childThere]);
    expect(tree.childrenByParent.get(sessionRowKeyFor(remoteLead))).toEqual([childHere]);

    expect(buildSessionTree([childThere, childHere]).roots).toEqual([childThere, childHere]);
  });

  it("Should nest a system Goal under its loaded origin session", () => {
    const origin = treeSession("sess-origin");
    const goal = treeSession("sess-goal", {
      parent: "sess-origin",
      sessionType: "system",
    });

    const tree = buildSessionTree([origin, goal]);

    expect(tree.roots.map(session => session.id)).toEqual(["sess-origin"]);
    expect(tree.childrenByParent.get("sess-origin")?.map(session => session.id)).toEqual([
      "sess-goal",
    ]);
  });

  it("Should keep continued and forked sessions top-level while spawned children nest", () => {
    const source = treeSession("sess-source");
    const continued = treeSession("sess-continued", { parent: "sess-source", kind: "continue" });
    const forked = treeSession("sess-forked", { parent: "sess-source", kind: "fork" });
    const spawned = treeSession("sess-spawned", { parent: "sess-source", kind: "spawn" });
    const spawnedByContinued = treeSession("sess-worker", {
      parent: "sess-continued",
      kind: "spawn",
    });

    const tree = buildSessionTree([source, continued, forked, spawned, spawnedByContinued]);

    expect(tree.roots.map(session => session.id)).toEqual([
      "sess-source",
      "sess-continued",
      "sess-forked",
    ]);
    expect(tree.childrenByParent.get("sess-source")?.map(session => session.id)).toEqual([
      "sess-spawned",
    ]);
    expect(tree.childrenByParent.get("sess-continued")?.map(session => session.id)).toEqual([
      "sess-worker",
    ]);
  });

  it("Should nest repeated continuations of a child in its original parent's thread", () => {
    const conductor = treeSession("sess-conductor");
    const interrupted = treeSession("sess-worker", {
      parent: "sess-conductor",
      kind: "provenance",
    });
    const continued = treeSession("sess-worker-2", {
      parent: "sess-worker",
      kind: "continue",
      treeParent: "sess-conductor",
    });
    const continuedAgain = treeSession("sess-worker-3", {
      parent: "sess-worker-2",
      kind: "continue",
      treeParent: "sess-conductor",
    });

    const tree = buildSessionTree([conductor, interrupted, continued, continuedAgain]);

    expect(tree.roots.map(session => session.id)).toEqual(["sess-conductor"]);
    expect(tree.childrenByParent.get("sess-conductor")?.map(session => session.id)).toEqual([
      "sess-worker",
      "sess-worker-2",
      "sess-worker-3",
    ]);
  });

  it("Should keep a continuation a root when its tree parent is not loaded", () => {
    const continued = treeSession("sess-worker-2", {
      parent: "sess-worker",
      kind: "continue",
      treeParent: "sess-conductor",
    });

    const tree = buildSessionTree([continued]);

    expect(tree.roots.map(session => session.id)).toEqual(["sess-worker-2"]);
  });

  it("Should keep a self-parented session as a root", () => {
    const cyclic = treeSession("sess-cyclic", { parent: "sess-cyclic" });
    const tree = buildSessionTree([cyclic]);
    expect(tree.roots.map(session => session.id)).toEqual(["sess-cyclic"]);
    expect(tree.childrenByParent.size).toBe(0);
  });

  it("Should keep every participant in a multi-session cycle visible as a root", () => {
    const first = treeSession("sess-first", { parent: "sess-second" });
    const second = treeSession("sess-second", { parent: "sess-first" });
    const child = treeSession("sess-child", { parent: "sess-first" });

    const tree = buildSessionTree([first, second, child]);

    expect(tree.roots.map(session => session.id)).toEqual(["sess-first", "sess-second"]);
    expect(tree.childrenByParent.get("sess-first")?.map(session => session.id)).toEqual([
      "sess-child",
    ]);
  });
});

describe("isOrphanedSubagentSession", () => {
  const subagent = (parent: string, parentTitle?: string): SessionPayload => {
    const session = treeSession("sub", { parent });
    return {
      ...session,
      lineage: { ...session.lineage!, spawn_role: "subagent" },
      ...(parentTitle === undefined ? {} : { parent_title: parentTitle }),
    };
  };

  it.each([
    { case: "a parent with no title", session: subagent("gone", ""), orphaned: true },
    { case: "a parent the catalog never titled", session: subagent("gone"), orphaned: true },
    { case: "a titled parent off the page", session: subagent("p", "Plan"), orphaned: false },
    { case: "a blank parent id", session: subagent("  ", ""), orphaned: false },
    {
      case: "a child, not a subagent",
      session: treeSession("c", { parent: "x" }),
      orphaned: false,
    },
    { case: "a root session", session: treeSession("root"), orphaned: false },
  ])("Should read $case as orphaned: $orphaned", ({ session, orphaned }) => {
    expect(isOrphanedSubagentSession(session)).toBe(orphaned);
  });
});

describe("collectThreadSessions", () => {
  it("Should flatten deep descendants into their root thread in depth-first order", () => {
    const sessions = [
      treeSession("sess-root"),
      treeSession("sess-a", { parent: "sess-root" }),
      treeSession("sess-a1", { parent: "sess-a" }),
      treeSession("sess-b", { parent: "sess-root" }),
    ];
    const tree = buildSessionTree(sessions);

    expect(collectThreadSessions("sess-root", tree.childrenByParent).map(s => s.id)).toEqual([
      "sess-a",
      "sess-a1",
      "sess-b",
    ]);
    expect(collectThreadSessions("sess-b", tree.childrenByParent)).toEqual([]);
  });

  it("Should retain one matching descendant and its ancestors in linear tree order", () => {
    const sessions = [
      treeSession("sess-root"),
      treeSession("sess-parent", { parent: "sess-root" }),
      treeSession("sess-match", { parent: "sess-parent" }),
      treeSession("sess-sibling", { parent: "sess-root" }),
    ];
    const tree = buildSessionTree(sessions);

    expect(
      filterThreadSessions(
        sessions[0]!,
        tree.childrenByParent,
        session => session.id === "sess-match"
      )?.map(session => session.id)
    ).toEqual(["sess-parent", "sess-match"]);
  });
});

describe("childSessionSignalState", () => {
  it("Should rank waiting on the operator above failures above running", () => {
    const running = treeSession("sess-running", { parent: "p", badge: "running" });
    const hung = treeSession("sess-hung", { parent: "p", badge: "hung" });
    const waiting = treeSession("sess-waiting", { parent: "p", badge: "waiting-for-auth" });
    const asking = treeSession("sess-asking", { parent: "p", badge: "waiting-for-input" });
    const failed = treeSession("sess-failed", { parent: "p", badge: "failed" });
    const stopped = treeSession("sess-stopped", { parent: "p", badge: "stopped" });
    const unverified = treeSession("sess-unverified", { parent: "p", badge: "needs-attention" });

    expect(childSessionSignalState([stopped])).toBeNull();
    expect(childSessionSignalState([stopped, running])).toBe("running");
    expect(childSessionSignalState([running, hung])).toBe("failed");
    expect(childSessionSignalState([running, failed])).toBe("failed");
    expect(childSessionSignalState([running, hung, waiting])).toBe("attention");
    expect(childSessionSignalState([running, asking])).toBe("attention");
    expect(childSessionSignalState([failed, asking])).toBe("attention");
    // An unverified stop needs the operator: it escalates like any needs-you ask.
    expect(childSessionSignalState([running, unverified])).toBe("attention");
  });

  it("Should leave finished-unseen work unsignalled — done is an inbox item, not an escalation", () => {
    const done = treeSession("sess-done", { parent: "p", badge: "done" });
    const running = treeSession("sess-running", { parent: "p", badge: "running" });

    expect(childSessionSignalState([done])).toBeNull();
    expect(childSessionSignalState([done, running])).toBe("running");
  });
});

// S9: subagent sessions are off the page; context rules decide which ancestors to read and
// where the rows land, so a subagent always nests and never becomes a root.
describe("subagent context", () => {
  const subagent = (id: string, parent: string): SessionPayload => {
    const session = treeSession(id, { parent });
    return { ...session, lineage: { ...session.lineage!, spawn_role: "subagent" } };
  };
  const ids = (sessions: readonly SessionPayload[]) => sessions.map(session => session.id);

  it("Should request each missing hop and nest a depth-3 reveal under the on-page ancestor", () => {
    const root = treeSession("root");
    const a = subagent("a", "root");
    const b = subagent("b", "a");
    const viewed = subagent("viewed", "b");
    const input = { sessions: [root], revealed: viewed, searching: false };

    expect(subagentContextRequests({ ...input, loaded: new Map() })).toEqual([
      { sessionId: "b", workspaceId: "ws-1" },
    ]);
    expect(subagentContextRequests({ ...input, loaded: new Map([["b", b]]) })).toEqual([
      { sessionId: "a", workspaceId: "ws-1" },
    ]);
    const loaded = new Map([
      ["a", a],
      ["b", b],
    ]);
    expect(subagentContextRequests({ ...input, loaded })).toEqual([]);
    const listed = withSubagentContext({ ...input, loaded });
    expect(ids(listed)).toEqual(["root", "a", "b", "viewed"]);
    expect(buildSessionTree(listed).roots.map(session => session.id)).toEqual(["root"]);
  });

  it("Should reveal nothing when the chain reaches a non-subagent ancestor off the page", () => {
    const offPage = treeSession("off-page");
    const viewed = subagent("viewed", "off-page");
    const listed = withSubagentContext({
      sessions: [treeSession("other")],
      loaded: new Map([["off-page", offPage]]),
      revealed: viewed,
      searching: false,
    });

    expect(ids(listed)).toEqual(["other"]);
  });

  it("Should lead a search match's thread with its non-matching ancestor and hold it while loading", () => {
    const parent = treeSession("parent");
    const middle = subagent("middle", "parent");
    const match = subagent("match", "middle");
    const page = [treeSession("other"), match];

    expect(
      ids(withSubagentContext({ sessions: page, loaded: new Map(), searching: true }))
    ).toEqual(["other"]);
    const listed = withSubagentContext({
      sessions: page,
      loaded: new Map([
        ["middle", middle],
        ["parent", parent],
      ]),
      searching: true,
    });
    expect(ids(listed)).toEqual(["other", "parent", "middle", "match"]);
    expect(buildSessionTree(listed).roots.map(session => session.id)).toEqual(["other", "parent"]);
  });

  // Invariant: on the Archived shelf an archived subagent session nests under its active
  // parent, read as a context row; one whose parent is on the shelf stays in that parent's
  // subagent list instead of showing twice.
  it("Should nest archived subagent sessions on the Archived shelf without duplicates", () => {
    const active = treeSession("active");
    const archivedParent = treeSession("archived-parent");
    const underActive = subagent("under-active", "active");
    const underArchived = subagent("under-archived", "archived-parent");
    const input = {
      sessions: [archivedParent, underArchived, underActive],
      searching: false,
      archiveShelf: true,
    };

    expect(subagentContextRequests({ ...input, loaded: new Map() })).toEqual([
      { sessionId: "active", workspaceId: "ws-1" },
    ]);
    const listed = withSubagentContext({ ...input, loaded: new Map([["active", active]]) });
    expect(ids(listed)).toEqual(["archived-parent", "active", "under-active"]);
    expect(buildSessionTree(listed).roots.map(session => session.id)).toEqual([
      "archived-parent",
      "active",
    ]);
  });

  // Invariant: the archive envelope sends an archived subagent in `sessions` and its active parent
  // in `ancestors`. That parent's subagent list hides archived rows, so the child stays a row.
  it("Should keep an archived subagent under a catalog context parent on the Archived shelf", () => {
    const active = treeSession("active");
    const archived = {
      ...subagent("archived-sub", "active"),
      archived_at: "2026-10-08T13:00:00Z",
    };
    const page = sessionCatalogPageRows({ sessions: [archived], ancestors: [active] });
    const input = { sessions: page, searching: false, archiveShelf: true };

    expect(subagentContextRequests({ ...input, loaded: new Map() })).toEqual([]);
    const listed = withSubagentContext({ ...input, loaded: new Map() });
    expect(ids(listed)).toEqual(["active", "archived-sub"]);
    expect(listed[0]?.listContext).toBe(true);
    expect(buildSessionTree(listed).roots.map(session => session.id)).toEqual(["active"]);
  });

  // Invariant: a Filter's matched subagent stays a row under its matched parent. The parent's
  // subagent list reads every subagent without the facets, so it cannot stand in for the match.
  it.each([
    { shelf: "the Archived shelf", archiveShelf: true },
    { shelf: "the active list", archiveShelf: false },
  ])(
    "Should keep a filtered subagent match under its matched parent on $shelf",
    ({ archiveShelf }) => {
      const parent = { ...treeSession("parent"), archived_at: "2026-10-08T13:00:00Z" };
      const match = { ...subagent("match", "parent"), archived_at: "2026-10-08T13:00:00Z" };
      const page = sessionCatalogPageRows({ sessions: [parent, match], ancestors: [] });
      const input = { sessions: page, searching: false, archiveShelf, filtering: true };

      expect(subagentContextRequests({ ...input, loaded: new Map() })).toEqual([]);
      const listed = withSubagentContext({ ...input, loaded: new Map() });
      expect(ids(listed)).toEqual(["parent", "match"]);
      expect(buildSessionTree(listed).roots.map(session => session.id)).toEqual(["parent"]);
    }
  );

  // Invariant: a subagent row whose own subagents are on the shelf stays a session row, since
  // only its branch shows them; the deepest row is the duplicate that leaves.
  it("Should keep a middle subagent row on the Archived shelf for its own subagents", () => {
    const parent = treeSession("p");
    const middle = subagent("a", "p");
    const deepest = subagent("b", "a");
    const listed = withSubagentContext({
      sessions: [parent, middle, deepest],
      loaded: new Map(),
      searching: false,
      archiveShelf: true,
    });
    expect(ids(listed)).toEqual(["p", "a"]);
    expect(buildSessionTree(listed).roots.map(session => session.id)).toEqual(["p"]);
  });

  // Invariant: an on-page row that anchors another target's chain stays a session row, also when
  // the chain reaches it through an off-page ancestor; that ancestor then nests under it.
  it("Should keep an anchor reached through an off-page ancestor on the Archived shelf", () => {
    const parent = treeSession("p");
    const middle = subagent("a", "p");
    const offPage = subagent("m", "a");
    const deepest = subagent("b", "m");
    const listed = withSubagentContext({
      sessions: [parent, middle, deepest],
      loaded: new Map([["m", offPage]]),
      searching: false,
      archiveShelf: true,
    });
    expect(ids(listed)).toEqual(["p", "a", "m", "b"]);
    expect(buildSessionTree(listed).roots.map(session => session.id)).toEqual(["p"]);
  });

  it("Should keep rows below a deleted ancestor, led by the outermost surviving row", () => {
    const middle = subagent("middle", "gone");
    const viewed = subagent("viewed", "middle");
    const match = subagent("match", "gone");
    const input = {
      sessions: [treeSession("other"), match],
      loaded: new Map([["middle", middle]]),
      deleted: new Set(["gone"]),
      searching: true,
    };

    expect(subagentContextRequests({ ...input, revealed: viewed })).toEqual([]);
    const listed = withSubagentContext({ ...input, revealed: viewed });
    expect(ids(listed)).toEqual(["middle", "viewed", "other", "match"]);
    expect(buildSessionTree(listed).roots.map(session => session.id)).toEqual([
      "middle",
      "other",
      "match",
    ]);
  });
});
