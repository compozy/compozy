import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { pendingApproverFixture } from "../../mocks/fixtures";
import { DeviceConfirmCard } from "../device-confirm-card";

const approver = pendingApproverFixture();

const meta: Meta<typeof DeviceConfirmCard> = {
  title: "systems/credentials/components/DeviceConfirmCard",
  component: DeviceConfirmCard,
  parameters: {
    docs: {
      description: {
        component:
          "A new device waits for a person to compare its code. Needs you and Vault show it.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="max-w-sm p-8 text-fg">
        <Story />
      </div>
    ),
  ],
  args: {
    check: "mac",
    device: {
      computerId: "local",
      computerName: "Mac Studio",
      keyId: approver.key_id,
      name: approver.name,
      code: approver.code ?? "",
      approver,
    },
    confirmations: {
      busyKeyId: null,
      checking: false,
      error: null,
      failedKeyId: null,
      confirm: fn(),
      refuse: fn(),
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

export const SystemCheck: Story = {
  args: {
    confirmations: {
      busyKeyId: approver.key_id,
      checking: true,
      error: null,
      failedKeyId: null,
      confirm: fn(),
      refuse: fn(),
    },
  },
};
