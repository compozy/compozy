import type { Meta, StoryObj } from "@storybook/react-native";

import { fixtureSession } from "@/data/fixtures";
import { SheetFrame } from "@/gallery/screen-frames";

import { AccountSheet } from "./account-sheet";

const noop = () => undefined;

const meta = {
  title: "Screens/Account sheet",
  component: AccountSheet,
  args: { session: fixtureSession, onSignOut: noop, onDeleteAccount: noop },
  parameters: { gallery: "screen" },
  decorators: [
    Story => (
      <SheetFrame>
        <Story />
      </SheetFrame>
    ),
  ],
} satisfies Meta<typeof AccountSheet>;

export default meta;
type Story = StoryObj<typeof meta>;

export const GitHub: Story = { name: "GitHub" };

export const Google: Story = { args: { session: { ...fixtureSession, provider: "google" } } };

/** Apple can hide the real address behind a relay address (US-001.EC-3). */
export const AppleHiddenEmail: Story = {
  args: {
    session: {
      ...fixtureSession,
      provider: "apple",
      email: "k7f2m9xq4t@privaterelay.appleid.com",
    },
  },
};

export const SigningOut: Story = { args: { signingOut: true } };
