import type { Meta, StoryObj } from "@storybook/react-vite";

import { HelpTip } from "../help-tip";
import { RunTransit } from "../run-transit";

const meta: Meta<typeof RunTransit> = {
  title: "components/custom/RunTransit",
  component: RunTransit,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Origin-to-destination progress with one status pill. `badge` defaults to a plain word for `status`; `done` always reads as complete. The optional `link` is the only control and only navigates.",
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
    from: { code: "Combined work", label: "feat/export" },
    to: { code: "Pull request #418", label: "Into main" },
    progress: 0.55,
    status: "running",
    badge: "Checks running",
    headerAccessory: (
      <HelpTip label="About merge readiness">
        Shows how close the combined changes are to merging.
      </HelpTip>
    ),
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const ChecksRunning: Story = {};

export const WithLink: Story = {
  args: {
    link: { label: "Open #418", href: "https://example.com/pull/418", external: true },
    meta: "Updated 2m ago",
  },
};

export const ReadyToMerge: Story = {
  args: { progress: 0.92, status: "waiting", badge: "Ready for you to merge" },
};

export const ChecksFailed: Story = {
  args: { progress: 0.6, status: "failed", badge: "1 check failed" },
};

export const Merged: Story = {
  args: {
    progress: 0.4,
    status: "done",
    badge: "Merged",
    to: { code: "Main branch", label: "Merged via #418" },
  },
};

export const NotStarted: Story = {
  args: { progress: 0, status: "waiting", badge: undefined },
};

export const LongNames: Story = {
  args: {
    from: {
      code: "Combined work for a very long specification name that will not fit",
      label: "feat/a-very-long-branch-name-for-stress",
    },
    to: { code: "Pull request #41812", label: "Into release/2026-12-long-branch" },
  },
};
