// Suite: model of the team panel (R1, R3, R8, R16, `_dx.md` "Blocks of the team presentation")
// Invariant: only the presentation hint selects the team views; each tab decides alone if it has
// its blocks; the state sentence is the first match of R3; a part accepts only the answer to its
// own request, and its chunks join in order.
// Boundary IN: `toTeamRun`, `stateSentence` and the store of the parts, from trees of the program.
// Boundary OUT: the views and the host (panel block and session block suites), the transport.

import { describe, expect, it } from "vitest";

import { pendingNeeds, type NeedEntry } from "../lib/team-run/needs";
import { partContent } from "../lib/team-run/part-content";
import { partKey } from "../lib/team-run/parts";
import { stateSentence, type PendingNeeds } from "../lib/team-run/state-sentence";
import { toTeamRun } from "../lib/team-run/to-team-run";
import type { TeamRun, TeamTabId } from "../lib/team-run/types";
import {
  teamGroupOf,
  teamList,
  teamTasks,
  teamTree,
  teamWaits,
  type TeamTreeInput,
} from "../mocks/team-run/tree";
import { teamPartsLogic } from "../stores/team-parts-store";
import type { PanelBlock, PanelTree } from "../types";

function runOf(tree: PanelTree, options?: Parameters<typeof toTeamRun>[1]): TeamRun {
  const run = toTeamRun(tree, options);
  if (!run) throw new Error("the tree has no team presentation");
  return run;
}

function tabStatus(run: TeamRun) {
  return Object.fromEntries(run.tabs.map(tab => [tab.id, tab.status]));
}

const ALL_READY = { overview: "ready", activity: "ready", messages: "ready", members: "ready" };
const TAB_IDS: readonly TeamTabId[] = ["overview", "activity", "messages", "members"];

describe("team run selector", () => {
  it("Should give four empty tabs for the smallest tree [UT-062]", () => {
    const run = runOf(teamTree());

    expect(tabStatus(run)).toEqual(ALL_READY);
    expect(run).toMatchObject({
      id: "sw_1",
      title: "Nightly build",
      state: "starting",
      tasks: { total: 0, finished: 0, closed: 0 },
      groups: [],
      members: [],
      attention: [],
      conversation: { entries: [], total: 0 },
    });
    expect(run.result).toBeUndefined();
  });

  it.each(TAB_IDS)(
    "Should give only %s to the standard renderer when its block is absent [UT-028] [UT-062]",
    id => {
      const run = runOf(teamTree({ blocks: { [id]: [{ type: "text", text: "Other content" }] } }));

      expect(tabStatus(run)).toEqual({ ...ALL_READY, [id]: "standard" });
    }
  );

  it("Should not check the blocks of a deferred tab [UT-062]", () => {
    const tree = teamTree({ deferred: ["activity", "members"] });
    const cached = new Map([["members", [teamList()]]]);

    expect(tabStatus(runOf(tree, { cached }))).toEqual({
      ...ALL_READY,
      activity: "loading",
      members: "stale",
    });
  });

  it("Should return null without the hint, also with the tab IDs of a Swarm [UT-028]", () => {
    const { presentation: _hint, ...tree } = teamTree();

    expect(toTeamRun(tree)).toBeNull();
  });

  it("Should drop a group with no task and keep a member without a group [UT-027]", () => {
    const run = runOf(
      teamTree({
        blocks: {
          overview: [
            teamTasks(3),
            teamList(
              teamGroupOf("lead", [{ id: "lead", title: "lead", status: "working" }], "Lead"),
              teamGroupOf("research", [], "Research"),
              teamGroupOf(
                "build",
                [
                  {
                    id: "api",
                    title: "api",
                    status: "working",
                    children: [{ id: "helper", title: "helper", parent: "api", status: "idle" }],
                  },
                ],
                "Build"
              ),
              teamGroupOf("", [{ id: "docs", title: "docs", status: "ready" }], "No group")
            ),
          ],
        },
      })
    );

    expect(run.groups).toEqual([{ id: "build", title: "Build", kind: undefined }]);
    expect(
      run.members.map(({ name, role, groupId, parent }) => ({ name, role, groupId, parent }))
    ).toEqual([
      { name: "lead", role: "lead", groupId: undefined, parent: undefined },
      { name: "api", role: "member", groupId: "build", parent: undefined },
      { name: "helper", role: "member", groupId: "build", parent: "api" },
      { name: "docs", role: "member", groupId: undefined, parent: undefined },
    ]);
  });

  it("Should keep the work of a member that works now without an end [UT-062]", () => {
    const timeline: PanelBlock = {
      type: "timeline",
      id: "run",
      role: "run",
      range: { from: 100, to: 400 },
      lanes: [{ id: "api", title: "api" }],
      spans: [
        { id: "api-100", lane: "api", from: 100, to: 200, tone: "done" },
        { id: "api-300", lane: "api", from: 300, to: 400, tone: "working" },
      ],
    };
    const run = runOf(teamTree({ blocks: { overview: [teamTasks(1), timeline] } }));

    expect(run.overview?.run?.spans.map(({ from, to }) => [from, to])).toEqual([
      [100, 200],
      [300, null],
    ]);
  });
});

