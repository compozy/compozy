import type { Meta, StoryObj } from "@storybook/react-native";

import {
  FIXTURE_NOW,
  fixtureComputers,
  fixtureComputersByStatus,
  fixtureSession,
} from "@/data/fixtures";
import { fixtureHomeSessions, fixtureStudioSessions } from "@/data/fixture-sessions";
import type { SessionSummary } from "@/data/sessions";
import type { ComputerSnapshot } from "@/data/types";
import { TabScreenFrame } from "@/gallery/screen-frames";

import { computerActivity } from "./computer-activity";
import { ComputersList, type ComputersListState } from "./computers-list";

const noop = () => undefined;

const ready = (...snapshots: ComputerSnapshot[]): ComputersListState => ({
  status: "ready",
  snapshots,
});

const { online, offline } = fixtureComputersByStatus;

const activity = (
  studioSessions: SessionSummary[] = fixtureStudioSessions,
  options: { nextCursor?: string } = {}
) =>
  computerActivity([
    {
      computer: online,
      sessions: studioSessions,
      live: true,
      loaded: true,
      nextCursor: options.nextCursor ?? null,
    },
    {
      computer: offline,
      sessions: fixtureHomeSessions,
      live: false,
      loaded: true,
      nextCursor: null,
    },
  ]);

const meta = {
  title: "Screens/Computers",
  component: ComputersList,
  args: {
    state: ready(...fixtureComputers),
    activity: activity(),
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

export const TypicalAccount: Story = {};

export const EveryStatus: Story = {
  args: { state: ready(...Object.values(fixtureComputersByStatus)) },
};

export const Online: Story = { args: { state: ready(online) } };

/** Nothing works and nothing waits, so the card shows the number of sessions. */
export const OnlineIdle: Story = {
  args: {
    state: ready(online),
    activity: activity(fixtureStudioSessions.filter(session => session.badge === "done")),
  },
};

/** The phone loaded one page of a longer list, so the number is a minimum. */
export const OnlineManySessions: Story = {
  args: {
    state: ready(online),
    activity: activity(
      fixtureStudioSessions.filter(session => session.badge === "done"),
      { nextCursor: "page-2" }
    ),
  },
};

export const OnlineNoSessions: Story = {
  args: { state: ready(online), activity: activity([]) },
};

export const LoadingSessions: Story = {
  args: { state: ready(online, offline), activity: null },
};

export const LongName: Story = {
  args: {
    state: ready({
      ...online,
      computer: { ...online.computer, name: "Maya's 16-inch MacBook Pro in the Lisbon studio" },
    }),
  },
};

export const Connecting: Story = { args: { state: ready(fixtureComputersByStatus.connecting) } };

export const Offline: Story = { args: { state: ready(offline) } };

export const PhoneAccessOff: Story = {
  args: { state: ready(fixtureComputersByStatus.phoneAccessOff) },
};

export const PhoneAccessNotAllowed: Story = {
  args: { state: ready(fixtureComputersByStatus.notAllowed) },
};

export const NeedsPro: Story = { args: { state: ready(fixtureComputersByStatus.needsPro) } };

export const NeedsUpdate: Story = { args: { state: ready(fixtureComputersByStatus.needsUpdate) } };

export const WaitingForApproval: Story = {
  args: { state: ready(fixtureComputersByStatus.waitingForApproval) },
};

export const ApprovalDenied: Story = {
  args: { state: ready(fixtureComputersByStatus.approvalDenied) },
};

export const ApprovalExpired: Story = {
  args: { state: ready(fixtureComputersByStatus.approvalExpired) },
};

export const AccessNotConfirmed: Story = {
  args: { state: ready(fixtureComputersByStatus.accessUnconfirmed) },
};

export const Retrying: Story = {
  args: {
    state: ready(fixtureComputersByStatus.accessUnconfirmed),
    retryingId: fixtureComputersByStatus.accessUnconfirmed.computer.id,
  },
};

export const CannotVerify: Story = {
  args: { state: ready(fixtureComputersByStatus.cannotVerify) },
};

export const CannotConnect: Story = {
  args: { state: ready(fixtureComputersByStatus.cannotConnect) },
};

export const PhoneAccessStarting: Story = {
  args: { state: ready(fixtureComputersByStatus.routeStarting) },
};

export const PhoneAccessFailed: Story = {
  args: { state: ready(fixtureComputersByStatus.routeFailed) },
};

export const Loading: Story = { args: { state: { status: "loading" } } };

export const LoadFailed: Story = { args: { state: { status: "error" } } };

export const LastUpdateFailed: Story = {
  args: { state: { status: "ready", snapshots: fixtureComputers, stale: true } },
};
