import type { Meta, StoryObj } from "@storybook/react-native";

import { fixtureDevices } from "@/data/account-fixtures";
import { FIXTURE_NOW } from "@/data/fixtures";
import { StackScreenFrame } from "@/gallery/screen-frames";

import { DeviceList } from "./device-list";

const noop = () => undefined;

const meta = {
  title: "Screens/Devices",
  component: DeviceList,
  args: {
    state: { status: "ready", devices: fixtureDevices },
    now: FIXTURE_NOW,
    onRefresh: noop,
    onRevoke: noop,
  },
  parameters: { gallery: "screen" },
  decorators: [
    Story => (
      <StackScreenFrame title="Devices" back="Settings">
        <Story />
      </StackScreenFrame>
    ),
  ],
} satisfies Meta<typeof DeviceList>;

export default meta;
type Story = StoryObj<typeof meta>;

export const AllKinds: Story = {};

export const OnlyThisPhone: Story = {
  args: {
    state: { status: "ready", devices: fixtureDevices.filter(device => device.thisDevice) },
  },
};

export const Revoking: Story = {
  args: {
    revokingId: fixtureDevices.find(device => device.kind === "mobile" && !device.thisDevice)?.id,
  },
};

export const Loading: Story = { args: { state: { status: "loading" } } };

export const LoadFailed: Story = { args: { state: { status: "error" } } };
