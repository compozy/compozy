import type { Meta, StoryObj } from "@storybook/react-native";

import {
  credentialGrant,
  fixtureApprovingPhone,
  fixtureCredentialComputer,
} from "@/data/fixture-credentials";
import type { PhoneApproval } from "@/data/credentials";
import { FIXTURE_NOW } from "@/data/fixtures";
import { StackScreenFrame } from "@/gallery/screen-frames";

import { ConfirmDeviceCard } from "./confirm-device-card";
import { PasswordApprovalsView } from "./password-approvals-view";
import { awsRequest } from "./story-passwords";
import type { ApprovalComputer } from "./use-password-approvals";

const noop = () => undefined;
const at = FIXTURE_NOW.getTime();
const CODE = "K7QM2XRT9BHD";

const computer = (
  phone?: Partial<PhoneApproval>,
  patch: Partial<ApprovalComputer> = {}
): ApprovalComputer => ({
  ...fixtureCredentialComputer,
  phone: { ...fixtureApprovingPhone, ...phone },
  busy: false,
  refused: false,
  problem: null,
  ...patch,
});

const old = computer(undefined, {
  id: "cmp_old",
  name: "Old laptop",
  supported: false,
  phone: undefined,
});
const waiting = { code: CODE, expiresAt: at + 9 * 60_000 };
const nothing = { entries: [], unread: [] };

const meta = {
  title: "Screens/Password approvals",
  component: PasswordApprovalsView,
  args: {
    computers: [computer()],
    access: {
      entries: [
        {
          key: "aws",
          computerId: fixtureCredentialComputer.id,
          computerName: fixtureCredentialComputer.name,
          grant: { ...credentialGrant(awsRequest, "session", { at, seconds: 14_400 }), uses: 2 },
          session: "Deploy the API",
          revoking: false,
        },
      ],
      unread: [],
    },
    now: FIXTURE_NOW,
    onRefresh: noop,
    onSetUp: noop,
    onTurnOff: noop,
    onRevoke: noop,
  },
  parameters: { gallery: "screen" },
  decorators: [
    Story => (
      <StackScreenFrame title="Password approvals" back="Settings">
        <Story />
      </StackScreenFrame>
    ),
  ],
} satisfies Meta<typeof PasswordApprovalsView>;

export default meta;
type Story = StoryObj<typeof meta>;

export const On: Story = {};

export const Off: Story = {
  args: { computers: [computer({ key: "missing" })], access: nothing },
};

/** The first device of a computer: the person compares the code on that computer. */
export const FirstDeviceWaits: Story = {
  args: {
    computers: [computer({ admission: "open", activeApprovers: 0, key: "waiting", waiting })],
    access: nothing,
  },
};

export const NextDeviceWaits: Story = {
  args: { computers: [computer({ key: "waiting", waiting })], access: nothing },
};

export const SetupRefused: Story = {
  args: { computers: [computer({ key: "missing" }, { refused: true })], access: nothing },
};

/** One computer needs an update, and one has no 1Password connection. */
export const SeveralComputers: Story = {
  args: {
    computers: [
      computer(),
      computer({ admission: "never", key: "missing" }, { id: "cmp_lab", name: "Lab workstation" }),
      old,
    ],
  },
};

export const OnlyAnOldComputer: Story = { args: { computers: [old], access: nothing } };

export const AnotherDeviceWaits: Story = {
  args: {
    devices: (
      <ConfirmDeviceCard
        waiting={{
          key: "macbook",
          computerId: fixtureCredentialComputer.id,
          computerName: fixtureCredentialComputer.name,
          device: {
            keyId: "cak_macbook",
            name: "MacBook Pro",
            code: CODE,
            subject: new Uint8Array(),
            expiresAt: waiting.expiresAt,
          },
          busy: null,
          problem: null,
        }}
      />
    ),
  },
};

export const Loading: Story = { args: { access: { entries: null, unread: [] } } };
