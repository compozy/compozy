import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, userEvent, within } from "storybook/test";

import { ComponentBlock } from "../component-block/component-block";
import {
  ComponentBlockLimitNotice,
  ComponentBlockNotice,
  ComponentBlockLoading,
} from "../component-block/component-block-states";
import type { ComponentBlockErrorCode, ComponentProvenance } from "../component-block/types";
import { SentryMark, StripeMark } from "./component-block-brand-marks";
import {
  BARE_STACK,
  DRAFT,
  LINEAR_ISSUE,
  PROGRESS,
  RESEARCH,
  STATS,
  TABLE,
  TEXT_AND_MEDIA,
} from "./component-block-fixtures";
import { BREAKDOWN_AND_LIST, CHARTS, TIMELINE_AND_GALLERY } from "./component-block-viz-fixtures";

const ALL_KINDS = ["tool", "url", "copy", "navigate", "prompt_session", "handler"] as const;

const LINEAR: ComponentProvenance = {
  extensionTitle: "Linear",
  version: "1.4.0",
  componentId: "ext.linear.issue_card",
  description: "Shows one Linear issue with its checks and sub-issues.",
  toolName: "linear__get_issue",
  sourceUrl: "https://linear.app/acme/issue/ENG-142",
  sourceLabel: "Linear",
};

const STRIPE: ComponentProvenance = {
  extensionTitle: "Stripe",
  version: "0.8.2",
  componentId: "ext.stripe.revenue",
  mark: <StripeMark />,
};

const meta: Meta<typeof ComponentBlock> = {
  title: "components/custom/ComponentBlock",
  component: ComponentBlock,
  args: { onAction: fn(), onChoose: fn(), availableActionKinds: [...ALL_KINDS] },
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Session-agnostic renderer for `TranscriptBlock v1`. Every built-in node, the pending skeleton, the failure notice, and the limit fallback. Snapshots render without motion.",
      },
    },
  },
  render: args => (
    <div className="w-[640px] max-w-full">
      <ComponentBlock {...args} />
    </div>
  ),
};

export default meta;
type Story = StoryObj<typeof meta>;

export const ToolCard: Story = { args: { block: LINEAR_ISSUE, provenance: LINEAR } };

export const Stats: Story = { args: { block: STATS, provenance: STRIPE } };

export const Table: Story = { args: { block: TABLE } };

export const Progress: Story = { args: { block: PROGRESS } };

export const Charts: Story = { args: { block: CHARTS } };

export const BreakdownAndList: Story = { args: { block: BREAKDOWN_AND_LIST } };

export const TimelineAndGallery: Story = { args: { block: TIMELINE_AND_GALLERY } };

export const Draft: Story = {
  tags: ["play-fn"],
  args: { block: DRAFT },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const warm = canvas.getByRole("button", { name: "Warm" });
    await userEvent.click(warm);
    await expect(warm).toHaveAttribute("aria-pressed", "true");
    await expect(canvas.getByText(/Thanks for the patience/)).toBeInTheDocument();
    // A synthetic click focuses by script, which Chrome treats as `:focus-visible`. A real
    // pointer click shows no focus ring, so the story ends in that resting state.
    warm.blur();
  },
};

export const ResearchWithSourcesAndChoice: Story = { args: { block: RESEARCH } };

export const TextAndMedia: Story = { args: { block: TEXT_AND_MEDIA } };

export const BareStackRoot: Story = { args: { block: BARE_STACK } };

export const LiveConnected: Story = {
  args: { block: LINEAR_ISSUE, provenance: LINEAR, live: { status: "connected" } },
};

export const LivePaused: Story = {
  args: { block: LINEAR_ISSUE, provenance: LINEAR, live: { status: "paused" } },
};

export const LiveClosed: Story = {
  args: {
    block: LINEAR_ISSUE,
    provenance: LINEAR,
    live: { status: "closed", updatedLabel: "Updated 4 min ago" },
  },
};

export const ActionPending: Story = {
  args: {
    block: LINEAR_ISSUE,
    provenance: LINEAR,
    actionFeedback: { status: "pending", actionId: "assign" },
  },
};

export const ActionResolved: Story = {
  args: {
    block: LINEAR_ISSUE,
    provenance: LINEAR,
    actionFeedback: { status: "resolved", actionId: "assign", summary: "Assigned ENG-142 to you." },
  },
};

/** The daemon allows only some host-run actions: the others are absent, not disabled. */
export const ActionsFilteredByDaemon: Story = {
  args: { block: LINEAR_ISSUE, provenance: LINEAR, availableActionIds: ["assign"] },
};

/** An inactive extension or an archived session: only `url` and `copy` actions remain. */
export const ExtensionInactive: Story = {
  args: {
    block: LINEAR_ISSUE,
    provenance: { ...LINEAR, status: "inactive" },
    availableActionKinds: ["url", "copy"],
  },
};

export const ExtensionRemoved: Story = {
  args: {
    block: LINEAR_ISSUE,
    provenance: { ...LINEAR, status: "removed", mark: <SentryMark /> },
    availableActionKinds: ["url", "copy"],
  },
};

export const Narrow390: Story = {
  args: { block: STATS, provenance: STRIPE },
  render: args => (
    <div className="w-[390px]">
      <ComponentBlock {...args} />
    </div>
  ),
};

export const Pending: Story = {
  render: () => (
    <div className="flex w-[640px] max-w-full flex-col gap-4">
      <ComponentBlockLoading />
      <ComponentBlockLoading provenance={LINEAR} />
    </div>
  ),
};

const CODES: ComponentBlockErrorCode[] = [
  "component_render_timeout",
  "component_extension_unavailable",
  "component_block_invalid",
  "component_extension_inactive",
  "component_render_interrupted",
];

export const FailureNotices: Story = {
  render: () => (
    <div className="flex w-[640px] max-w-full flex-col gap-3">
      {CODES.map(code => (
        <ComponentBlockNotice code={code} key={code} title="Linear issue" />
      ))}
    </div>
  ),
};

/** Extension nodes inside an `openui` fence: disabled extension and the per-fence node limit. */
export const FenceRows: Story = {
  render: () => (
    <div className="flex w-[640px] max-w-full flex-col gap-3 rounded-lg bg-card p-4 shadow-card">
      <p className="m-0 text-small-body text-fg">Here is where the release stands.</p>
      <ComponentBlockNotice code="component_extension_inactive" inline title="Linear issue" />
      <ComponentBlockLimitNotice />
    </div>
  ),
};
