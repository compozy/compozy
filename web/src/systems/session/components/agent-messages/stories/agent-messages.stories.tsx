import type { Meta, StoryObj } from "@storybook/react-vite";
import { useLocale } from "@compozy/i18n/react";
import { QueryClientProvider } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { fn } from "storybook/test";

import { Button, UIProvider } from "@compozy/ui";

import { AgentIdentityCatalogContext } from "@/systems/agent";
import { STORY_WORKSPACE_ID } from "@/systems/session/components/session-messages/stories/session-message-story-fixtures";
import { SubagentNavigationContext } from "@/systems/session/contexts/session-subagents-context-value";
import type {
  MessagesDrawerTarget,
  MessagesDrawerTargetRequest,
} from "@/systems/session/contexts/session-window-drawer-store";
import { sessionMessageReplyIndex } from "@/systems/session/lib/session-message-replies";
import { SessionRuntimeRenderContext } from "@/systems/session/lib/session-runtime-render-context-value";
import { steerProvenanceForMessages } from "@/systems/session/lib/steer-provenance-cache";

import { AgentMessageList } from "../agent-message-list";
import {
  buildLiveAppendScene,
  CORE_INDEX,
  CORE_MESSAGES,
  EMPTY_DURABLE_IDS,
  EMPTY_INTERACTIONS,
  makeQueryClient,
  OUTCOMES_INDEX,
  OUTCOMES_MESSAGES,
  STORY_SESSION_ID,
  storyCatalog,
} from "./agent-messages-story-fixtures";

const onOpenSession = fn();
const onView = fn();
const onLoadOlder = fn();

const SUBAGENT_NAVIGATION_VALUE = { openSession: onOpenSession };
const RUNTIME_RENDER_VALUE = {
  durableMessageIds: EMPTY_DURABLE_IDS,
  expiredInteractions: EMPTY_INTERACTIONS,
  resolvedInteractions: EMPTY_INTERACTIONS,
  sessionId: STORY_SESSION_ID,
  workspaceId: STORY_WORKSPACE_ID,
};

const OLDER_NONE = { available: false, loading: false, error: null, onLoad: onLoadOlder };
const OLDER_IDLE = { available: true, loading: false, error: null, onLoad: onLoadOlder };
const OLDER_LOADING = { available: true, loading: true, error: null, onLoad: onLoadOlder };
const OLDER_ERROR = {
  available: true,
  loading: false,
  error: new Error("Could not reach daemon."),
  onLoad: onLoadOlder,
};

function DrawerShell({ children, narrow = false }: { children: ReactNode; narrow?: boolean }) {
  const [client] = useState(makeQueryClient);
  return (
    <QueryClientProvider client={client}>
      <UIProvider>
        <AgentIdentityCatalogContext value={storyCatalog}>
          <SubagentNavigationContext value={SUBAGENT_NAVIGATION_VALUE}>
            <SessionRuntimeRenderContext value={RUNTIME_RENDER_VALUE}>
              <div
                className={
                  narrow
                    ? "h-[640px] w-[390px] border border-line bg-canvas"
                    : "h-[680px] w-[540px] border border-line bg-canvas"
                }
              >
                {children}
              </div>
            </SessionRuntimeRenderContext>
          </SubagentNavigationContext>
        </AgentIdentityCatalogContext>
      </UIProvider>
    </QueryClientProvider>
  );
}

function InteractiveDrawer({
  initialTarget,
  narrow = false,
  older = OLDER_NONE,
}: {
  initialTarget: MessagesDrawerTargetRequest;
  narrow?: boolean;
  older?: { available: boolean; loading: boolean; error: Error | null; onLoad: () => void };
}) {
  const locale = useLocale();
  const [target, setTarget] = useState<MessagesDrawerTarget>({ ...initialTarget, seq: 1 });
  const replyIndex = sessionMessageReplyIndex(CORE_MESSAGES);
  const steerProvenance = steerProvenanceForMessages(CORE_MESSAGES, locale);
  const handleTarget = (next: MessagesDrawerTargetRequest) =>
    setTarget(previous => ({ ...next, seq: (previous.seq ?? 0) + 1 }));
  return (
    <DrawerShell narrow={narrow}>
      <AgentMessageList
        index={CORE_INDEX}
        messages={CORE_MESSAGES}
        replyIndex={replyIndex}
        steerProvenance={steerProvenance}
        agentName="general"
        target={target}
        older={older}
        onTarget={handleTarget}
        onView={onView}
      />
    </DrawerShell>
  );
}

