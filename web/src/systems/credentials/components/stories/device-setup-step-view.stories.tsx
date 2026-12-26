import type { Meta, StoryObj } from "@storybook/react-vite";

import { activeApproverFixture } from "../../mocks/fixtures";
import { DeviceSetupStepView } from "../device-setup-step-view";

const base = {
  computerName: "Mac Studio",
  approving: [],
  checking: false,
  error: null,
};

const meta: Meta<typeof DeviceSetupStepView> = {
  title: "systems/credentials/components/DeviceSetupStepView",
  component: DeviceSetupStepView,
  parameters: {
    docs: {
      description: {
        component: "Each step of the dialog that makes this device approve passwords.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="flex max-w-md flex-col p-8 text-fg">
        <Story />
      </div>
    ),
  ],
  args: {
    check: "mac",
    setup: { ...base, step: { kind: "offer", offer: { kind: "set-up", confirm: "first" } } },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const FirstDevice: Story = {};

export const NextDevice: Story = {
  args: {
    setup: {
      ...base,
      approving: [activeApproverFixture()],
      step: { kind: "offer", offer: { kind: "set-up", confirm: "device" } },
    },
  },
};

export const SystemCheck: Story = {
  args: {
    setup: {
      ...base,
      checking: true,
      step: { kind: "offer", offer: { kind: "set-up", confirm: "first" } },
    },
  },
};

export const WrongAddress: Story = {
  args: {
    setup: {
      ...base,
      step: {
        kind: "offer",
        offer: { kind: "wrong-address", url: "http://localhost:2323/vault?tab=1password" },
      },
    },
  },
};

export const NotConnected: Story = {
  args: {
    setup: {
      ...base,
      step: { kind: "offer", offer: { kind: "connect-first", ownComputer: false } },
    },
  },
};

export const Code: Story = {
  args: { setup: { ...base, step: { kind: "code", code: "K7QM2XRT9BHD", confirm: "device" } } },
};

export const Ready: Story = { args: { setup: { ...base, step: { kind: "ready" } } } };

export const Refused: Story = { args: { setup: { ...base, step: { kind: "refused" } } } };
