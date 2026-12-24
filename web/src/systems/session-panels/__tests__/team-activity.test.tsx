// Suite: Activity tab of the team panel (US-007, US-009, UT-042, UT-058)
// Invariant: one clock and one set of loaded entries drive every view, so two views never count
// different messages, and a hidden tab plays nothing. One step of the clock costs the same for each
// number of members.
// The real tab, stores and mappers run. The panel connection is replaced at the parts store.
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { MotionConfig } from "motion/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ActivityTab } from "../components/team/activity/activity-tab";
import { ActivityView } from "../components/team/activity/activity-view";
import { TeamPartsContext } from "../contexts/team-parts-context";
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

/** The answer of the program for the entries before `cursor`. */
function page(cursor: number, size: number, talk: ReadonlyMap<number, string>): PanelPart {
  const from = Math.max(0, cursor - size);
  const { spans, marks } = entriesBetween(from, cursor, talk);
  return {
    ref: PART,
    cursor: String(cursor),
    next: from === 0 ? undefined : String(from),
    blocks: [
      {
        type: "timeline",
        range: { from: timeOf(from), to: timeOf(cursor) },
        spans: spans.map(({ id, member, from: start, to, label }) => ({
          id,
          lane: member,
          from: start,
          to: to ?? undefined,
          label,
        })),
        marks: marks.map(({ member, to, at, kind, number, headline }) => ({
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

interface TabOptions {
  reducedMotion?: boolean;
  members?: TeamRun["members"];
  focus?: ActivityTarget;
}

function renderTab(
  activity: TeamActivity,
  minutes: number,
  { reducedMotion = false, members = WORKING_RUN.members, focus = { view: "map" } }: TabOptions = {}
) {
  const parts = teamPartsLogic.createStore(undefined);
  parts.trigger.connected({ view: "view-1" });
  const tab = (next: TeamActivity, now: number) => (
    <MotionConfig reducedMotion={reducedMotion ? "always" : "never"}>
      <TeamPartsContext value={parts}>
        <ActivityTab
          focus={{ ...focus, tab: "activity", key: 1 }}
          nav={FIXTURE_NAV}
          now={timeOf(now)}
          run={{ ...WORKING_RUN, members, activity: next }}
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

  it("Should keep the start of the loaded part when the run has more than 5,000 entries", () => {
    const tab = renderTab(frame(200, 5_200, new Map()), 5_200);

    fireEvent.click(screen.getByRole("button", { name: "Play the run from the start" }));

    expect(tab.wanted()).toBeUndefined();
    const start = formatTeamClock(timeOf(200), "en");
    const bar = screen.getByTestId("team-activity-from");
    expect(bar).toHaveTextContent(`From ${start}`);
    expect(within(bar).queryByRole("button")).not.toBeInTheDocument();
    expect(screen.getByTestId("team-activity-time")).toHaveTextContent(start);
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
