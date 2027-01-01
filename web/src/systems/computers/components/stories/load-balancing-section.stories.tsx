import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { CenteredSurface } from "@/storybook/story-layout";

import { HOST_LIMITS, HOST_RESOURCES } from "../../mocks/load-balancing-fixtures";
import { COMPUTERS_PRO, LOCAL_COMPUTER } from "../../mocks/remote-computers-fixtures";
import { LoadBalancingSection } from "../load-balancing-section";

/** The route label of the shared fixture has a user name and an address. */
const COMPUTERS = COMPUTERS_PRO.map(computer =>
  computer.routeInUse?.kind === "ssh"
    ? { ...computer, routeInUse: { ...computer.routeInUse, label: "via SSH devbox.local" } }
    : computer
);

const meta = {
  title: "systems/computers/components/LoadBalancingSection",
  component: LoadBalancingSection,
  parameters: { layout: "fullscreen" },
  decorators: [
    Story => (
      <CenteredSurface>
        <div className="w-full max-w-3xl p-6">
          <Story />
        </div>
      </CenteredSurface>
    ),
  ],
  args: {
    local: LOCAL_COMPUTER,
    computers: COMPUTERS,
    hostResources: HOST_RESOURCES,
    automaticLimits: HOST_LIMITS,
    enabled: true,
    defaultOpen: true,
    onToggleEnabled: fn(),
    onChangeLocalWeight: fn(),
    onChangeComputerWeight: fn(),
    onChangeAutomaticLimit: fn(),
  },
} satisfies Meta<typeof LoadBalancingSection>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Calculated, set, lowered, read-only, on battery, low disk, older version, offline. */
export const EachState: Story = {};

/** Load balancing is off, so no computer has a limit field. */
export const Off: Story = { args: { enabled: false } };