/** A run with one row for each member, from its status word. */
function runWith(
  members: Readonly<Record<string, string>>,
  {
    header,
    extra = [],
    open = 1,
  }: { header?: TeamTreeInput["header"]; extra?: PanelBlock[]; open?: number } = {}
): TeamRun {
  const rows = Object.entries(members).map(([id, status]) => ({ id, title: id, status }));
  const overview = [
    teamTasks(rows.length, rows.length > 0 ? rows.length - open : 0),
    teamList(teamGroupOf("build", rows)),
    ...extra,
  ];
  return runOf(teamTree({ header, blocks: { overview } }));
}

function need(kind: NeedEntry["kind"], member: string): NeedEntry {
  return { id: `${kind}-${member}`, kind, title: "An item", member, content: null };
}

const NO_NEEDS: PendingNeeds = { count: 0 };
const ONE_QUESTION = pendingNeeds([need("question", "api")]);
const PAUSED = { state: { code: "limit", word: "Limit reached", tone: "idle" } };
const EACH_OTHER = teamWaits(["api", "web"], ["web", "api"]);

describe("state sentence [UT-025]", () => {
  it.each<[string, TeamRun, PendingNeeds, string]>([
    [
      "the result of a finished swarm",
      runWith(
        { api: "finished" },
        {
          header: {
            state: { code: "finished", word: "Finished", tone: "success" },
            text: "The build is two times faster.",
          },
        }
      ),
      NO_NEEDS,
      "The build is two times faster.",
    ],
    [
      "the cause of a pause",
      runWith({ api: "idle" }, { header: PAUSED }),
      NO_NEEDS,
      "The swarm used its token limit.",
    ],
    [
      "one item, with the member that asks",
      runWith({ api: "needs_you", web: "working" }),
      ONE_QUESTION,
      "api has a question for you. 1 member works.",
    ],
    [
      "the count of more items",
      runWith({ api: "needs_you", web: "failed" }),
      pendingNeeds([need("question", "api"), need("stopped", "web")]),
      "2 items need you.",
    ],
    [
      "members that wait only for each other",
      runWith({ api: "waiting", web: "waiting" }, { extra: [EACH_OTHER] }),
      NO_NEEDS,
      "api and web wait for each other.",
    ],
    [
      "open work that nobody does",
      runWith({ api: "idle", web: "finished" }),
      NO_NEEDS,
      "All members stopped, and work is still open.",
    ],
    ["a lead without members", runOf(teamTree()), NO_NEEDS, "The lead is planning the work."],
    [
      "work that runs",
      runWith({ api: "working", web: "waiting" }, { extra: [teamWaits(["web", "api"])] }),
      NO_NEEDS,
      "Nothing needs your input right now.",
    ],
  ])("Should say %s", (_case, run, needs, text) => {
    expect(stateSentence(run, needs, "en").text).toBe(text);
  });

  it("Should let the first of two cases win", () => {
    const paused = runWith({ api: "needs_you" }, { header: PAUSED });
    const circle = runWith({ api: "waiting", web: "waiting" }, { extra: [EACH_OTHER] });

    expect(stateSentence(paused, ONE_QUESTION, "en").text).toBe("The swarm used its token limit.");
    expect(stateSentence(circle, ONE_QUESTION, "en").text).toBe("api has a question for you.");
  });
});

