import type { ComponentProps } from "react";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { HostedPhoneApprovalsPane, type HostedPhoneApprovalItem } from "../hosted-phone-panes";

const request: HostedPhoneApprovalItem = {
  id: "permission",
  requestId: "request-1",
  turnId: "turn-1",
  sessionId: "session-1",
  workspaceId: "workspace",
  sessionTitle: "Review accessibility changes to the navigation and session browser",
  projectName: "desktop-navigation",
  title: "Read a file",
  command: "cat web/src/systems/computers/components/stories/hosted-phone-approvals.stories.tsx",
  kind: "permission",
};

function PhoneApprovalsStory({
  submitting,
  ...props
}: Omit<ComponentProps<typeof HostedPhoneApprovalsPane>, "pendingIds"> & { submitting: boolean }) {
  return (
    <HostedPhoneApprovalsPane {...props} pendingIds={new Set(submitting ? [request.id] : [])} />
  );
}

const meta = {
  title: "systems/computers/components/HostedPhoneApprovals",
  component: PhoneApprovalsStory,
  parameters: { layout: "fullscreen" },
  decorators: [
    Story => (
      <div className="mx-auto flex h-dvh w-full max-w-sm flex-col bg-background">
        <Story />
      </div>
    ),
  ],
  args: {
    approvals: [
      request,
      {
        ...request,
        id: "question",
        requestId: "request-2",
        turnId: "turn-2",
        sessionId: "session-2",
        sessionTitle: "Prepare release notes",
        command: "",
        title: "Which release should I compare against?",
        kind: "clarify",
      },
    ],
    submitting: false,
    onApprove: fn(),
    onDeny: fn(),
    onOpenSession: fn(),
  },
} satisfies Meta<typeof PhoneApprovalsStory>;

export default meta;
type Story = StoryObj<typeof meta>;

export const PendingDecisions: Story = {};
export const Submitting: Story = { args: { submitting: true } };
export const Empty: Story = { args: { approvals: [] } };
