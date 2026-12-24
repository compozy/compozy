// Suite: Activity tab of the team panel (US-007, US-009, UT-042, UT-058)
// Invariant: one clock and one set of loaded entries drive every view, so two views never count
// different messages, and a hidden tab plays nothing. One step of the clock costs the same for each
// number of members.
// The real tab, stores and mappers run. The panel connection is replaced at the parts store.
import { act, fireEvent, render, renderHook, screen, within } from "@testing-library/react";
import { MotionConfig } from "motion/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ActivityTab } from "../components/team/activity/activity-tab";
import { ActivityView } from "../components/team/activity/activity-view";
import { TeamPartsContext } from "../contexts/team-parts-context";
import { useTeamNow } from "../hooks/use-team-now";
import { formatTeamClock } from "../lib/team-run/format";
import type {
  ActivityTarget,
  TeamActivity,
  TeamMark,
  TeamRun,
  TeamSpan,
} from "../lib/team-run/types";
import { activityScene, NO_MORE_PAIRS, type ActivitySetup } from "../mocks/team-run/activity-scene";
import { FIXTURE_NAV } from "../mocks/team-run/host";
import { MINUTE } from "../mocks/team-run/members";
import { DELIVERED_RUN } from "../mocks/team-run/results";
import { WORKING_RUN } from "../mocks/team-run/runs";
import { teamPartsLogic } from "../stores/team-parts-store";
import type { PanelPart } from "../types";

const START = Date.parse("2026-12-23T00:00:00Z");
const PART = "activity:sw_browser";
const FIRST = "s1-stream";
const SECOND = "s5-window";

const LANES = ["lead", FIRST, SECOND].map(id => ({ id, title: id, left: false }));

/** One entry for each minute of the run. The entries in `talk` are messages between the pair. */
interface Entries {
  spans: readonly TeamSpan[];
  marks: readonly TeamMark[];
}

function timeOf(minute: number): number {
  return START + minute * MINUTE;
}

/** `talk` maps a minute to the author of a message. Each other minute has one short turn. */
function entriesBetween(from: number, to: number, talk: ReadonlyMap<number, string>): Entries {
  const spans: TeamSpan[] = [];
  const marks: TeamMark[] = [];
  for (let minute = from; minute < to; minute += 1) {
    const at = timeOf(minute);
    const member = talk.get(minute);
    if (member === undefined) {
      const id = `turn:${minute}`;
      spans.push({ id, member: "lead", from: at, to: at + MINUTE / 2, kind: "work", label: id });
    } else {
      marks.push({
        id: `message:${minute}`,
        member,
        to: [member === FIRST ? SECOND : FIRST],
        at,
        kind: "note",
        number: minute,
        headline: `Talk ${minute}`,
      });
    }
  }
  return { spans, marks };
}

function frame(from: number, to: number, talk: ReadonlyMap<number, string>): TeamActivity {
  return {
    timeline: {
      from: timeOf(from),
      to: timeOf(to),
      lanes: LANES,
      ...entriesBetween(from, to, talk),
    },
    part: PART,
    next: from === 0 ? undefined : String(from),
    pairs: [],
    tokens: [],
  };
}

/** One answer of the program. Without `next`, nothing is older. */
function answer(
  cursor: string,
  from: number,
  next: string | undefined,
  entries: Entries
): PanelPart {
  return {
    ref: PART,
    cursor,
    next,
    blocks: [
      {
        type: "timeline",
        range: { from: timeOf(from), to: timeOf(from + 1) },
        spans: entries.spans.map(({ id, member, from: start, to, label }) => ({
          id,
          lane: member,
          from: start,
          to: to ?? undefined,
          label,
        })),
        marks: entries.marks.map(({ member, to, at, kind, number, headline }) => ({
          lane: member,
          to: [...to],
          at,
          kind,
          ref: String(number),
          headline,
        })),
      },
    ],
  };
}

/** The answer of the program for the entries before `cursor`. */
function page(cursor: number, size: number, talk: ReadonlyMap<number, string>): PanelPart {
  const from = Math.max(0, cursor - size);
  const next = from === 0 ? undefined : String(from);
  return answer(String(cursor), from, next, entriesBetween(from, cursor, talk));
}

