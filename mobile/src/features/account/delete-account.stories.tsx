import type { Meta, StoryObj } from "@storybook/react-native";

import { fixtureSession } from "@/data/fixtures";
import type { AuthProvider } from "@/data/types";
import { StackScreenFrame } from "@/gallery/screen-frames";

import { CONFIRM_EMAIL } from "./delete-account-state";
import { DeleteAccountView } from "./delete-account-view";

const noop = () => undefined;

const account = (provider: AuthProvider) => ({ email: fixtureSession.email, provider });

const meta = {
  title: "Screens/Delete account",
  component: DeleteAccountView,
  args: {
    state: { step: "intro", busy: null, error: null },
    account: account("github"),
    storeSubscription: null,
    onReauthenticate: noop,
    onSubmitCode: noop,
    onResendCode: noop,
    onDelete: noop,
    onManageSubscription: noop,
  },
  parameters: { gallery: "screen" },
  decorators: [
    Story => (
      <StackScreenFrame title="Delete account" back="Back">
        <Story />
      </StackScreenFrame>
    ),
  ],
} satisfies Meta<typeof DeleteAccountView>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Start: Story = {};

export const StartWithApple: Story = { args: { account: account("apple") } };

/** US-006.AC-2: the store keeps billing after the deletion. */
export const AppStoreSubscription: Story = {
  args: { account: account("apple"), storeSubscription: "apple" },
};

export const GooglePlaySubscription: Story = {
  args: { account: account("google"), storeSubscription: "google_play" },
};

export const CompozyDotComSubscription: Story = { args: { cancelsSubscription: true } };

export const CheckingSignIn: Story = {
  args: { state: { step: "intro", busy: "checking", error: null } },
};

export const OtherAccount: Story = {
  args: {
    state: { step: "intro", busy: null, error: "account_mismatch" },
  },
};

export const SignInExpired: Story = {
  args: { state: { step: "intro", busy: null, error: "sign_in_expired" } },
};

/** GitHub accounts only (Decision D7). */
export const EmailCode: Story = {
  args: {
    state: { step: "code", sentTo: "m•••@studio.dev", busy: null, error: null, notice: null },
  },
};

export const WrongCode: Story = {
  args: {
    state: {
      step: "code",
      sentTo: "m•••@studio.dev",
      busy: null,
      error: "invalid_code",
      notice: null,
    },
  },
};

export const ConfirmEmail: Story = {
  args: { state: CONFIRM_EMAIL },
};

export const ConfirmEmailWithStoreSubscription: Story = {
  args: { state: CONFIRM_EMAIL, storeSubscription: "apple" },
};

export const WrongEmail: Story = {
  args: { state: { ...CONFIRM_EMAIL, error: "email_mismatch" } },
};

export const NoScreenLock: Story = {
  args: { state: { ...CONFIRM_EMAIL, notice: "no_screen_lock" } },
};

export const DeleteFailed: Story = {
  args: { state: { ...CONFIRM_EMAIL, notice: "offline" } },
};

export const Deleting: Story = {
  args: { state: { ...CONFIRM_EMAIL, busy: "delete" } },
};
