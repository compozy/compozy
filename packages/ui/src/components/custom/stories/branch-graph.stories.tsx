import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, within } from "storybook/test";

import { AgentAvatar } from "../agent-avatar";
import { BranchGraph, type BranchGraphCommit } from "../branch-graph";

function avatar(seed: string, label: string) {
  return (
    <AgentAvatar appearance={{ avatar: "generated", seed }} label={label} quietIdle size={16} />
  );
}

// Newest first: two side branches forked from the schema commit; one is still combining.
const COMMITS: readonly BranchGraphCommit[] = [
  {
    id: "jobs",
    title: "Background export queue",
    author: "Jobs worker",
    status: "integrating",
    sourceBranch: "feat/jobs",
    sourceSha: "5c0de11",
    baseCommitId: "schema",
    timeLabel: "now",
  },
  {
    id: "web",
    title: "Export history table with filters and a download column",
    author: "Web worker",
    authorAvatar: avatar("web", "Web worker"),
    status: "landed",
    sha: "e12f94b",
    sourceSha: "77a4d2c",
    sourceBranch: "feat/web",
    baseCommitId: "schema",
    tag: "web",
    trailer: "Co-authored-by: Web worker",
    files: 6,
    added: 214,
    removed: 12,
    timeLabel: "8m ago",
    detail: "Adds the export history table and wires the download column to the new endpoint.",
  },
  {
    id: "api",
    title: "Download endpoints",
    author: "API worker",
    status: "landed",
    sha: "b7a91e0",
    sourceSha: "41fe2a9",
    sourceBranch: "feat/api",
    baseCommitId: "schema",
    files: 4,
    added: 120,
    removed: 8,
    timeLabel: "21m ago",
  },
  {
    id: "schema",
    title: "Export schema",
    author: "Lead",
    status: "landed",
    sha: "a1b2c3d",
    timeLabel: "40m ago",
  },
];

const meta: Meta<typeof BranchGraph> = {
  title: "components/custom/BranchGraph",
  component: BranchGraph,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Fork-and-squash history, newest first. Lane 0 is the main line; each side branch forks from `baseCommitId` and squashes back in. Rows stay plain; SHAs, branches and trailers expand on click. Arrow keys, Home and End move between rows; Escape collapses. Read-only apart from copying a SHA.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-[480px] max-w-full bg-background p-4">
        <Story />
      </div>
    ),
  ],
  args: { branch: "main", commits: COMMITS, headSha: "e12f94b" },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Integrating: Story = {};

export const CommitExpanded: Story = {
  args: { defaultExpandedId: "web" },
};

export const LongTrailer: Story = {
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const trailer = within(canvasElement).getByText(/Co-authored-by: Export Reviewer/);
    await expect(trailer).toBeVisible();
    await expect(trailer.scrollWidth).toBeLessThanOrEqual(trailer.clientWidth);
    await expect(trailer.scrollHeight).toBeLessThanOrEqual(trailer.clientHeight);
  },
  args: {
    defaultExpandedId: "web",
    commits: COMMITS.map(commit =>
      commit.id === "web"
        ? {
            ...commit,
            trailer:
              "Co-authored-by: Export Reviewer <web-export-accessibility-reviewer@integration.example.com>\nChange-Id: I92591a1e9b36fdadfadb152a9895bbffbd826914",
          }
        : commit
    ),
  },
  render: args => (
    <div className="w-80 max-w-full">
      <BranchGraph {...args} />
    </div>
  ),
};

export const OverlapResolving: Story = {
  args: {
    commits: [
      {
        ...COMMITS[0]!,
        status: "conflict",
        conflictsWithId: "web",
        conflictCount: 1,
        conflictSummary: "routes.go lines 40 to 58 changed in both branches.",
      },
      ...COMMITS.slice(1),
    ],
    defaultExpandedId: "jobs",
  },
};

export const FailedSquash: Story = {
  args: {
    commits: [
      { ...COMMITS[0]!, status: "failed", detail: "Stopped after 3 tries." },
      ...COMMITS.slice(1),
    ],
  },
};

export const AllLanded: Story = {
  args: { commits: COMMITS.slice(1) },
};

export const Empty: Story = {
  args: { commits: [] },
};

const VOLUME_COMMITS: BranchGraphCommit[] = Array.from(
  { length: 24 },
  (_, idx): BranchGraphCommit => {
    const num = 24 - idx;
    return {
      id: `c${num}`,
      title:
        num % 4 === 0
          ? `Part ${num} with a deliberately long plain name that wraps onto two lines`
          : `Part ${num}`,
      author: `Worker ${(num % 5) + 1}`,
      status: idx < 2 ? "integrating" : "landed",
      sha: idx < 2 ? undefined : `${num.toString(16).padStart(2, "0")}a9f3c`,
      sourceBranch: `feat/part-${num}`,
      baseCommitId: num > 3 ? `c${num - 3}` : undefined,
      timeLabel: `${idx * 4}m ago`,
    };
  }
);

export const Volume: Story = {
  args: { commits: VOLUME_COMMITS, headSha: undefined },
};

export const KeyboardNavigation: Story = {
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const rows = canvas.getAllByRole("button");
    rows[0]!.focus();
    await userEvent.keyboard("{ArrowDown}");
    await expect(rows[1]).toHaveFocus();
    await userEvent.keyboard("{Enter}");
    await expect(rows[1]).toHaveAttribute("aria-expanded", "true");
    await userEvent.keyboard("{Escape}");
    await expect(rows[1]).toHaveAttribute("aria-expanded", "false");
  },
};
