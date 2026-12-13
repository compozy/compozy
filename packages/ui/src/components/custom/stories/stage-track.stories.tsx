import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, within } from "storybook/test";

import { HelpTip } from "../help-tip";
import { StageTrack, type StageTrackLoop, type StageTrackStage } from "../stage-track";

const RUNNING: readonly StageTrackStage[] = [
  { id: "draft", label: "Draft", status: "done", meta: "1", duration: "6m" },
  { id: "plan", label: "Plan", status: "done", meta: "9 parts", duration: "4m" },
  {
    id: "build",
    label: "Build",
    status: "running",
    meta: "4 of 9",
    duration: "42m",
    detail: "Four parts are done. Three are being built now.",
  },
  { id: "combine", label: "Combine", status: "queued" },
  { id: "review", label: "Review", status: "queued" },
  { id: "ship", label: "Ship", status: "queued" },
];

const RETURNS: readonly StageTrackLoop[] = [
  {
    id: "combine-build",
    from: "combine",
    to: "build",
    count: 2,
    reasons: ["Two parts edited the same route file.", "A shared type changed shape."],
  },
];

function withStatus(
  stages: readonly StageTrackStage[],
  id: string,
  status: StageTrackStage["status"],
  detail?: string
): StageTrackStage[] {
  return stages.map(stage => (stage.id === id ? { ...stage, status, detail } : stage));
}

const meta: Meta<typeof StageTrack> = {
  title: "components/custom/StageTrack",
  component: StageTrack,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Calm horizontal stage rail. A continuous bar fills through finished stages. Return loops fold into one neutral arc with a count chip. Click a stage or the chip for its detail card. Arrow keys, Home and End move one tab stop across the stages. Escape closes the card.",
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
    title: "Progress",
    headerAccessory: (
      <HelpTip label="About stages">
        Each stage runs in order. The arc shows work sent back.
      </HelpTip>
    ),
    stages: RUNNING,
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Running: Story = {
  args: { summary: "4 of 9 parts done" },
};

export const ReturnLoop: Story = {
  args: {
    stages: withStatus(RUNNING, "combine", "running"),
    loops: RETURNS,
    defaultSelectedLoopId: "combine-build",
  },
  parameters: {
    docs: { description: { story: "The selected chip lists every return and its reasons." } },
  },
};

export const NeedsInput: Story = {
  args: {
    stages: withStatus(
      RUNNING.map(stage => (stage.id === "build" ? { ...stage, status: "done" } : stage)),
      "plan",
      "attention",
      "The plan waits for your reply in the chat."
    ),
    defaultSelectedStageId: "plan",
  },
};

export const Failed: Story = {
  args: {
    stages: withStatus(RUNNING, "build", "failed", "One part stopped after its retry limit."),
    loops: RETURNS,
  },
};

export const AllDone: Story = {
  args: {
    stages: RUNNING.map(stage => ({ ...stage, status: "done" })),
    loops: RETURNS,
    summary: "Delivered",
  },
};

export const WithStageMeta: Story = {
  args: { showStageMeta: true },
};

export const ManyReturns: Story = {
  args: {
    stages: [
      ...RUNNING.slice(0, 5).map(stage => ({ ...stage, status: "done" as const })),
      { id: "ship", label: "Ship", status: "running" },
      { id: "verify", label: "Verify", status: "queued" },
      { id: "announce", label: "Announce", status: "queued" },
    ],
    loops: [
      ...RETURNS,
      { id: "review-build", from: "review", to: "build", count: 3, reasons: ["Missing test"] },
      { id: "ship-review", from: "ship", to: "review", count: 4 },
      { id: "plan-draft", from: "plan", to: "draft", count: 1, reasons: ["Scope grew"] },
    ],
  },
  parameters: {
    docs: {
      description: {
        story: "Eight stages and ten returns still draw one arc and one chip.",
      },
    },
  },
};

export const Empty: Story = {
  args: { stages: [], summary: "Not started" },
};

export const KeyboardInspection: Story = {
  tags: ["play-fn"],
  args: { loops: RETURNS, stages: withStatus(RUNNING, "combine", "running") },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const combine = canvas.getByRole("button", { name: "Combine: In progress" });
    combine.focus();
    await userEvent.keyboard("{ArrowLeft}");
    await expect(canvas.getByRole("button", { name: "Build: In progress" })).toHaveFocus();
    await userEvent.keyboard("{Enter}");
    await expect(canvas.getByRole("status")).toHaveTextContent("Three are being built now.");
    await userEvent.keyboard("{Escape}");
    await expect(canvas.queryByRole("status")).toBeNull();
    await userEvent.click(canvas.getByRole("button", { name: /^Sent back from Combine/ }));
    await expect(canvas.getByRole("status")).toHaveTextContent("A shared type changed shape.");
  },
};
