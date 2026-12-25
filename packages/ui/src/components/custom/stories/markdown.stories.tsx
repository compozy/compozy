import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, waitFor, within } from "storybook/test";

import { Markdown } from "../markdown";

const meta: Meta<typeof Markdown> = {
  title: "components/custom/Markdown",
  component: Markdown,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          'Prose grammar for every rendered Markdown surface. The default density is the reading column; `compact` keeps the small heading tier for dense panels, and `compact="relaxed"` pairs that tier with prose paragraph breaks.',
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-full max-w-[720px] bg-background p-3 sm:p-6">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

const PROSE = [
  "Keep SQLite and move transcript bodies out of the hot table. Background is in the [SQLite WAL documentation](https://www.sqlite.org/wal.html).",
  "",
  "# Session transcript persistence",
  "",
  "Transcripts are append-heavy and read rarely. That is the source of the **p95 regression on workspace open**.",
  "",
  "## Options compared",
  "",
  "| Option | Write path | List p95 | Verdict |",
  "| ------ | ---------- | -------- | ------- |",
  "| Status quo | Single `messages` table | 412 ms | Too slow past 25k rows |",
  "| Split body table | `messages` + `message_bodies` | 38 ms | **Ship first** |",
  "",
  "### Rollout steps",
  "",
  "Ship it in three steps:",
  "",
  "1. Add `message_bodies` with a foreign key.",
  "   - Backfill in batches of 500.",
  "     - Verify with a row-count parity check.",
  "2. Switch the thread list query.",
  "",
  "> User state upgrades losslessly; every shape change ships its migration.",
  "",
  "#### Rollback",
  "",
  "The old column is still populated during the window.",
  "",
  "##### Open questions",
  "",
  "- Should attachments move too?",
].join("\n");

export const Reading: Story = {
  render: () => <Markdown>{PROSE}</Markdown>,
};

const TASKS = [
  "- [x] Add `message_bodies` with a foreign key.",
  "- [ ] Switch the thread list query, then compare the p95 of both queries on a workspace with more than 25k rows before the old one goes.",
  "  - [ ] Keep the old column during the window.",
  "- [x] `packages/ui/src/components/custom/__tests__/stream-markdown.test.tsx`",
  "- Tell the team.",
  "",
  "Before the release:",
  "",
  "1. [x] Back up the database.",
  "2. [ ] Run the migration.",
].join("\n");

/**
 * A task's mark takes the place of its bullet. A task in an ordered list keeps its number. In a
 * narrow column a long path starts on the line of its mark.
 */
export const TaskList: Story = {
  tags: ["play-fn"],
  render: () => (
    <div className="grid gap-6">
      <Markdown>{TASKS}</Markdown>
      <Markdown compact>{TASKS}</Markdown>
      <div className="w-60">
        <Markdown>{TASKS}</Markdown>
      </div>
    </div>
  ),
  play: async ({ canvasElement }) => {
    const marks = canvasElement.querySelectorAll<HTMLElement>('[data-slot="markdown-task"]');
    await expect(marks).toHaveLength(18);
    for (const mark of marks) {
      const text = document.createRange();
      text.setStartAfter(mark);
      text.setEndAfter(mark.parentNode!.lastChild!);
      const firstLine = [...text.getClientRects()].find(rect => rect.width > 0)!;
      const box = mark.getBoundingClientRect();
      const offset = (box.top + box.bottom - firstLine.top - firstLine.bottom) / 2;
      await expect(Math.abs(offset)).toBeLessThan(4);
    }
  },
};

const PUNCTUATION = [
  "Run both suites (`e2e-chromium` and `e2e-webkit`).",
  "Check `[data-test=pay]`.",
  "`v0.9.4`: Fix the payment button.",
].join("\n\n");

export const InlinePunctuation: Story = {
  render: () => (
    <div className="grid gap-6">
      <Markdown>{PUNCTUATION}</Markdown>
      <Markdown compact>{PUNCTUATION}</Markdown>
    </div>
  ),
};

export const Compact: Story = {
  render: () => <Markdown compact>{PROSE}</Markdown>,
};

export const CompactRelaxed: Story = {
  render: () => <Markdown compact="relaxed">{PROSE}</Markdown>,
};

/** Only the table that needs horizontal scrolling should take a Tab stop. */
export const TableOverflow: Story = {
  render: () => (
    <div className="w-72 max-w-full">
      <Markdown>
        {[
          "| Area | State |",
          "| --- | --- |",
          "| Web | Ready |",
          "",
          "| Package | Revision |",
          "| --- | --- |",
          "| UI | 213a4df9625572d3cbeb51a75c2ec5336a2b91b2 |",
        ].join("\n")}
      </Markdown>
    </div>
  ),
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const [fitted, wide] = canvas.getAllByRole("table");
    const first = fitted!.parentElement!;
    const second = wide!.parentElement!;
    await expect(canvas.queryByRole("region", { name: "Table" })).toBeNull();
    await expect(first.scrollWidth).toBeLessThanOrEqual(first.clientWidth);
    await expect(first).not.toHaveAttribute("tabindex");
    await expect(second.scrollWidth).toBeGreaterThan(second.clientWidth);
    await waitFor(() => expect(second).toHaveAttribute("tabindex", "0"));
    await userEvent.tab();
    await expect(second).toHaveFocus();
  },
};
