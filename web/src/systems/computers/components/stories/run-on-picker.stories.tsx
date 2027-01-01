import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { CenteredSurface } from "@/storybook/story-layout";

import { LOCAL_COMPUTER, makeComputerFixture } from "../../mocks/remote-computers-fixtures";
import { RunOnPicker } from "../run-on-picker";

const builder = makeComputerFixture({
  id: "cmp_builder",
  name: "build-worker-eu-central",
  status: "connected",
  routeInUse: null,
});

const meta = {
  title: "systems/computers/components/RunOnPicker",
  component: RunOnPicker,
  parameters: { layout: "fullscreen" },
  decorators: [
    Story => (
      <CenteredSurface>
        <div className="min-h-[520px] w-80 max-w-full p-4">
          <Story />
        </div>
      </CenteredSurface>
    ),
  ],
} satisfies Meta<typeof RunOnPicker>;

export default meta;
type Story = StoryObj<typeof meta>;

export const AutoWithRemoteActions: Story = {
  args: {
    localComputer: LOCAL_COMPUTER,
    computers: [
      builder,
      makeComputerFixture({
        id: "cmp_offline",
        name: "studio-render-workstation",
        status: "offline",
        lastConnectedLabel: "2 hours ago",
        routeInUse: null,
        load: null,
      }),
      makeComputerFixture({
        id: "cmp_limited",
        name: "gpu-worker",
        status: "needs_pro",
        planState: "limited",
        routeInUse: null,
        load: null,
      }),
    ],
    value: "auto",
    loadBalancingEnabled: true,
    autoResolution: {
      computerId: builder.id,
      computerName: builder.name,
      reason: "This computer is at its automatic limit (12 of 12 agents).",
    },
    defaultOpen: true,
    onChange: fn(),
    onReconnect: fn(),
    onUpgrade: fn(),
    onAddComputer: fn(),
  },
};
