import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { clockLabels } from "../trace-axis-model";
import { TraceFlame } from "../trace-flame";
import { TraceWaterfall } from "../trace-waterfall";
import type { TraceCall, TraceRow } from "../trace-types";

const START = Date.UTC(2026, 11, 9, 12, 0);
const second = (count: number) => START + count * 1_000;

function call(id: string, label: string, from: number, state: TraceCall["state"]): TraceCall {
  return { id, label, kind: "run", state, start: second(from), end: second(from + 5) };
}

const ROWS: readonly TraceRow[] = [
  {
    id: "build",
    name: "build",
    color: "var(--color-group-1)",
    state: "done",
    turns: [
      {
        id: "t1",
        kind: "work",
        label: "Wrote the view",
        state: "done",
        start: second(0),
        end: second(40),
        calls: [
          call("c1", "Changed view.tsx", 5, "done"),
          call("c2", "Ran the checks", 20, "failed"),
        ],
      },
      {
        id: "t2",
        kind: "work",
        label: "Fixed the view",
        state: "done",
        start: second(50),
        end: second(80),
        calls: [call("c3", "Changed view.tsx again", 55, "done")],
      },
    ],
  },
  {
    id: "review",
    name: "review",
    color: "var(--color-group-2)",
    state: "done",
    turns: [
      {
        id: "t3",
        kind: "work",
        label: "Read the change",
        state: "done",
        start: second(90),
        end: second(120),
        calls: [call("c4", "Read view.tsx", 95, "done")],
      },
    ],
  },
];

function lineNames(): string[] {
  return screen
    .getAllByRole("treeitem")
    .map(line => line.getAttribute("aria-label")?.split(",")[0] ?? "");
}

describe("TraceWaterfall", () => {
  it("Should keep only the failed calls and their parents when Errors is selected", async () => {
    render(
      <TraceWaterfall
        now={second(130)}
        root={{ label: "All work", state: "done" }}
        rows={ROWS}
        start={START}
        title="Trace"
      />
    );

    await userEvent.click(screen.getByRole("button", { name: "Errors 1" }));

    expect(lineNames()).toEqual(["All work", "build", "Wrote the view", "Ran the checks"]);
  });

  it("Should show one text row and no calls when the details of a turn are unavailable", () => {
    const [build] = ROWS;
    const turn = {
      ...build!.turns[0]!,
      details: "unavailable" as const,
      detailsNote: "Details are not available. The session was deleted.",
    };
    render(
      <TraceWaterfall
        now={second(130)}
        rows={[{ ...build!, turns: [turn] }]}
        start={START}
        title="Trace"
      />
    );

    expect(lineNames()).toEqual([
      "build",
      "Wrote the view",
      "Details are not available. The session was deleted.",
    ]);
  });

  it.each([
    { read: "complete", details: "ready", text: "No tool call failed." },
    { read: "loading", details: "loading", text: "Loading the tool calls." },
    {
      read: "not available",
      details: "unavailable",
      text: "No failed tool call here, but some tool calls are not loaded.",
    },
  ] as const)(
    "Should tell what Errors knows when the read of the calls is $read",
    ({ details, text }) => {
      const [build] = ROWS;
      const [failed, fixed] = build!.turns;
      const turns = [fixed!, { ...failed!, calls: [], details }];
      render(
        <TraceWaterfall
          defaultFilter="errors"
          now={second(130)}
          rows={[{ ...build!, turns }]}
          start={START}
          title="Trace"
        />
      );

      expect(screen.queryByRole("treeitem")).not.toBeInTheDocument();
      expect(screen.getByText(text)).toBeVisible();
    }
  );
});

describe("clock of the trace", () => {
  const minute = 60_000;
  const axis = {
    start: 0,
    range: 100 * minute,
    step: 45 * minute,
    ticks: [45 * minute, 90 * minute],
  };

  it("Should give no text to a tick whose clock time does not fit before the right edge", () => {
    // At 300 px the second tick has 30 px before the edge, and at 400 px it has 40 px.
    expect([...clockLabels(axis, null, 300).ticks]).toEqual([45 * minute]);
    expect([...clockLabels(axis, 0, 300).ticks]).toEqual([45 * minute]);
    expect([...clockLabels(axis, null, 400).ticks]).toEqual(axis.ticks);
  });
});

describe("TraceFlame", () => {
  const [turn] = ROWS[0]!.turns;
  const block = (name: RegExp) => screen.getByRole("button", { name });

  function renderFlame(shown = turn!) {
    render(<TraceFlame color="var(--color-group-1)" now={second(130)} turn={shown} />);
  }

  it("Should name each call with its state and length, and mark the one that a press zooms", async () => {
    renderFlame();
    const failed = block(/^Ran the checks, Failed, 5/);
    expect(failed).toHaveAttribute("aria-pressed", "false");

    await userEvent.click(failed);
    expect(failed).toHaveAttribute("aria-pressed", "true");
    expect(block(/^Changed view\.tsx, Done, 5/)).toHaveAttribute("aria-pressed", "false");

    await userEvent.click(screen.getByRole("button", { name: "Show the full turn" }));
    expect(failed).toHaveAttribute("aria-pressed", "false");
  });

  it("Should move, zoom and return with the keyboard only", async () => {
    renderFlame();
    await userEvent.tab();
    expect(block(/^Wrote the view/)).toHaveFocus();

    // The time of the model before, between and after the two calls also has its blocks.
    await userEvent.keyboard("{ArrowDown}{ArrowRight}{ArrowRight}{ArrowRight}");
    const failed = block(/^Ran the checks/);
    expect(failed).toHaveFocus();
    await userEvent.keyboard("{Enter}");
    expect(failed).toHaveAttribute("aria-pressed", "true");

    await userEvent.keyboard("{Escape}");
    expect(failed).toHaveAttribute("aria-pressed", "false");
    expect(failed).toHaveFocus();
    await userEvent.keyboard("{ArrowUp}");
    expect(block(/^Wrote the view/)).toHaveFocus();
  });

  it("Should show a sentence and no block for a turn without loaded calls", () => {
    renderFlame({ ...turn!, calls: [], details: "unavailable" });

    expect(screen.getByText("Details are not available.")).toBeVisible();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });
});
