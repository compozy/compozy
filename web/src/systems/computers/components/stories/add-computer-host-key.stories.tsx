import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { CenteredSurface } from "@/storybook/story-layout";

import { AddComputerHostKeyCard } from "../add-computer-ssh-prompt";

const meta = {
  title: "systems/computers/components/AddComputerHostKey",
  component: AddComputerHostKeyCard,
  parameters: { layout: "fullscreen" },
  decorators: [
    Story => (
      <CenteredSurface className="p-4">
        <div className="w-full max-w-xl">
          <Story />
        </div>
      </CenteredSurface>
    ),
  ],
  args: {
    mode: "changed",
    hostLabel: "Release builder",
    target: "builder@release-engineering-staging-worker.example.com",
    keyType: "ED25519",
    fingerprint: "SHA256:3vQ8mN2pR7xK4wL9cF1hJ6tB5yD0sA8eG2qUW9xzJ4Q",
    previousFingerprint: "SHA256:vW1z8kY4cP9nR0fK2xA6mT3qB5eS7uD4nX9wL2pQ8sU",
    onTrust: fn(),
    onDecline: fn(),
  },
} satisfies Meta<typeof AddComputerHostKeyCard>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Changed: Story = {};
export const FirstConnection: Story = { args: { mode: "trust", previousFingerprint: undefined } };