interface TabOptions {
  reducedMotion?: boolean;
  members?: TeamRun["members"];
  state?: TeamRun["state"];
  focus?: ActivityTarget;
}

function renderTab(
  activity: TeamActivity,
  minutes: number,
  {
    reducedMotion = false,
    members = WORKING_RUN.members,
    state = WORKING_RUN.state,
    focus = { view: "map" },
  }: TabOptions = {}
) {
  const parts = teamPartsLogic.createStore(undefined);
  parts.trigger.connected({ view: "view-1" });
  // The calls of a turn come from its session, and the suite of the session trace owns that read.
  const roster = members.map(member => ({ ...member, sessionId: undefined }));
  const tab = (next: TeamActivity, now: number) => (
    <MotionConfig reducedMotion={reducedMotion ? "always" : "never"}>
      <TeamPartsContext value={parts}>
        <ActivityTab
          focus={{ ...focus, tab: "activity", key: 1 }}
          nav={FIXTURE_NAV}
          now={timeOf(now)}
          run={{ ...WORKING_RUN, members: roster, state, activity: next }}
        />
      </TeamPartsContext>
    </MotionConfig>
  );
  const view = render(tab(activity, minutes));
  return {
    /** Cursor of the page that the tab waits for. */
    wanted: () => parts.getSnapshot().context.active.part?.cursor,
    answer: (part: PanelPart) => act(() => parts.trigger.treeArrived({ part })),
    update: (next: TeamActivity, now: number) => view.rerender(tab(next, now)),
    close: view.unmount,
  };
}

function show(name: string) {
  fireEvent.click(screen.getByRole("button", { name }));
}

function holdEarlierMoment() {
  fireEvent.keyDown(screen.getByRole("slider"), { key: "ArrowLeft" });
}

function countText(count: number): string {
  return `${count} ${count === 1 ? "message" : "messages"}`;
}

/** Each view of the talk between the pair must have the same messages. */
function expectTalk(sent: number, answered: number) {
  const total = sent + answered;
  show("Map");
  const link = screen.getByRole("button", {
    name: `${FIRST} and ${SECOND}, ${countText(total)}`,
  });
  if (link.getAttribute("aria-pressed") !== "true") fireEvent.click(link);
  expect(within(screen.getByTestId("team-pair-messages")).getAllByText(/^Talk /)).toHaveLength(
    total
  );
  show("Table");
  screen.getByRole("button", { name: `${FIRST} to ${SECOND}, ${countText(sent)}` });
  screen.getByRole("button", { name: `${SECOND} to ${FIRST}, ${countText(answered)}` });
  show("Bars");
  show("Messages");
  expect(
    within(screen.getByRole("region", { name: "Messages in order" })).getAllByText(/^Talk /)
  ).toHaveLength(total);
}

/** The charts with the calls of each lane, as the readers of the traces left them. */
function renderScene(run: TeamRun, setup: ActivitySetup) {
  const scene = activityScene(run, setup);
  render(
    <TeamPartsContext value={teamPartsLogic.createStore(undefined)}>
      <ActivityView
        {...scene}
        morePairs={NO_MORE_PAIRS}
        nav={FIXTURE_NAV}
        now={scene.activity.timeline.to}
      />
    </TeamPartsContext>
  );
}

