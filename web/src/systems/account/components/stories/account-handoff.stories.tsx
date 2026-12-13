import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, within } from "storybook/test";

import { SIGN_IN_WAITING_GOOGLE } from "@/systems/computers/mocks/remote-computers-fixtures-sign-in";

import { UpgradeSheet } from "../account-upgrade-sheet";
import { CloudUpgradePage } from "../cloud-upgrade-page";
import { SignInCloudPage } from "../sign-in-cloud-page";
import { SignInScreen } from "../sign-in-screen";

const meta = {
  title: "systems/account/components/AccountHandoff",
  parameters: { layout: "fullscreen" },
  decorators: [
    Story => (
      <div className="flex h-dvh min-w-0 flex-col">
        <Story />
      </div>
    ),
  ],
} satisfies Meta;
export default meta;
type Story = StoryObj<typeof meta>;

const ownerEmail = "engineering.platform+development@example.com";

export const Waiting: Story = {
  render: () => (
    <SignInScreen
      title="Sign in to CompozyOS"
      waiting={SIGN_IN_WAITING_GOOGLE}
      onReopenBrowser={fn()}
      onCancelWaiting={fn()}
    />
  ),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const copy = canvas.getByRole("button", { name: "Copy verification code" });
    const code = canvas.getByText(SIGN_IN_WAITING_GOOGLE.userCode);
    const copyBox = copy.getBoundingClientRect();
    const codeBox = code.getBoundingClientRect();
    await expect(
      copyBox.top >= codeBox.bottom ||
        copyBox.left >= codeBox.right ||
        copyBox.right <= codeBox.left
    ).toBe(true);
    await expect(canvas.getByRole("button", { name: "Reopen browser" })).toBeEnabled();
    await expect(canvas.getByRole("button", { name: "Cancel" })).toBeEnabled();
  },
};

export const Activation: Story = {
  render: () => (
    <SignInCloudPage
      accountEmail={ownerEmail}
      installationName="development-workstation-east"
      kind="activate"
      provider="google"
      userCode={SIGN_IN_WAITING_GOOGLE.userCode}
    />
  ),
};

export const UpgradeIdentity: Story = {
  render: () => <CloudUpgradePage ownerEmail={ownerEmail} signedInProvider="google" />,
};

export const UpgradeRedirect: Story = {
  render: () => (
    <CloudUpgradePage ownerEmail={ownerEmail} signedInProvider="google" status="redirecting" />
  ),
};

export const UpgradeComplete: Story = {
  render: () => (
    <CloudUpgradePage ownerEmail={ownerEmail} signedInProvider="google" status="success" />
  ),
};

export const PlanOptions: Story = {
  render: () => <UpgradeSheet open onClose={fn()} phase="select" />,
};

export const PlanSummary: Story = {
  render: () => <UpgradeSheet open onClose={fn()} phase="done" />,
};
