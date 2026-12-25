import type { Meta, StoryObj } from "@storybook/react-native";

import { AppLockScreen } from "./app-lock-screen";
import { PrivacyCover } from "./privacy-cover";

const meta = {
  title: "Screens/App lock",
  component: AppLockScreen,
  args: { state: { kind: "prompt", failures: 0 }, onUnlock: () => undefined },
  parameters: { gallery: "screen" },
} satisfies Meta<typeof AppLockScreen>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Prompt: Story = {};

export const Checking: Story = { args: { checking: true } };

export const NotRecognized: Story = { args: { state: { kind: "prompt", failures: 1 } } };

export const PasscodeFallback: Story = { args: { state: { kind: "passcode_fallback" } } };

export const NoBiometrics: Story = { args: { state: { kind: "no_biometrics" } } };

/** What the app switcher shows in place of the app content. */
export const AppSwitcherCover: Story = { render: () => <PrivacyCover /> };
