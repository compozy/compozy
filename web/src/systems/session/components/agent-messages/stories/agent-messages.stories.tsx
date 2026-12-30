import type { ThreadMessage } from "@assistant-ui/react";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { fn } from "storybook/test";

import { Button, UIProvider } from "@compozy/ui";

import { AgentIdentityCatalogContext, type AgentIdentitySource } from "@/systems/agent";
import {
  ANSWER,
  LONG_MESSAGE,
  QUESTION,
  STORY_WORKSPACE_ID,
  at,
} from "@/systems/session/components/session-messages/stories/session-message-story-fixtures";
import { SubagentNavigationContext } from "@/systems/session/contexts/session-subagents-context-value";
import type { MessagesDrawerTarget } from "@/systems/session/contexts/session-window-drawer-store";
import {
  transcriptRowKey,
  type AgentMessageIndex,
  type AgentMessageItem,
  type AgentMessagePeer,
  type AgentMessageSection,
} from "@/systems/session/lib/agent-message-types";
import { SESSION_MESSAGE_PART_NAME } from "@/systems/session/lib/session-message-payload";
import { sessionDetailOptions } from "@/systems/session/lib/query-options";
import { SessionRuntimeRenderContext } from "@/systems/session/lib/session-runtime-render-context-value";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";

import { AgentMessageList } from "../agent-message-list";

const STORY_SESSION_ID = "sess-general-lead";
const EMPTY_DURABLE_IDS: ReadonlySet<string> = new Set();
const EMPTY_INTERACTIONS: ReadonlyMap<string, never> = new Map();
const onOpenSession = fn();
const onView = fn();
const onLoadOlder = fn();

const PEER_BILLING: AgentMessagePeer = {
  sessionId: "sess-7f3a2c11d09e4b58",
  workspaceId: STORY_WORKSPACE_ID,
  agentName: "billing",
  titleAtSend: "Refactor billing",
};

const PEER_REVIEWER: AgentMessagePeer = {
  sessionId: "sess-c03f9d61b2e84a07",
  workspaceId: STORY_WORKSPACE_ID,
  agentName: "reviewer",
  titleAtSend: "Billing reviewer",
};

const PEER_DOCS: AgentMessagePeer = {
  sessionId: "sess-91d0aa3c55e7b201",
  workspaceId: "ws_site",
  agentName: "docs",
  titleAtSend: "Docs sweep",
};

const STORY_AGENTS: readonly AgentIdentitySource[] = [
  {
    name: "general",
    label: "General",
    resolved_appearance: { version: 1, avatar: "icon", icon: "sparkles", color: "#8a8f98" },
  },
  {
    name: "billing",
    label: "Billing",
    resolved_appearance: {
      version: 1,
      avatar: "character",
      character: "robots/magnet",
      color: "#e8b04a",
    },
  },
  {
    name: "reviewer",
    label: "Reviewer",
    resolved_appearance: {
      version: 1,
      avatar: "character",
      character: "animals/owl",
      color: "#6898e8",
    },
  },
  {
    name: "docs",
    label: "Docs",
    resolved_appearance: {
      version: 1,
      avatar: "character",
      character: "animals/cat",
      color: "#63b98f",
    },
  },
];

const storyCatalog = () => STORY_AGENTS;

function makeMessage(
  id: string,
  role: "user" | "assistant" | "system",
  content: unknown[],
  custom?: Record<string, unknown>
): ThreadMessage {
  return {
    id,
    role,
    content,
    createdAt: new Date(at(0)),
    metadata: { custom: custom ?? {} },
  } as unknown as ThreadMessage;
}

function makeIndex(sections: readonly AgentMessageSection[]): AgentMessageIndex {
  const itemByKey = new Map<string, AgentMessageItem>();
  for (const section of sections) {
    for (const item of section.items) {
      itemByKey.set(item.key, item);
    }
  }
  return {
    marks: [],
    sections,
    markByAnchor: new Map(),
    hidden: new Set(),
    markOfItem: new Map(),
    itemByKey,
  };
}

