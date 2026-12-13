import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { CriticalPath, type CriticalPathLane, type CriticalPathSpan } from "../critical-path";
import { computeCriticalPath } from "../critical-path-layout";
import {
  buildCriticalEdges,
  formatCompactDuration,
  minSpanWidthPct,
  type RoutableSpanBox,
} from "../critical-path-routing";

const MIN = 60_000;

const LANES: readonly CriticalPathLane[] = [
  { id: "backend", label: "Backend" },
  { id: "frontend", label: "Interface" },
];

// a -> b -> d is the longest chain. c is unstarted, so it takes a nominal slot.
const SPANS: readonly CriticalPathSpan[] = [
  { id: "a", code: "S1", label: "Schema", lane: "backend", status: "done", durationMs: 10 * MIN },
  {
    id: "b",
    code: "S2",
    label: "Writer",
    lane: "backend",
    status: "running",
    durationMs: 20 * MIN,
    deps: ["a"],
    detail: "Writes the export rows.",
  },
  { id: "c", code: "S3", label: "Screen", lane: "frontend", status: "queued", deps: ["a"] },
  { id: "d", code: "S4", label: "Wire up", lane: "frontend", status: "queued", deps: ["b", "c"] },
];

describe("computeCriticalPath", () => {
  it("Should schedule spans after their dependencies and find the longest chain", () => {
    const layout = computeCriticalPath(LANES, SPANS, false);
    const byId = new Map(layout.placed.map(item => [item.span.id, item]));

    expect(layout.criticalChain).toEqual(["a", "b", "d"]);
    expect(byId.get("b")?.startMs).toBe(10 * MIN);
    expect(byId.get("d")?.startMs).toBe(30 * MIN);
    expect(layout.runEndMs).toBe(31 * MIN);
    expect(byId.get("c")?.isCritical).toBe(false);
    expect(byId.get("c")?.slackMs).toBe(19 * MIN);
    expect(byId.get("b")?.succs).toEqual(["d"]);
    expect(layout.remainingCriticalCount).toBe(2);
    expect(layout.bottleneck?.span.id).toBe("b");
  });

  it("Should mark spans without a measured duration as nominal slots", () => {
    const layout = computeCriticalPath(LANES, SPANS, false);
    const byId = new Map(layout.placed.map(item => [item.span.id, item.span]));

    expect(byId.get("c")?.estimatedSlot).toBe(true);
    expect(byId.get("c")?.durationMs).toBe(MIN);
    expect(byId.get("a")?.estimatedSlot).toBe(false);
  });

  it("Should keep only the critical chain when asked", () => {
    const layout = computeCriticalPath(LANES, SPANS, true);

    expect(layout.placed.map(item => item.span.id).sort()).toEqual(["a", "b", "d"]);
    expect(layout.totalCount).toBe(4);
  });

  it("Should survive cycles, duplicate ids, self and unknown dependencies", () => {
    const layout = computeCriticalPath(
      [],
      [
        { id: "x", label: "X", lane: "solo", status: "done", durationMs: MIN, deps: ["y", "x"] },
        { id: "y", label: "Y", lane: "solo", status: "done", durationMs: MIN, deps: ["x", "z"] },
        { id: "x", label: "X again", lane: "solo", status: "failed", durationMs: MIN },
      ],
      false
    );

    expect(layout.placed.map(item => item.span.id).sort()).toEqual(["x", "y"]);
    expect(layout.laneBands.map(band => band.lane)).toEqual([{ id: "solo", label: "solo" }]);
  });
});

