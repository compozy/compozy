import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import type { SourceConnection } from "../../hooks/use-source-connection";
import { sourceStatus } from "../../lib/source-status";
import { credentialSourceFixture } from "../../mocks/fixtures";
import type { CredentialSource } from "../../types";
import { OnePasswordConnection } from "../one-password-connection";

function connectionWith(
  source: Partial<CredentialSource> | null,
  overrides: Partial<SourceConnection> = {}
): SourceConnection {
  const state = source
    ? credentialSourceFixture(source)
    : { ...credentialSourceFixture(), source: null };
  return {
    source: state.source,
    status: sourceStatus(state, null),
    canWrite: false,
    reread: fn(),
    check: { run: fn(), isPending: false, error: null },
    connect: fn(async () => ({ kind: "unanswered" as const })),
    disconnect: fn(async () => ({ kind: "unanswered" as const })),
    ...overrides,
  };
}

const meta: Meta<typeof OnePasswordConnection> = {
  title: "systems/credentials/components/OnePasswordConnection",
  component: OnePasswordConnection,
  parameters: {
    docs: {
      description: {
        component: "The 1Password connection of a profile in Vault, and each change of it.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="max-w-160 p-8 text-fg">
        <Story />
      </div>
    ),
  ],
  args: { computer: "Mac Studio", connection: connectionWith({}) },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Connected: Story = {};

export const NotConnected: Story = { args: { connection: connectionWith(null) } };

export const TokenRejected: Story = {
  args: { connection: connectionWith({ last_error_code: "credential_source_rejected" }) },
};

export const LimitReached: Story = {
  args: { connection: connectionWith({ last_error_code: "credential_source_rate_limited" }) },
};

export const TokenCanWrite: Story = {
  args: {
    connection: connectionWith(
      {
        vaults: [
          { id: "vault-agents", name: "Agents", items: 6 },
          { id: "vault-private", name: "Private", items: 212 },
        ],
      },
      { canWrite: true }
    ),
  },
};

/** A hosted browser without the right to manage the computer. */
export const OtherComputer: Story = {
  args: { connection: connectionWith(null, { status: "refused" }) },
};
