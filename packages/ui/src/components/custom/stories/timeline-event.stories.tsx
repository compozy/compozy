import type { Meta, StoryObj } from "@storybook/react-vite";

import { Pill } from "@compozy/ui";
import { GitCommitIcon, ZapIcon } from "../../../icons";
import { Timeline } from "../timeline";
import { TimelineEvent } from "../timeline-event";

const meta: Meta<typeof TimelineEvent> = {
  title: "components/custom/TimelineEvent",
  component: TimelineEvent,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Single event row inside a `Timeline`. Composes a leading marker (icon or tone dot), title + optional description + meta, and a trailing mono time stamp. Tone drives only the marker dot color, never the surface — keeps the rail quiet.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-[480px] max-w-full bg-background p-4">
        <Timeline>
          <Story />
        </Timeline>
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

/**
 * Event with a tone dot marker (no icon).
 */
export const ToneDot: Story = {
  args: {},
  render: () => (
    <TimelineEvent
      title="Workspace bootstrapped"
      description="Created `personal` workspace with 3 connected providers."
      time="2m"
      tone="brand"
    />
  ),
};

/**
 * A long event title and machine identifier keep their timestamp in a narrow feed.
 */
export const NarrowActivity: Story = {
  args: {},
  render: () => (
    <TimelineEvent
      title="Remote workspace synchronization needs attention"
      description="integration-worker-west-000000000000000000000000001"
      time="12:08:41 UTC"
      tone="warning"
    />
  ),
};

export const WithIconAndMeta: Story = {
  args: {},
  render: () => (
    <TimelineEvent
      title="Capability registered"
      description="`task.list` is now available through the extension Host API."
      time="04:21:15"
      meta={
        <>
          <Pill tone="success">Live</Pill>
          <span>kind=capability</span>
        </>
      }
      icon={ZapIcon}
      tone="success"
    />
  ),
};

/**
 * Marker-less event for compact log entries.
 */
export const NoMarker: Story = {
  args: {},
  render: () => (
    <TimelineEvent
      title="System note"
      description="Connection re-established after a brief network blip."
      time="04:25:01"
      hasMarker={false}
    />
  ),
};

/**
 * Combination — multiple events to verify the rail layout.
 */
export const Composed: Story = {
  args: {},
  render: () => (
    <>
      <TimelineEvent title="Session opened" time="04:00" tone="brand" icon={GitCommitIcon} />
      <TimelineEvent
        title="First message"
        description="User: refactor task scheduling"
        time="04:01"
        tone="neutral"
      />
      <TimelineEvent title="Done" time="04:42" tone="success" />
    </>
  ),
};

export const Compact: Story = {
  args: {
    variant: "compact",
    title: "Checked the deployment status",
    description: "Atlas · Release verification",
    time: "14:32",
    meta: <Pill>Staging</Pill>,
    icon: ZapIcon,
  },
};