function makeItem(
  overrides: Partial<AgentMessageItem> & Pick<AgentMessageItem, "key" | "row">
): AgentMessageItem {
  return {
    source: "received",
    direction: "in",
    verb: "tells",
    peers: [PEER_BILLING],
    timestampMs: at(0),
    answers: [],
    wait: null,
    interim: false,
    held: false,
    send: null,
    ...overrides,
  };
}

function makeQueryClient() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  });
  const seed = (peer: AgentMessagePeer) => {
    client.setQueryData(sessionDetailOptions(peer.workspaceId, peer.sessionId).queryKey, {
      ...primarySessionFixture,
      id: peer.sessionId,
      name: peer.titleAtSend ?? peer.sessionId,
      agent_name: peer.agentName ?? "claude",
      workspace_id: peer.workspaceId,
    });
  };
  seed(PEER_BILLING);
  seed(PEER_REVIEWER);
  seed(PEER_DOCS);
  return client;
}

function DrawerShell({ children, narrow = false }: { children: ReactNode; narrow?: boolean }) {
  const [client] = useState(makeQueryClient);
  return (
    <QueryClientProvider client={client}>
      <UIProvider>
        <AgentIdentityCatalogContext.Provider value={storyCatalog}>
          <SubagentNavigationContext.Provider value={{ openSession: onOpenSession }}>
            <SessionRuntimeRenderContext.Provider
              value={{
                durableMessageIds: EMPTY_DURABLE_IDS,
                expiredInteractions: EMPTY_INTERACTIONS,
                resolvedInteractions: EMPTY_INTERACTIONS,
                sessionId: STORY_SESSION_ID,
                workspaceId: STORY_WORKSPACE_ID,
              }}
            >
              <div
                className={
                  narrow
                    ? "h-[640px] w-[390px] border border-line bg-canvas"
                    : "h-[680px] w-[540px] border border-line bg-canvas"
                }
              >
                {children}
              </div>
            </SessionRuntimeRenderContext.Provider>
          </SubagentNavigationContext.Provider>
        </AgentIdentityCatalogContext.Provider>
      </UIProvider>
    </QueryClientProvider>
  );
}

const OP_MOMENT_MSG = makeMessage("m-op-1", "user", [
  { type: "text", text: "Coordinate the retry budget split before opening both PRs." },
]);
const AGENT_MOMENT_MSG = makeMessage("m-agent-1", "assistant", [
  {
    type: "text",
    id: "txt-agent-1",
    text: "Checking with Billing reviewer and Docs sweep now.",
    timestamp: new Date(at(2)).toISOString(),
  },
]);
const OPENING_MSG = makeMessage("m-open", "user", [{ type: "text", text: QUESTION }], {
  origin: {
    kind: "session",
    session_id: PEER_BILLING.sessionId,
    workspace_id: PEER_BILLING.workspaceId,
    agent_name: PEER_BILLING.agentName,
    title_at_send: PEER_BILLING.titleAtSend,
    notify_on_complete: true,
  },
});
const DOCS_MSG = makeMessage("m-docs", "user", [
  { type: "text", text: "I also noticed the billing docs mention a per-job cap of 5." },
]);
const ANSWER_QUOTED_MSG = makeMessage("m-ans", "assistant", [
  { type: "text", id: "txt-ans", text: ANSWER, timestamp: new Date(at(3)).toISOString() },
]);
const SENT_CONTEXT_MSG = makeMessage("m-sent-ctx", "assistant", [
  {
    type: "tool-call",
    toolCallId: "call-ctx",
    toolName: "compozy__session_prompt",
    args: { message: "Update the table once PR 2 lands so the docs match." },
  },
  {
    type: "data-compozy-session-message",
    data: {
      tool_call_id: "call-ctx",
      target_session_id: PEER_DOCS.sessionId,
      target_workspace_id: PEER_DOCS.workspaceId,
      state: "done",
    },
  },
]);
const SENT_FOLLOWUP_MSG = makeMessage("m-sent-2", "assistant", [
  {
    type: "tool-call",
    toolCallId: "call-2",
    toolName: "compozy__session_prompt",
    args: { message: "Keep the old section until the flag is removed." },
  },
  {
    type: "data-compozy-session-message",
    data: {
      tool_call_id: "call-2",
      target_session_id: PEER_DOCS.sessionId,
      target_workspace_id: PEER_DOCS.workspaceId,
      state: "done",
    },
  },
]);
const LONG_MSG = makeMessage("m-long", "user", [{ type: "text", text: LONG_MESSAGE }]);
const FILES_MSG = makeMessage(
  "m-files",
  "user",
  [
    { type: "text", text: "Attached the current retry config and notes." },
    {
      type: "data",
      name: "compozy-attachment",
      data: {
        id: "att-1",
        name: "billing.toml",
        mime_type: "text/plain",
        bytes: 812,
      },
    },
  ],
  {
    attachments: [{ id: "att-1", bytes: 812 }],
  }
);

