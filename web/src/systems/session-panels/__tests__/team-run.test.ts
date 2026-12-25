// Suite: model of the team panel (R1, R3, R8, R16, `_dx.md` "Blocks of the team presentation")
// Invariant: only the presentation hint selects the team views; each tab decides alone if it has
// its blocks; the state sentence is the first match of R3; a part accepts only the answer to its
// own request, and its chunks join in order.
// Boundary IN: `toTeamRun`, `stateSentence` and the store of the parts, from trees of the program.
// Boundary OUT: the views and the host (panel block and session block suites), the transport.

import { describe, expect, it } from "vitest";

import { laneIntervals } from "../lib/team-run/activity-intervals";
import { withCurrentMembers } from "../lib/team-run/activity-roster";
import { traceRange } from "../lib/team-run/member-facts";
import { pendingNeeds, type NeedEntry } from "../lib/team-run/needs";
import { partContent } from "../lib/team-run/part-content";
import { partKey } from "../lib/team-run/parts";
import { stateSentence, type PendingNeeds } from "../lib/team-run/state-sentence";
import { stateCounts, teamSentence } from "../lib/team-run/team-sentence";
import { toTeamRun } from "../lib/team-run/to-team-run";
import type { TeamRun, TeamTabId } from "../lib/team-run/types";
import { workStateLegend } from "../lib/team-run/work-state";
import {
  sentRun,
  SIZE_NOTICE,
  teamGroupOf,
  teamList,
  teamNotice,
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

  it.each(TAB_IDS)(
    "Should keep %s when the program left only the notice of the size limit [UT-062]",
    id => {
      const run = runOf(teamTree({ blocks: { [id]: [teamNotice(id)] } }));

      expect(tabStatus(run)).toEqual({ ...ALL_READY, [id]: "cut" });
      expect(
        run.tabs.filter(tab => tab.notice).map(({ id: tab, notice }) => [tab, notice])
      ).toEqual([[id, SIZE_NOTICE]]);
    }
  );

  it("Should give a tab with a notice and another block to the standard renderer [UT-028]", () => {
    const form: PanelBlock = { type: "form", id: "limits", title: "Limits" };
    const run = runOf(teamTree({ blocks: { messages: [teamNotice("messages"), form] } }));

    expect(tabStatus(run)).toEqual({ ...ALL_READY, messages: "standard" });
  });

  it("Should tell that a shorter Overview has a notice, and not that the lead plans [UT-062]", () => {
    const run = runOf(teamTree({ blocks: { overview: [teamTasks(3), teamNotice("overview")] } }));

    expect(run.tabs[0]).toMatchObject({ id: "overview", status: "ready", notice: SIZE_NOTICE });
    expect(run).toMatchObject({ state: "open", tasks: { total: 3 }, members: [] });
    expect(stateSentence(run, { count: 0 }, "en").text).toBe("");
  });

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

  it("Should keep a status and a receipt that this Web does not know apart from the known ones", () => {
    const rows = [
      { id: "api", title: "api", status: "in_review", secondary_state: "In review" },
      { id: "web", title: "web", status: "in_review" },
      { id: "docs", title: "docs", secondary_state: "Later" },
    ];
    const run = runOf(
      teamTree({
        blocks: {
          overview: [teamTasks(3), teamList(teamGroupOf("build", rows, "Build"))],
          messages: [
            {
              type: "feed",
              role: "feed",
              items: [
                {
                  number: 7,
                  author: "operator",
                  text: "Start",
                  receipts: [
                    { name: "api", state: "read" },
                    {
                      name: "web",
                      state: "snoozed",
                      cause: { code: "later", detail: "Later today" },
                    },
                  ],
                },
              ],
            },
          ],
        },
      })
    );

    expect(run.members.map(({ name, state, stateText }) => ({ name, state, stateText }))).toEqual([
      { name: "api", state: "unknown", stateText: "In review" },
      { name: "web", state: "unknown", stateText: undefined },
      { name: "docs", state: "idle", stateText: undefined },
    ]);
    expect(stateSentence(run, NO_NEEDS, "en").text).toBe("Nothing needs your input right now.");
    expect(run.conversation?.entries).toMatchObject([
      {
        receipts: [
          { member: "api", state: "read" },
          { member: "web", state: "unknown", cause: "Later today" },
        ],
      },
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

  it("Should keep the threads, the text parts and the unassigned tokens of Activity [UT-062]", () => {
    const tree = teamTree({ blocks: { activity: sentActivity() } });
    const { activity } = runOf(tree, { handlers: ["part"] });

    expect(activity?.timeline.marks).toEqual([
      expect.objectContaining({ number: 4, member: "lead", to: ["api"], kind: "handoff" }),
      expect.objectContaining({ number: 5, kind: "result", replyTo: 4, part: "text:sw_1:5" }),
    ]);
    expect(activity?.tokens).toEqual([
      expect.objectContaining({ member: "api", model: "model-a", tokens: 900 }),
      expect.objectContaining({ member: "api", model: undefined, tokens: 100, unassigned: true }),
      expect.objectContaining({ member: "web", tokens: undefined }),
    ]);
    expect(activity?.tokens[0]?.unassigned).toBeUndefined();
  });

  it("Should keep the text of a message in Activity but not its part when the program has no parts [UT-063]", () => {
    const run = runOf(teamTree({ blocks: { activity: sentActivity() } }));

    expect(run.activity?.timeline.marks).toEqual([
      expect.objectContaining({ number: 4, headline: "Build the API.", part: undefined }),
      expect.objectContaining({ number: 5, headline: "The API is ready.", part: undefined }),
    ]);
  });

  it("Should read the tiles, the partial use and the lost notifications of a run [UT-062]", () => {
    const run = runOf(sentRun());

    expect(run.overview?.tiles).toEqual({
      waiting: 1,
      workTime: 120_000,
      tokens: 0,
      images: undefined,
    });
    expect(run.usage).toEqual({ tokens: 0, limit: 2_000, partial: true });
    expect(run.delivery).toEqual({
      text: "1 notification had a problem",
      detail: "1 not confirmed. The messages stay in Conversation.",
    });
  });

  it("Should keep the tokens of each member and the limit after the end [UT-062]", () => {
    const run = runOf(sentRun({ finished: true }));

    expect(run.usage).toEqual({ tokens: 120, limit: 2_000, partial: true });
    expect(run.overview?.tokens).toEqual([
      expect.objectContaining({ member: "api", state: "closed", tokens: 120, unassigned: true }),
    ]);
  });

  it("Should tell both token views that the program sent only the first rows", () => {
    const cut = (tree: PanelTree) => {
      for (const tab of tree.tabs ?? []) {
        for (const block of tab.blocks) if (block.role === "tokens") block.truncated = true;
      }
      return runOf(tree);
    };
    const active = () => teamTree({ blocks: { activity: sentActivity() } });

    expect(cut(active()).activity?.tokensCut).toBe(true);
    expect(cut(sentRun({ finished: true })).overview?.tokensCut).toBe(true);
    expect(runOf(active()).activity?.tokensCut).toBeUndefined();
    expect(runOf(sentRun({ finished: true })).overview?.tokensCut).toBeUndefined();
  });

  it("Should offer the complete detail of a left item only to a host that can load it", () => {
    const tree = teamTree({
      header: { state: { code: "finished", word: "Finished", tone: "success" } },
      blocks: {
        overview: [
          teamTasks(0),
          {
            type: "list",
            id: "result-left",
            role: "left",
            groups: [
              {
                title: "Left for you",
                count: 1,
                rows: [
                  {
                    id: "left-1",
                    title: "Approve",
                    subtitle: "The start",
                    part: "text:sw_1:left:1",
                  },
                ],
              },
            ],
          },
        ],
      },
    });

    expect(runOf(tree, { handlers: ["part"] }).result?.left).toEqual([
      expect.objectContaining({ detail: "The start", part: "text:sw_1:left:1", handled: false }),
    ]);
    expect(runOf(tree).result?.left[0]?.part).toBeUndefined();
  });

  it("Should not show a member that left as a member that stands still [UT-062]", () => {
    const run = runOf(
      teamTree({
        deferred: ["overview", "messages", "members"],
        blocks: {
          activity: [
            {
              type: "timeline",
              id: "activity-entries",
              role: "entries",
              range: { from: 1, to: 2 },
              lanes: [
                { id: "gone", title: "gone", status: "left" },
                { id: "docs", title: "docs", status: "finished" },
                // A state that only a newer program knows does not tell that the member left.
                { id: "api", title: "api", status: "reviewing" },
              ],
            },
          ],
        },
      })
    );

    expect(run.members.map(({ name, state }) => [name, state])).toEqual([
      ["gone", "closed"],
      ["docs", "finished"],
      ["api", "unknown"],
    ]);
    expect(run.activity?.timeline.lanes.map(lane => lane.left)).toEqual([true, true, false]);
  });

  it("Should open a member that joined after the last roster or that has no roster [UT-062]", () => {
    const [entries, tokens] = sentActivity();
    const part = (name: string) => `member:sw_1:${name}`;
    const activity: PanelBlock[] = [
      entries!,
      {
        ...tokens!,
        groups: tokens!.groups?.map(group => ({
          ...group,
          rows: group.rows.map(row => ({ ...row, part: part(row.title) })),
        })),
      },
    ];
    const tree = teamTree({
      deferred: ["overview", "messages", "members"],
      blocks: { activity },
    });
    const roster = [
      teamTasks(1),
      teamList(
        teamGroupOf("build", [
          {
            id: "api",
            title: "api",
            subtitle: "Build the API",
            status: "working",
            part: part("api"),
          },
        ])
      ),
    ];
    const opened = (options: Parameters<typeof toTeamRun>[1]) =>
      runOf(tree, options).members.map(member => [member.name, member.task, member.part]);

    expect(opened({ handlers: ["part"], cached: new Map([["overview", roster]]) })).toEqual([
      ["api", "Build the API", part("api")],
      ["lead", "", undefined],
      ["web", "", part("web")],
    ]);
    expect(opened({ handlers: ["part"] })).toEqual([
      ["lead", "", undefined],
      ["api", "", part("api")],
      ["web", "", part("web")],
    ]);
    expect(opened({}).every(([, , ref]) => ref === undefined)).toBe(true);

    // A new session with the name of an earlier member opens the same view.
    const lanes = [{ id: "web", title: "web", left: false, sessionId: "sess-new" }];
    const run = runOf(tree, { handlers: ["part"] });
    const members = run.members.map(member => ({ ...member, sessionId: "sess-old" }));
    const renamed = withCurrentMembers({ ...run, members }, { lanes, spans: [] });
    expect(renamed.members.find(member => member.name === "web")).toMatchObject({
      sessionId: "sess-new",
      part: part("web"),
    });
  });

  it("Should end the trace of a member when it left or when the run ended [UT-062]", () => {
    const since = new Date(60_000).toISOString();
    const rows = [
      { id: "api", title: "api", status: "finished", since },
      { id: "docs", title: "docs", status: "finished", code: "left", since },
      { id: "web", title: "web", status: "closed", code: "left", since },
    ];
    const run = runOf(
      teamTree({
        blocks: { overview: [teamTasks(3), teamList(teamGroupOf("build", rows, "Build"))] },
      })
    );

    const ends = (endedAt: number | undefined) =>
      run.members.map(member => traceRange({ ...run, endedAt }, member).until);
    const iso = (at: number) => new Date(at).toISOString();
    // The first member reported its task and is still in the swarm.
    expect(ends(undefined)).toEqual([undefined, since, since]);
    expect(ends(90_000)).toEqual([iso(90_000), since, since]);
    expect(ends(30_000)).toEqual([iso(30_000), iso(30_000), iso(30_000)]);

    // Activity can open before the roster loads. Its lanes tell who left, but not when.
    const lanes = [
      { id: "docs", title: "docs", left: true, reported: true },
      { id: "api", title: "api", left: false },
    ];
    const spans = lanes.map(({ id }) => ({
      id: `${id}:1`,
      member: id,
      from: 10_000,
      to: 50_000,
      kind: "work" as const,
    }));
    const alone = withCurrentMembers({ ...run, members: [] }, { lanes, spans });
    expect(alone.members.map(member => traceRange(alone, member).until)).toEqual([
      iso(50_000),
      undefined,
    ]);
  });

  it("Should add the name of a turn, the stop and the question that the entries do not have [UT-062]", () => {
    const members = [
      { id: "api", title: "api", status: "needs_you", since: new Date(60_000).toISOString() },
      { id: "web", title: "web", status: "waiting" },
    ];
    const run = runOf(
      teamTree({
        blocks: {
          overview: [teamTasks(2), teamList(teamGroupOf("build", members))],
          activity: sentActivity(),
        },
      })
    );
    const { spans, marks } = run.activity!.timeline;
    const lane = (name: string) =>
      laneIntervals(run, spans, marks).flatMap(({ member, kind, label, from, to }) =>
        member === name ? [{ kind, label, from, to }] : []
      );

    expect(lane("api")).toEqual([
      { kind: "work", label: "The API is ready.", from: 10_000, to: 20_000 },
      { kind: "failed", label: undefined, from: 20_000, to: 50_000 },
      { kind: "work", label: undefined, from: 50_000, to: null },
      { kind: "needs_you", label: undefined, from: 60_000, to: null },
    ]);
    // The wait starts inside the turn that asked, so it shows after that turn.
    expect(lane("web")).toEqual([
      { kind: "work", label: undefined, from: 10_000, to: 30_000 },
      { kind: "wait", label: "Waiting for api", from: 30_000, to: null },
    ]);
  });
});

/** The blocks of Activity as `panel_activity.go` sends them: a failed turn, a wait and no names. */
function sentActivity(): PanelBlock[] {
  return [
    {
      type: "timeline",
      id: "activity-entries",
      role: "entries",
      part: "activity:sw_1",
      range: { from: 5_000, to: 60_000 },
      lanes: ["lead", "api", "web"].map(id => ({ id, title: id })),
      spans: [
        { id: "turn-1", lane: "api", from: 10_000, to: 20_000, status: "failed", tone: "failed" },
        { id: "turn-2", lane: "web", from: 10_000, to: 30_000, status: "work", tone: "done" },
        {
          id: "wait:3",
          ref: "3",
          lane: "web",
          from: 25_000,
          status: "wait",
          tone: "idle",
          label: "Waiting for api",
        },
        { id: "turn-3", lane: "api", from: 50_000, status: "work", tone: "working" },
      ],
      marks: [
        {
          id: "message:4",
          ref: "4",
          lane: "lead",
          at: 5_000,
          to: ["api"],
          kind: "brief",
          headline: "Build the API.",
          part: "text:sw_1:4",
        },
        {
          id: "message:5",
          ref: "5",
          lane: "api",
          at: 19_000,
          to: ["lead"],
          kind: "done",
          headline: "The API is ready.",
          reply_to: 4,
          part: "text:sw_1:5",
        },
      ],
    },
    {
      type: "list",
      id: "activity-tokens",
      role: "tokens",
      groups: [
        {
          title: "Tokens",
          count: 3,
          rows: [
            { id: "api:model-a", title: "api", status: "needs_you", model: "model-a", tokens: 900 },
            {
              id: "api:unassigned",
              title: "api",
              status: "needs_you",
              code: "unassigned",
              tokens: 100,
            },
            { id: "web:unreported", title: "web", status: "waiting", code: "unreported" },
          ],
        },
      ],
    },
  ];
}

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

describe("counts of members and tasks", () => {
  const members = (states: Record<string, string>) => stateCounts(runWith(states).members, "pt-BR");
  const tasks = (count: number) =>
    (["failed", "ready", "finished", "closed"] as const)
      .map(state => workStateLegend(state, count, "pt-BR"))
      .join(", ");

  it.each([
    [
      "one member",
      () => members({ api: "finished", web: "closed" }),
      "1 finalizado, 1 encerrado sem relatório",
    ],
    ["more members", () => members({ api: "finished", web: "finished" }), "2 finalizados"],
    ["one task", () => tasks(1), "parada, disponível, finalizada, encerrada sem relatório"],
    ["more tasks", () => tasks(2), "paradas, disponíveis, finalizadas, encerradas sem relatório"],
  ])("Should use the form of %s in Portuguese", (_case, read, text) => {
    expect(read()).toBe(text);
  });

  it.each([
    [1, "No máximo 1 trabalhou ao mesmo tempo."],
    [2, "No máximo 2 trabalharam ao mesmo tempo."],
  ])("Should tell in Portuguese that at most %d worked at one time", (most, sentence) => {
    expect(teamSentence(runWith({ api: "working" }), most, 0, "pt-BR")).toContain(sentence);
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
    text: () => partContent("text", entry())?.text,
    answer: (part: PanelTree["part"]) => store.trigger.treeArrived({ part }),
  };
}

describe("parts of the panel [UT-063]", () => {
  it("Should read the model form from the row of a member, and nothing without it", () => {
    const form: PanelBlock = { type: "form", id: "set_runtime-api", title: "Change model" };
    const member = (detail: PanelBlock[]) =>
      partContent("member", {
        status: "ready",
        pages: [
          {
            ref: "member:sw_1:api",
            blocks: [
              {
                ...teamList(teamGroupOf("build", [{ id: "api", title: "api", detail }])),
                role: "member",
              },
            ],
          },
        ],
      });

    expect(member([{ type: "composer", id: "message-api" }, form])?.modelForm).toEqual(form);
    expect(member([{ type: "composer", id: "message-api" }])?.modelForm).toBeUndefined();
  });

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
    const release = () => store.getSnapshot().context.release;
    const member = { kind: "member", ref: "member:sw_1:api", first: "" } as const;
    const key = partKey(member.ref, "");
    store.trigger.opened(member);
    store.trigger.opened(member);

    store.trigger.closed({ key });
    store.trigger.closed({ key: partKey(SUMMARY, "") });
    expect(release()).toBeUndefined();
    store.trigger.closed({ key });
    const waiting = release();
    expect(waiting).toEqual({ ref: member.ref });
    if (!waiting) throw new Error("no member waits for its close");
    store.trigger.releaseAdmitted({ release: waiting });
    expect(release()).toBeUndefined();
  });

  it("Should also close the member that the program still has when the next one never came", () => {
    const { store } = openSummary();
    const release = () => store.getSnapshot().context.release;
    const api = { kind: "member", ref: "member:sw_1:api", first: "" } as const;
    const web = { ...api, ref: "member:sw_1:web" };
    store.trigger.opened(api);
    store.trigger.treeArrived({ detail: { ref: api.ref } });
    store.trigger.closed({ key: partKey(api.ref, "") });

    store.trigger.opened(web);
    expect(release()).toBeUndefined();
    store.trigger.closed({ key: partKey(web.ref, "") });
    const last = release();
    if (!last) throw new Error("no member waits for its close");
    store.trigger.releaseAdmitted({ release: last });

    expect(last.ref).toBe(web.ref);
    expect(release()).toEqual({ ref: api.ref });
  });
});
