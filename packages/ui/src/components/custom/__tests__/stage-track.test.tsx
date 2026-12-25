import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { StageTrack, type StageTrackLoop, type StageTrackStage } from "../stage-track";
import { buildStageArcLayout } from "../stage-track-geometry";

const STAGES: readonly StageTrackStage[] = [
  { id: "draft", label: "Draft", status: "done", detail: "Written and approved." },
  { id: "build", label: "Build", status: "done", duration: "18m" },
  { id: "check", label: "Check", status: "running", detail: "Two checks still run." },
  { id: "ship", label: "Ship", status: "queued" },
];

const LOOPS: readonly StageTrackLoop[] = [
  { id: "l1", from: "check", to: "build", count: 2, reasons: ["Type error", "Type error"] },
  { id: "l2", from: "build", to: "draft", count: 1, reasons: ["Scope changed"] },
];

describe("buildStageArcLayout", () => {
  it("Should return no arc when there are no stages or no loops", () => {
    expect(buildStageArcLayout([], LOOPS)).toEqual({ arcs: [], heightPx: 0 });
    expect(buildStageArcLayout(STAGES, [])).toEqual({ arcs: [], heightPx: 0 });
  });

  it("Should drop forward, unknown, empty and duplicate loops", () => {
    const layout = buildStageArcLayout(STAGES, [
      { id: "forward", from: "build", to: "ship", count: 1 },
      { id: "unknown", from: "nowhere", to: "build", count: 1 },
      { id: "empty", from: "check", to: "build", count: 0 },
      { id: "dup", from: "check", to: "build", count: 1 },
      { id: "dup", from: "ship", to: "draft", count: 5 },
    ]);

    expect(layout.arcs).toHaveLength(1);
    expect(layout.arcs[0]?.foldedLoops.map(loop => loop.id)).toEqual(["dup"]);
    expect(layout.arcs[0]?.totalCount).toBe(1);
  });

  it("Should fold every valid loop into one arc drawn from the active stage", () => {
    const layout = buildStageArcLayout(STAGES, LOOPS);

    expect(layout.arcs).toHaveLength(1);
    const arc = layout.arcs[0]!;
    expect(arc.loop.id).toBe("l1");
    expect(arc.totalCount).toBe(3);
    expect(arc.fromIndex).toBe(2);
    expect(arc.toIndex).toBe(1);
    expect(arc.chipLeftPct).toBeCloseTo(50);
    expect(layout.heightPx).toBeGreaterThan(0);
  });

  it("Should prefer a loop from a failed stage over a later stage", () => {
    const stages: StageTrackStage[] = [
      { id: "a", label: "A", status: "done" },
      { id: "b", label: "B", status: "failed" },
      { id: "c", label: "C", status: "done" },
    ];
    const layout = buildStageArcLayout(stages, [
      { id: "from-c", from: "c", to: "a", count: 1 },
      { id: "from-b", from: "b", to: "a", count: 1 },
    ]);

    expect(layout.arcs[0]?.loop.id).toBe("from-b");
  });

  it("Should draw a loop that returns to its own stage", () => {
    const layout = buildStageArcLayout(STAGES, [
      { id: "self", from: "build", to: "build", count: 1 },
    ]);

    expect(layout.arcs[0]?.fromIndex).toBe(1);
    expect(layout.arcs[0]?.toIndex).toBe(1);
    expect(layout.arcs[0]?.path).toMatch(/^M /);
  });
});

