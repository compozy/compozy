import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { BrowserSignInGate } from "../browser-sign-in-gate";

const meta = {
  title: "systems/computers/components/BrowserSignInGate",
  component: BrowserSignInGate,
  parameters: { layout: "fullscreen" },
  args: {
    kind: "waiting_approval",
    computerName: "Studio build machine",
    hostname: "studio-release-engineering-workstation.example.com",
    deviceName: "Phone browser",
    browserFingerprint: "SHA256:3vQ8mN2pR7xK4wL9cF1hJ6tB5yD0sA8eG2qU",
    onPrimaryAction: fn(),
    onSecondaryAction: fn(),
  },
} satisfies Meta<typeof BrowserSignInGate>;

export default meta;
type Story = StoryObj<typeof meta>;

export const WaitingForApproval: Story = {};
export const AnotherAccount: Story = {
  args: { kind: "another_account", signedInEmail: "release-engineering-workstation@example.com" },
};