const WAITING_MSG = makeMessage("m-wait", "assistant", [
  {
    type: "tool-call",
    toolCallId: "call-wait",
    toolName: "compozy__session_prompt",
    args: { message: "Does webhook retry share the same budget?" },
  },
  {
    type: "data",
    name: SESSION_MESSAGE_PART_NAME.replace(/^data-/, ""),
    data: {
      tool_call_id: "call-wait",
      target_session_id: PEER_REVIEWER.sessionId,
      target_workspace_id: PEER_REVIEWER.workspaceId,
      reply_watch_id: "rw-wait",
      state: "done",
    },
  },
]);

const FAILED_SEND_MSG = makeMessage("m-send-fail", "assistant", [
  {
    type: "tool-call",
    toolCallId: "call-fail",
    toolName: "compozy__session_prompt",
    args: { message: "Ping when the migration completes." },
    isError: true,
    result: { error: { message: "Target session is closed." } },
  },
  {
    type: "data-compozy-session-message",
    data: {
      tool_call_id: "call-fail",
      target_session_id: PEER_REVIEWER.sessionId,
      target_workspace_id: PEER_REVIEWER.workspaceId,
      state: "error",
    },
  },
]);

function replyMessage(id: string, outcome: string, text: string, truncated = false): ThreadMessage {
  return makeMessage(id, "system", [], {
    synthetic: {
      kind: "session_reply",
      wake_event_id: `rw-${id}`,
      child_session_id: PEER_REVIEWER.sessionId,
      child_workspace_id: PEER_REVIEWER.workspaceId,
      child_agent_name: PEER_REVIEWER.agentName,
      child_title: PEER_REVIEWER.titleAtSend,
      reason: outcome,
      summary: text,
      reply_truncated: truncated,
    },
  });
}

const CORE_MESSAGES: readonly ThreadMessage[] = [
  OPENING_MSG,
  OP_MOMENT_MSG,
  DOCS_MSG,
  AGENT_MOMENT_MSG,
  ANSWER_QUOTED_MSG,
  SENT_CONTEXT_MSG,
  SENT_FOLLOWUP_MSG,
  LONG_MSG,
  FILES_MSG,
];