describe("one clock over the loaded entries [UT-058]", () => {
  // Three messages of the pair are older than the first 500 entries, and two are in them.
  const talk = new Map([
    [20, FIRST],
    [40, FIRST],
    [60, SECOND],
    [300, FIRST],
    [400, SECOND],
  ]);

  it("Should count the same messages in each view before and after the earlier part loads", () => {
    const tab = renderTab(frame(420, 620, talk), 620);
    tab.answer(page(420, 150, talk));
    tab.answer(page(270, 150, talk));

    expect(tab.wanted()).toBeUndefined();
    const bar = screen.getByTestId("team-activity-from");
    expect(bar).toHaveTextContent(`From ${formatTeamClock(timeOf(120), "en")}`);

    holdEarlierMoment();
    expectTalk(1, 1);
    expect(bar).toHaveTextContent(`From ${formatTeamClock(timeOf(120), "en")}`);
    expect(tab.wanted()).toBe("120");

    tab.answer(page(120, 150, talk));
    expectTalk(3, 2);
    expect(screen.queryByTestId("team-activity-from")).not.toBeInTheDocument();
  });

  it("Should hold the newest 5,000 entries while pages and frames bring more", () => {
    // 999 must leave with the last page. 1,000 and 1,009 must leave with the live frame.
    const messages = new Map([
      [999, FIRST],
      [1_000, SECOND],
      [1_009, SECOND],
      [1_010, FIRST],
      [5_900, FIRST],
      [5_901, SECOND],
    ]);
    const tab = renderTab(frame(5_800, 6_000, messages), 6_000);
    const bar = screen.getByTestId("team-activity-from");

    fireEvent.click(screen.getByRole("button", { name: "Play the run from the start" }));
    for (let cursor = tab.wanted(); cursor !== undefined; cursor = tab.wanted()) {
      tab.answer(page(Number(cursor), 190, messages));
    }

    // The last page has 190 entries, and only 50 of them have room.
    const start = formatTeamClock(timeOf(1_000), "en");
    expect(bar).toHaveTextContent(`From ${start}`);
    expect(within(bar).queryByRole("button")).not.toBeInTheDocument();
    expect(screen.getByTestId("team-activity-time")).toHaveTextContent(start);
    show("Back to now");
    expectTalk(2, 3);

    tab.update(frame(5_810, 6_010, messages), 6_010);
    expect(bar).toHaveTextContent(`From ${formatTeamClock(timeOf(1_010), "en")}`);
    expect(tab.wanted()).toBeUndefined();
    expectTalk(2, 1);
  });

  it("Should load the entries between two frames that do not overlap", () => {
    const between = new Map([
      [50, FIRST],
      [150, FIRST],
      [350, SECOND],
    ]);
    const tab = renderTab(frame(0, 100, between), 100);
    expect(screen.queryByTestId("team-activity-from")).not.toBeInTheDocument();

    tab.update(frame(300, 400, between), 400);
    expect(tab.wanted()).toBe("300");
    expect(screen.getByTestId("team-activity-from")).toHaveTextContent(
      `From ${formatTeamClock(timeOf(300), "en")}`
    );

    tab.answer(page(300, 150, between));
    expect(tab.wanted()).toBe("150");
    tab.answer(page(150, 150, between));

    expect(tab.wanted()).toBeUndefined();
    expect(screen.queryByTestId("team-activity-from")).not.toBeInTheDocument();
    expectTalk(2, 1);
  });

  it("Should load a message that a cut between two entries with the same time hides", () => {
    // Three messages have the time of minute 99. The first frame ends at one of them, and the next
    // frame starts at the last one. The last turn of the lead comes again in each frame.
    const first = frame(0, 100, new Map([[99, FIRST]]));
    const later = frame(100, 300, new Map());
    const [known] = first.timeline.marks;
    const sameTime = (number: number, member: string): TeamMark => ({
      ...known!,
      id: `message:${number}`,
      member,
      to: [member === FIRST ? SECOND : FIRST],
      number,
      headline: `Talk ${number}`,
    });
    const tab = renderTab(first, 100);

    tab.update(
      {
        ...later,
        timeline: {
          ...later.timeline,
          from: timeOf(99),
          spans: [...first.timeline.spans.slice(-1), ...later.timeline.spans],
          marks: [sameTime(1_001, FIRST)],
        },
        next: "tie",
      },
      300
    );
    expect(tab.wanted()).toBe("tie");

    tab.answer(answer("tie", 99, "99", { spans: [], marks: [known!, sameTime(1_000, SECOND)] }));
    expect(tab.wanted()).toBeUndefined();
    expect(screen.queryByTestId("team-activity-from")).not.toBeInTheDocument();
    expectTalk(2, 1);
  });
});

