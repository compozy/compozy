import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { ChecksTrack, type CheckTrackItem } from "../checks-track";
import {
  checkBarGeometry,
  checkTimeLabel,
  findSlowestPassedId,
  formatCheckTime,
  resolveCheckScaleMs,
} from "../checks-track-model";

const ITEMS: readonly CheckTrackItem[] = [
  { id: "lint", label: "Lint", status: "passed", startMs: 0, durationMs: 20_000 },
  { id: "unit", label: "Unit tests", status: "passed", startMs: 0, durationMs: 70_000 },
  {
    id: "types",
    label: "Type check",
    status: "failed",
    startMs: 5_000,
    durationMs: 40_000,
    detail: "One type error in the export table.",
    repairNote: "Being fixed in the table part",
    excerpt: "src/table.tsx(12,3): error TS2322",
  },
  { id: "e2e", label: "Browser tests", status: "pending" },
];

describe("checks track model", () => {
  it("Should format durations as seconds, minutes, or both", () => {
    expect(formatCheckTime(45_000)).toBe("45s");
    expect(formatCheckTime(120_000)).toBe("2m");
    expect(formatCheckTime(125_400)).toBe("2m 5s");
    expect(formatCheckTime(-10)).toBe("0s");
  });

  it("Should round the axis up to the next 30 second step with a 60 second floor", () => {
    expect(resolveCheckScaleMs(ITEMS)).toBe(90_000);
    expect(resolveCheckScaleMs([{ id: "a", label: "A", status: "pending" }])).toBe(60_000);
    expect(resolveCheckScaleMs(ITEMS, 300_000)).toBe(300_000);
  });

  it("Should keep every bar visible and inside the rail", () => {
    expect(checkBarGeometry(ITEMS[1]!, 90_000).widthPct).toBeCloseTo(77.78, 1);
    expect(checkBarGeometry({ ...ITEMS[0]!, durationMs: 1 }, 90_000).widthPct).toBe(6);
    const late = checkBarGeometry({ ...ITEMS[0]!, startMs: 200_000 }, 90_000);
    expect(late.leftPct).toBe(92);
    expect(late.leftPct + late.widthPct).toBeLessThanOrEqual(100);
  });

  it("Should pick the slowest passed check and label time by precedence", () => {
    expect(findSlowestPassedId(ITEMS)).toBe("unit");
    expect(checkTimeLabel({ ...ITEMS[0]!, duration: "about 20s" })).toBe("about 20s");
    expect(checkTimeLabel(ITEMS[0]!)).toBe("20s");
    expect(checkTimeLabel(ITEMS[3]!)).toBe("Queued");
  });
});

describe("ChecksTrack", () => {
  it("Should name each row by label and status and expand only rows with detail", async () => {
    const user = userEvent.setup();
    render(<ChecksTrack items={ITEMS} summary="2 of 4 passed" />);

    const lint = screen.getByRole("button", { name: /Lint, Passed/ });
    const types = screen.getByRole("button", { name: /Type check, Failed/ });
    expect(lint).not.toHaveAttribute("aria-expanded");
    expect(types).toHaveAttribute("aria-expanded", "false");

    await user.click(types);
    expect(types).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText("One type error in the export table.")).toBeVisible();
    expect(screen.getByText("Being fixed in the table part")).toBeVisible();
    expect(screen.queryByText(/error TS2322/)).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Technical details" }));
    expect(screen.getByText(/error TS2322/)).toBeVisible();
  });

  it("Should collapse with Escape and move between rows with the arrow keys", async () => {
    const user = userEvent.setup();
    render(<ChecksTrack defaultExpandedId="types" items={ITEMS} />);

    const rows = screen
      .getAllByRole("button")
      .filter(button => button.dataset.slot === "checks-track-row");
    rows[0]!.focus();
    await user.keyboard("{End}");
    expect(rows[3]).toHaveFocus();
    await user.keyboard("{ArrowUp}");
    expect(rows[2]).toHaveFocus();

    await user.keyboard("{Escape}");
    expect(rows[2]).toHaveAttribute("aria-expanded", "false");
  });

  it("Should drop the time axis and keep full labels when no check has timing", () => {
    const { container } = render(
      <ChecksTrack
        items={[
          {
            id: "j1",
            label: "Export 5,000 invoices to CSV and verify column totals",
            status: "passed",
          },
          { id: "j2", label: "Deny export for a workspace role", status: "pending" },
        ]}
        title="Product journeys"
      />
    );

    expect(
      screen.getByRole("button", { name: /Export 5,000 invoices to CSV and verify column totals/ })
    ).toBeInTheDocument();
    expect(container.querySelector('[data-slot="checks-track-bar-rail"]')).toBeNull();
    expect(screen.queryByText("Time")).not.toBeInTheDocument();
  });

  it("Should show the empty message without the track", () => {
    render(<ChecksTrack emptyMessage="Checks have not started." items={[]} />);

    expect(screen.getByText("Checks have not started.")).toBeInTheDocument();
    expect(screen.queryByRole("list")).not.toBeInTheDocument();
  });
});
