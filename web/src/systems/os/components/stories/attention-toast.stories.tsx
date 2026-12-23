import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, within } from "storybook/test";

import { Toaster } from "@compozy/ui";

import { notifyUser } from "@/lib/user-feedback";
import { CenteredSurface } from "@/storybook/story-layout";

import { AttentionToast } from "../attention-toast";
import type { AttentionDelivery, AttentionDeliveryTarget } from "../../lib/attention-delivery";
import type { OsTerminalInputAttentionRow } from "../../lib/attention-model";

function target(overrides: Partial<AttentionDeliveryTarget> = {}): AttentionDeliveryTarget {
  return {
    id: "sess-refactor",
    title: "Refactor session store",
    agentName: "claude",
    workspaceId: "ws-compozy",
    workspaceLabel: "compozy",
    badge: "waiting-for-input",
    reason: "Should I drop the legacy column?",
    ...overrides,
  };
}

function Stack({ deliveries }: { deliveries: AttentionDelivery[] }) {
  return (
    <div className="flex w-90 max-w-full flex-col gap-2.5">
      {deliveries.map(delivery => (
        <AttentionToast delivery={delivery} key={delivery.key} onActivate={fn()} />
      ))}
    </div>
  );
}

const meta: Meta<typeof Stack> = {
  title: "systems/os/components/AttentionToast",
  component: Stack,
  parameters: {
    docs: {
      description: {
        component:
          "Attention toast content. The whole toast is the jump, so actionable toasts carry no separate buttons; multiple toasts stack in the Toaster and expand on hover.",
      },
    },
  },
  decorators: [
    Story => (
      <CenteredSurface>
        <Story />
      </CenteredSurface>
    ),
  ],
};

export default meta;

type Story = StoryObj<typeof Stack>;

export const LongSessionName: Story = {
  args: {
    deliveries: [
      {
        kind: "needs-you",
        key: "long-session",
        target: target({
          title: "Review changes in integration-worker-europe-west-production-003",
        }),
      },
    ],
  },
};

export const McpSignInEnded: Story = {
  args: {
    deliveries: [
      {
        kind: "mcp-auth",
        key: "mcp-auth:mcp-occurrence",
        notice: {
          occurrence_id: "mcp-occurrence",
          profile_id: "00000000000000000000000000",
          profile_name: "default",
          workspace_id: "",
          title: "linear sign-in ended",
          body: "The provider ended this sign-in for extension:linear (HTTP 400 invalid_grant). Sign in again.",
          at: "2026-08-16T12:04:00Z",
          mcp_auth: {
            target: { server_name: "linear", owner: "extension:linear", scope: "user" },
            http_status: 400,
            oauth_error: "invalid_grant",
          },
        },
      },
    ],
  },
};

const TERMINAL_REQUEST: OsTerminalInputAttentionRow = {
  kind: "terminal-input",
  id: "req-5d02",
  sessionId: "sess-atlas",
  title: "Atlas migration",
  agentName: "claude",
  terminalId: "term-5d02",
  workspaceId: "ws-compozy",
  workspaceLabel: "compozy",
  reason: "Password requested: [sudo] password for pedro:",
  requestedAt: "2026-08-25T12:47:31Z",
  redacted: true,
  stale: false,
};

/** A program waits in a terminal: the session leads, then the line on which the program waits. */
export const TerminalRequest: Story = {
  args: {
    deliveries: [
      { kind: "terminal-input", key: "terminal-input:password", row: TERMINAL_REQUEST },
      {
        kind: "terminal-input",
        key: "terminal-input:question",
        row: {
          ...TERMINAL_REQUEST,
          id: "req-9c11",
          title: "Rollout checks",
          reason: "Answer requested: Overwrite 00078_terminal_journal.sql? [y/N]",
          redacted: false,
        },
      },
    ],
  },
};

/** The three actionable kinds side by side: a question, an agent's message, and ended MCP auth. */
export const Stacked: Story = {
  args: {
    deliveries: [
      { kind: "needs-you", key: "a", target: target() },
      {
        kind: "agent",
        key: "c",
        notification: {
          profile_id: "00000000000000000000000000",
          profile_name: "default",
          notification_id: "ntf-1",
          session_id: "sess-payments",
          workspace_id: "ws-compozy",
          title: "Staging deploy is live",
          body: "Ledger row confirmed; ready for the go/no-go call.",
          at: "2026-07-20T18:12:00Z",
        },
        target: target({ id: "sess-payments", title: "Fix payment retries" }),
      },
      {
        kind: "mcp-auth",
        key: "mcp-auth:mcp-stack",
        notice: {
          occurrence_id: "mcp-stack",
          profile_id: "00000000000000000000000000",
          profile_name: "default",
          workspace_id: "ws-compozy",
          title: "linear sign-in ended",
          body: "The provider ended this sign-in for extension:linear (HTTP 400 invalid_grant). Sign in again.",
          at: "2026-08-16T12:04:00Z",
          mcp_auth: {
            target: {
              server_name: "linear",
              owner: "extension:linear",
              scope: "workspace",
              scope_id: "ws-compozy",
            },
            http_status: 400,
            oauth_error: "invalid_grant",
          },
        },
      },
    ],
  },
};

/** One tone, three glyphs: the needs-you class never relies on colour alone. */
export const NeedsYouVariants: Story = {
  args: {
    deliveries: [
      { kind: "needs-you", key: "input", target: target() },
      {
        kind: "needs-you",
        key: "auth",
        target: target({
          id: "sess-chargeback",
          title: "Chargeback flow",
          badge: "waiting-for-auth",
          reason: "Wants to run stripe trigger payment_intent.succeeded",
          workspaceLabel: "payments",
        }),
      },
      {
        kind: "needs-you",
        key: "failed",
        target: target({
          id: "sess-tf",
          title: "TF upgrade",
          agentName: "codex",
          badge: "failed",
          reason: "Exited with code 1 during terraform plan",
          workspaceLabel: "infra",
        }),
      },
    ],
  },
};

/** A stale click lands safely and explains that the attention already cleared. */
export const ResolvedBeforeClick: Story = {
  args: { deliveries: [] },
  render: () => <Toaster duration={60_000} position="top-right" />,
  play: async ({ canvasElement }) => {
    notifyUser({ message: "This session no longer needs attention.", tone: "info" });
    const notice = await within(canvasElement.ownerDocument.body).findByText(
      "This session no longer needs attention."
    );
    await expect(notice).toBeInTheDocument();
  },
};
