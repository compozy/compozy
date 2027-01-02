import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { CenteredSurface } from "@/storybook/story-layout";

import { HOST_LIMITS, HOST_RESOURCES } from "../../mocks/load-balancing-fixtures";
import { COMPUTERS_PRO, LOCAL_COMPUTER } from "../../mocks/remote-computers-fixtures";
import { LoadBalancingSection } from "../load-balancing-section";

/** The shared fixture has a user name in its SSH label and its last contact in English only. */
function storyComputers(locale: Locale) {
  return COMPUTERS_PRO.map(computer => ({
    ...computer,
    lastConnectedLabel: m.computers_minutes_ago({ minutes: 38 }, { locale }),
    ...(computer.routeInUse?.kind === "ssh"
      ? { routeInUse: { ...computer.routeInUse, label: "via SSH devbox.local" } }
      : {}),
  }));
}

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
  render: function Render(args) {
    return <LoadBalancingSection {...args} computers={storyComputers(useLocale())} />;
  },
  args: {
    local: LOCAL_COMPUTER,
    computers: COMPUTERS_PRO,
    hostResources: HOST_RESOURCES,
    automaticLimits: HOST_LIMITS,
    enabled: true,
    distributeSubagents: true,
    defaultOpen: true,
    onToggleEnabled: fn(),
    onToggleDistributeSubagents: fn(),
    onChangeLocalWeight: fn(),
    onChangeComputerWeight: fn(),
    onChangeAutomaticLimit: fn(),
  },
} satisfies Meta<typeof LoadBalancingSection>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Calculated, set, lowered, read-only, on battery, low disk, older version, offline. */
export const EachState: Story = {};

/** Load balancing is off, so the subagent switch and the limit fields are absent. */
export const Off: Story = { args: { enabled: false } };