const CORE_INDEX = makeIndex([
  {
    moment: null,
    items: [
      makeItem({
        key: "opening",
        source: "received",
        direction: "in",
        verb: "asks",
        peers: [PEER_BILLING],
        timestampMs: at(0),
        row: transcriptRowKey(OPENING_MSG.id, null),
      }),
    ],
  },
  {
    moment: { row: transcriptRowKey(OP_MOMENT_MSG.id, null), writer: "operator" },
    items: [
      makeItem({
        key: "docs-note",
        source: "received",
        direction: "in",
        verb: "tells",
        peers: [PEER_DOCS],
        timestampMs: at(1),
        row: transcriptRowKey(DOCS_MSG.id, null),
      }),
    ],
  },
  {
    moment: { row: transcriptRowKey(AGENT_MOMENT_MSG.id, "txt-agent-1"), writer: "agent" },
    items: [
      makeItem({
        key: "ans-quoted",
        source: "answer",
        direction: "out",
        verb: "answers",
        peers: [PEER_BILLING, PEER_DOCS],
        timestampMs: at(3),
        row: transcriptRowKey(ANSWER_QUOTED_MSG.id, "txt-ans"),
        answers: ["opening"],
      }),
      makeItem({
        key: "sent-ctx",
        source: "sent",
        direction: "out",
        verb: "tells",
        peers: [PEER_DOCS],
        timestampMs: at(4),
        row: transcriptRowKey(SENT_CONTEXT_MSG.id, "session-message:call-ctx"),
        send: "sent",
      }),
      makeItem({
        key: "sent-cont",
        source: "sent",
        direction: "out",
        verb: "tells",
        peers: [PEER_DOCS],
        timestampMs: at(5),
        row: transcriptRowKey(SENT_FOLLOWUP_MSG.id, "session-message:call-2"),
        send: "sent",
      }),
      makeItem({
        key: "long-body",
        source: "received",
        direction: "in",
        verb: "tells",
        peers: [PEER_BILLING],
        timestampMs: at(12),
        row: transcriptRowKey(LONG_MSG.id, null),
      }),
      makeItem({
        key: "files-msg",
        source: "received",
        direction: "in",
        verb: "tells",
        peers: [PEER_BILLING],
        timestampMs: at(14),
        row: transcriptRowKey(FILES_MSG.id, null),
      }),
    ],
  },
]);

function InteractiveDrawer({
  initialTarget,
  narrow = false,
  older = { available: false, loading: false, error: null, onLoad: onLoadOlder },
}: {
  initialTarget: MessagesDrawerTarget;
  narrow?: boolean;
  older?: { available: boolean; loading: boolean; error: Error | null; onLoad: () => void };
}) {
  const [target, setTarget] = useState<MessagesDrawerTarget>(initialTarget);
  return (
    <DrawerShell narrow={narrow}>
      <AgentMessageList
        index={CORE_INDEX}
        messages={CORE_MESSAGES}
        agentName="general"
        target={target}
        older={older}
        onTarget={setTarget}
        onView={onView}
      />
    </DrawerShell>
  );
}

