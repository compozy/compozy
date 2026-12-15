import type { Meta, StoryObj } from "@storybook/react-vite";

import { Button } from "@compozy/ui";
import { CircleCheckIcon, OctagonXIcon, TriangleAlertIcon } from "../../../icons";
import { ActionResultBanner } from "../action-result-banner";

const meta: Meta<typeof ActionResultBanner> = {
  title: "components/custom/ActionResultBanner",
  component: ActionResultBanner,
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          "Compact result banner used after a destructive or asynchronous action completes. Tones map to the desaturated Compozy signal palette (success / warning / danger / info / neutral) and render at 6–10% tint.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-[480px] max-w-screen bg-background sm:p-4">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

/**
 * Success after a successful save — desaturated success tint, no saturated banner.
 */
export const Success: Story = {
  args: {},
  render: () => (
    <ActionResultBanner
      tone="success"
      icon={CircleCheckIcon}
      title="Workspace saved"
      description="Settings will reload on the next session."
    />
  ),
};

/**
 * Warning with inline actions — keeps the warning tint quiet behind the title.
 */
export const Warning: Story = {
  args: {},
  render: () => (
    <ActionResultBanner
      tone="warning"
      icon={TriangleAlertIcon}
      title="Provider quota nearing limit"
      description="The agent will throttle requests once the daily budget is reached."
      actions={
        <Button size="xs" variant="outline">
          Review
        </Button>
      }
    />
  ),
};

/**
 * Danger reserved for hard failures the operator must acknowledge.
 */
export const Danger: Story = {
  args: {},
  render: () => (
    <ActionResultBanner
      tone="destructive"
      icon={OctagonXIcon}
      title="Extension handshake failed"
      description="The extension rejected the initialization request."
      actions={
        <Button size="xs" variant="outline">
          Retry
        </Button>
      }
    />
  ),
};

/**
 * Neutral — quiet status row when no signal tone applies.
 */
export const Neutral: Story = {
  args: {},
  render: () => (
    <ActionResultBanner
      tone="neutral"
      title="No changes to apply"
      description="The provider configuration matches the local snapshot."
    />
  ),
};

/** A compact pane with a single action, a long destination, and a pair of decisions. */
export const Narrow: Story = {
  args: {},
  parameters: { layout: "fullscreen" },
  render: () => (
    <div className="flex w-80 max-w-full flex-col gap-3">
      <ActionResultBanner
        title="Workspace saved"
        tone="success"
        icon={CircleCheckIcon}
        actions={
          <Button size="sm" variant="outline">
            Undo
          </Button>
        }
      />
      <ActionResultBanner
        title="This session belongs to marketing-operations."
        tone="info"
        actions={
          <Button
            className="h-auto min-h-button-sm max-w-full py-1 wrap-anywhere whitespace-normal"
            size="sm"
            variant="secondary"
          >
            Switch to marketing-operations
          </Button>
        }
      />
      <ActionResultBanner
        title="The saved layout has changed"
        description="Choose which layout to use."
        tone="warning"
        icon={TriangleAlertIcon}
        actions={
          <>
            <Button size="sm" variant="neutral">
              Replace current layout
            </Button>
            <Button size="sm" variant="outline">
              Keep current layout
            </Button>
          </>
        }
      />
    </div>
  ),
};
