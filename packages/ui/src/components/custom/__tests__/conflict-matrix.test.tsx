import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import {
  ConflictMatrix,
  type ConflictMatrixColumn,
  type ConflictMatrixFile,
} from "../conflict-matrix";
import {
  buildConflictRows,
  countConflicts,
  detectOverlap,
  pickFocusedRow,
} from "../conflict-matrix-model";

const COLUMNS: readonly ConflictMatrixColumn[] = [
  { id: "api", label: "API", subtitle: "Export endpoints" },
  { id: "web", label: "Web", subtitle: "Export table" },
  { id: "jobs", label: "Jobs" },
];

const ROUTES: ConflictMatrixFile = {
  path: "internal/export/routes.go",
  edits: [
    { columnId: "api", lines: [10, 40], summary: "Adds the download route." },
    { columnId: "web", lines: [55, 30], summary: "Renames the list route." },
  ],
};
const TYPES: ConflictMatrixFile = {
  path: "internal/export/types.go",
  edits: [
    { columnId: "api", lines: [1, 10] },
    { columnId: "jobs", lines: [20, 30] },
  ],
};
const QUEUE: ConflictMatrixFile = {
  path: "internal/export/queue.go",
  edits: [
    { columnId: "jobs", lines: [5, 15] },
    { columnId: "api", lines: [15, 18] },
  ],
  resolvedBy: "jobs",
};
const RECORDED: ConflictMatrixFile = {
  path: "internal/export/export.go",
  edits: [{ columnId: "api", lines: [4, 8] }],
  recorded: true,
};

describe("conflict matrix model", () => {
  it("Should detect intersecting line spans in either order and return their union", () => {
    expect(detectOverlap(ROUTES)).toEqual({ columnIds: ["api", "web"], from: 10, to: 55 });
    expect(detectOverlap(TYPES)).toBeNull();
  });

  it("Should settle an overlap only when resolvedBy names a column inside it", () => {
    const rows = buildConflictRows([
      ROUTES,
      QUEUE,
      { ...ROUTES, path: "a.go", resolvedBy: "jobs" },
    ]);

    expect(rows.map(row => row.state)).toEqual(["open", "settled", "open"]);
    expect(rows[1]!.keptColumnId).toBe("jobs");
    expect(rows[2]!.keptColumnId).toBeUndefined();
  });

  it("Should keep a recorded overlap open even when its known edits do not intersect", () => {
    const rows = buildConflictRows([
      RECORDED,
      { ...TYPES, recorded: true },
      TYPES,
      { ...QUEUE, recorded: true },
    ]);

    expect(rows.map(row => row.state)).toEqual(["open", "open", "clean", "open"]);
    expect(rows.map(row => row.recordedOnly)).toEqual([true, true, false, false]);
    expect(rows[3]!.keptColumnId).toBeUndefined();
    expect(countConflicts(rows)).toEqual({ open: 3, overlapping: 3 });
  });

  it("Should focus the selected overlap, else the first open one, else the last settled one", () => {
    const rows = buildConflictRows([QUEUE, TYPES, ROUTES]);

    expect(pickFocusedRow(rows, null)?.file.path).toBe(ROUTES.path);
    expect(pickFocusedRow(rows, QUEUE.path)?.file.path).toBe(QUEUE.path);
    expect(pickFocusedRow(rows, TYPES.path)?.file.path).toBe(ROUTES.path);
    expect(pickFocusedRow(buildConflictRows([QUEUE, TYPES]), null)?.file.path).toBe(QUEUE.path);
    expect(pickFocusedRow(buildConflictRows([TYPES]), null)).toBeNull();
  });
});

describe("ConflictMatrix", () => {
  it("Should fold into a calm summary when no file overlaps and expand on request", async () => {
    const user = userEvent.setup();
    render(<ConflictMatrix columns={COLUMNS} files={[TYPES]} title="Overlapping files" />);

    expect(screen.getByText("0 conflicts across 1 file")).toBeInTheDocument();
    expect(screen.queryByRole("table")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Show files" }));
    expect(screen.getByRole("table", { name: /Overlapping files/ })).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Hide files" }));
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
  });

  it("Should show a recorded conflict with one known edit as open instead of calm", () => {
    render(<ConflictMatrix columns={COLUMNS} files={[RECORDED, TYPES]} />);

    expect(screen.queryByText(/0 conflicts across/)).not.toBeInTheDocument();
    expect(screen.getByText("1 conflict open")).toBeInTheDocument();
    expect(screen.getAllByText("Recorded conflict · other edit unknown")).toHaveLength(1);
    expect(screen.getByRole("table")).toHaveTextContent("API: lines 4 to 8");
  });

  it("Should render a real table with one header per column and one row per file", () => {
    render(<ConflictMatrix columns={COLUMNS} files={[ROUTES, TYPES]} />);

    const table = screen.getByRole("table");
    expect(
      within(table)
        .getAllByRole("columnheader")
        .map(th => th.textContent)
    ).toEqual(["File", "API", "Web", "Jobs"]);
    expect(within(table).getAllByRole("rowheader")).toHaveLength(2);
    expect(within(table).getByText("Web: lines 55 to 30")).toBeInTheDocument();
    expect(within(table).getAllByText("Jobs: untouched")).toHaveLength(1);
    expect(screen.getByText("1 conflict open")).toBeInTheDocument();
  });

  it("Should show the selected overlap in the detail card", async () => {
    const user = userEvent.setup();
    render(<ConflictMatrix columns={COLUMNS} files={[ROUTES, QUEUE]} />);

    const card = () => screen.getByText(/· lines/).closest("[data-slot]") as HTMLElement;
    expect(card()).toHaveTextContent("internal/export/routes.go · lines 10 to 55");
    expect(card()).toHaveTextContent("Combining changes");

    const queueButton = screen.getByRole("button", { name: /queue\.go/ });
    await user.click(queueButton);

    expect(queueButton).toHaveAttribute("aria-pressed", "true");
    expect(card()).toHaveTextContent("internal/export/queue.go · lines 5 to 18");
    expect(card()).toHaveTextContent("Resolved · kept Jobs");
    expect(within(card()).getByText("Kept")).toBeInTheDocument();
  });

  it("Should hide the detail card when asked and only make overlapping files selectable", () => {
    render(<ConflictMatrix columns={COLUMNS} files={[ROUTES, TYPES]} hideFocusCard />);

    expect(screen.queryByText("Combining changes")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /routes\.go/ })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /types\.go/ })).not.toBeInTheDocument();
  });
});