describe("pairs of the map [US-009]", () => {
  const talk = new Map([
    [10, FIRST],
    [20, SECOND],
  ]);

  it("Should keep one selection in the bars and in the table, and clear it from both", () => {
    renderTab(frame(0, 100, talk), 100);
    show("Table");
    const cell = (from: string, to: string) =>
      screen.getByRole("button", { name: `${from} to ${to}, 1 message` });

    fireEvent.click(cell(SECOND, FIRST));
    expect(cell(SECOND, FIRST)).toHaveAttribute("aria-pressed", "true");
    expect(cell(FIRST, SECOND)).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByTestId("team-pair-messages")).toBeVisible();
    fireEvent.click(cell(SECOND, FIRST));
    expect(cell(SECOND, FIRST)).toHaveAttribute("aria-pressed", "false");
    expect(screen.queryByTestId("team-pair-messages")).not.toBeInTheDocument();

    show("Bars");
    const pairs = within(screen.getByTestId("team-pairs"));
    fireEvent.click(pairs.getByRole("button", { expanded: false }));
    show("Table");
    expect(cell(FIRST, SECOND)).toHaveAttribute("aria-pressed", "true");
    fireEvent.keyDown(cell(FIRST, SECOND), { key: "Escape" });
    expect(cell(FIRST, SECOND)).toHaveAttribute("aria-pressed", "false");
    show("Bars");
    expect(pairs.queryByRole("button", { expanded: true })).not.toBeInTheDocument();
  });

  /** One page of the messages between the pair, one message for each minute of `from` to `to`. */
  function talkPage(cursor: string, from: number, to: number, next?: string): PanelPart {
    return {
      ref: "talk:pair",
      cursor,
      next,
      blocks: [
        {
          type: "feed",
          items: entriesBetween(
            from,
            to,
            new Map(Array.from({ length: to - from }, (_, index) => [from + index, FIRST]))
          ).marks.map(({ number, at, member, to: readers, headline }) => ({
            number,
            time: new Date(at).toISOString(),
            author: member,
            to: [...readers],
            kind: "note",
            headline,
            text: headline,
          })),
        },
      ],
    };
  }

  it("Should load the messages of a pair that are older than the loaded part, only at the newest moment", () => {
    const activity: TeamActivity = {
      ...frame(0, 100, talk),
      pairs: [{ a: FIRST, b: SECOND, ab: 5, ba: 1, part: "talk:pair" }],
    };
    const tab = renderTab(activity, 100);
    const pairs = within(screen.getByTestId("team-pairs"));
    const texts = () =>
      within(screen.getByTestId("team-pair-messages"))
        .getAllByText(/^Talk /)
        .map(element => element.textContent);

    expect(tab.wanted()).toBeUndefined();
    fireEvent.click(pairs.getByRole("button", { expanded: false }));
    expect(tab.wanted()).toBe("");
    expect(texts()).toEqual(["Talk 10", "Talk 20"]);

    // The first page has one message that the tab holds already.
    tab.answer(talkPage("", 8, 11, "7"));
    expect(texts()).toEqual(["Talk 8", "Talk 9", "Talk 10", "Talk 20"]);
    expect(tab.wanted()).toBeUndefined();
    fireEvent.click(pairs.getByRole("button", { name: "Load the earlier part" }));
    expect(tab.wanted()).toBe("7");
    tab.answer(talkPage("7", 6, 8));
    expect(texts()).toEqual(["Talk 6", "Talk 7", "Talk 8", "Talk 9", "Talk 10", "Talk 20"]);
    expect(pairs.queryByRole("button", { name: "Load the earlier part" })).not.toBeInTheDocument();

    holdEarlierMoment();
    expect(texts()).toEqual(["Talk 10", "Talk 20"]);
    expect(tab.wanted()).toBeUndefined();
  });

  /** The program sends the heaviest pair, and `next` gives the others. */
  function withPairs(activity: TeamActivity, next: string): TeamActivity {
    return {
      ...activity,
      pairs: [{ a: "lead", b: FIRST, ab: 9, ba: 0 }],
      pairsPart: "pairs:sw_browser",
      pairsNext: next,
    };
  }

  function pairsPage(cursor: string, sent: number): PanelPart {
    return {
      ref: "pairs:sw_browser",
      cursor,
      blocks: [
        {
          type: "graph",
          edges: [
            { from: FIRST, to: SECOND, weight: sent },
            { from: SECOND, to: FIRST, weight: 1 },
          ],
        },
      ],
    };
  }

  function expectPair(sent: number) {
    screen.getByRole("button", { name: `${FIRST} to ${SECOND}, ${countText(sent)}` });
    screen.getByRole("button", { name: `${SECOND} to ${FIRST}, 1 message` });
  }

  it("Should keep the loaded pairs and count a new message until the limit removes it", () => {
    const later = new Map([...talk, [100, FIRST]]);
    const tab = renderTab(withPairs(frame(0, 100, talk), "first"), 100);
    show("Table");
    show("Load more pairs");
    expect(tab.wanted()).toBe("first");
    tab.answer(pairsPage("first", 4));
    expectPair(4);

    tab.update(withPairs(frame(0, 101, later), "second"), 101);
    expectPair(5);
    expect(tab.wanted()).toBeUndefined();

    // The newest 5,000 entries start after the new message, so only the program can count it.
    tab.update(withPairs(frame(50, 5_400, later), "third"), 5_400);
    expect(
      screen.queryByRole("button", { name: new RegExp(`^${FIRST} to ${SECOND}`) })
    ).not.toBeInTheDocument();
    show("Load more pairs");
    expect(tab.wanted()).toBe("third");
    tab.answer(pairsPage("third", 5));
    expectPair(5);
  });

  it("Should count an older message one time when the newest entries have only turns", () => {
    const tab = renderTab(withPairs(frame(100, 110, talk), "first"), 110);
    tab.answer(page(100, 100, talk));
    show("Table");
    show("Load more pairs");
    tab.answer(pairsPage("first", 1));
    expectPair(1);

    const later = new Map([...talk, [110, FIRST]]);
    tab.update(withPairs(frame(100, 111, later), "second"), 111);
    expectPair(2);
  });
});