const SUMMARY = "text:sw_1:summary";

function openSummary() {
  const store = teamPartsLogic.createStore({ view: "view-1" });
  store.trigger.opened({ kind: "text", ref: SUMMARY, first: "" });
  const context = () => store.getSnapshot().context;
  const entry = () => context().entries[partKey(SUMMARY, "")];
  return {
    store,
    request: () => context().active.part,
    status: () => entry()?.status,
    text: () => partContent("text", entry()),
    answer: (part: PanelTree["part"]) => store.trigger.treeArrived({ part }),
  };
}

describe("parts of the panel [UT-063]", () => {
  it("Should ignore an answer with another reference or another cursor", () => {
    const summary = openSummary();
    expect(summary.request()).toMatchObject({ ref: SUMMARY, cursor: "" });

    summary.answer({ ref: "text:sw_1:brief:api", text: "Another text" });
    summary.answer({ ref: SUMMARY, cursor: "64", text: "A later chunk" });

    expect(summary.status()).toBe("loading");
    expect(summary.text()).toBeUndefined();
    summary.answer({ ref: SUMMARY, text: "The answer" });
    expect(summary.text()).toBe("The answer");
  });

  it("Should ask for each next chunk and join the chunks in order", () => {
    const summary = openSummary();

    summary.answer({ ref: SUMMARY, text: "One, ", next: "5" });
    expect(summary.request()).toMatchObject({ ref: SUMMARY, cursor: "5" });
    // The same chunk again is not the answer to the second request.
    summary.answer({ ref: SUMMARY, text: "One, ", next: "5" });
    summary.answer({ ref: SUMMARY, cursor: "5", text: "two, ", next: "10" });
    expect(summary.text()).toBeUndefined();
    summary.answer({ ref: SUMMARY, cursor: "10", text: "three." });

    expect(summary.text()).toBe("One, two, three.");
    expect(summary.request()).toBeUndefined();
  });

  it("Should ask again for the chunk that failed and keep the chunks before it", () => {
    const summary = openSummary();
    summary.answer({ ref: SUMMARY, text: "One, ", next: "5" });
    const lost = summary.request();
    if (!lost) throw new Error("the second chunk was not requested");

    summary.store.trigger.requestFailed({ id: lost.id });
    expect(summary.status()).toBe("failed");
    summary.store.trigger.retried({ key: lost.key });
    expect(summary.request()).toMatchObject({ ref: SUMMARY, cursor: "5" });
    // The time limit of the first request ends after the second one started.
    summary.store.trigger.requestFailed({ id: lost.id });
    expect(summary.status()).toBe("loading");

    summary.answer({ ref: SUMMARY, cursor: "5", text: "two." });
    expect(summary.text()).toBe("One, two.");
  });

  it("Should tell the program one time that no view shows a member, and never for a text", () => {
    const { store } = openSummary();
    const released: string[] = [];
    store.on("released", ({ ref }) => released.push(ref));
    const member = { kind: "member", ref: "member:sw_1:api", first: "" } as const;
    const key = partKey(member.ref, "");
    store.trigger.opened(member);
    store.trigger.opened(member);

    store.trigger.closed({ key });
    store.trigger.closed({ key: partKey(SUMMARY, "") });
    expect(released).toEqual([]);
    store.trigger.closed({ key });
    expect(released).toEqual([member.ref]);
  });
});
