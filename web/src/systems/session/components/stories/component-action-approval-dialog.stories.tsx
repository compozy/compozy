import type { Meta, StoryObj } from "@storybook/react-vite";
import { delay, HttpResponse } from "msw";
import { fn } from "storybook/test";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";

import type { SessionComponentScope } from "../../hooks/use-session-component-scope";
import { ComponentActionApprovalDialog } from "../component-action-approval-dialog";

const SCOPE: SessionComponentScope = {
  workspaceId: "ws_checkout",
  sessionId: "sess-checkout-flake",
  profile: "default",
  computerId: LOCAL_COMPUTER_ID,
  running: false,
  ready: true,
  readOnly: false,
  acceptsMessages: true,
};

/** The approval the daemon opened for the CI card's "Re-run failed jobs" tool action, and its resolve. */
function approvalParameters(read: () => Promise<unknown>, approvalStatus = "pending") {
  return storybookMswParameters({
    "tool-approvals": [
      compozyApiMock.get("/api/tools/approvals/{id}", async () => {
        await read();
        return HttpResponse.json({
          approval_status: approvalStatus,
          expires_at: "2026-12-09T21:00:00Z",
        });
      }),
      // Approve completes the tool run; Deny records the denial.
      compozyApiMock.post("/api/tools/approvals/{id}/resolve", async ({ request }) => {
        const { decision } = (await request.json()) as { decision: string };
        return HttpResponse.json(
          decision === "approved"
            ? { approval_status: "approved", execution_status: "completed" }
            : { approval_status: "denied" }
        );
      }),
    ],
  });
}

const meta: Meta<typeof ComponentActionApprovalDialog> = {
  title: "systems/session/components/ComponentActionApprovalDialog",
  component: ComponentActionApprovalDialog,
  args: {
    scope: SCOPE,
    request: { approvalId: "apr_rerun_4821", title: "Re-run failed jobs" },
    onClose: fn(),
  },
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "The approval prompt of a card's `tool` action when the session's tool policy asks first. Approve runs the tool and reports the outcome as a toast. Deny, Escape, and the close button deny the pending approval.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** The approval is pending: Deny and Approve are open. */
export const Pending: Story = { parameters: approvalParameters(async () => undefined) };

/** The status is still being read: the note is a text bar and Approve waits. */
export const Loading: Story = { parameters: approvalParameters(() => delay("infinite")) };

/** The approval expired before a decision: the note says so and only Close remains. */
export const Expired: Story = {
  parameters: approvalParameters(async () => undefined, "timeout"),
};
