import type { Meta, StoryObj } from "@storybook/react-vite";

import { AgentAvatar } from "../agent-avatar";
import { DagNodeCard, type DagNodeStatus } from "../dag-node-card";

const STATUSES: readonly DagNodeStatus[] = [
  "done",
  "running",
  "waiting",
  "attention",
  "failed",
  "queued",
];

const meta: Meta<typeof DagNodeCard> = {
  title: "components/custom/DagNodeCard",
  component: DagNodeCard,
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          "Node for a dependency graph canvas. It shows status, group and a plain title that ends with an ellipsis when it does not fit. A short title can carry its full name, which shows in the tooltip. Ids, owners and meta stay optional so the default card is calm. The host canvas owns layout, width, edges and selection.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="bg-background p-4">
        <Story />
      </div>
    ),
  ],
  args: { title: "Queue", group: "Backend", status: "running" },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Running: Story = {};

export const Statuses: Story = {
  render: args => (
    <div className="grid grid-cols-3 gap-3">
      {STATUSES.map(status => (
        <DagNodeCard {...args} key={status} status={status} title={`Part ${status}`} />
      ))}
    </div>
  ),
};

export const CriticalAndSelected: Story = {
  render: args => (
    <div className="flex gap-3">
      <DagNodeCard {...args} critical returns={1} status="done" title="Writer" />
      <DagNodeCard {...args} critical selected />
      <DagNodeCard {...args} dimmed status="queued" title="Guide" />
    </div>
  ),
};

export const WithOwnerAndMeta: Story = {
  args: {
    code: "S5",
    returns: 3,
    meta: "e12f94b",
    avatar: (
      <AgentAvatar
        appearance={{ avatar: "generated", seed: "Builder" }}
        label="Builder"
        size={14}
      />
    ),
  },
};

export const Compact: Story = {
  args: { compact: true, code: "S5", meta: "e12f94b" },
};

export const LongTitle: Story = {
  args: { title: "Background export queue with bounded retry backoff", returns: 12 },
};

export const ShortTitleWithFullName: Story = {
  render: args => (
    <div className="flex gap-3">
      <DagNodeCard
        {...args}
        fullTitle="Async export queue runner and retry policy"
        title="Async export queue"
        width={160}
      />
      <DagNodeCard {...args} status="done" title="Export job schema and SQLite migration" />
    </div>
  ),
};
