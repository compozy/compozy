import type { Meta, StoryObj } from "@storybook/react-native";
import { useState } from "react";

import type { AccountOverview } from "@/data/account";
import { fixtureDevices, fixtureOverviews } from "@/data/account-fixtures";
import { fixtureSession } from "@/data/fixtures";
import type { SubscriptionSectionProps } from "@/features/billing/subscription-section";
import { LanguageRow } from "@/features/language/language-row";
import { TabScreenFrame } from "@/gallery/screen-frames";

import { SettingsView, type SettingsViewProps } from "./settings-view";

const noop = () => undefined;

function InteractiveSettings(props: SettingsViewProps) {
  const [enabled, setEnabled] = useState(props.appLock.enabled);
  const [mode, setMode] = useState(props.appearance.mode);
  return (
    <SettingsView
      {...props}
      // The theme switch of the gallery owns the theme. This control only moves here.
      appearance={{ mode, onChange: setMode }}
      appLock={{ ...props.appLock, enabled, onChange: setEnabled }}
    />
  );
}

const subscriptionActions = { onManage: noop, onRestore: noop, onRetry: noop };

const subscription = (
  overview: AccountOverview,
  overrides: Partial<SubscriptionSectionProps> = {}
): SubscriptionSectionProps => ({
  ...subscriptionActions,
  state: { status: "ready", overview },
  ...overrides,
});

const meta = {
  title: "Screens/Settings",
  component: SettingsView,
  args: {
    session: fixtureSession,
    appearance: { mode: "system", onChange: noop },
    language: <LanguageRow onPress={noop} />,
    notifications: "Needs you, Finished",
    deviceCount: fixtureDevices.length,
    appLock: { enabled: true, available: true, onChange: noop },
    subscription: subscription(fixtureOverviews.apple),
    version: "0.1.0",
    onAccount: noop,
    onDevices: noop,
    onNotifications: noop,
    onPasswordApprovals: noop,
    onCopyDiagnostics: noop,
  },
  parameters: { gallery: "screen" },
  decorators: [
    Story => (
      <TabScreenFrame title="Settings" tab="settings">
        <Story />
      </TabScreenFrame>
    ),
  ],
  render: args => <InteractiveSettings {...args} />,
} satisfies Meta<typeof SettingsView>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

export const NoScreenLock: Story = {
  args: { appLock: { enabled: true, available: false, onChange: noop } },
};

export const DarkAppearance: Story = {
  args: { appearance: { mode: "dark", onChange: noop } },
};

export const NotificationsOff: Story = { args: { notifications: "Off" } };

/** Apple can hide the real address behind a relay address (US-001.EC-3). */
export const LongEmail: Story = {
  args: {
    session: {
      ...fixtureSession,
      provider: "apple",
      email: "maya.fernandes-k7f2m9xq4t@privaterelay.appleid.com",
    },
  },
};

/** "Manage subscription" opens the store page. */
export const GooglePlaySubscription: Story = {
  args: { subscription: subscription(fixtureOverviews.googlePlay) },
};

/** Store rule 3.1.1: text without a link. */
export const CompozyDotComSubscription: Story = {
  args: { subscription: subscription(fixtureOverviews.stripe) },
};

export const ComplimentaryPro: Story = {
  args: { subscription: subscription(fixtureOverviews.complimentary) },
};

export const CanceledSubscription: Story = {
  args: { subscription: subscription(fixtureOverviews.appleCanceled) },
};

export const PaymentIssue: Story = {
  args: { subscription: subscription(fixtureOverviews.stripePaymentIssue) },
};

export const RestoringPurchases: Story = {
  args: { subscription: subscription(fixtureOverviews.apple, { restoring: true }) },
};

/** The first moment after a launch: only the account of this phone is known. */
export const LoadingSubscription: Story = {
  args: {
    subscription: { ...subscriptionActions, state: { status: "loading" } },
    notifications: null,
    deviceCount: null,
  },
};

export const SubscriptionLoadFailed: Story = {
  args: { subscription: { ...subscriptionActions, state: { status: "error" } } },
};
