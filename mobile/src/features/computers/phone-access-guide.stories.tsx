import type { Meta, StoryObj } from "@storybook/react-native";

import { FIXTURE_NOW, fixtureComputersByStatus, fixtureSession } from "@/data/fixtures";
import type { ComputerSnapshot } from "@/data/types";
import { TabScreenFrame } from "@/gallery/screen-frames";

import { ComputersList, type ComputersListState } from "./computers-list";

const noop = () => undefined;

const ready = (...snapshots: ComputerSnapshot[]): ComputersListState => ({
  status: "ready",
  snapshots,
});

/** The guide lives on the Computers tab, so its stories show the whole tab. */
const meta = {
  title: "Screens/Set up your computer",
  component: ComputersList,
  args: {
    state: ready(),
    now: FIXTURE_NOW,
    account: fixtureSession,
    onShareSetup: noop,
    onRefresh: noop,
    onOpen: noop,
    onRetry: noop,
  },
  parameters: { gallery: "screen" },
  decorators: [
    Story => (
      <TabScreenFrame title="Computers" tab="computers">
        <Story />
      </TabScreenFrame>
    ),
  ],
} satisfies Meta<typeof ComputersList>;

export default meta;
type Story = StoryObj<typeof meta>;

export const NoComputer: Story = {};

export const AppleAccount: Story = {
  args: {
    account: { provider: "apple", email: "k7f2m9xq4t@privaterelay.appleid.com" },
  },
};

/** The computer is linked, so the first two steps are done. */
export const HostedRouteOff: Story = {
  args: { state: ready(fixtureComputersByStatus.phoneAccessOff) },
};

export const PhoneAccessStarting: Story = {
  args: { state: ready(fixtureComputersByStatus.routeStarting) },
};

export const PhoneAccessFailed: Story = {
  args: { state: ready(fixtureComputersByStatus.routeFailed) },
};

/** The guide is gone: one computer has phone access. */
export const PhoneAccessOn: Story = {
  args: { state: ready(fixtureComputersByStatus.online) },
};
