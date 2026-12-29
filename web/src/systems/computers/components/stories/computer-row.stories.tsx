import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { CenteredSurface } from "@/storybook/story-layout";

import {
  ALL_REMOTE_SCOPES,
  makeComputerFixture,
  type ComputerRouteFixture,
} from "../../mocks/remote-computers-fixtures";
import { COMPUTER_DEVICES, type ComputerDevice } from "../../lib/computer-device";
import { ComputerRow } from "../computer-row";

const route: ComputerRouteFixture = {
  id: "rt_worker",
  kind: "ssh",
  address: "builder@integration-worker-eu-central.example.com",
  label: "via SSH",
  inUse: true,
  learned: false,
  lastError: null,
};

const MODELS: Readonly<Record<ComputerDevice, string>> = {
  macbook: "MacBook Pro",
  "mac-studio": "Mac Studio",
  "mac-mini": "Mac mini",
  imac: "iMac",
  "pc-laptop": "Windows laptop",
  "pc-tower": "Linux PC",
  server: "Linux server",
  cloud: "Cloud server",
};

const meta = {
  title: "systems/computers/components/ComputerRow",
  component: ComputerRow,
  parameters: { layout: "fullscreen" },
  decorators: [
    Story => (
      <CenteredSurface className="p-2">
        <div className="w-full max-w-sm border-y border-line-soft">
          <Story />
        </div>
      </CenteredSurface>
    ),
  ],
  args: {
    computer: makeComputerFixture({
      id: "cmp_worker",
      name: "integration-worker-eu-central",
      routeInUse: route,
      routes: [
        route,
        {
          id: "rt_lan",
          kind: "direct",
          address: "192.0.2.42:47823",
          label: "via LAN",
          inUse: false,
          learned: true,
          identityMismatch: true,
          lastError: null,
        },
      ],
      scopes: ALL_REMOTE_SCOPES.slice(0, 3),
    }),
    onRename: fn(),
    onRemoveRoute: fn(),
    onToggleEnabled: fn(),
  },
} satisfies Meta<typeof ComputerRow>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Each machine with its model line, then an older computer with the sign of its platform. */
export const Machines: Story = {
  render: args => (
    <>
      {COMPUTER_DEVICES.map(device => (
        <ComputerRow
          {...args}
          computer={{
            ...args.computer,
            id: `cmp_${device}`,
            name: `build-${COMPUTER_DEVICES.indexOf(device) + 1}`,
            iconKind: device,
            deviceKind: device,
            model: MODELS[device],
          }}
          key={device}
        />
      ))}
      <ComputerRow {...args} computer={{ ...args.computer, id: "cmp_older", name: "build-9" }} />
    </>
  ),
};
export const Permissions: Story = { args: { defaultDisclosure: "permissions" } };
export const Routes: Story = { args: { defaultDisclosure: "routes" } };
