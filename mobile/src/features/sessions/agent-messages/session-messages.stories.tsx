import * as m from "@compozy/i18n/messages/mobile_session";
import * as t from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-native";
import { useState } from "react";

import { DataSourceProvider } from "@/data/data-source-context";
import { createFixtureDataSource } from "@/data/fixture-data-source";
import { fixtureImageUri } from "@/data/fixture-image";
import { fixtureAgentTalkTranscript } from "@/data/fixture-transcript-events";
import { StackScreenFrame } from "@/gallery/screen-frames";

import { agentMessagesOf } from "../transcript/agent-messages";
import { SessionMessages, type SessionMessagesProps } from "./session-messages";

const noop = () => undefined;
const REF = { computerId: "cmp_studio", workspaceId: "ws_platform", sessionId: "ses_replay" };

const messages = fixtureAgentTalkTranscript.map(({ message }) => message);
const talk = agentMessagesOf(messages, { atStart: true, running: false });
const noTalk = agentMessagesOf([], { atStart: true, running: false });
const older = { available: false, loading: false, failed: false, onLoad: noop };

const firstOf = (mark: number) => talk.index.marks[mark]?.itemKeys[0] ?? "";

/** The fixture computer answers, so an always-on agent shows its name and its color. */
function Screen(props: SessionMessagesProps) {
  const locale = useLocale();
  const [source] = useState(() => createFixtureDataSource({ signedIn: true, latencyMs: 0 }));
  return (
    <DataSourceProvider value={source}>
      <StackScreenFrame
        title={t.transcript_messages_agent_drawer_title({ agent: props.self.label }, { locale })}
        back={m.mobile_session_title({}, { locale })}
      >
        <SessionMessages {...props} />
      </StackScreenFrame>
    </DataSourceProvider>
  );
}

const meta = {
  title: "Screens/Agent messages",
  component: Screen,
  args: {
    status: "ready",
    talk,
    messages,
    self: { session: REF, agentName: "claude", label: "Claude", ink: null },
    target: { itemKey: firstOf(0), ring: false },
    older,
    loadAttachment: async () => ({ uri: fixtureImageUri }),
    onOpenPeer: noop,
    onRetry: noop,
  },
  parameters: { gallery: "screen" },
} satisfies Meta<typeof Screen>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Conversation: Story = {};

/** A press on a face opens the conversation at one message and draws a ring around it. */
export const OpenedAtMessage: Story = {
  args: { target: { itemKey: firstOf(1), ring: true } },
};

export const OlderNotLoaded: Story = {
  args: { older: { ...older, available: true, failed: true } },
};

export const Empty: Story = { args: { talk: noTalk, messages: [] } };

export const Loading: Story = { args: { status: "loading" } };

export const ComputerDoesNotAnswer: Story = { args: { status: "unreachable" } };
