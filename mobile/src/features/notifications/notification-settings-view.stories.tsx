import type { Meta, StoryObj } from "@storybook/react-native";
import { useState } from "react";

import { createFixtureReminderSettings } from "@/data/fixture-reminder-settings";
import { fixtureComputers, fixtureComputersByStatus } from "@/data/fixtures";
import { DEFAULT_NOTIFICATION_PREFS } from "@/data/notifications";
import { StackScreenFrame } from "@/gallery/screen-frames";

import {
  NotificationSettingsView,
  type NotificationSettingsViewProps,
} from "./notification-settings-view";
import { changeComputer, changeKind } from "./notification-prefs";

const noop = () => undefined;

function InteractiveSettings(props: NotificationSettingsViewProps) {
  const [prefs, setPrefs] = useState(props.prefs);
  return (
    <NotificationSettingsView
      {...props}
      prefs={prefs}
      onKindChange={(kind, enabled) => setPrefs(changeKind(prefs, kind, enabled))}
      onComputerChange={(id, enabled) => setPrefs(changeComputer(prefs, id, enabled))}
    />
  );
}

const meta = {
  title: "Screens/Notification settings",
  component: NotificationSettingsView,
  args: {
    permission: "granted",
    prefs: DEFAULT_NOTIFICATION_PREFS,
    computers: {
      status: "ready",
      computers: fixtureComputers.map(({ computer, connection }) => ({
        ...computer,
        connected: connection.state === "connected",
      })),
    },
    reminders: createFixtureReminderSettings(),
    onAllow: noop,
    onOpenSystemSettings: noop,
    onKindChange: noop,
    onComputerChange: noop,
    onRetryComputers: noop,
  },
  parameters: { gallery: "screen" },
  decorators: [
    Story => (
      <StackScreenFrame title="Notifications" back="Settings">
        <Story />
      </StackScreenFrame>
    ),
  ],
  render: args => <InteractiveSettings {...args} />,
} satisfies Meta<typeof NotificationSettingsView>;

export default meta;
type Story = StoryObj<typeof meta>;

/** "Needs you" on and "Finished" off, as after the first sign-in. */
export const Default: Story = {};

export const FinishedOn: Story = {
  args: { prefs: { ...DEFAULT_NOTIFICATION_PREFS, finished: true } },
};

/** The agents send their own messages to this phone. */
export const AgentNoticesOn: Story = {
  args: { prefs: { ...DEFAULT_NOTIFICATION_PREFS, notices: true } },
};

export const ComputerMuted: Story = {
  args: {
    prefs: {
      ...DEFAULT_NOTIFICATION_PREFS,
      mutedComputers: fixtureComputers.slice(0, 1).map(({ computer }) => computer.id),
    },
  },
};

/** US-021.EC-1: the permission is off in the settings of the phone. */
export const BlockedBySystem: Story = { args: { permission: "denied" } };

export const NotAskedYet: Story = { args: { permission: "undetermined" } };

export const LoadingComputers: Story = { args: { computers: { status: "loading" } } };

export const ComputersUnavailable: Story = { args: { computers: { status: "error" } } };

export const NoComputers: Story = { args: { computers: { status: "ready", computers: [] } } };

export const SaveFailed: Story = { args: { saveFailed: true } };

export const ComputerOffline: Story = {
  args: {
    computers: {
      status: "ready",
      computers: [{ ...fixtureComputersByStatus.offline.computer, connected: false }],
    },
  },
};

export const PushOff: Story = {
  args: {
    computers: {
      status: "ready",
      computers: [{ ...fixtureComputersByStatus.online.computer, connected: true }],
    },
    reminders: createFixtureReminderSettings({
      pushEnabled: false,
      delays: ["15m", "4h"],
      quietHours: "22:00-08:00",
    }),
  },
};