describe("critical path routing helpers", () => {
  it("Should format durations compactly", () => {
    expect(formatCompactDuration(-5)).toBe("0s");
    expect(formatCompactDuration(59_000)).toBe("59s");
    expect(formatCompactDuration(MIN)).toBe("1m");
    expect(formatCompactDuration(60 * MIN)).toBe("1h");
    expect(formatCompactDuration(90 * MIN)).toBe("1h 30m");
  });

  it("Should keep bar widths between a readable minimum and a cap", () => {
    expect(minSpanWidthPct()).toBe(20);
    expect(minSpanWidthPct("S1", "A very long label that never fits")).toBe(46);
    expect(minSpanWidthPct("S1", "Queue job")).toBeGreaterThan(minSpanWidthPct("S1"));
  });

  it("Should link the chain and the focused span neighbors", () => {
    const boxes: RoutableSpanBox[] = [
      { id: "a", topPx: 0, startPct: 0, widthPct: 20, isCritical: true, preds: [] },
      { id: "b", topPx: 0, startPct: 30, widthPct: 20, isCritical: true, preds: ["a"] },
      { id: "c", topPx: 40, startPct: 30, widthPct: 20, isCritical: false, preds: ["a"] },
    ];

    const calm = buildCriticalEdges(boxes, ["a", "b"], null);
    expect(calm.map(edge => edge.id)).toEqual(["a->b"]);
    expect(calm[0]?.isCritical).toBe(true);
    expect(calm[0]?.path).toContain(" L ");

    const focused = buildCriticalEdges(boxes, ["a", "b"], "a");
    expect(focused.map(edge => edge.id)).toEqual(["a->b", "a->c"]);
    expect(focused[1]?.isCritical).toBe(false);
  });
});

describe("CriticalPath", () => {
  it("Should show the empty message when there are no spans", () => {
    render(<CriticalPath emptyMessage="Nothing planned yet." lanes={LANES} spans={[]} />);

    expect(screen.getByRole("region", { name: "Critical path" })).toHaveTextContent(
      "Nothing planned yet."
    );
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });

  it("Should name each bar with its code, status and chain membership", () => {
    render(<CriticalPath lanes={LANES} spans={SPANS} />);

    expect(
      screen.getByRole("button", { name: "S1 Schema: 10m · Done, on critical path" })
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "S3 Screen: Up next" })).toBeInTheDocument();
    expect(screen.getByText("2 left · Writer unblocks 1")).toBeInTheDocument();
  });

  it("Should toggle between all spans and the critical chain", async () => {
    const user = userEvent.setup();
    render(<CriticalPath lanes={LANES} spans={SPANS} />);

    const filter = screen.getByRole("button", { name: "All (4)" });
    expect(filter).toHaveAttribute("aria-pressed", "false");
    await user.click(filter);

    expect(screen.getByRole("button", { name: "Critical chain (3 of 4)" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    expect(screen.queryByRole("button", { name: "S3 Screen: Up next" })).not.toBeInTheDocument();
  });

  it("Should inspect a span, follow its links and close the detail", async () => {
    const onSelect = vi.fn();
    const onInspectAction = vi.fn();
    const user = userEvent.setup();
    render(
      <CriticalPath
        inspectActionLabel="Open part"
        lanes={LANES}
        onInspectAction={onInspectAction}
        onSelect={onSelect}
        spans={SPANS}
      />
    );

    await user.click(screen.getByRole("button", { name: /^S2 Writer:/ }));
    const detail = screen.getByRole("status");
    expect(detail).toHaveTextContent("Writes the export rows.");
    expect(onSelect).toHaveBeenLastCalledWith("b");

    await user.click(within(detail).getByRole("button", { name: "Open part" }));
    expect(onInspectAction).toHaveBeenCalledWith("b");

    await user.click(within(detail).getByRole("button", { name: "S4" }));
    expect(onSelect).toHaveBeenLastCalledWith("d");
    expect(screen.getByRole("status")).toHaveTextContent("Wire up");

    await user.click(screen.getByRole("button", { name: "Close path detail" }));
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    expect(onSelect).toHaveBeenLastCalledWith(null);
  });

  it("Should start the tab stop on the bottleneck and move it within a row", async () => {
    const user = userEvent.setup();
    render(<CriticalPath lanes={LANES} spans={SPANS} />);

    const writer = screen.getByRole("button", { name: /^S2 Writer:/ });
    const schema = screen.getByRole("button", { name: /^S1 Schema:/ });
    expect(writer).toHaveAttribute("tabindex", "0");
    expect(schema).toHaveAttribute("tabindex", "-1");

    writer.focus();
    await user.keyboard("{ArrowLeft}");
    expect(schema).toHaveFocus();
    await user.keyboard("{End}");
    expect(writer).toHaveFocus();

    await user.keyboard("{Enter}");
    expect(screen.getByRole("status")).toBeInTheDocument();
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
  });
});
