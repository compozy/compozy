import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, within } from "storybook/test";

import {
  ConflictMatrix,
  type ConflictMatrixColumn,
  type ConflictMatrixFile,
} from "../conflict-matrix";
import { HelpTip } from "../help-tip";

const COLUMNS: readonly ConflictMatrixColumn[] = [
  { id: "api", label: "API", subtitle: "Download endpoints" },
  { id: "web", label: "Web", subtitle: "Export history table" },
  { id: "jobs", label: "Jobs", subtitle: "Background export queue" },
];

const ROUTES: ConflictMatrixFile = {
  path: "internal/export/routes.go",
  edits: [
    { columnId: "api", lines: [40, 72], summary: "Adds the signed download route." },
    { columnId: "jobs", lines: [58, 90], summary: "Moves route setup behind the queue." },
  ],
};

const CLEAN_FILES: readonly ConflictMatrixFile[] = [
  {
    path: "internal/export/types.go",
    edits: [
      { columnId: "api", lines: [1, 20] },
      { columnId: "jobs", lines: [30, 44] },
    ],
  },
  { path: "web/src/export-table.tsx", edits: [{ columnId: "web", lines: [1, 180] }] },
  {
    path: "internal/export/queue.go",
    edits: [{ columnId: "jobs", lines: [1, 120] }],
  },
];

const meta: Meta<typeof ConflictMatrix> = {
  title: "components/custom/ConflictMatrix",
  component: ConflictMatrix,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Read-only table of files (rows) by edit source (columns). Overlapping line spans are detected automatically; `resolvedBy` on a file marks the kept column, and `recorded` keeps a producer-recorded overlap open when only one edit is known. With no overlap the matrix folds into a one-line calm summary that can show the files on request.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-[480px] bg-background p-4">
        <Story />
      </div>
    ),
  ],
  args: {
    columns: COLUMNS,
    files: [ROUTES, ...CLEAN_FILES],
    title: "Overlapping files",
    headerAccessory: (
      <HelpTip label="About overlapping files">
        Shows which branches touched the same lines in parallel.
      </HelpTip>
    ),
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const OpenOverlap: Story = {};

export const Resolved: Story = {
  args: { files: [{ ...ROUTES, resolvedBy: "jobs" }, ...CLEAN_FILES] },
};

/** The producer recorded an open overlap but knows only one of its edits. */
export const RecordedConflict: Story = {
  args: {
    files: [
      {
        path: "internal/export/export.go",
        edits: [{ columnId: "api", lines: [4, 8] }],
        recorded: true,
      },
      ...CLEAN_FILES,
    ],
  },
};

export const WithoutDetailCard: Story = {
  args: { hideFocusCard: true },
};

export const Calm: Story = {
  args: { files: CLEAN_FILES, title: "File overlap check" },
};

export const Empty: Story = {
  args: { files: [], title: "File overlap check" },
};

const VOLUME_COLUMNS: ConflictMatrixColumn[] = Array.from(
  { length: 8 },
  (_, idx): ConflictMatrixColumn => ({
    id: `p${idx + 1}`,
    label: `P${idx + 1}`,
    subtitle: `Part ${idx + 1} with a long plain name`,
  })
);

const VOLUME_FILES: ConflictMatrixFile[] = Array.from(
  { length: 24 },
  (_, idx): ConflictMatrixFile => ({
    path: `internal/module_${idx % 6}/very_long_file_name_number_${idx}.go`,
    edits: [
      { columnId: `p${(idx % 8) + 1}`, lines: [idx * 3, idx * 3 + 20] },
      { columnId: `p${((idx + 3) % 8) + 1}`, lines: [idx * 3 + (idx % 4 === 0 ? 10 : 40), 200] },
    ],
    resolvedBy: idx % 8 === 0 ? `p${(idx % 8) + 1}` : undefined,
  })
);

export const Volume: Story = {
  args: { columns: VOLUME_COLUMNS, files: VOLUME_FILES },
};

export const SelectFile: Story = {
  tags: ["play-fn"],
  args: { files: [ROUTES, { ...ROUTES, path: "internal/export/handler.go" }, ...CLEAN_FILES] },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const handler = canvas.getByRole("button", { name: /handler\.go/ });
    // The complete file cell selects the row.
    const target = handler.getBoundingClientRect();
    const cell = handler.closest("th")!.getBoundingClientRect();
    await expect(cell.width - target.width).toBeLessThan(1);
    await expect(cell.height - target.height).toBeLessThan(2);
    await userEvent.click(handler);
    await expect(handler).toHaveAttribute("aria-pressed", "true");
    await expect(canvas.getByText(/internal\/export\/handler\.go · lines/)).toBeVisible();
  },
};
