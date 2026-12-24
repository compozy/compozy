// Suite: panel session store (ADR-006, UT-043)
// Invariant: the host draws exactly the program's tree at the latest revision it can prove; a
// frame that does not follow that revision keeps the last good tree and asks once for a full
// tree; a failed ask waits on a bounded backoff, never asks again at once, and after the last
// attempt waits for a new gap; a dropped stream reconnects with the tree still drawn and no error
// state. A tab that the program defers keeps the last content of this connection and this swarm.
// Boundary IN: panel session store, frame apply (patch and collection), reconnect transitions, the
// tabs of the team run that the views read from the store.
// Boundary OUT: transport (adapter), rendering (block suites).

import { describe, expect, it } from "vitest";

import { PANEL_RECONNECT_ATTEMPTS, PANEL_RESYNC_ATTEMPTS } from "../lib/panel-session";
import { walkPanelBlocks } from "../lib/panel-tree";
import { toTeamRun } from "../lib/team-run/to-team-run";
import type { TeamTabId } from "../lib/team-run/types";
import { collectionFrame, fullFrame, patchFrame, releasePanelTree } from "../mocks/panel-fixtures";
import { teamTasks, teamTree } from "../mocks/team-run/tree";
import { createPanelSessionStore } from "../stores/panel-session-store";
import type { PanelBlock, PanelTree } from "../types";

function openStore() {
  const store = createPanelSessionStore();
  store.trigger.opened({ frame: fullFrame("r1") });
  return store;
}

function context(store: ReturnType<typeof createPanelSessionStore>) {
  return store.getSnapshot().context;
}

function block(tree: PanelTree | undefined, id: string): PanelBlock {
  let found: PanelBlock | undefined;
  if (tree) {
    walkPanelBlocks(tree, candidate => {
      if (candidate.id === id) found = candidate;
    });
  }
  if (!found) throw new Error(`no block ${id}`);
  return found;
}

function feedNumbers(store: ReturnType<typeof createPanelSessionStore>): number[] {
  return (block(context(store).snapshot?.tree, "activity").items ?? []).map(
    item => item.number ?? -1
  );
}