describe("talk of the members [US-007]", () => {
  it("Should show the messages of a member with the name you, and none of the operator", () => {
    const { timeline, ...activity } = frame(
      0,
      10,
      new Map([
        [4, "you"],
        [6, "operator"],
      ])
    );
    const lanes = [...LANES, { id: "you", title: "you", left: false }];
    renderTab({ ...activity, timeline: { ...timeline, lanes } }, 10);

    expect(
      screen.getByRole("button", { name: `${FIRST} and you, ${countText(1)}` })
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /operator/i })).not.toBeInTheDocument();
  });
});

describe("timeline of the run [US-007]", () => {
  it("Should give a lane and its messages to a participant without a loaded turn", () => {
    // Only the lead has turns. Each of the two members has a message, and one of them left.
    const activity = frame(0, 12, new Map([[2, FIRST]]));
    const lanes = LANES.map(lane => (lane.id === SECOND ? { ...lane, left: true } : lane));
    renderTab({ ...activity, timeline: { ...activity.timeline, lanes } }, 12, { members: [] });
    show("Timeline");

    const chart = within(screen.getByRole("region", { name: "Who did what, and when" }));
    for (const name of ["lead", FIRST, SECOND]) expect(chart.getByText(name)).toBeVisible();
    expect(
      chart.getByRole("button", { name: new RegExp(`${FIRST}.*${SECOND}.*Talk 2`) })
    ).toBeVisible();
  });
});

