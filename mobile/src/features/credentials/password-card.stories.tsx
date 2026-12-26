import type { Meta, StoryObj } from "@storybook/react-native";
import { ScrollView } from "react-native";

import { credentialRequest, fixtureApprovingPhone } from "@/data/fixture-credentials";
import { FIXTURE_NOW } from "@/data/fixtures";
import { TabScreenFrame } from "@/gallery/screen-frames";

import { PasswordCard } from "./password-card";
import { approvedPassword, awsRequest, storyPassword, sudoRequest } from "./story-passwords";

const noop = () => undefined;
const at = FIXTURE_NOW.getTime();

const meta = {
  title: "Screens/Password request",
  component: PasswordCard,
  args: {
    entry: storyPassword(),
    phone: fixtureApprovingPhone,
    now: FIXTURE_NOW,
    onApprove: noop,
    onDeny: noop,
    onRevoke: async () => undefined,
    onSetUp: noop,
    onOpenSession: noop,
  },
  parameters: { gallery: "screen" },
  decorators: [
    Story => (
      <TabScreenFrame title="Needs you" tab="needs-you" needsYouCount={1}>
        <ScrollView contentContainerClassName="px-3.5 pb-8 pt-1">
          <Story />
        </ScrollView>
      </TabScreenFrame>
    ),
  ],
} satisfies Meta<typeof PasswordCard>;

export default meta;
type Story = StoryObj<typeof meta>;

export const OneTimeCode: Story = {};

export const HiddenPrompt: Story = { args: { entry: storyPassword(sudoRequest) } };

const field = (item: string, name: string) => ({
  vault_id: "vlt_agents",
  item_id: `itm_${name}`,
  section_id: "",
  field_id: "password",
  vault: "Agents",
  item,
  label: "password",
  kind: "concealed",
  bind: { env: name },
});

export const TwoItems: Story = {
  args: {
    entry: storyPassword(
      credentialRequest(
        "databases",
        { fields: [field("Orders database", "PGPASSWORD"), field("Cache", "REDIS_PASSWORD")] },
        { at }
      )
    ),
  },
};

export const SystemCheckOpen: Story = {
  args: { entry: storyPassword(awsRequest, { kind: "confirming" }) },
};

export const Sending: Story = {
  args: { entry: storyPassword(awsRequest, { kind: "sending", action: "approve" }) },
};

export const CheckingTheResult: Story = {
  args: { entry: storyPassword(awsRequest, { kind: "checking" }) },
};

export const ComputerOffline: Story = {
  args: { entry: storyPassword(awsRequest, { kind: "ready", problem: "offline" }) },
};

export const BiometricsLocked: Story = {
  args: { entry: storyPassword(awsRequest, { kind: "ready", problem: "biometrics_locked" }) },
};

export const WrongClock: Story = {
  args: { entry: storyPassword(awsRequest, { kind: "ready", problem: "clock" }) },
};

export const PhoneNotSetUp: Story = {
  args: { phone: { ...fixtureApprovingPhone, key: "missing" } },
};

export const BiometricsChanged: Story = {
  args: { phone: { ...fixtureApprovingPhone, key: "invalid" } },
};

export const NewerVersion: Story = {
  args: { entry: storyPassword(credentialRequest("new", { v: 2 }, { at })) },
};

export const ApprovedForOneUse: Story = { args: { entry: approvedPassword() } };

export const ApprovedForFourHours: Story = { args: { entry: approvedPassword(14_400) } };

export const ApprovedOnAnotherDevice: Story = { args: { entry: approvedPassword(0, false) } };

export const CanceledByTheAgent: Story = {
  args: {
    entry: storyPassword(
      { ...awsRequest, status: "canceled", reason: "agent" },
      { kind: "settled", here: false }
    ),
  },
};