describe("panel session store [UT-043]", () => {
  it("Should draw the first frame and apply a patch on top of its revision", () => {
    const store = openStore();
    expect(context(store)).toMatchObject({ phase: "open", snapshot: { revision: "r1" } });

    store.trigger.frameReceived({
      frame: patchFrame("r1", "r2", [
        { op: "replace", path: "/header/title", value: "Release v1.4.1" },
      ]),
    });

    expect(context(store).snapshot).toMatchObject({
      revision: "r2",
      tree: { header: { title: "Release v1.4.1" } },
    });
    expect(context(store).resync).toBe("none");
  });

  it("Should expose no handlers when a static frame sends null", () => {
    const store = createPanelSessionStore();
    const frame = fullFrame("r1");
    store.trigger.opened({
      frame: { ...frame, handlers: null as unknown as typeof frame.handlers },
    });
    expect(context(store).handlers).toEqual([]);
    expect(context(store).snapshot?.revision).toBe("r1");
  });

  it("Should apply append, prepend, replace_range and reset to a feed window", () => {
    const store = openStore();

    store.trigger.frameReceived({
      frame: collectionFrame("r2", {
        from: "r1",
        block: "activity",
        op: "append",
        items: [{ id: "i12", number: 12, text: "Deployed" }],
        last_seq: 12,
      }),
    });
    expect(feedNumbers(store)).toEqual([10, 11, 12]);

    store.trigger.frameReceived({
      frame: collectionFrame("r3", {
        from: "r2",
        block: "activity",
        op: "prepend",
        items: [{ id: "i9", number: 9, text: "Queued" }],
        first_seq: 9,
      }),
    });
    expect(feedNumbers(store)).toEqual([9, 10, 11, 12]);
    expect(block(context(store).snapshot?.tree, "activity").window).toMatchObject({
      first: 9,
      last: 12,
    });

    store.trigger.frameReceived({
      frame: collectionFrame("r4", {
        from: "r3",
        block: "activity",
        op: "replace_range",
        items: [{ id: "i10b", number: 10, text: "Build restarted" }],
        first_seq: 10,
        last_seq: 11,
      }),
    });
    expect(feedNumbers(store)).toEqual([9, 10, 12]);

    store.trigger.frameReceived({
      frame: collectionFrame("r5", {
        from: "r4",
        block: "activity",
        op: "reset",
        items: [{ id: "i20", number: 20, text: "New run" }],
        first_seq: 20,
        last_seq: 20,
      }),
    });
    expect(feedNumbers(store)).toEqual([20]);
    expect(context(store).snapshot?.revision).toBe("r5");
  });

  it("Should apply a collection to the one group of a list", () => {
    const store = openStore();

    store.trigger.frameReceived({
      frame: collectionFrame("r2", {
        from: "r1",
        block: "suites",
        op: "append",
        items: [{ id: "lint", title: "Lint" }],
      }),
    });

    const rows = block(context(store).snapshot?.tree, "suites").groups?.[0]?.rows ?? [];
    expect(rows.map(row => row.id)).toEqual(["unit", "e2e", "lint"]);
  });

  it("Should share the untouched parts of the tree when a nested block takes a collection", () => {
    const first = releasePanelTree();
    const feed = first.tabs?.[1]?.blocks?.[0];
    if (!feed) throw new Error("no feed");
    first.tabs?.[1]?.blocks?.splice(0, 1, { type: "section", id: "log", blocks: [feed] });
    const before = structuredClone(first);
    const store = createPanelSessionStore();
    store.trigger.opened({ frame: fullFrame("r1", first) });

    store.trigger.frameReceived({
      frame: collectionFrame("r2", {
        from: "r1",
        block: "activity",
        op: "append",
        items: [{ id: "i12", number: 12, text: "Deployed" }],
        last_seq: 12,
      }),
    });

    expect(feedNumbers(store)).toEqual([10, 11, 12]);
    expect(first).toEqual(before);
    const next = context(store).snapshot?.tree;
    expect(next?.header).toBe(first.header);
    expect(next?.tabs?.[0]).toBe(first.tabs?.[0]);
    expect(block(next, "activity").items?.[0]).toBe(feed.items?.[0]);
  });

  it("Should keep the last good tree on a revision gap and ask once for a full tree", () => {
    const store = openStore();
    const before = context(store).snapshot;

    store.trigger.frameReceived({
      frame: patchFrame("r7", "r8", [{ op: "replace", path: "/header/title", value: "Lost" }]),
    });
    expect(context(store).snapshot).toBe(before);
    expect(context(store).resync).toBe("needed");

    store.trigger.resyncSent();
    store.trigger.frameReceived({
      frame: collectionFrame("r9", { from: "r8", block: "activity", op: "append", items: [] }),
    });
    expect(context(store).resync).toBe("sent");
    expect(context(store).snapshot).toBe(before);

    const tree = releasePanelTree();
    tree.header = { ...tree.header, title: "Release v1.5.0" };
    store.trigger.frameReceived({ frame: fullFrame("r10", tree) });
    expect(context(store)).toMatchObject({
      resync: "none",
      snapshot: { revision: "r10", tree: { header: { title: "Release v1.5.0" } } },
    });
  });

  it("Should wait after a failed full-tree ask and stop after the last attempt", () => {
    const store = openStore();
    const before = context(store).snapshot;
    const gap = () =>
      store.trigger.frameReceived({
        frame: patchFrame("r7", "r8", [{ op: "replace", path: "/header/title", value: "Lost" }]),
      });
    gap();

    for (let attempt = 1; attempt <= PANEL_RESYNC_ATTEMPTS; attempt += 1) {
      store.trigger.resyncSent();
      store.trigger.resyncFailed();
      // The connection asks only on `needed`: a rejected POST must not ask again at once.
      expect(context(store)).toMatchObject({ resync: "waiting", resyncAttempts: attempt });
      store.trigger.resyncRetried();
    }
    expect(context(store)).toMatchObject({
      resync: "waiting",
      resyncAttempts: PANEL_RESYNC_ATTEMPTS,
    });
    expect(context(store).snapshot).toBe(before);

    gap();
    expect(context(store)).toMatchObject({ resync: "needed", resyncAttempts: 0 });

    store.trigger.resyncSent();
    store.trigger.frameReceived({ frame: fullFrame("r9") });
    expect(context(store)).toMatchObject({
      resync: "none",
      resyncAttempts: 0,
      snapshot: { revision: "r9" },
    });
  });

  it("Should treat a coalesced frame and an unappliable patch as a gap", () => {
    const store = openStore();
    store.trigger.frameReceived({ frame: { ...patchFrame("r1", "r2", []), resync: true } });
    expect(context(store).resync).toBe("needed");

    const second = openStore();
    second.trigger.frameReceived({
      frame: patchFrame("r1", "r2", [{ op: "remove", path: "/tabs/9" }]),
    });
    expect(context(second)).toMatchObject({ resync: "needed", snapshot: { revision: "r1" } });
  });

  it("Should reconnect after a dropped stream with the tree drawn and no error state", () => {
    const store = openStore();
    const before = context(store).snapshot;

    store.trigger.streamLost();
    expect(context(store)).toMatchObject({ phase: "reconnecting", failure: null });
    expect(context(store).snapshot).toBe(before);

    const epoch = context(store).openEpoch;
    store.trigger.reopenRequested();
    expect(context(store).openEpoch).toBe(epoch + 1);
    store.trigger.openFailed({
      failure: { code: "extension_unavailable", message: "restarting", details: {} },
    });
    expect(context(store)).toMatchObject({ phase: "reconnecting", failure: null });

    store.trigger.opened({ frame: fullFrame("r2") });
    expect(context(store)).toMatchObject({
      phase: "open",
      failure: null,
      reconnectAttempts: 0,
      snapshot: { revision: "r2" },
    });
  });

  it("Should read as crashed with the last tree after every reconnect attempt fails", () => {
    const store = openStore();
    const before = context(store).snapshot;
    store.trigger.streamLost();
    const failure = { code: "extension_unavailable", message: "stopped", details: {} };
    for (let attempt = 0; attempt < PANEL_RECONNECT_ATTEMPTS; attempt += 1) {
      store.trigger.openFailed({ failure });
    }

    expect(context(store)).toMatchObject({ phase: "crashed", failure });
    expect(context(store).snapshot).toBe(before);

    store.trigger.retryRequested();
    expect(context(store)).toMatchObject({
      phase: "reconnecting",
      failure: null,
      reconnectAttempts: 0,
    });
  });

  it("Should map a first open failure to timeout, mismatch or unavailable", () => {
    const timeout = createPanelSessionStore();
    timeout.trigger.openFailed({
      failure: { code: "panel_open_timeout", message: "late", details: {} },
    });
    expect(context(timeout).phase).toBe("timeout");

    const mismatch = createPanelSessionStore();
    mismatch.trigger.openFailed({
      failure: { code: "protocol_mismatch", message: "v2", details: { host: 1, requested: 2 } },
    });
    expect(context(mismatch).phase).toBe("mismatch");

    const missing = createPanelSessionStore();
    missing.trigger.opened({ frame: fullFrame("r1"), missing: ["timeline"] });
    expect(context(missing)).toMatchObject({ phase: "missing", missing: ["timeline"] });
  });
});

