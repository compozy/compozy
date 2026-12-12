import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { fn } from "storybook/test";

import { SessionChangedFilesRowView } from "@/components/assistant-ui/session-changed-files-row";
import type { SessionChangedFilesRow } from "@/components/assistant-ui/session-timeline.logic";

function row(expanded: boolean): SessionChangedFilesRow {
  return {
    kind: "changed-files",
    id: "changed-files:story-turn",
    turnId: "story-turn",
    expanded,
    additions: 9,
    deletions: 3,
    files: [
      { path: "/workspace/app/src/launch-note.ts", additions: 1, deletions: 1 },
      { path: "/workspace/app/src/config/flags.ts", additions: 3, deletions: 2 },
      { path: "/workspace/RELEASE.md", additions: 5, deletions: 0 },
    ],
  };
}

/**
 * The settled-turn changed-files roll-up in isolation. Collapsed it reads
 * `Edited N files +a/-d`; expanded it lists each modified file with diff stats.
 * The +/− pair takes the diff hues (success / danger).
 * With a file root, each file opens Changes at its path.
 */
const meta: Meta<typeof SessionChangedFilesRowView> = {
  title: "systems/session/components/assistant-ui/ChangedFilesRollup",
  component: SessionChangedFilesRowView,
  args: { onToggle: fn() },
  render: function InteractiveRollup(args) {
    const [expanded, setExpanded] = useState(args.row.expanded);
    return (
      <SessionChangedFilesRowView
        {...args}
        row={{ ...args.row, expanded }}
        onToggle={() => {
          setExpanded(current => !current);
          args.onToggle();
        }}
      />
    );
  },
  parameters: { layout: "padded" },
  decorators: [
    Story => (
      <div className="max-w-[560px] bg-background p-4">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Collapsed: Story = {
  args: { row: row(false) },
};

export const Expanded: Story = {
  args: { row: row(true) },
};

const basename = "session-environment-materialization.integration.test.tsx";

/** Tab through both matching filenames and check the paths in the Actions panel. */
export const DuplicateLongNames: Story = {
  globals: { viewport: { value: "iphone14" } },
  args: {
    onOpenFile: fn(),
    row: {
      ...row(true),
      additions: 1270,
      deletions: 142,
      files: [
        { path: `web/src/systems/session/tests/${basename}`, additions: 1218, deletions: 135 },
        { path: `web/src/systems/worktree/tests/${basename}`, additions: 48, deletions: 7 },
        { path: "README.md", additions: 4, deletions: 0 },
      ],
    },
  },
};

export const RightToLeft: Story = {
  ...DuplicateLongNames,
  decorators: [
    Story => (
      <div dir="rtl">
        <Story />
      </div>
    ),
  ],
};
