import type { Meta, StoryObj } from "@storybook/react-native";
import { useState } from "react";

import { createFixtureNeedsYou } from "@/data/fixture-needs-you";
import { fixtureSession } from "@/data/fixtures";
import {
  fixtureHome,
  fixtureNeedsYou,
  fixtureNeedsYouAcrossComputers,
  fixtureStudio,
  needsYouComputer,
} from "@/data/needs-you-fixtures";
import { TabScreenFrame } from "@/gallery/screen-frames";

import { NeedsYouStoreProvider, useAnswerActions, useNeedsYouQueue } from "./needs-you-context";
import { NeedsYouList, type NeedsYouListProps } from "./needs-you-list";
import { NeedsYouStore } from "./needs-you-store";
import { OTHER_DEVICE, answeredHere, storyList, waitingCount } from "./story-entries";

const noop = () => undefined;
const nothing = [needsYouComputer(fixtureStudio)];

function Framed(props: NeedsYouListProps) {
  return (
    <TabScreenFrame
      title="Needs you"
      tab="needs-you"
      needsYouCount={waitingCount(props.state.entries)}
    >
      <NeedsYouList {...props} />
    </TabScreenFrame>
  );
}

const meta = {
  title: "Screens/Needs you",
  component: Framed,
  args: {
    state: storyList(fixtureNeedsYou),
    onRefresh: noop,
    onDecide: noop,
    onAnswer: noop,
    onOpenSession: noop,
  },
  parameters: { gallery: "screen" },
} satisfies Meta<typeof Framed>;

export default meta;
type Story = StoryObj<typeof meta>;

/** One computer has requests and one is offline. */
export const OneComputerOffline: Story = {};

export const SeveralComputers: Story = {
  args: { state: storyList(fixtureNeedsYouAcrossComputers) },
};

const [first, ...rest] = storyList(fixtureNeedsYou).entries;

/** The answered request stays until the screen closes. */
export const OneAnswered: Story = {
  args: {
    state: storyList(fixtureNeedsYou, {
      entries: first ? [{ ...first, phase: answeredHere("allow-once") }, ...rest] : rest,
    }),
  },
};

export const NothingNeedsYou: Story = { args: { state: storyList(nothing) } };

export const NothingAndOneOffline: Story = {
  args: { state: storyList([...nothing, needsYouComputer(fixtureHome)]) },
};

/** The computer is online, but its last read failed. */
export const OneComputerUnread: Story = {
  args: {
    state: storyList(fixtureNeedsYou.slice(0, 1).map(entry => ({ ...entry, stale: true }))),
  },
};

export const Loading: Story = { args: { state: storyList([], { status: "loading" }) } };

export const CannotLoad: Story = { args: { state: storyList([], { status: "error" }) } };

export const LastKnownRequests: Story = {
  args: { state: storyList(fixtureNeedsYou, { stale: true }) },
};

/**
 * The real queue over in-memory computers: answers apply, and the badge goes down. Another
 * device answers the question about the Pix QR code first.
 */
function LiveQueue() {
  const [store] = useState(
    () =>
      new NeedsYouStore({
        selfDeviceId: fixtureSession.deviceId,
        api: createFixtureNeedsYou(fixtureNeedsYou, {
          deviceId: fixtureSession.deviceId,
          onAnswer: target =>
            target.requestId === "req_choices"
              ? {
                  outcome: "already-resolved",
                  resolved_by: OTHER_DEVICE,
                  resolved_answer: "Above the amount",
                }
              : undefined,
        }),
      })
  );
  return (
    <NeedsYouStoreProvider store={store} confirm={passCheck}>
      <LiveList />
    </NeedsYouStoreProvider>
  );
}

const passCheck = async () => true;

function LiveList() {
  const { snapshot, refreshing, refresh } = useNeedsYouQueue();
  const { decide, answer, setDraft } = useAnswerActions();
  return (
    <Framed
      state={snapshot}
      refreshing={refreshing}
      onRefresh={() => void refresh()}
      onDecide={(entry, decision) => void decide(entry, decision)}
      onAnswer={(entry, value) => void answer(entry, value)}
      onDraft={setDraft}
    />
  );
}

export const TryIt: Story = { render: () => <LiveQueue /> };
