import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { ActivityLog, type ActivityLogEntry } from "../activity-log";
import { layoutActivityLog } from "../activity-log-layout";

const ENTRIES: readonly ActivityLogEntry[] = [
  { id: "a", action: "Started the run", timeLabel: "12:50" },
  { id: "b", actor: "API worker", action: "Started", thread: "api" },
  { id: "c", actor: "Web worker", action: "Started", thread: "web" },
  { id: "d", actor: "API worker", action: "Finished", thread: "api" },
  { id: "e", action: "Combined", subject: "API", merges: ["api"], detail: "abc1234 squashed" },
  { id: "f", action: "Combined", subject: "Web", merges: ["web"], status: "failed" },
];

describe("layoutActivityLog", () => {
  it("Should fork each thread from the main entry above it and join it where it merges", () => {
    const { rows } = layoutActivityLog(ENTRIES);
    const apiLane = rows[1]!.lane;
    const webLane = rows[2]!.lane;

    expect(rows[0]!.lane).toBe(0);
    expect(apiLane).toBeGreaterThan(0);
    expect(webLane).toBeGreaterThan(0);
    expect(webLane).not.toBe(apiLane);
    expect(rows[3]!.lane).toBe(apiLane);
    expect(rows[0]!.forksOut).toEqual([apiLane, webLane].sort((a, b) => a - b));
    expect(rows[4]!.joinsIn).toEqual([apiLane]);
    expect(rows[5]!.joinsIn).toEqual([webLane]);
  });

  it("Should draw the main rail only between the first and the last main entry", () => {
    const { rows } = layoutActivityLog(ENTRIES);

    expect(rows[0]!.mainAbove).toBe(false);
    expect(rows[0]!.mainBelow).toBe(true);
    expect(rows[2]!.mainAbove).toBe(true);
    expect(rows[5]!.mainAbove).toBe(true);
    expect(rows[5]!.mainBelow).toBe(false);
  });

  it("Should reuse a side lane once the previous thread has joined", () => {
    const { rows, maxLane } = layoutActivityLog([
      { id: "m1", action: "Start" },
      { id: "t1", action: "One", thread: "one" },
      { id: "m2", action: "Join one", merges: ["one"] },
      { id: "t2", action: "Two", thread: "two" },
      { id: "m3", action: "Join two", merges: ["two"] },
    ]);

    expect(rows[1]!.lane).toBe(1);
    expect(rows[3]!.lane).toBe(1);
    expect(maxLane).toBe(1);
  });

  it("Should return an empty layout for no entries", () => {
    expect(layoutActivityLog([])).toEqual({ rows: [], maxLane: 0, gutterWidth: 24 });
  });
});

describe("ActivityLog", () => {
  it("Should toggle the technical detail of an entry that has one", async () => {
    const user = userEvent.setup();
    render(<ActivityLog entries={ENTRIES} title="History" />);

    const toggle = screen.getByRole("button", { name: /Combined\s*API/ });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByText("abc1234 squashed")).not.toBeInTheDocument();

    await user.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText("abc1234 squashed")).toBeVisible();

    await user.click(toggle);
    expect(screen.queryByText("abc1234 squashed")).not.toBeInTheDocument();
  });

  it("Should render entries without detail as plain text, not as buttons", () => {
    render(<ActivityLog entries={ENTRIES} />);

    expect(screen.getAllByRole("button")).toHaveLength(1);
    expect(screen.getAllByRole("listitem")).toHaveLength(ENTRIES.length);
  });

  it("Should name the log by its title and announce a non-calm status", () => {
    render(<ActivityLog entries={ENTRIES} title="History" />);

    const log = screen.getByRole("region", { name: "History" });
    const failed = within(log).getAllByRole("listitem")[5]!;
    expect(failed).toHaveTextContent("Failed: Combined");
  });

  it("Should show the empty message when there are no entries", () => {
    render(<ActivityLog emptyMessage="Nothing happened yet." entries={[]} />);

    expect(screen.getByText("Nothing happened yet.")).toBeInTheDocument();
    expect(screen.queryByRole("list")).not.toBeInTheDocument();
  });
});
