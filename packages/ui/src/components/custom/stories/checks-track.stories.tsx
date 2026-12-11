import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, within } from "storybook/test";

import { ChecksTrack, type CheckTrackItem } from "../checks-track";
import { HelpTip } from "../help-tip";

const RUNNING: readonly CheckTrackItem[] = [
  { id: "fmt", label: "Format", status: "passed", startMs: 0, durationMs: 9_000 },
  { id: "lint", label: "Lint", status: "passed", startMs: 0, durationMs: 31_000 },
  { id: "unit", label: "Unit tests", status: "passed", startMs: 2_000, durationMs: 74_000 },
  { id: "types", label: "Type check", status: "running", startMs: 4_000, durationMs: 52_000 },
  { id: "build", label: "Build", status: "pending" },
  { id: "e2e", label: "Browser tests", status: "skipped", duration: "Skipped" },
];

const FAILED: readonly CheckTrackItem[] = RUNNING.map((item): CheckTrackItem =>
  item.id === "types"
    ? {
        ...item,
        status: "failed",
        durationMs: 48_000,
        detail: "One type error in the export history table.",
        repairNote: "Being fixed in Export history since 13:42",
        excerpt:
          "src/export-table.tsx(118,7): error TS2322: Type 'string | undefined' is not assignable to type 'string'.",
      }
    : item
);

const meta: Meta<typeof ChecksTrack> = {
  title: "components/custom/ChecksTrack",
  component: ChecksTrack,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Checks on one shared time axis. Bars place each check by `startMs` and `durationMs`; the slowest passed check is marked. Rows with `detail`, `repairNote` or `excerpt` expand in place; raw output stays under `Technical details`. Arrow keys, Home and End move between rows; Escape collapses.",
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
    items: RUNNING,
    summary: "3 of 6 passed",
    headerAccessory: (
      <HelpTip label="About checks">Tests and builds run against the combined work.</HelpTip>
    ),
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Running: Story = {};

export const FailedExpanded: Story = {
  args: { items: FAILED, summary: "3 of 6 passed · 1 failed", defaultExpandedId: "types" },
};

export const AllPassed: Story = {
  args: {
    items: RUNNING.map((item): CheckTrackItem => ({
      ...item,
      status: "passed",
      startMs: item.startMs ?? 60_000,
      durationMs: item.durationMs ?? 40_000,
      duration: undefined,
    })),
    summary: "6 of 6 passed",
  },
};

export const Empty: Story = {
  args: { items: [], summary: undefined },
};

const VOLUME_ITEMS: CheckTrackItem[] = Array.from({ length: 32 }, (_, idx): CheckTrackItem => ({
  id: `c${idx}`,
  label: idx % 6 === 0 ? `Integration suite shard ${idx} with a long plain name` : `Check ${idx}`,
  status: idx % 11 === 0 ? "failed" : idx > 26 ? "running" : "passed",
  startMs: (idx % 8) * 15_000,
  durationMs: 20_000 + ((idx * 7_000) % 140_000),
  detail: idx % 11 === 0 ? "Exited with code 1." : undefined,
}));

export const Volume: Story = {
  args: { items: VOLUME_ITEMS, summary: "32 checks" },
};

export const ExpandFailure: Story = {
  tags: ["play-fn"],
  args: { items: FAILED, summary: "1 failed" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const row = canvas.getByRole("button", { name: /Type check, Failed/ });
    await userEvent.click(row);
    await expect(row).toHaveAttribute("aria-expanded", "true");
    await expect(canvas.getByText("One type error in the export history table.")).toBeVisible();
    await userEvent.keyboard("{Escape}");
    await expect(row).toHaveAttribute("aria-expanded", "false");
  },
};