const TEAM_TABS: readonly TeamTabId[] = ["overview", "activity", "messages", "members"];

/** A frame of the program: only one tab has content. */
function teamFrame(revision: string, open: TeamTabId, tasks = 0, swarm = "sw_1") {
  return fullFrame(
    revision,
    teamTree({
      header: { id: swarm },
      blocks: { overview: [teamTasks(tasks)] },
      deferred: TEAM_TABS.filter(tab => tab !== open),
    })
  );
}

/** What the views of the team presentation get from the store. */
function shownTabs(store: ReturnType<typeof createPanelSessionStore>) {
  const { snapshot, heldTabs } = context(store);
  const run = snapshot && toTeamRun(snapshot.tree, { cached: heldTabs.tabs });
  if (!run) throw new Error("the store has no team run");
  return {
    tasks: run.tasks.total,
    ...Object.fromEntries(run.tabs.map(tab => [tab.id, tab.status])),
  };
}

/** Overview had two tasks, and then the operator opened Activity. */
function openActivityAfterOverview() {
  const store = createPanelSessionStore();
  store.trigger.opened({ frame: teamFrame("r1", "overview", 2) });
  store.trigger.frameReceived({ frame: teamFrame("r2", "activity") });
  return store;
}

const HELD_OVERVIEW = {
  tasks: 2,
  overview: "stale",
  activity: "ready",
  messages: "loading",
  members: "loading",
};

describe("deferred tabs of a team panel", () => {
  it("Should keep the last content of a deferred tab until a frame has it again [UT-029]", () => {
    const store = openActivityAfterOverview();
    expect(shownTabs(store)).toEqual(HELD_OVERVIEW);

    store.trigger.frameReceived({ frame: teamFrame("r3", "overview", 3) });
    expect(shownTabs(store)).toEqual({
      ...HELD_OVERVIEW,
      tasks: 3,
      overview: "ready",
      activity: "stale",
    });
  });

  it("Should keep the content of each tab when the connection fails [UT-029]", () => {
    const store = openActivityAfterOverview();
    const failure = { code: "extension_unavailable", message: "stopped", details: {} };

    store.trigger.streamLost();
    expect(shownTabs(store)).toEqual(HELD_OVERVIEW);
    for (let attempt = 0; attempt < PANEL_RECONNECT_ATTEMPTS; attempt += 1) {
      store.trigger.openFailed({ failure });
    }
    expect(context(store).phase).toBe("crashed");
    expect(shownTabs(store)).toEqual(HELD_OVERVIEW);
  });

  it("Should drop the content of the tabs with another swarm [UT-057]", () => {
    const store = openActivityAfterOverview();

    store.trigger.frameReceived({ frame: teamFrame("r3", "activity", 0, "sw_2") });
    expect(shownTabs(store)).toEqual({ ...HELD_OVERVIEW, tasks: 0, overview: "loading" });
    // The first swarm comes back without its old content.
    store.trigger.frameReceived({ frame: teamFrame("r4", "activity") });
    expect(shownTabs(store)).toEqual({ ...HELD_OVERVIEW, tasks: 0, overview: "loading" });
  });

  it("Should drop the content of the tabs with a new connection [UT-057]", () => {
    const store = openActivityAfterOverview();

    store.trigger.streamLost();
    store.trigger.reopenRequested();
    store.trigger.opened({ frame: teamFrame("r1", "activity") });
    expect(shownTabs(store)).toEqual({ ...HELD_OVERVIEW, tasks: 0, overview: "loading" });
  });
});