describe("members of the newest frame [US-007]", () => {
  it("Should show who left and who came after the roster of another tab", () => {
    // Overview sent the roster while the first member worked. This tab has newer lanes and turns.
    const roster = WORKING_RUN.members.flatMap(member =>
      member.name === FIRST ? [{ ...member, state: "working" as const, headline: "Old work" }] : []
    );
    const activity = frame(0, 12, new Map([[2, FIRST]]));
    const { timeline } = activity;
    const turn = { from: timeOf(3), kind: "work" as const };
    const spans: readonly TeamSpan[] = [
      ...timeline.spans,
      { ...turn, id: "turn:gone", member: FIRST, to: timeOf(6), label: "First version" },
      { ...turn, id: "turn:new", member: SECOND, to: null, label: "New work" },
    ];
    const lanes = LANES.map(lane =>
      lane.id === FIRST ? { ...lane, left: true, reported: true } : lane
    );
    renderTab({ ...activity, timeline: { ...timeline, lanes, spans } }, 12, { members: roster });

    screen.getByLabelText(`${FIRST}, Finished`);
    screen.getByLabelText(`${SECOND}, Working, New work`);
    show("Timeline");
    const workers = within(screen.getByTestId("team-moment-workers"));
    expect(workers.getByText(SECOND)).toBeVisible();
    expect(workers.queryByText(FIRST)).not.toBeInTheDocument();
  });
});

describe("live edge of the run [US-007]", () => {
  // The program sends the last full minute as the end of an open run.
  const END = 65;
  const SECONDS = 1_000;

  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date", "setInterval", "clearInterval"] });
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it.each([
    ["is five minutes slow", -5 * MINUTE, 0],
    ["is right", 20 * SECONDS, 20 * SECONDS],
    ["is five minutes fast", 5 * MINUTE, MINUTE],
  ])("Should follow the program when the browser clock %s", (_, browser, expected) => {
    vi.setSystemTime(timeOf(END) + browser);
    const run = { ...WORKING_RUN, activity: frame(0, END, new Map()) };
    const { result } = renderHook(() => useTeamNow(run, "activity"));

    expect(result.current - timeOf(END)).toBe(expected);
    act(() => {
      vi.advanceTimersByTime(3 * SECONDS);
    });
    expect(result.current - timeOf(END)).toBe(expected + 3 * SECONDS);
  });
});

describe("held moment [UT-042]", () => {
  it("Should name a turn from the messages until the moment", () => {
    const activity = frame(
      0,
      12,
      new Map([
        [2, FIRST],
        [10, FIRST],
      ])
    );
    const turn: TeamSpan = {
      id: "turn:long",
      member: FIRST,
      from: START,
      to: timeOf(11),
      kind: "work",
    };
    const { timeline } = activity;
    renderTab({ ...activity, timeline: { ...timeline, spans: [turn, ...timeline.spans] } }, 12);
    show("Timeline");
    fireEvent.click(screen.getByRole("button", { name: new RegExp(`^${FIRST}, .*Talk 10`) }));
    const title = () => within(screen.getByTestId("team-turn")).getByRole("heading", { level: 3 });
    expect(title()).toHaveTextContent("Talk 10");

    const slider = screen.getByRole("slider");
    fireEvent.keyDown(slider, { key: "Home" });
    expect(title()).not.toHaveTextContent("Talk");

    // One press is a fortieth of the run, so the moment is after the first message.
    for (let press = 0; press < 10; press += 1) fireEvent.keyDown(slider, { key: "ArrowRight" });
    expect(title()).toHaveTextContent("Talk 2");
    expect(screen.queryByRole("button", { name: /Talk 10/ })).not.toBeInTheDocument();
  });
});