function OutcomesStory() {
  const messages: readonly ThreadMessage[] = [
    WAITING_MSG,
    FAILED_SEND_MSG,
    replyMessage("m-rep-interim", "completed", "Checking webhook middleware first…"),
    replyMessage("m-rep-cut", "completed", ANSWER, true),
    replyMessage("m-rep-fail", "failed", "Provider error: rate limit exceeded (429)."),
    replyMessage("m-rep-cancel", "canceled", "Stopped after checking retry.go."),
    replyMessage("m-rep-drop", "dropped", ""),
    replyMessage("m-rep-exp", "expired", ""),
    replyMessage("m-rep-unk", "unknown", ""),
  ];
  const index = makeIndex([
    {
      moment: null,
      items: [
        makeItem({
          key: "waiting",
          source: "sent",
          direction: "out",
          verb: "asks",
          peers: [PEER_REVIEWER],
          timestampMs: at(0),
          row: transcriptRowKey(WAITING_MSG.id, "session-message:call-wait"),
          wait: "open",
          held: true,
          send: "sent",
        }),
        makeItem({
          key: "failed-send",
          source: "sent",
          direction: "out",
          verb: "tells",
          peers: [PEER_REVIEWER],
          timestampMs: at(1),
          row: transcriptRowKey(FAILED_SEND_MSG.id, "session-message:call-fail"),
          send: "failed",
        }),
        makeItem({
          key: "interim",
          source: "reply",
          direction: "in",
          verb: "answers",
          peers: [PEER_REVIEWER],
          timestampMs: at(2),
          row: transcriptRowKey("m-rep-interim", null),
          interim: true,
        }),
        makeItem({
          key: "cut-reply",
          source: "reply",
          direction: "in",
          verb: "answers",
          peers: [PEER_REVIEWER],
          timestampMs: at(3),
          row: transcriptRowKey("m-rep-cut", null),
        }),
        makeItem({
          key: "failed-reply",
          source: "reply",
          direction: "in",
          verb: "answers",
          peers: [PEER_REVIEWER],
          timestampMs: at(4),
          row: transcriptRowKey("m-rep-fail", null),
          wait: "failed",
        }),
        makeItem({
          key: "canceled-reply",
          source: "reply",
          direction: "in",
          verb: "answers",
          peers: [PEER_REVIEWER],
          timestampMs: at(5),
          row: transcriptRowKey("m-rep-cancel", null),
          wait: "canceled",
        }),
        makeItem({
          key: "dropped-reply",
          source: "reply",
          direction: "in",
          verb: "answers",
          peers: [PEER_REVIEWER],
          timestampMs: at(6),
          row: transcriptRowKey("m-rep-drop", null),
          wait: "dropped",
        }),
        makeItem({
          key: "expired-reply",
          source: "reply",
          direction: "in",
          verb: "answers",
          peers: [PEER_REVIEWER],
          timestampMs: at(7),
          row: transcriptRowKey("m-rep-exp", null),
          wait: "expired",
        }),
        makeItem({
          key: "unknown-reply",
          source: "reply",
          direction: "in",
          verb: "answers",
          peers: [PEER_REVIEWER],
          timestampMs: at(8),
          row: transcriptRowKey("m-rep-unk", null),
          wait: "unknown",
        }),
      ],
    },
  ]);
  const [target, setTarget] = useState<MessagesDrawerTarget>({ itemKey: "waiting", ring: false });
  return (
    <DrawerShell>
      <AgentMessageList
        index={index}
        messages={messages}
        agentName="general"
        target={target}
        older={{ available: false, loading: false, error: null, onLoad: onLoadOlder }}
        onTarget={setTarget}
        onView={onView}
      />
    </DrawerShell>
  );
}

function LiveAppendStory({ atEnd }: { atEnd: boolean }) {
  const [count, setCount] = useState(4);
  const messages: ThreadMessage[] = Array.from({ length: count }, (_, idx) =>
    makeMessage(`m-live-${idx}`, "user", [
      { type: "text", text: `Live update #${idx + 1} from Refactor billing.` },
    ])
  );
  const items: AgentMessageItem[] = messages.map((msg, idx) =>
    makeItem({
      key: `live-${idx}`,
      source: "received",
      direction: idx % 2 === 0 ? "in" : "out",
      verb: "tells",
      peers: [PEER_BILLING],
      timestampMs: at(idx * 5),
      row: transcriptRowKey(msg.id, null),
    })
  );
  const index = makeIndex([{ moment: null, items }]);
  const [target, setTarget] = useState<MessagesDrawerTarget>({
    itemKey: atEnd ? `live-${count - 1}` : "live-0",
    ring: false,
  });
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
          agentName="general"
          target={target}
          older={{ available: false, loading: false, error: null, onLoad: onLoadOlder }}
          onTarget={setTarget}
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
    <InteractiveDrawer
      initialTarget={{ itemKey: "opening", ring: false }}
      older={{ available: true, loading: false, error: null, onLoad: onLoadOlder }}
    />
  ),
};

/** Older history control: loading. */
export const OlderHistoryLoading: Story = {
  render: () => (
    <InteractiveDrawer
      initialTarget={{ itemKey: "opening", ring: false }}
      older={{ available: true, loading: true, error: null, onLoad: onLoadOlder }}
    />
  ),
};

/** Older history control: error with Try again. */
export const OlderHistoryError: Story = {
  render: () => (
    <InteractiveDrawer
      initialTarget={{ itemKey: "opening", ring: false }}
      older={{
        available: true,
        loading: false,
        error: new Error("Could not reach daemon."),
        onLoad: onLoadOlder,
      }}
    />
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
