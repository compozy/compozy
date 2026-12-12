import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { CenteredSurface } from "@/storybook/story-layout";

import {
  DISPLAYED_REMOTE_SCOPES,
  makeComputerFixture,
  type ComputerRouteFixture,
} from "../../mocks/remote-computers-fixtures";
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
      scopes: DISPLAYED_REMOTE_SCOPES.slice(0, 3).map(item => item.scope),
    }),
    onRename: fn(),
    onRemoveRoute: fn(),
    onToggleEnabled: fn(),
  },
} satisfies Meta<typeof ComputerRow>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Permissions: Story = { args: { defaultDisclosure: "permissions" } };
export const Routes: Story = { args: { defaultDisclosure: "routes" } };