describe("a turn that another surface asks for [UT-058]", () => {
  const talk = new Map<number, string>();
  const turnAt = (minute: number): TabOptions => ({
    focus: { view: "timeline", turn: `turn:${minute}`, turnFrom: timeOf(minute) },
  });

  it("Should load the older pages until the turn is here, and select it", () => {
    const tab = renderTab(frame(600, 1_100, talk), 1_100, turnAt(200));
    expect(screen.queryByTestId("team-turn")).not.toBeInTheDocument();
    expect(tab.wanted()).toBe("600");

    tab.answer(page(600, 250, talk));
    expect(tab.wanted()).toBe("350");
    tab.answer(page(350, 250, talk));

    expect(
      within(screen.getByTestId("team-turn")).getByRole("heading", { name: "turn:200" })
    ).toBeVisible();
    expect(tab.wanted()).toBeUndefined();
  });

  it("Should load the older page of a turn that starts at the same time as the oldest entry", () => {
    const tie = { turn: "turn:tie", turnFrom: timeOf(600) };
    const tab = renderTab(frame(600, 1_100, talk), 1_100, { focus: { view: "timeline", ...tie } });
    expect(tab.wanted()).toBe("600");

    const { spans } = entriesBetween(599, 601, talk);
    const [older, same] = spans;
    const both = [older!, { ...same!, id: tie.turn, label: tie.turn }];
    tab.answer(answer("600", 599, "599", { spans: both, marks: [] }));
    expect(
      within(screen.getByTestId("team-turn")).getByRole("heading", { name: "turn:tie" })
    ).toBeVisible();
    expect(tab.wanted()).toBeUndefined();
  });

  it("Should tell that the turn is too old when no older page can come", () => {
    const tab = renderTab({ ...frame(200, 260, talk), part: undefined }, 260, turnAt(100));

    expect(tab.wanted()).toBeUndefined();
    expect(screen.getByRole("status")).toHaveTextContent(
      "The selected turn is older than the part of the run that Activity can show."
    );
    expect(screen.queryByTestId("team-turn")).not.toBeInTheDocument();
  });
});