describe("StageTrack", () => {
  it("Should name every stage with its plain status", () => {
    render(<StageTrack stages={STAGES} />);

    expect(screen.getByRole("region", { name: "Stage progress" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Draft: Done" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Check: In progress" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Ship: Up next" })).toBeInTheDocument();
  });

  it("Should open the stage detail on click and close it on a second click", async () => {
    const onSelect = vi.fn();
    const user = userEvent.setup();
    render(<StageTrack onSelect={onSelect} stages={STAGES} />);

    const check = screen.getByRole("button", { name: "Check: In progress" });
    await user.click(check);
    expect(check).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("status")).toHaveTextContent("Two checks still run.");
    expect(onSelect).toHaveBeenLastCalledWith({ kind: "stage", id: "check" });

    await user.click(check);
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    expect(onSelect).toHaveBeenLastCalledWith(null);
  });

  it("Should close the stage detail with its close button and with Escape", async () => {
    const user = userEvent.setup();
    render(<StageTrack defaultSelectedStageId="build" stages={STAGES} />);

    expect(screen.getByRole("status")).toHaveTextContent("18m");
    await user.click(screen.getByRole("button", { name: "Close stage detail" }));
    expect(screen.queryByRole("status")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Draft: Done" }));
    expect(screen.getByRole("status")).toHaveTextContent("Written and approved.");
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
  });

  it("Should keep one tab stop on the active stage and move it with arrow keys", async () => {
    const user = userEvent.setup();
    render(<StageTrack stages={STAGES} />);

    const check = screen.getByRole("button", { name: "Check: In progress" });
    expect(check).toHaveAttribute("tabindex", "0");
    expect(screen.getByRole("button", { name: "Draft: Done" })).toHaveAttribute("tabindex", "-1");

    await user.tab();
    expect(check).toHaveFocus();
    await user.keyboard("{ArrowRight}");
    expect(screen.getByRole("button", { name: "Ship: Up next" })).toHaveFocus();
    await user.keyboard("{ArrowRight}");
    expect(screen.getByRole("button", { name: "Ship: Up next" })).toHaveFocus();
    await user.keyboard("{Home}");
    expect(screen.getByRole("button", { name: "Draft: Done" })).toHaveFocus();
    await user.keyboard("{End}");
    expect(screen.getByRole("button", { name: "Ship: Up next" })).toHaveFocus();
    await user.keyboard("{Control>}{ArrowLeft}{/Control}");
    expect(screen.getByRole("button", { name: "Ship: Up next" })).toHaveFocus();
  });

  it("Should fold every return into one chip that lists each loop and its reasons", async () => {
    const user = userEvent.setup();
    render(<StageTrack loops={LOOPS} stages={STAGES} />);

    const chip = screen.getByRole("button", {
      name: "3 fixes across 2 stages, latest from Check to Build",
    });
    await user.click(chip);
    expect(chip).toHaveAttribute("aria-pressed", "true");

    const detail = screen.getByRole("status");
    expect(within(detail).getByText("Sent back from Check to Build")).toBeInTheDocument();
    expect(within(detail).getByText("Sent back from Build to Draft")).toBeInTheDocument();
    expect(
      within(detail)
        .getAllByRole("listitem")
        .map(item => item.textContent)
    ).toEqual(["Type error", "Type error", "Scope changed"]);

    await user.click(screen.getByRole("button", { name: "Close fix history" }));
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
  });

  it("Should name a single return with its stages and count", () => {
    render(<StageTrack loops={[LOOPS[0]!]} stages={STAGES} />);

    expect(
      screen.getByRole("button", { name: "Sent back from Check to Build, 2 fixes" })
    ).toBeInTheDocument();
  });

  it("Should render the heading, summary and accessory only when given", () => {
    const { rerender } = render(<StageTrack stages={STAGES} />);
    expect(screen.queryByRole("heading")).not.toBeInTheDocument();

    rerender(
      <StageTrack
        headerAccessory={<span>Help</span>}
        stages={STAGES}
        summary="2 of 4 done"
        title="Progress"
      />
    );
    expect(screen.getByRole("heading", { name: "Progress" })).toBeInTheDocument();
    expect(screen.getByText("2 of 4 done")).toBeInTheDocument();
    expect(screen.getByText("Help")).toBeInTheDocument();
  });

  it("Should render an empty rail without stage buttons", () => {
    render(<StageTrack stages={[]} />);

    expect(screen.getByRole("region", { name: "Stage progress" })).toBeInTheDocument();
    expect(screen.queryAllByRole("button")).toHaveLength(0);
  });
});
