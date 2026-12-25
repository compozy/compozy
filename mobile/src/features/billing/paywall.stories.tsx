import type { Meta, StoryObj } from "@storybook/react-native";

import { fixtureLocalizedProducts, fixtureProducts } from "@/data/account-fixtures";
import { PaywallArt } from "@/features/auth/welcome/paywall-art";
import { STILL_MS } from "@/features/auth/welcome/scene-math";

import { INITIAL_PAYWALL, type PaywallNotice, type PaywallState } from "./paywall-state";
import { PaywallView } from "./paywall-view";

const noop = () => undefined;

const plans = (
  overrides: Partial<Extract<PaywallState, { view: "plans" }>> = {}
): PaywallState => ({
  view: "plans",
  plans: { status: "ready", products: fixtureProducts },
  busy: null,
  notice: null,
  ...overrides,
});

const withNotice = (notice: PaywallNotice): Story => ({ args: { state: plans({ notice }) } });

const meta = {
  title: "Screens/Paywall",
  component: PaywallView,
  args: {
    state: plans(),
    // One still frame, so a capture is repeatable.
    art: <PaywallArt time={STILL_MS} />,
    platform: "ios",
    onSubscribe: noop,
    onRestore: noop,
    onReloadPlans: noop,
    onCheckAgain: noop,
    onSeePlans: noop,
    onContinue: noop,
    onAccount: noop,
    onSupport: noop,
  },
  parameters: { gallery: "screen" },
} satisfies Meta<typeof PaywallView>;

export default meta;
type Story = StoryObj<typeof meta>;

/** The stories use fixture prices. The app shows the price that the store returns. */
export const Plans: Story = {};

export const PlansGooglePlay: Story = { args: { platform: "android" } };

export const LongLocalPrices: Story = {
  args: { state: plans({ plans: { status: "ready", products: fixtureLocalizedProducts } }) },
};

export const LoadingPlans: Story = { args: { state: INITIAL_PAYWALL } };

export const PlansUnavailable: Story = {
  args: { state: plans({ plans: { status: "unavailable" } }) },
};

export const Purchasing: Story = { args: { state: plans({ busy: "purchase" }) } };

export const PurchaseFailed: Story = withNotice("purchase_failed");

export const PurchasesNotAllowed: Story = withNotice("not_allowed");

export const Offline: Story = withNotice("offline");

export const Pending: Story = { args: { state: { view: "pending", checking: false } } };

export const Finishing: Story = { args: { state: { view: "finishing", slow: false } } };

export const FinishingSlowly: Story = { args: { state: { view: "finishing", slow: true } } };

export const NotActiveAfterTwoMinutes: Story = {
  args: { state: { view: "timeout", checking: false } },
};

export const YouHavePro: Story = { args: { state: { view: "success", closing: false } } };

export const Restoring: Story = { args: { state: plans({ busy: "restore" }) } };

export const NothingToRestore: Story = withNotice("restore_none");

export const OwnedByAnotherAccount: Story = withNotice("other_account");