describe("replay clock [UT-042]", () => {
  // The run plays in 48 seconds, so one second of the replay is ten minutes of this run.
  const LENGTH = 480;
  const complete = frame(0, LENGTH, new Map([[10, FIRST]]));
  let report: (shown: boolean) => void;

  function time() {
    return screen.getByTestId("team-activity-time").textContent;
  }

  function wait(milliseconds: number) {
    act(() => {
      vi.advanceTimersByTime(milliseconds);
    });
  }

  function play() {
    fireEvent.click(screen.getByRole("button", { name: "Play the run from the start" }));
  }

  beforeEach(() => {
    vi.useFakeTimers({
      toFake: [
        "setTimeout",
        "clearTimeout",
        "setInterval",
        "clearInterval",
        "requestAnimationFrame",
        "cancelAnimationFrame",
        "performance",
      ],
    });
    const callbacks = new Set<IntersectionObserverCallback>();
    report = shown => {
      act(() => {
        for (const callback of callbacks) {
          callback(
            [{ isIntersecting: shown } as IntersectionObserverEntry],
            {} as IntersectionObserver
          );
        }
      });
    };
    vi.stubGlobal(
      "IntersectionObserver",
      class {
        callback: IntersectionObserverCallback;
        constructor(callback: IntersectionObserverCallback) {
          this.callback = callback;
          callbacks.add(callback);
        }
        observe() {}
        unobserve() {}
        disconnect() {
          callbacks.delete(this.callback);
        }
      }
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it("Should stop while the tab is hidden and continue when it shows again", () => {
    renderTab(complete, LENGTH);
    play();
    wait(2_000);
    const reached = time();
    expect(reached).not.toBe(formatTeamClock(START, "en"));

    report(false);
    wait(10_000);
    expect(time()).toBe(reached);

    report(true);
    wait(2_000);
    expect(time()).not.toBe(reached);
    expect(time()).not.toBe("Now");
  });

  it("Should move in steps of one second with reduced motion", () => {
    renderTab(complete, LENGTH, { reducedMotion: true });
    play();

    wait(999);
    expect(time()).toBe(formatTeamClock(START, "en"));
    wait(1);
    expect(time()).toBe(formatTeamClock(timeOf(10), "en"));
    wait(999);
    expect(time()).toBe(formatTeamClock(timeOf(10), "en"));
    wait(1);
    expect(time()).toBe(formatTeamClock(timeOf(20), "en"));
  });

  it("Should count the tokens of a member that works at the held moment as work in progress", () => {
    const span = { member: FIRST, kind: "work", model: "model-a" } as const;
    const activity: TeamActivity = {
      ...frame(0, 0, new Map()),
      timeline: {
        from: START,
        to: timeOf(LENGTH),
        lanes: LANES,
        spans: [
          { ...span, id: "turn-1", from: START, to: timeOf(100), tokens: 700 },
          { ...span, id: "turn-2", from: timeOf(200), to: timeOf(LENGTH), tokens: 300 },
        ],
        marks: [],
      },
      tokens: [{ member: FIRST, model: "model-a", state: "ready", tokens: 1_000 }],
    };
    renderTab(activity, LENGTH, { reducedMotion: true, state: "finished" });
    show("Tokens");
    expect(screen.getByRole("button", { name: /^Finished work, / })).toBeInTheDocument();

    play();
    wait(30_000);
    expect(screen.getByRole("button", { name: /^In progress, 700 tokens/ })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Finished work, / })).toBeNull();
  });

  /** Elements that change when the clock moves and no turn starts or ends. */
  function changedByOneStep(view: string, chart: string, members: number): number {
    // One step is 15 seconds of this run, so the texts keep their minute.
    const length = 12;
    const ids = Array.from({ length: members }, (_, index) => `member-${index}`);
    const tab = renderTab(
      {
        timeline: {
          from: START,
          to: timeOf(length),
          lanes: ids.map(id => ({ id, title: id, left: false })),
          spans: ids.map(id => ({
            id: `turn:${id}`,
            member: id,
            from: START,
            to: null,
            kind: "work",
            label: `Work of ${id}`,
          })),
          marks: [],
        },
        part: PART,
        pairs: [],
        tokens: [],
      },
      length,
      { reducedMotion: true, members: [] }
    );
    show(view);
    play();
    wait(24_000);
    const lanes = within(screen.getByRole("region", { name: chart })).getAllByText(/^member-\d+$/);
    expect(lanes).toHaveLength(members);
    const observer = new MutationObserver(() => {});
    observer.observe(screen.getByTestId("team-activity"), {
      attributes: true,
      characterData: true,
      childList: true,
      subtree: true,
    });
    wait(1_000);
    const changed = new Set(observer.takeRecords().map(record => record.target));
    observer.disconnect();
    tab.close();
    return changed.size;
  }

  it.each([
    ["Timeline", "Who did what, and when"],
    ["Trace", "Every turn and tool call"],
  ])(
    "Should change the same number of elements in %s for each number of members",
    (view, chart) => {
      const few = changedByOneStep(view, chart, 2);

      expect(few).toBeGreaterThan(0);
      expect(changedByOneStep(view, chart, 12)).toBe(few);
    }
  );
});

describe("calls at a held moment [UT-042]", () => {
  // The turn works from minute 58 to minute 131, and one of its commands has no result.
  it.each([
    { when: "running before the end of its turn", minute: 130, unknown: 0 },
    { when: "without a result after the end of its turn", minute: 135, unknown: 1 },
  ])("Should show a call that has no result as $when", ({ minute, unknown }) => {
    renderScene(WORKING_RUN, { calls: "no-result", turn: "s1-stream:0", minute });

    const turn = within(screen.getByTestId("team-turn"));
    expect(turn.queryAllByRole("button", { name: /, No result recorded$/ })).toHaveLength(unknown);
    const running = turn.queryAllByRole("button", { name: /, Running, / });
    if (unknown > 0) expect(running).toHaveLength(0);
    else expect(running.length).toBeGreaterThan(0);
  });
});

describe("a held trace [UT-042]", () => {
  it.each([
    { run: "a finished run", source: DELIVERED_RUN, minute: 60, live: 0 },
    { run: "a run that works", source: WORKING_RUN, minute: 60, live: 0 },
    {
      run: "a run that works at its newest moment",
      source: WORKING_RUN,
      minute: undefined,
      live: 1,
    },
  ])(
    "Should say Live only at the newest moment of an open run: $run",
    ({ source, minute, live }) => {
      renderScene(source, { view: "trace", minute });

      const trace = within(screen.getByRole("region", { name: "Every turn and tool call" }));
      expect(trace.queryAllByText("Live")).toHaveLength(live);
      expect(trace.getAllByRole("treeitem").length).toBeGreaterThan(0);
    }
  );
});
