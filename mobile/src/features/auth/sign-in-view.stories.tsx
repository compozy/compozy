import * as m from "@compozy/i18n/messages/mobile_auth";
import { LocaleProvider, useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-native";
import { View } from "react-native";
import { SafeAreaInsetsContext } from "react-native-safe-area-context";

import { SignInView, type SignInViewProps } from "./sign-in-view";
import { STILL_MS } from "./welcome/scene-math";

const noop = () => undefined;

const meta = {
  title: "Screens/Sign-in",
  component: SignInView,
  // Every story shows one fixed time of the art, so a capture is repeatable.
  args: {
    state: { status: "idle" },
    time: 9000,
    onLanguage: noop,
    onProvider: noop,
    onRetry: noop,
  },
  parameters: { gallery: "screen" },
} satisfies Meta<typeof SignInView>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Also the state after a cancelled provider sheet: no error shows (US-001.EC-1). */
export const English: Story = {
  decorators: [
    Story => (
      <LocaleProvider locale="en">
        <Story />
      </LocaleProvider>
    ),
  ],
};

export const Portuguese: Story = {
  decorators: [
    Story => (
      <LocaleProvider locale="pt-BR">
        <Story />
      </LocaleProvider>
    ),
  ],
};

/** The entrance runs, as after the native splash. Open the story again to repeat it. */
export const Entrance: Story = { args: { time: undefined, entrance: true } };

/** The still frame that Reduce Motion shows. */
export const ReduceMotion: Story = { args: { time: STILL_MS } };

export const ProviderSheetOpen: Story = {
  args: { state: { status: "provider_open", provider: "google" } },
};

export const Finishing: Story = {
  args: { state: { status: "finishing", provider: "google" } },
};

export const Offline: Story = {
  args: { state: { status: "error", error: "offline", provider: "apple" } },
};

export const Suspended: Story = {
  args: { state: { status: "error", error: "account_suspended", provider: "github" } },
};

export const RateLimited: Story = {
  args: { state: { status: "error", error: "rate_limited", provider: "github" } },
};

export const UnknownError: Story = {
  args: { state: { status: "error", error: "unknown", provider: "google" } },
};

export const SignedOutByRevocation: Story = {
  args: { state: { status: "idle", notice: "revoked" } },
};

function RevokeFailed(props: SignInViewProps) {
  const locale = useLocale();
  return <SignInView {...props} signOutNotice={m.mobile_auth_revoke_failed({}, { locale })} />;
}

export const SignOutNotConfirmed: Story = {
  args: { state: { status: "idle", notice: "user" } },
  render: args => <RevokeFailed {...args} />,
};

const SMALL_PHONE = { width: 375, height: 667 };
const SMALL_PHONE_INSETS = { top: 20, bottom: 0, left: 0, right: 0 };

/** 375 by 667 pt, without a home indicator. The art shrinks, and the text keeps its size. */
export const SmallPhone: Story = {
  args: { state: { status: "error", error: "offline", provider: "google" } },
  decorators: [
    Story => (
      <SafeAreaInsetsContext.Provider value={SMALL_PHONE_INSETS}>
        <View className="flex-1 items-center justify-center">
          <View className="overflow-hidden" style={SMALL_PHONE}>
            <Story />
          </View>
        </View>
      </SafeAreaInsetsContext.Provider>
    ),
  ],
};