function OutcomesStory() {
  const locale = useLocale();
  const [target, setTarget] = useState<MessagesDrawerTarget>({
    itemKey: "waiting",
    ring: false,
    seq: 1,
  });
  const replyIndex = sessionMessageReplyIndex(OUTCOMES_MESSAGES);
  const steerProvenance = steerProvenanceForMessages(OUTCOMES_MESSAGES, locale);
  const handleTarget = (next: MessagesDrawerTargetRequest) =>
    setTarget(previous => ({ ...next, seq: (previous.seq ?? 0) + 1 }));
  return (
    <DrawerShell>
      <AgentMessageList
        index={OUTCOMES_INDEX}
        messages={OUTCOMES_MESSAGES}
        replyIndex={replyIndex}
        steerProvenance={steerProvenance}
        agentName="general"
        target={target}
        older={OLDER_NONE}
        onTarget={handleTarget}
        onView={onView}
      />
    </DrawerShell>
  );
}

function LiveAppendStory({ atEnd }: { atEnd: boolean }) {
  const locale = useLocale();
  const [count, setCount] = useState(4);
  const { messages, index } = buildLiveAppendScene(count);
  const replyIndex = sessionMessageReplyIndex(messages);
  const steerProvenance = steerProvenanceForMessages(messages, locale);
  const [target, setTarget] = useState<MessagesDrawerTarget>({
    itemKey: atEnd ? `live-${count - 1}` : "live-0",
    ring: false,
    seq: 1,
  });
  const handleTarget = (next: MessagesDrawerTargetRequest) =>
    setTarget(previous => ({ ...next, seq: (previous.seq ?? 0) + 1 }));
  return (
    <div className="flex flex-col gap-3 p-4">
      <div>
        <Button type="button" size="xs" variant="neutral" onClick={() => setCount(c => c + 1)}>
          Append message
        </Button>
      </div>
      <DrawerShell>
        <AgentMessageList
          index={index}
          messages={messages}
          replyIndex={replyIndex}
          steerProvenance={steerProvenance}
          agentName="general"
          target={target}
          older={OLDER_NONE}
          onTarget={handleTarget}
          onView={onView}
        />
      </DrawerShell>
    </div>
  );
}

const meta: Meta = {
  title: "systems/session/components/agent-messages/AgentMessageList",
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Conversation inside the messages drawer (`_uiux.md` S2): neutral chat bubbles, 28 px agent faces, sticky conversation moments, question boxes and inferred context lines, outcomes, attachments and older-history loading.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Opening message first, several agents, several readers, quoted question, context line, continuation, long body and files. */
export const OpenedByNumber: Story = {
  render: () => <InteractiveDrawer initialTarget={{ itemKey: "opening", ring: false }} />,
};

/** Opened by face: lands centered and rings the first message of that session. */
export const OpenedByFace: Story = {
  render: () => <InteractiveDrawer initialTarget={{ itemKey: "docs-note", ring: true }} />,
};

/** Waiting, held, failed send, interim reply, cut reply, and every reply outcome. */
export const OutcomesAndStates: Story = {
  render: () => <OutcomesStory />,
};

/** Older history control: idle. */
export const OlderHistoryIdle: Story = {
  render: () => (
    <InteractiveDrawer initialTarget={{ itemKey: "opening", ring: false }} older={OLDER_IDLE} />
  ),
};

/** Older history control: loading. */
export const OlderHistoryLoading: Story = {
  render: () => (
    <InteractiveDrawer initialTarget={{ itemKey: "opening", ring: false }} older={OLDER_LOADING} />
  ),
};

/** Older history control: error with Try again. */
export const OlderHistoryError: Story = {
  render: () => (
    <InteractiveDrawer initialTarget={{ itemKey: "opening", ring: false }} older={OLDER_ERROR} />
  ),
};

/** Live updates while reading at the end (follows new arrivals). */
export const LiveAtEnd: Story = {
  render: () => <LiveAppendStory atEnd />,
};

/** Live updates while reading above (stays still). */
export const LiveWhileReadingAbove: Story = {
  render: () => <LiveAppendStory atEnd={false} />,
};

/** Phone / narrow window (390 px). */
export const NarrowWindow: Story = {
  render: () => <InteractiveDrawer initialTarget={{ itemKey: "ans-quoted", ring: true }} narrow />,
};
