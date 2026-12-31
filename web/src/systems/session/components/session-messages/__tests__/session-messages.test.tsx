import type { ThreadMessage } from "@assistant-ui/react";
import { memo, type ReactNode } from "react";
import { CLARIFY_EVENT_TYPE } from "@compozy/client-core";
import {
  AA_TEXT_CONTRAST,
  IDENTITY_SURFACE_VALUES,
  contrastRatio,
  formatHexColor,
  mixColors,
  parseHexColor,
} from "@compozy/client-core/identity";
import { LocaleProvider } from "@compozy/i18n/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, renderHook, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { TooltipProvider, UIProvider } from "@compozy/ui";

import { createAgentMessageRows } from "@/components/assistant-ui/agent-message-rows";
import * as sessionTimelineLogicModule from "@/components/assistant-ui/session-timeline.logic";
import {
  deriveSessionRows,
  deriveSessionRowsForIndex,
} from "@/components/assistant-ui/session-timeline.logic";
import { firstFindRange } from "@/components/assistant-ui/session-find-ranges";
import { useAgentMessageIndex } from "@/components/assistant-ui/hooks/use-agent-message-index";
import {
  TimelineMessageIdContext,
  agentMessagePartsOf,
  assistantDataPartMarkRole,
} from "@/components/assistant-ui/session-agent-message-parts";
import { assistantMessagePlacement } from "@/components/assistant-ui/session-assistant-message.logic";
import { SessionSteerReceipt } from "@/components/assistant-ui/session-steer-receipt";
import { SessionThread } from "@/components/assistant-ui/session-thread";
import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { computersListOptions } from "@/systems/computers";
import { DEFAULT_COMPUTERS_LIST } from "@/systems/computers/mocks/handlers";
import { SessionChatRuntimeProvider } from "@/systems/session/components/session-chat-runtime-provider";
import {
  AgentMessageIndexContext,
  AgentMessagesDrawerContext,
} from "@/systems/session/contexts/agent-messages-context-value";
import {
  sessionWindowDrawerLogic,
  type MessagesDrawerTarget,
} from "@/systems/session/contexts/session-window-drawer-store";
import type {
  AgentMessageIndex,
  AgentMessageItem,
  AgentMessageMark as AgentMessageMarkModel,
  AgentMessagePeer,
  AgentMessageSection,
} from "@/systems/session/lib/agent-message-types";
import * as agentMessageContentModule from "@/systems/session/lib/agent-message-content";
import {
  indexMessagesById,
  resolveAgentMessageContent,
  resolveAgentMomentContent,
} from "@/systems/session/lib/agent-message-content";
import type { SessionPeerAddress } from "@/systems/session/lib/session-peer-computer";
import { SubagentNavigationContext } from "@/systems/session/contexts/session-subagents-context-value";
import { sameAgentMessageIndex } from "@/systems/session/lib/agent-message-equality";
import {
  agentMessageIndex,
  agentMessageSourcesById,
  contextOf,
  itemOfRow,
  parseTranscriptRowKey,
  talkOfTurn,
  transcriptRowKey,
  type AgentMessageSourceMessage,
} from "@/systems/session/lib/agent-message-index";
import { sessionDetailOptions, sessionOwnerKeys } from "@/systems/session/lib/query-options";
import { SessionRuntimeRenderContext } from "@/systems/session/lib/session-runtime-render-context-value";
import { sentReplies, sentReplyRecipients } from "@/systems/session/lib/session-sent-replies";
import { toReadonlyThreadMessages } from "@/systems/session/lib/session-thread-repository";
import { SessionTranscriptThreadProvider } from "@/systems/session/lib/session-transcript-thread-context";
import { steerProvenanceForMessages } from "@/systems/session/lib/steer-provenance-cache";
import {
  PROMPT_STEERED_MARKER,
  PROMPT_SUPERSEDED_MARKER,
} from "@/systems/session/lib/steer-marker";
import { SteerProvenanceProvider } from "@/systems/session/lib/steer-provenance-context";
import { toTimelineParts } from "@/systems/session/lib/timeline-message-parts";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import type { SessionMessage } from "@/systems/session/types";
import {
  extensionMessageSource,
  isOperatorPrompt,
  sessionMessageOriginFromPayload,
  sessionMessageOrigin,
  sessionMonitorWakeMeta,
  sessionReplyMeta,
  sessionSentMessagePart,
} from "@/systems/session/lib/session-message-payload";
import type { QueuedPrompt } from "@/systems/session/lib/queued-prompt";
import {
  sameInboundGroups,
  sessionInboundGroups,
} from "@/systems/session/lib/session-message-groups";
import {
  sessionMessageReplyIndex,
  sessionReplyKey,
  sessionReplyTargetMessageId,
} from "@/systems/session/lib/session-message-replies";

import { agentMessageWriterInk } from "../../agent-messages/agent-message-ink";
import { AgentMessageList } from "../../agent-messages/agent-message-list";
import { AgentMessageMark, AgentMessageMarkView } from "../../agent-messages/agent-message-mark";
import { buildAgentMessageDrawerRows } from "../../agent-messages/agent-message-rows";
import { findRangeScrollTop } from "../../agent-messages/hooks/agent-message-list-dom";
import { SessionQueueEntryRow } from "../../session-queue-strip-row";
import { SessionMessageCard } from "../session-message-card";
import type { SessionMessageParty } from "../session-message-party";
import { SessionReplyCard } from "../session-reply-card";
import { resolveSessionReplyBody } from "../session-reply-outcome";
import { SessionSentCard, type SessionSentCardProps } from "../session-sent-card";
import { sessionPartyMark } from "../session-message-party";
import { useSessionLabel } from "../use-session-label";
import { useSessionMessageOpen } from "../use-session-message-open";
import { useSessionSentTarget } from "@/systems/session/hooks/use-session-sent-target";
import { marketingProfileFixture } from "@/systems/profiles/mocks";
import {
  AgentIdentityCatalogContext,
  AgentIdentityScopeContext,
} from "@/systems/agent/lib/agent-identity-context";
import { agentInstanceFixture } from "@/systems/agent/mocks";
import type { AgentInstancePayload } from "@/systems/agent";

const INSTANCE_AGENT = "triage";
const alwaysOn = vi.hoisted(() => ({ instances: [] as AgentInstancePayload[] }));
vi.mock("@/systems/agent/adapters/agent-instance-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/agent/adapters/agent-instance-api")>()),
  fetchAgentInstances: async () => ({ instances: alwaysOn.instances, capacity: {} }),
}));

// Suite: session message surfaces (`_uiux.md` S1–S4; UT-061..064, UT-066, UT-067).
// Invariant: the daemon's typed origin / synthetic / part facts map to one view model, and the
// cards render the sender or target, its link, the mode and reply chips, the outcome and the
// reply state from it; a deleted session reads "a deleted session" with no link; a session
// message queued for this session offers Steer and Remove, never Edit; `in_reply_to` resolves to
// the loaded original and consecutive inbound messages group per sender (#760). A token of
// another message changes neither of the two lookups, so it wakes no card. A sender on another
// computer reads and opens there with the computer named (US-005); a computer that this app does
// not know and a device keep the recorded title, start no session read and have no link.
// Owning layer: session-messages components and their adapter (props in, callbacks out). Canonical suite: this file (`_tests.md`).
// Boundary IN: session detail / workspace detail reads (fetch). Boundary OUT: openSession.

const WS = "ws_alpha";
const SENDER_ID = "sess-7f3a2c11d09e4b58";

const sender: SessionMessageParty = {
  sessionId: SENDER_ID,
  workspaceId: WS,
  title: "Refactor billing",
  agentName: "claude",
};

const target: SessionMessageParty = {
  sessionId: "sess-c03f9d61b2e84a07",
  workspaceId: WS,
  title: "Billing reviewer",
  agentName: "codex",
};

const AT = Date.parse("2026-10-09T22:30:00.000Z");

function sessionDetail(id: string, name: string, agent = "claude") {
  return { session: { ...primarySessionFixture, id, name, agent_name: agent, workspace_id: WS } };
}

/** Routes the detail reads the labels make; any other session answers 404 (deleted). */
function stubDetailReads(sessions: Record<string, ReturnType<typeof sessionDetail>>) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const url = new URL(input instanceof Request ? input.url : String(input), "http://x");
      const workspace = /^\/api\/workspaces\/([^/]+)$/.exec(url.pathname);
      if (workspace) {
        return Response.json({ workspace: { id: workspace[1], name: "compozy-site" } });
      }
      const id = /\/sessions\/([^/]+)$/.exec(url.pathname)?.[1] ?? "";
      const session = sessions[id];
      return session
        ? Response.json(session)
        : Response.json(
            { error: `Session not found: ${id}`, code: "session_not_found" },
            { status: 404 }
          );
    })
  );
}

/** The sender on the computer of this transcript. */
const PEER = { sessionId: SENDER_ID };
const STUDIO_ID = "cmp_studio";
const LOCAL_ID = "cmp_local";

/** The registry knows this computer and Mac Studio. Records every session read by its path. */
function stubComputerReads() {
  const sessionReads: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const { pathname } = new URL(
        input instanceof Request ? input.url : String(input),
        "http://x"
      );
      if (pathname === "/api/computers") {
        return Response.json({
          computers: DEFAULT_COMPUTERS_LIST.computers.map(computer => ({
            ...computer,
            id: STUDIO_ID,
            name: "Mac Studio",
          })),
          local: { ...DEFAULT_COMPUTERS_LIST.local, id: LOCAL_ID, name: "MacBook Pro" },
        });
      }
      if (pathname.includes("/sessions/")) {
        sessionReads.push(pathname);
        if (pathname.endsWith(`/sessions/${SENDER_ID}`)) {
          return Response.json(sessionDetail(SENDER_ID, "Billing on the studio"));
        }
      }
      return Response.json({ error: "Not found" }, { status: 404 });
    })
  );
  return sessionReads;
}

function wrapper({ children }: { children: ReactNode }) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return (
    <QueryClientProvider client={client}>
      <UIProvider>{children}</UIProvider>
    </QueryClientProvider>
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("session message payload adapter", () => {
  it("Should distinguish verified notices, peer prompts and operator-confirmed actions", () => {
    expect(
      extensionMessageSource({ origin: { kind: "extension", provenance: "extension:swarm" } })
    ).toBe("Swarm");
    expect(
      extensionMessageSource({ origin: { kind: "extension", provenance: "extension:reports" } })
    ).toBe("reports");
    expect(extensionMessageSource({ origin: { kind: "extension" } })).toBe("Extension");
    const origin = { kind: "extension", provenance: `extension:sha256:${"a".repeat(64)}` };
    expect(extensionMessageSource({ origin })).toBe("Extension");
    expect(extensionMessageSource({ custom: { origin } })).toBe("Extension");
    expect(isOperatorPrompt({ message_id: "swarm:notice:1" })).toBe(true);
    expect(isOperatorPrompt({ origin: { kind: "component", provenance: "component:123" } })).toBe(
      true
    );
    expect(isOperatorPrompt({ origin: { kind: "session" } })).toBe(false);
    expect(isOperatorPrompt({ synthetic: { kind: "monitor" } })).toBe(false);
  });

  it("Should read a session origin and ignore every other origin kind", () => {
    const origin = {
      kind: "session",
      session_id: SENDER_ID,
      workspace_id: WS,
      agent_name: "claude",
      title_at_send: "Refactor billing",
      hop: 1,
      notify_on_complete: true,
      reply_watch_id: "rw-6e2d81a0",
    };
    expect(sessionMessageOrigin({ custom: { origin } })).toEqual({
      sessionId: SENDER_ID,
      workspaceId: WS,
      agentName: "claude",
      titleAtSend: "Refactor billing",
      hop: 1,
      notifyOnComplete: true,
      replyWatchId: "rw-6e2d81a0",
    });
    expect(
      sessionMessageOrigin({ custom: { origin: { ...origin, in_reply_to: " msg-ask-1 " } } })
        ?.inReplyTo
    ).toBe("msg-ask-1");
    const remote = { ...origin, computer_id: STUDIO_ID, computer_name: " Mac Studio " };
    expect(sessionMessageOrigin({ custom: { origin: remote } })).toMatchObject({
      computerId: STUDIO_ID,
      computerName: "Mac Studio",
    });
    expect(
      sessionMessageOrigin({ custom: { origin: { ...remote, profile_id: "prof-review" } } })
        ?.profileId
    ).toBe("prof-review");
    expect(sessionMessageOriginFromPayload(remote)).toEqual(
      sessionMessageOrigin({ custom: { origin: remote } })
    );
    expect(sessionMessageOrigin({ custom: { origin: { ...origin, kind: "goal" } } })).toBeNull();
    expect(sessionMessageOrigin({ custom: { turn_id: "turn-1" } })).toBeNull();
    expect(sessionMessageOriginFromPayload(origin)?.sessionId).toBe(SENDER_ID);
    expect(sessionMessageOriginFromPayload(null)).toBeNull();
  });

  it("Should keep remote senders with equal session IDs separate and retain the reply address", () => {
    const sender = {
      sender_session_id: SENDER_ID,
      sender_workspace_id: WS,
      sender_title: "Reviewer",
      sender_agent_name: "review",
      interim: false,
    };
    const remote = { ...sender, sender_computer_id: "cmp-a", sender_computer_name: "Office" };
    expect(sentReplyRecipients([sender, remote, { ...remote, interim: true }])).toEqual([
      sender,
      { ...remote, interim: true },
    ]);
    expect(
      sessionReplyMeta({
        custom: {
          synthetic: {
            kind: "session_reply",
            wake_event_id: "watch",
            child_session_id: SENDER_ID,
            child_computer_id: "cmp-a",
            child_computer_name: "Office",
            child_title: "Reviewer",
            child_agent_name: "review",
          },
        },
      })
    ).toMatchObject({
      computerId: "cmp-a",
      computerName: "Office",
      targetTitle: "Reviewer",
      targetAgentName: "review",
    });
    expect(
      sessionSentMessagePart("data-compozy-session-message", {
        tool_call_id: "call",
        target_session_id: SENDER_ID,
        target_computer: "Office",
      })
    ).toMatchObject({ targetComputer: "Office" });
    expect(
      sessionSentMessagePart("data-compozy-session-message", {
        tool_call_id: "call",
        target_session_id: SENDER_ID,
        target_computer: "Office",
        target_computer_id: "cmp-a",
        target_computer_name: "Office",
      })
    ).toMatchObject({ targetComputerId: "cmp-a", targetComputerName: "Office" });
  });

  it("Should read only session_reply wakes and fold an unknown reason to unknown (UT-066)", () => {
    const synthetic = {
      kind: "session_reply",
      wake_event_id: "rw-6e2d81a0",
      child_session_id: target.sessionId,
      child_workspace_id: WS,
      child_agent_name: "codex",
      reason: "completed",
      summary: " Per job, one shared counter. ",
      reply_truncated: true,
      hop: 1,
    };
    expect(sessionReplyMeta({ custom: { synthetic } })).toEqual({
      watchId: "rw-6e2d81a0",
      targetSessionId: target.sessionId,
      targetWorkspaceId: WS,
      targetAgentName: "codex",
      outcome: "completed",
      text: "Per job, one shared counter.",
      truncated: true,
    });
    expect(
      sessionReplyMeta({ custom: { synthetic: { ...synthetic, reason: "exploded" } } })?.outcome
    ).toBe("unknown");
    // A watch its TTL released before the target answered (#760).
    expect(
      sessionReplyMeta({ custom: { synthetic: { ...synthetic, reason: "expired" } } })?.outcome
    ).toBe("expired");
    expect(
      sessionReplyMeta({ custom: { synthetic: { ...synthetic, kind: "subagent_wake" } } })
    ).toBeNull();
    expect(sessionReplyMeta({ custom: { synthetic: { reason: "completed" } } })).toBeNull();
  });

  it("Should read only monitor wakes and fold an unknown monitor reason to unknown", () => {
    const synthetic = {
      kind: "monitor",
      wake_event_id: "mon-0123456789ab",
      reason: "monitor_exit",
      summary: " Release workflow publishes v0.3.0 ",
    };
    expect(sessionMonitorWakeMeta({ custom: { synthetic } })).toEqual({
      monitorId: "mon-0123456789ab",
      description: "Release workflow publishes v0.3.0",
      reason: "exit",
    });
    expect(
      sessionMonitorWakeMeta({
        custom: { synthetic: { ...synthetic, reason: "monitor_timer_elapsed" } },
      })?.reason
    ).toBe("timer_elapsed");
    expect(
      sessionMonitorWakeMeta({
        custom: { synthetic: { ...synthetic, reason: "monitor_pull_request_merged" } },
      })?.reason
    ).toBe("pull_request_merged");
    expect(
      sessionMonitorWakeMeta({
        custom: { synthetic: { ...synthetic, reason: "monitor_exploded" } },
      })?.reason
    ).toBe("unknown");
    expect(
      sessionMonitorWakeMeta({ custom: { synthetic: { ...synthetic, kind: "session_reply" } } })
    ).toBeNull();
    expect(sessionMonitorWakeMeta({ custom: { synthetic: { kind: "monitor" } } })).toBeNull();
  });

  it("Should map the sent part's mode and call state and match replies by watch id (UT-067)", () => {
    const part = sessionSentMessagePart("data-compozy-session-message", {
      tool_call_id: "call-1",
      target_session_id: target.sessionId,
      target_workspace_id: WS,
      message_id: "msg-retry-q",
      mode: "steer",
      delivery: "interrupt_then_prompt",
      reply_watch_id: "rw-6e2d81a0",
      state: "error",
    });
    expect(part).toMatchObject({ toolCallId: "call-1", mode: "steer", state: "failed" });
    expect(part?.inReplyTo).toBeUndefined();
    expect(
      sessionSentMessagePart("data-compozy-session-message", {
        tool_call_id: "call-2",
        target_session_id: target.sessionId,
        in_reply_to: "msg-ask-1",
        state: "done",
      })?.inReplyTo
    ).toBe("msg-ask-1");
    const state = (raw: string) =>
      sessionSentMessagePart("data-compozy-session-message", {
        tool_call_id: "call-1",
        target_session_id: target.sessionId,
        state: raw,
      })?.state;
    expect([state("running"), state("done"), state("error")]).toEqual([
      "sending",
      "sent",
      "failed",
    ]);
    // The chip follows the daemon's delivery, not the requested mode (m-4).
    const mode = (requested: string, delivery?: string, steerDelivery?: string) =>
      sessionSentMessagePart("data-compozy-session-message", {
        tool_call_id: "call-1",
        target_session_id: target.sessionId,
        mode: requested,
        ...(delivery ? { delivery } : {}),
        ...(steerDelivery ? { steer_delivery: steerDelivery } : {}),
        state: "done",
      })?.mode;
    expect([
      mode("steer", "interrupt_then_prompt"),
      mode("interrupt", "interrupt_then_prompt"),
      mode("steer", "direct"),
      mode("interrupt", "direct"),
      mode("queue", "after_turn"),
      mode("steer"),
      mode("steer", "interrupt_then_prompt", "interrupt_fallback"),
    ]).toEqual(["steer", "interrupt", "queue", "queue", "queue", "queue", "interrupt"]);
    expect(sessionSentMessagePart("data-compozy-subagent", { target_session_id: "x" })).toBeNull();

    const reply = (watch: string, reason: string) => ({
      role: "system",
      metadata: {
        custom: {
          synthetic: {
            kind: "session_reply",
            wake_event_id: watch,
            child_session_id: target.sessionId,
            reason,
          },
        },
      },
    });
    const { outcomes } = sessionMessageReplyIndex([
      { role: "user", metadata: {} },
      reply("rw-a", "completed"),
      reply("rw-b", "dropped"),
    ]);
    expect(outcomes.get("rw-a")).toBe("completed");
    expect(outcomes.get("rw-b")).toBe("dropped");
    expect(outcomes.get("rw-c")).toBeUndefined();
  });
});

describe("session message replies (#760)", () => {
  const inbound = (id: string, inReplyTo?: string) => ({
    id,
    role: "user",
    metadata: {
      custom: {
        origin: {
          kind: "session",
          session_id: SENDER_ID,
          workspace_id: WS,
          hop: 1,
          ...(inReplyTo ? { in_reply_to: inReplyTo } : {}),
        },
      },
    },
  });
  const sent = (id: string, messageId: string, target = SENDER_ID) => ({
    id,
    role: "assistant",
    content: [
      {
        type: "data",
        name: "compozy-session-message",
        data: { tool_call_id: `call-${id}`, target_session_id: target, message_id: messageId },
      },
    ],
  });

  it("Should resolve in_reply_to to this session's Sent card or the received prompt", () => {
    const index = sessionMessageReplyIndex([
      sent("turn-ask", "msg-ask-1"),
      inbound("msg-answer", "msg-ask-1"),
      inbound("msg-from-peer"),
    ]);
    // The sender's side: the answer points at the turn holding the "Sent to" card.
    expect(sessionReplyTargetMessageId(index, "msg-ask-1", PEER, "incoming")).toBe("turn-ask");
    // The target's side: the received prompt's thread id is its message id.
    expect(sessionReplyTargetMessageId(index, "msg-from-peer", PEER, "outgoing")).toBe(
      "msg-from-peer"
    );
    expect(sessionReplyTargetMessageId(index, "msg-not-loaded", PEER, "incoming")).toBeNull();
    expect(index.answered.has(sessionReplyKey(PEER, "msg-ask-1"))).toBe(true);
    expect(index.answered.has(sessionReplyKey(PEER, "msg-from-peer"))).toBe(false);
  });

  it("Should link to the sender's authored id even when the rendered id was uniquified", () => {
    const peer = inbound("ask-2");
    const index = sessionMessageReplyIndex([
      { id: "ask", role: "user" },
      { ...peer, metadata: { custom: { ...peer.metadata.custom, message_id: "ask" } } },
    ]);
    expect(sessionReplyTargetMessageId(index, "ask", PEER, "outgoing")).toBe("ask-2");
    expect(
      sessionReplyTargetMessageId(index, "ask", { sessionId: "another-session" }, "outgoing")
    ).toBeNull();
  });

  it("Should only jump to the opposite direction when both sessions sent the same id", () => {
    const outgoing = sent("turn-plan", "plan");
    const incoming = inbound("plan");
    const both = sessionMessageReplyIndex([outgoing, incoming]);
    expect(sessionReplyTargetMessageId(both, "plan", PEER, "incoming")).toBe("turn-plan");
    expect(sessionReplyTargetMessageId(both, "plan", PEER, "outgoing")).toBe("plan");
    expect(
      sessionReplyTargetMessageId(sessionMessageReplyIndex([incoming]), "plan", PEER, "incoming")
    ).toBeNull();
    expect(
      sessionReplyTargetMessageId(sessionMessageReplyIndex([outgoing]), "plan", PEER, "outgoing")
    ).toBeNull();
  });

  it("Should keep replies apart when one message id went to two targets", () => {
    const index = sessionMessageReplyIndex([
      sent("turn-plan-a", "plan", "sess-target-a"),
      sent("turn-plan-b", "plan", SENDER_ID),
      inbound("msg-answer", "plan"),
    ]);
    // Only the target that answered (SENDER_ID) is marked replied and linked.
    expect(index.answered.has(sessionReplyKey(PEER, "plan"))).toBe(true);
    expect(index.answered.has(sessionReplyKey({ sessionId: "sess-target-a" }, "plan"))).toBe(false);
    expect(sessionReplyTargetMessageId(index, "plan", PEER, "incoming")).toBe("turn-plan-b");
    expect(
      sessionReplyTargetMessageId(index, "plan", { sessionId: "sess-target-a" }, "incoming")
    ).toBe("turn-plan-a");
  });

  it("Should give an answer to the send of its own computer when two hold the same session ID", () => {
    const sentTo = (id: string, computer: Record<string, string>) => {
      const message = sent(id, "rel-1");
      const [part] = message.content;
      return {
        ...message,
        content: [{ ...part, data: { ...part!.data, ...computer } }],
      };
    };
    const answer = inbound("msg-answer", "rel-1");
    const { origin } = answer.metadata.custom;
    const index = sessionMessageReplyIndex([
      sentTo("turn-b", { target_computer_id: "cmp_b" }),
      sentTo("turn-c", { target_computer_id: "cmp_c" }),
      // The older record holds only the name that the call used. It pairs with no computer.
      sentTo("turn-old", { target_computer: "Studio" }),
      {
        ...answer,
        metadata: {
          custom: { origin: { ...origin, computer_id: "cmp_b", computer_name: "Studio" } },
        },
      },
    ]);
    const onB = { ...PEER, computerId: "cmp_b" };
    const onC = { ...PEER, computerId: "cmp_c" };
    expect(index.answered).toEqual(new Set([sessionReplyKey(onB, "rel-1")]));
    expect(sessionReplyTargetMessageId(index, "rel-1", onB, "incoming")).toBe("turn-b");
    expect(sessionReplyTargetMessageId(index, "rel-1", onC, "incoming")).toBe("turn-c");
    expect(sessionReplyTargetMessageId(index, "msg-answer", onB, "outgoing")).toBe("msg-answer");
    expect(sessionReplyTargetMessageId(index, "msg-answer", onC, "outgoing")).toBeNull();
    expect(sessionReplyTargetMessageId(index, "msg-answer", PEER, "outgoing")).toBeNull();
  });

  it("Should keep the index through a token of another message until a reply arrives", () => {
    const settled = [sent("turn-ask", "msg-ask-1"), inbound("msg-from-peer")];
    const live = (text: string) => ({
      id: "msg-live",
      role: "assistant",
      content: [{ type: "text", text }],
    });
    const index = sessionMessageReplyIndex([...settled, live("Wor")]);
    expect(sessionMessageReplyIndex([...settled, live("Working")])).toBe(index);

    const replied = sessionMessageReplyIndex([
      ...settled,
      live("Working"),
      inbound("msg-answer", "msg-ask-1"),
    ]);
    expect(replied.answered.has(sessionReplyKey(PEER, "msg-ask-1"))).toBe(true);
    expect(index.answered.has(sessionReplyKey(PEER, "msg-ask-1"))).toBe(false);
  });

  it("Should tell a group that grew from the same groups read again", () => {
    const run = [inbound("a1"), inbound("a2")];
    const groupsOf = (messages: typeof run) => sessionInboundGroups(messages, () => false);
    expect(sameInboundGroups(groupsOf(run), groupsOf([...run]))).toBe(true);
    expect(sameInboundGroups(groupsOf(run), groupsOf([...run, inbound("a3")]))).toBe(false);
    expect(sameInboundGroups(groupsOf(run), groupsOf([inbound("a1"), inbound("a4")]))).toBe(false);
  });

  it("Should group consecutive inbound messages per sender across silent rows only", () => {
    const other = {
      ...inbound("x"),
      metadata: {
        custom: { origin: { kind: "session", session_id: "sess-other", workspace_id: WS, hop: 1 } },
      },
    };
    const messages = [
      inbound("a1"),
      { id: "silent-1", role: "assistant" },
      inbound("a2"),
      inbound("a3"),
      { id: "visible", role: "assistant" },
      inbound("a4"),
      { ...other, id: "b1" },
      inbound("a5"),
      inbound("a6"),
      { id: "operator", role: "user", metadata: {} },
      inbound("a7"),
    ];
    const groups = sessionInboundGroups(messages, message => message.id.startsWith("silent"));
    expect(groups.get("a1")?.group.memberIds).toEqual(["a1", "a2", "a3"]);
    expect([groups.get("a1")?.latest, groups.get("a3")?.latest]).toEqual([false, true]);
    expect(groups.get("a3")?.group.sender.sessionId).toBe(SENDER_ID);
    // A visible row, another sender, and the operator's own prompt each end a run.
    expect(groups.has("a4")).toBe(false);
    expect(groups.has("b1")).toBe(false);
    expect(groups.get("a5")?.group.memberIds).toEqual(["a5", "a6"]);
    expect(groups.has("a7")).toBe(false);
  });

  it("Should end a group when the same session ID comes from another computer", () => {
    const from = (id: string, computerId: string) => ({
      id,
      role: "user",
      metadata: {
        custom: {
          origin: {
            kind: "session",
            session_id: SENDER_ID,
            workspace_id: WS,
            hop: 1,
            computer_id: computerId,
          },
        },
      },
    });
    const groups = sessionInboundGroups(
      [from("a1", STUDIO_ID), from("a2", STUDIO_ID), from("b1", "cmp_other")],
      () => false
    );
    expect(groups.get("a1")?.group.memberIds).toEqual(["a1", "a2"]);
    expect(groups.has("b1")).toBe(false);
  });
});

describe("agent message index", () => {
  const BASE_MS = Date.parse("2026-10-09T22:00:00.000Z");
  const isoAt = (offsetMs: number) => new Date(BASE_MS + offsetMs).toISOString();

  function buildIndex(
    messages: readonly AgentMessageSourceMessage[],
    options: { startLoaded?: boolean; running?: boolean } = {}
  ) {
    const provenance = steerProvenanceForMessages(messages, "en");
    const rowsOf = createAgentMessageRows(messages, { locale: "en", provenance });
    return agentMessageIndex(messages, {
      startLoaded: options.startLoaded ?? true,
      rowsOf,
      running: options.running,
    });
  }

  function operatorMsg(
    id: string,
    text: string,
    offsetMs = 0,
    turnId?: string
  ): AgentMessageSourceMessage {
    return {
      id,
      role: "user",
      content: [{ type: "text", text }],
      metadata: {
        custom: {
          message_id: id,
          ...(turnId ? { turn_id: turnId } : {}),
          timestamp: isoAt(offsetMs),
          origin: { kind: "operator" },
        },
      },
    };
  }

  function receivedMsg(
    id: string,
    opts: {
      sessionId?: string;
      agentName?: string;
      title?: string;
      offsetMs?: number;
      turnId?: string;
      notifyOnComplete?: boolean;
      replyWatchId?: string;
      inReplyTo?: string;
      authoredId?: string;
    } = {}
  ): AgentMessageSourceMessage {
    return {
      id,
      role: "user",
      content: [{ type: "text", text: `Body of ${id}` }],
      metadata: {
        custom: {
          message_id: opts.authoredId ?? id,
          ...(opts.turnId ? { turn_id: opts.turnId } : {}),
          timestamp: isoAt(opts.offsetMs ?? 0),
          origin: {
            kind: "session",
            session_id: opts.sessionId ?? SENDER_ID,
            workspace_id: WS,
            agent_name: opts.agentName ?? "claude",
            title_at_send: opts.title ?? "Refactor billing",
            hop: 1,
            notify_on_complete: opts.notifyOnComplete ?? false,
            ...(opts.replyWatchId ? { reply_watch_id: opts.replyWatchId } : {}),
            ...(opts.inReplyTo ? { in_reply_to: opts.inReplyTo } : {}),
          },
        },
      },
    };
  }

  function replyWakeMsg(
    id: string,
    opts: {
      watchId: string;
      sessionId?: string;
      reason?: string;
      offsetMs?: number;
      interim?: boolean;
      watchIds?: readonly string[];
      summary?: string;
      computerId?: string;
      computerName?: string;
      title?: string;
    }
  ): AgentMessageSourceMessage {
    return {
      id,
      role: "system",
      content: [{ type: "text", text: "Session reply received." }],
      metadata: {
        custom: {
          timestamp: isoAt(opts.offsetMs ?? 0),
          synthetic: {
            kind: "session_reply",
            wake_event_id: opts.watchId,
            child_session_id: opts.sessionId ?? target.sessionId,
            child_workspace_id: WS,
            child_agent_name: "codex",
            child_title: opts.title ?? target.title,
            ...(opts.computerId ? { child_computer_id: opts.computerId } : {}),
            ...(opts.computerName ? { child_computer_name: opts.computerName } : {}),
            reason: opts.reason ?? "completed",
            summary: opts.summary ?? "Per job.",
            ...(opts.interim ? { reply_interim: true } : {}),
            ...(opts.watchIds ? { reply_watch_ids: [...opts.watchIds] } : {}),
          },
        },
      },
    };
  }

  function sentPart(opts: {
    toolCallId: string;
    targetSessionId?: string;
    targetComputerId?: string;
    targetComputerName?: string;
    messageId?: string;
    replyWatchId?: string;
    inReplyTo?: string;
    state?: "running" | "done" | "error";
    delivery?: string;
    offsetMs?: number;
    turnId?: string;
    parentToolCallId?: string;
  }) {
    return {
      type: "data-compozy-session-message",
      id: `part-${opts.toolCallId}`,
      timestamp: isoAt(opts.offsetMs ?? 0),
      ...(opts.turnId ? { turnId: opts.turnId } : {}),
      ...(opts.parentToolCallId ? { parentToolCallId: opts.parentToolCallId } : {}),
      data: {
        tool_call_id: opts.toolCallId,
        target_session_id: opts.targetSessionId ?? target.sessionId,
        target_workspace_id: WS,
        ...(opts.targetComputerId ? { target_computer_id: opts.targetComputerId } : {}),
        ...(opts.targetComputerName ? { target_computer_name: opts.targetComputerName } : {}),
        ...(opts.messageId ? { message_id: opts.messageId } : {}),
        ...(opts.replyWatchId ? { reply_watch_id: opts.replyWatchId } : {}),
        ...(opts.inReplyTo ? { in_reply_to: opts.inReplyTo } : {}),
        ...(opts.delivery ? { delivery: opts.delivery } : {}),
        state: opts.state ?? "done",
      },
    };
  }

  function steerReceiptPart(opts: {
    id: string;
    authoredId: string;
    sessionId?: string;
    offsetMs?: number;
    turnId?: string;
    targetTurnId?: string;
    notifyOnComplete?: boolean;
    replyWatchId?: string;
    kind?: string;
    authoredText?: string;
  }) {
    return {
      type: "data-compozy-event",
      id: opts.id,
      timestamp: isoAt(opts.offsetMs ?? 0),
      ...(opts.turnId ? { turnId: opts.turnId } : {}),
      data: {
        type: "transcript_marker.created",
        turn_id: opts.turnId,
        timestamp: isoAt(opts.offsetMs ?? 0),
        marker: {
          kind: opts.kind ?? "transcript_marker.prompt_steered",
          summary: "Steered into live turn.",
          occurred_at: isoAt(opts.offsetMs ?? 0),
          evidence: {
            message_id: opts.authoredId,
            authored_text: opts.authoredText ?? "Check retry budget first.",
            steer_delivery: "pending_injection",
            ...(opts.targetTurnId ? { target_turn_id: opts.targetTurnId } : {}),
            origin: {
              kind: "session",
              session_id: opts.sessionId ?? SENDER_ID,
              workspace_id: WS,
              agent_name: "claude",
              title_at_send: "Refactor billing",
              hop: 1,
              notify_on_complete: opts.notifyOnComplete ?? false,
              ...(opts.replyWatchId ? { reply_watch_id: opts.replyWatchId } : {}),
            },
          },
        },
      },
    };
  }

  function operatorSteerPart(opts: {
    id: string;
    authoredId: string;
    offsetMs?: number;
    turnId?: string;
    kind?: string;
    authoredText?: string;
  }) {
    return {
      type: "data-compozy-event",
      id: opts.id,
      timestamp: isoAt(opts.offsetMs ?? 0),
      ...(opts.turnId ? { turnId: opts.turnId } : {}),
      data: {
        type: "transcript_marker.created",
        turn_id: opts.turnId,
        timestamp: isoAt(opts.offsetMs ?? 0),
        marker: {
          kind: opts.kind ?? "transcript_marker.prompt_steered",
          summary: "Steered into live turn.",
          occurred_at: isoAt(opts.offsetMs ?? 0),
          evidence: {
            message_id: opts.authoredId,
            authored_text: opts.authoredText ?? "Operator guidance.",
            steer_delivery: "pending_injection",
          },
        },
      },
    };
  }

  it("UT-010 groups received, sent, reply wake and session steer receipt into one mark, and returns empty for plain transcripts", () => {
    const plain = buildIndex([
      operatorMsg("op-1", "Hello", 0),
      { id: "asst-plain", role: "assistant", content: [{ type: "text", id: "t1", text: "Hi" }] },
    ]);
    expect(plain.marks).toEqual([]);
    expect(plain.hidden.size).toBe(0);
    expect(plain.sections).toEqual([]);
    expect(plain.itemByKey.size).toBe(0);

    const messages: AgentMessageSourceMessage[] = [
      operatorMsg("op-0", "Coordinate with peers", 0, "turn-0"),
      receivedMsg("in-1", { offsetMs: 1000 }),
      {
        id: "asst-1",
        role: "assistant",
        content: [
          sentPart({
            toolCallId: "call-1",
            messageId: "m-sent-1",
            replyWatchId: "rw-1",
            offsetMs: 2000,
            turnId: "turn-1",
          }),
          steerReceiptPart({
            id: "steer-part-1",
            authoredId: "steer-msg-1",
            offsetMs: 3000,
            turnId: "turn-1",
            targetTurnId: "turn-1",
          }),
        ],
      },
      replyWakeMsg("wake-1", { watchId: "rw-1", offsetMs: 4000 }),
    ];

    const index = buildIndex(messages);
    expect(index.marks).toHaveLength(1);
    const mark = index.marks[0]!;
    expect(mark.anchor).toBe(transcriptRowKey("in-1", null));
    expect(mark.itemKeys).toHaveLength(4);
    expect(index.markByAnchor.get(mark.anchor)).toBe(mark);

    expect(index.hidden.has(mark.anchor)).toBe(false);
    expect(index.hidden.has(transcriptRowKey("asst-1", "session-message:call-1"))).toBe(true);
    expect(index.hidden.has(transcriptRowKey("asst-1", "data:steer-part-1"))).toBe(true);
    expect(index.hidden.has(transcriptRowKey("wake-1", null))).toBe(true);
    expect(index.hidden.size).toBe(3);

    expect(index.sections).toHaveLength(1);
    expect(index.sections[0]!.moment).toEqual({
      row: transcriptRowKey("op-0", null),
      writer: "operator",
    });
    expect(index.sections[0]!.items.map(item => item.source)).toEqual([
      "received",
      "sent",
      "steer",
      "reply",
    ]);
    for (const key of mark.itemKeys) {
      expect(index.markOfItem.get(key)).toBe(mark);
    }
  });

  it("UT-011 keeps the opening agent message visible when startLoaded is true, hides it when false, and marks agent messages after an operator prompt", () => {
    const openingTranscript: AgentMessageSourceMessage[] = [
      receivedMsg("open-1", { offsetMs: 0, notifyOnComplete: true, replyWatchId: "rw-open" }),
    ];

    const atStart = buildIndex(openingTranscript, { startLoaded: true });
    expect(atStart.marks).toEqual([]);
    expect(atStart.hidden.size).toBe(0);
    expect(atStart.markOfItem.size).toBe(0);
    expect(atStart.sections).toHaveLength(1);
    expect(atStart.sections[0]!.moment).toBeNull();
    expect(atStart.sections[0]!.items).toHaveLength(1);
    expect(atStart.sections[0]!.items[0]!.source).toBe("received");

    const paginated = buildIndex(openingTranscript, { startLoaded: false });
    expect(paginated.marks).toHaveLength(1);
    expect(paginated.marks[0]!.anchor).toBe(transcriptRowKey("open-1", null));
    expect(paginated.markOfItem.size).toBe(1);

    const operatorStarted = buildIndex(
      [operatorMsg("op-1", "Start", 0), receivedMsg("in-after-op", { offsetMs: 1000 })],
      { startLoaded: true }
    );
    expect(operatorStarted.marks).toHaveLength(1);
    expect(operatorStarted.marks[0]!.anchor).toBe(transcriptRowKey("in-after-op", null));
    expect(operatorStarted.sections[0]!.moment).toEqual({
      row: transcriptRowKey("op-1", null),
      writer: "operator",
    });
  });

  it("UT-014 splits marks on every visible boundary row and never hides them, while tool work, reasoning and subagent cards stay neutral live or settled", () => {
    const boundaryCases: { name: string; between: AgentMessageSourceMessage }[] = [
      {
        name: "agent text",
        between: {
          id: "b-text",
          role: "assistant",
          content: [{ type: "text", id: "t-1", text: "Here is what I found." }],
        },
      },
      { name: "operator message", between: operatorMsg("b-op", "Continue", 500) },
      {
        name: "pending dock-only clarify question",
        between: {
          id: "b-clarify",
          role: "assistant",
          content: [
            {
              type: "data-compozy-event",
              id: "ev-clarify",
              data: {
                type: CLARIFY_EVENT_TYPE,
                request_id: "clar-1",
                status: "pending",
                questions: [{ id: "q1", text: "Which environment?" }],
              },
            },
          ],
        },
      },
      {
        name: "pending dock-only permission request",
        between: {
          id: "b-perm",
          role: "assistant",
          content: [
            {
              type: "data-compozy-permission",
              id: "ev-perm",
              data: { type: "permission_request", request_id: "perm-1", tool_name: "Bash" },
            },
          ],
        },
      },
      {
        name: "report",
        between: {
          id: "b-report",
          role: "assistant",
          content: [
            {
              type: "data-compozy-report",
              id: "ev-report",
              data: {
                report_id: "rep-1",
                instance_id: "inst-1",
                kind: "digest",
                created_at: isoAt(500),
              },
            },
          ],
        },
      },
      {
        name: "compaction",
        between: {
          id: "b-compact",
          role: "assistant",
          content: [
            {
              type: "data-compozy-compaction",
              id: "ev-compact",
              data: {
                kind: "compaction",
                compaction_id: "cmp-1",
                status: "completed",
                started_at: isoAt(500),
              },
            },
          ],
        },
      },
      {
        name: "error event",
        between: {
          id: "b-err",
          role: "assistant",
          content: [
            {
              type: "data-compozy-event",
              id: "ev-err",
              data: { type: "error", error: "Provider disconnected" },
            },
          ],
        },
      },
      {
        name: "message-level error status",
        between: {
          id: "b-status-err",
          role: "assistant",
          status: { type: "incomplete", reason: "error" },
          content: [],
        },
      },
      {
        name: "MCP reload",
        between: {
          id: "b-mcp",
          role: "assistant",
          content: [
            {
              type: "data-compozy-event",
              id: "ev-mcp",
              data: { type: "session.mcp_reloaded", raw: { outcome: "applied", added: ["fs"] } },
            },
          ],
        },
      },
      {
        name: "unverified file mutation",
        between: {
          id: "b-file",
          role: "assistant",
          content: [
            {
              type: "data-compozy-event",
              id: "ev-file",
              data: {
                type: "transcript_marker.created",
                marker: {
                  kind: "transcript_marker.file_mutation_unverified",
                  summary: "File mutation could not be verified.",
                  occurred_at: isoAt(500),
                },
              },
            },
          ],
        },
      },
      {
        name: "monitor wake",
        between: {
          id: "b-monitor",
          role: "system",
          metadata: {
            custom: {
              synthetic: {
                kind: "monitor",
                wake_event_id: "mon-1",
                reason: "monitor_exit",
                summary: "Build finished",
              },
            },
          },
        },
      },
      {
        name: "child wake",
        between: {
          id: "b-child",
          role: "system",
          metadata: {
            custom: {
              synthetic: {
                kind: "session_child",
                child_session_id: "sess-child-1",
                child_workspace_id: WS,
                reason: "completed",
              },
            },
          },
        },
      },
      {
        name: "subagent wake",
        between: {
          id: "b-subagent-wake",
          role: "system",
          metadata: {
            custom: {
              synthetic: { kind: "subagent_wake", reason: "subagent_settled" },
            },
          },
        },
      },
      {
        name: "extension message",
        between: {
          id: "b-ext",
          role: "user",
          content: [{ type: "text", text: "Swarm update" }],
          metadata: { custom: { origin: { kind: "extension", provenance: "extension:swarm" } } },
        },
      },
      {
        name: "component card",
        between: {
          id: "b-component",
          role: "assistant",
          content: [
            {
              type: "data-compozy-component",
              id: "ev-comp",
              data: {
                block_id: "blk-1",
                origin: "tool",
                status: "ok",
                component_id: "ext.demo.card",
                title: "Demo card",
                extension: "demo",
              },
            },
          ],
        },
      },
    ];

    for (const { name, between } of boundaryCases) {
      const index = buildIndex([
        operatorMsg("lead-op", "Go", 0),
        receivedMsg("m-before", { offsetMs: 100 }),
        between,
        receivedMsg("m-after", { offsetMs: 1000 }),
      ]);
      expect(index.marks, `expected ${name} to split marks`).toHaveLength(2);
      expect(index.marks[0]!.anchor).toBe(transcriptRowKey("m-before", null));
      expect(index.marks[1]!.anchor).toBe(transcriptRowKey("m-after", null));
      expect(index.hidden.has(transcriptRowKey(between.id, null))).toBe(false);
    }

    // Neutral rows (live and settled) + a send nested inside a provider subagent never split a mark.
    for (const settled of [false, true]) {
      const toolState = settled ? "output-available" : "input-available";
      const reasoningState = settled ? "done" : "streaming";
      const index = buildIndex([
        operatorMsg("op-n", "Work", 0),
        receivedMsg("m-1", { offsetMs: 100 }),
        {
          id: "asst-work",
          role: "assistant",
          content: [
            { type: "reasoning", id: "r-1", text: "Thinking...", state: reasoningState },
            {
              type: "tool-call",
              id: "t-read",
              toolCallId: "t-read",
              toolName: "Read",
              args: { path: "README.md" },
              state: toolState,
              ...(settled ? { result: { ok: true } } : {}),
            },
            {
              type: "tool-call",
              id: "sub-call",
              toolCallId: "sub-call",
              toolName: "Agent",
              args: { prompt: "Inspect" },
              state: toolState,
              ...(settled ? { result: { ok: true } } : {}),
            },
            {
              type: "data-compozy-subagent",
              id: "sub-card",
              data: { subagent_id: "sub-1", tool_call_id: "sub-call", turn_id: "asst-work" },
            },
            {
              type: "tool-call",
              id: "nested-send",
              toolCallId: "nested-send",
              toolName: "compozy__session_prompt",
              parentToolCallId: "sub-call",
              args: { session_id: target.sessionId, message: "From subagent" },
              state: "output-available",
              result: { ok: true },
            },
            sentPart({
              toolCallId: "nested-send",
              messageId: "m-sub-send",
              offsetMs: 400,
              turnId: "asst-work",
            }),
          ],
        },
        receivedMsg("m-2", { offsetMs: 900 }),
      ]);

      expect(index.marks, `settled=${settled}`).toHaveLength(1);
      expect(index.marks[0]!.itemKeys).toHaveLength(2);
      expect(index.itemByKey.size).toBe(2);
    }
  });

  it("UT-015 keeps anchors and order stable as a run grows, separates marks within one assistant message and reused toolCallIds, and shares keys between steer receipt and user message", () => {
    const base: AgentMessageSourceMessage[] = [
      operatorMsg("op-1", "Go", 0),
      receivedMsg("in-1", { offsetMs: 100 }),
      receivedMsg("in-2", { offsetMs: 200 }),
    ];
    const before = buildIndex(base);
    const after = buildIndex([...base, receivedMsg("in-3", { offsetMs: 300 })]);

    expect(after.marks).toHaveLength(1);
    expect(after.marks[0]!.anchor).toBe(before.marks[0]!.anchor);
    expect(after.marks[0]!.itemKeys.slice(0, 2)).toEqual(before.marks[0]!.itemKeys);
    expect(after.marks[0]!.itemKeys).toHaveLength(3);

    // Two marks in one assistant message separated by prose keep separate anchors, keys and moments.
    const multiInOne = buildIndex([
      operatorMsg("op-a", "Check two peers", 0, "turn-1"),
      {
        id: "asst-multi",
        role: "assistant",
        content: [
          sentPart({ toolCallId: "call-1", messageId: "m1", offsetMs: 100, turnId: "turn-1" }),
          {
            type: "text",
            id: "mid-prose",
            text: "First check done.",
            timestamp: isoAt(200),
            turnId: "turn-1",
          },
          sentPart({ toolCallId: "call-2", messageId: "m2", offsetMs: 300, turnId: "turn-1" }),
        ],
      },
    ]);
    expect(multiInOne.marks).toHaveLength(2);
    expect(multiInOne.marks[0]!.anchor).toBe(
      transcriptRowKey("asst-multi", "session-message:call-1")
    );
    expect(multiInOne.marks[1]!.anchor).toBe(
      transcriptRowKey("asst-multi", "session-message:call-2")
    );
    expect(multiInOne.marks[0]!.itemKeys[0]).not.toBe(multiInOne.marks[1]!.itemKeys[0]);
    expect(multiInOne.sections).toHaveLength(2);
    expect(multiInOne.sections[0]!.moment).toEqual({
      row: transcriptRowKey("op-a", null),
      writer: "operator",
    });
    expect(multiInOne.sections[1]!.moment).toEqual({
      row: transcriptRowKey("asst-multi", "text:mid-prose"),
      writer: "agent",
    });

    // The same toolCallId reused in a later assistant message of another turn keeps separate anchors, keys and moments.
    const reusedCallId = buildIndex([
      operatorMsg("op-t1", "First turn", 0, "turn-1"),
      {
        id: "asst-turn-1",
        role: "assistant",
        content: [
          sentPart({ toolCallId: "call-dup", messageId: "m1", offsetMs: 100, turnId: "turn-1" }),
        ],
      },
      operatorMsg("op-t2", "Second turn", 200, "turn-2"),
      {
        id: "asst-turn-2",
        role: "assistant",
        content: [
          sentPart({ toolCallId: "call-dup", messageId: "m2", offsetMs: 300, turnId: "turn-2" }),
        ],
      },
    ]);
    expect(reusedCallId.marks).toHaveLength(2);
    expect(reusedCallId.marks[0]!.anchor).toBe(
      transcriptRowKey("asst-turn-1", "session-message:call-dup")
    );
    expect(reusedCallId.marks[1]!.anchor).toBe(
      transcriptRowKey("asst-turn-2", "session-message:call-dup")
    );
    expect(reusedCallId.marks[0]!.itemKeys[0]).not.toBe(reusedCallId.marks[1]!.itemKeys[0]);
    expect(reusedCallId.sections).toHaveLength(2);
    expect(reusedCallId.sections[0]!.moment).toEqual({
      row: transcriptRowKey("op-t1", null),
      writer: "operator",
    });
    expect(reusedCallId.sections[1]!.moment).toEqual({
      row: transcriptRowKey("op-t2", null),
      writer: "operator",
    });

    // A steer receipt and its real user message have the exact same item key.
    const receiptOnly = buildIndex([
      operatorMsg("op-s", "Work", 0),
      {
        id: "asst-s",
        role: "assistant",
        content: [
          steerReceiptPart({
            id: "st-1",
            authoredId: "authored-steer-9",
            offsetMs: 500,
            turnId: "turn-s",
          }),
        ],
      },
    ]);
    const withRealUser = buildIndex([
      operatorMsg("op-s", "Work", 0),
      {
        id: "asst-s",
        role: "assistant",
        content: [
          steerReceiptPart({
            id: "st-1",
            authoredId: "authored-steer-9",
            offsetMs: 500,
            turnId: "turn-s",
          }),
        ],
      },
      receivedMsg("rendered-steer-9", { authoredId: "authored-steer-9", offsetMs: 500 }),
    ]);

    const receiptItem = receiptOnly.sections[0]!.items[0]!;
    const realItem = withRealUser.sections[0]!.items[0]!;
    expect(receiptItem.source).toBe("steer");
    expect(realItem.source).toBe("received");
    expect(receiptItem.key).toBe(realItem.key);
    expect(withRealUser.itemByKey.size).toBe(1);
  });

  it("UT-016 preserves record order even when timestamps go backward", () => {
    const index = buildIndex([
      operatorMsg("op-1", "Go", 0),
      receivedMsg("first-later-time", { offsetMs: 60_000 }),
      receivedMsg("second-earlier-time", { offsetMs: 10_000 }),
      receivedMsg("third-oldest-time", { offsetMs: 1_000 }),
    ]);

    expect(index.sections[0]!.items.map(item => item.row)).toEqual([
      transcriptRowKey("first-later-time", null),
      transcriptRowKey("second-earlier-time", null),
      transcriptRowKey("third-oldest-time", null),
    ]);
    expect(index.marks[0]!.itemKeys).toEqual(index.sections[0]!.items.map(item => item.key));
  });

  it("UT-017 resolves recorded answers, bounds contextOf to 10 minutes, and returns null when the recorded question is unloaded", () => {
    const recorded = buildIndex([
      operatorMsg("op-1", "Ask peer", 0),
      {
        id: "asst-ask",
        role: "assistant",
        content: [
          sentPart({
            toolCallId: "ask-1",
            targetSessionId: SENDER_ID,
            messageId: "q-1",
            replyWatchId: "rw-1",
            offsetMs: 0,
            turnId: "turn-ask",
          }),
        ],
      },
      receivedMsg("ans-explicit", {
        sessionId: SENDER_ID,
        inReplyTo: "q-1",
        offsetMs: 30_000,
      }),
      replyWakeMsg("wake-explicit", {
        watchId: "rw-1",
        sessionId: SENDER_ID,
        offsetMs: 60_000,
      }),
      receivedMsg("unloaded-answer", {
        sessionId: SENDER_ID,
        inReplyTo: "q-not-loaded",
        offsetMs: 90_000,
      }),
    ]);

    const [sentItem, explicitIn, wakeIn, unloadedAns] = recorded.sections[0]!.items;
    expect(explicitIn!.answers).toEqual([sentItem!.key]);
    expect(wakeIn!.answers).toEqual([sentItem!.key]);
    expect(contextOf(recorded, explicitIn!.key)).toBeNull();
    expect(unloadedAns!.verb).toBe("answers");
    expect(unloadedAns!.answers).toEqual([]);
    expect(contextOf(recorded, unloadedAns!.key)).toBeNull();

    // Unlinked messages: exact 10-minute boundary (600_000 ms) vs 10m + 1s (601_000 ms).
    const boundary = buildIndex([
      operatorMsg("op-ctx", "Ping", 0),
      {
        id: "asst-ctx",
        role: "assistant",
        content: [
          sentPart({
            toolCallId: "ctx-send",
            targetSessionId: SENDER_ID,
            messageId: "ctx-1",
            offsetMs: 0,
            turnId: "turn-ctx",
          }),
        ],
      },
      receivedMsg("at-10m", { sessionId: SENDER_ID, offsetMs: 10 * 60 * 1000 }),
      receivedMsg("at-10m-1s", { sessionId: SENDER_ID, offsetMs: 10 * 60 * 1000 + 1000 }),
    ]);

    const [ctxSent, at10m, at10m1s] = boundary.sections[0]!.items;
    expect(contextOf(boundary, at10m!.key)).toBe(ctxSent);
    expect(contextOf(boundary, at10m1s!.key)).toBeNull();
  });

  it("UT-018 projects open, completed, failed, canceled, dropped, expired and unknown waits, held delivery, and send states", () => {
    const reasons = ["completed", "failed", "canceled", "dropped", "expired", "brand_new"] as const;
    const expectedOutcomes = [
      "completed",
      "failed",
      "canceled",
      "dropped",
      "expired",
      "unknown",
    ] as const;

    const messages: AgentMessageSourceMessage[] = [
      operatorMsg("op-w", "Dispatch", 0),
      {
        id: "asst-waits",
        role: "assistant",
        content: [
          sentPart({
            toolCallId: "c-open",
            replyWatchId: "w-open",
            state: "done",
            offsetMs: 100,
            turnId: "t-w",
          }),
          sentPart({
            toolCallId: "c-held-open",
            replyWatchId: "w-held-open",
            delivery: "held",
            state: "done",
            offsetMs: 200,
            turnId: "t-w",
          }),
          sentPart({
            toolCallId: "c-held-done",
            replyWatchId: "w-held-done",
            delivery: "held",
            state: "done",
            offsetMs: 300,
            turnId: "t-w",
          }),
          sentPart({
            toolCallId: "c-sending",
            replyWatchId: "w-sending",
            state: "running",
            offsetMs: 400,
            turnId: "t-w",
          }),
          sentPart({
            toolCallId: "c-send-failed",
            replyWatchId: "w-send-failed",
            delivery: "held",
            state: "error",
            offsetMs: 500,
            turnId: "t-w",
          }),
          ...reasons.map((reason, idx) =>
            sentPart({
              toolCallId: `c-${reason}`,
              replyWatchId: `w-${reason}`,
              state: "done",
              offsetMs: 600 + idx * 100,
              turnId: "t-w",
            })
          ),
        ],
      },
      replyWakeMsg("wake-held-done", {
        watchId: "w-held-done",
        reason: "completed",
        offsetMs: 1500,
      }),
      ...reasons.map((reason, idx) =>
        replyWakeMsg(`wake-${reason}`, {
          watchId: `w-${reason}`,
          reason,
          offsetMs: 2000 + idx * 100,
        })
      ),
    ];

    const index = buildIndex(messages);
    const byCall = (callId: string) =>
      itemOfRow(index, transcriptRowKey("asst-waits", `session-message:${callId}`))!;

    expect(byCall("c-open")).toMatchObject({ send: "sent", wait: "open", held: false });
    expect(byCall("c-held-open")).toMatchObject({ send: "sent", wait: "open", held: true });
    expect(byCall("c-held-done")).toMatchObject({ send: "sent", wait: "completed", held: false });
    expect(byCall("c-sending")).toMatchObject({ send: "sending", wait: null, held: false });
    expect(byCall("c-send-failed")).toMatchObject({ send: "failed", wait: null, held: false });

    for (const [idx, reason] of reasons.entries()) {
      expect(byCall(`c-${reason}`).wait).toBe(expectedOutcomes[idx]);
      const wakeItem = itemOfRow(index, transcriptRowKey(`wake-${reason}`, null))!;
      expect(wakeItem.wait).toBe(expectedOutcomes[idx]);
    }
  });

  it("UT-019 returns the exact same AgentMessageIndex object across 100 streaming text deltas and shares identity across useAgentMessageIndex callers", () => {
    const settledPrefix: AgentMessageSourceMessage[] = [
      operatorMsg("op-stream", "Check peers", 0),
      receivedMsg("in-stream", { offsetMs: 100 }),
    ];
    const makeLive = (text: string): AgentMessageSourceMessage => ({
      id: "asst-live",
      role: "assistant",
      status: { type: "running" },
      content: [{ type: "text", id: "live-t", text, state: "streaming" }],
    });

    const first = buildIndex([...settledPrefix, makeLive("tok-0")]);
    for (let step = 1; step <= 100; step += 1) {
      const next = buildIndex([...settledPrefix, makeLive(`tok-${step}`)]);
      expect(next).toBe(first);
    }

    // Two callers of useAgentMessageIndex (one inside SteerProvenanceProvider, one outside) get the exact same object.
    let currentMessages = [
      ...settledPrefix,
      makeLive("delta-0"),
    ] as unknown as readonly ThreadMessage[];
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrap = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>
        <SessionTranscriptThreadProvider
          messages={currentMessages}
          status="success"
          error={null}
          hasOlder={false}
          retry={() => undefined}
        >
          {children}
        </SessionTranscriptThreadProvider>
      </QueryClientProvider>
    );

    const outside = renderHook(() => useAgentMessageIndex(), { wrapper: wrap });
    const inside = renderHook(() => useAgentMessageIndex(), {
      wrapper: ({ children }) =>
        wrap({ children: <SteerProvenanceProvider>{children}</SteerProvenanceProvider> }),
    });
    expect(outside.result.current).toBe(inside.result.current);

    const initialRef = outside.result.current;
    currentMessages = [
      ...settledPrefix,
      makeLive("delta-1"),
    ] as unknown as readonly ThreadMessage[];
    outside.rerender();
    expect(outside.result.current).toBe(initialRef);
  });

  it("UT-032 handles interim and grouped reply wakes, received waiting turns, and legacy replies without the new fields", () => {
    expect(
      sessionReplyMeta({
        custom: {
          synthetic: {
            kind: "session_reply",
            wake_event_id: "rw-1",
            reply_interim: true,
            reply_watch_ids: ["rw-1", "rw-2", "rw-1"],
            child_session_id: target.sessionId,
            child_workspace_id: WS,
            reason: "completed",
            summary: "Still working",
          },
        },
      })
    ).toMatchObject({ watchId: "rw-1", interim: true, watchIds: ["rw-1", "rw-2"] });

    expect(
      sentReplies([
        {
          sender_session_id: SENDER_ID,
          sender_workspace_id: WS,
          sender_title: "Refactor billing",
          interim: false,
          watch_id: "rw-in",
          message_id: "in-q",
          turn_id: "turn-ans",
        },
      ])
    ).toEqual([
      {
        sender_session_id: SENDER_ID,
        sender_workspace_id: WS,
        sender_title: "Refactor billing",
        interim: false,
        watch_id: "rw-in",
        message_id: "in-q",
        turn_id: "turn-ans",
      },
    ]);

    // Interim grouped wake closes peer watch rw-2 while keeping primary rw-1 open; legacy wake closes rw-3.
    const grouped = buildIndex([
      operatorMsg("op-g", "Ask three", 0),
      {
        id: "asst-g",
        role: "assistant",
        content: [
          sentPart({ toolCallId: "g1", replyWatchId: "rw-1", offsetMs: 100, turnId: "t-g" }),
          sentPart({ toolCallId: "g2", replyWatchId: "rw-2", offsetMs: 200, turnId: "t-g" }),
          sentPart({ toolCallId: "g3", replyWatchId: "rw-3", offsetMs: 300, turnId: "t-g" }),
        ],
      },
      replyWakeMsg("wake-interim-group", {
        watchId: "rw-1",
        interim: true,
        watchIds: ["rw-1", "rw-2"],
        reason: "completed",
        offsetMs: 400,
      }),
      replyWakeMsg("wake-legacy", { watchId: "rw-3", reason: "completed", offsetMs: 500 }),
    ]);

    const g1 = itemOfRow(grouped, transcriptRowKey("asst-g", "session-message:g1"))!;
    const g2 = itemOfRow(grouped, transcriptRowKey("asst-g", "session-message:g2"))!;
    const g3 = itemOfRow(grouped, transcriptRowKey("asst-g", "session-message:g3"))!;
    const interimWake = itemOfRow(grouped, transcriptRowKey("wake-interim-group", null))!;
    expect(g1.wait).toBe("open");
    expect(g2.wait).toBe("completed");
    expect(g3.wait).toBe("completed");
    expect(interimWake.interim).toBe(true);
    expect(interimWake.answers).toEqual([g1.key, g2.key]);

    // Final grouped wake closes both rw-a and rw-b.
    const finalGrouped = buildIndex([
      operatorMsg("op-fg", "Ask two", 0),
      {
        id: "asst-fg",
        role: "assistant",
        content: [
          sentPart({ toolCallId: "fa", replyWatchId: "rw-a", offsetMs: 100, turnId: "t-fg" }),
          sentPart({ toolCallId: "fb", replyWatchId: "rw-b", offsetMs: 200, turnId: "t-fg" }),
        ],
      },
      replyWakeMsg("wake-final-group", {
        watchId: "rw-a",
        watchIds: ["rw-a", "rw-b"],
        reason: "completed",
        offsetMs: 300,
      }),
    ]);
    expect(itemOfRow(finalGrouped, transcriptRowKey("asst-fg", "session-message:fa"))!.wait).toBe(
      "completed"
    );
    expect(itemOfRow(finalGrouped, transcriptRowKey("asst-fg", "session-message:fb"))!.wait).toBe(
      "completed"
    );

    // Received question: wait is "open" while its turn runs and null once the turn ends without an answer.
    const runningReceived = buildIndex([
      receivedMsg("q-run", { notifyOnComplete: true, replyWatchId: "rw-run", turnId: "turn-run" }),
      {
        id: "asst-run",
        role: "assistant",
        status: { type: "running" },
        content: [
          { type: "text", id: "rt", text: "Working...", state: "streaming", turnId: "turn-run" },
        ],
      },
    ]);
    expect(itemOfRow(runningReceived, transcriptRowKey("q-run", null))!.wait).toBe("open");

    const settledWithoutAnswer = buildIndex([
      receivedMsg("q-done", {
        notifyOnComplete: true,
        replyWatchId: "rw-done",
        turnId: "turn-done",
      }),
      {
        id: "asst-done",
        role: "assistant",
        content: [
          { type: "text", id: "dt", text: "Done locally.", state: "done", turnId: "turn-done" },
        ],
      },
    ]);
    expect(itemOfRow(settledWithoutAnswer, transcriptRowKey("q-done", null))!.wait).toBeNull();
  });

  it("UT-033 keeps an opening agent message and its sent_replies answer visible in one section with no marks and no repeated moment", () => {
    const messages: AgentMessageSourceMessage[] = [
      receivedMsg("open-q", {
        offsetMs: 0,
        turnId: "turn-open",
        notifyOnComplete: true,
        replyWatchId: "rw-open",
      }),
      {
        id: "asst-ans",
        role: "assistant",
        metadata: {
          custom: {
            turn_id: "turn-open",
            timestamp: isoAt(2000),
            sent_replies: [
              {
                watch_id: "rw-open",
                message_id: "open-q",
                turn_id: "turn-open",
                sender_session_id: SENDER_ID,
                sender_workspace_id: WS,
                sender_title: "Refactor billing",
                sender_agent_name: "claude",
                interim: false,
              },
            ],
          },
        },
        content: [
          {
            type: "tool-call",
            id: "read-1",
            toolCallId: "read-1",
            toolName: "Read",
            args: { path: "budget.go" },
            state: "output-available",
            result: { ok: true },
          },
          { type: "text", id: "ans-text", text: "The limit is per job.", timestamp: isoAt(2000) },
        ],
      },
    ];

    const index = buildIndex(messages, { startLoaded: true });
    expect(index.marks).toEqual([]);
    expect(index.hidden.size).toBe(0);
    expect(index.markOfItem.size).toBe(0);
    expect(index.sections).toHaveLength(1);
    expect(index.sections[0]!.moment).toBeNull();

    const [opening, answer] = index.sections[0]!.items;
    expect(opening!.source).toBe("received");
    expect(answer).toMatchObject({
      source: "answer",
      direction: "out",
      verb: "answers",
      answers: [opening!.key],
      wait: null,
      interim: false,
      row: transcriptRowKey("asst-ans", "text:ans-text"),
    });
    expect(itemOfRow(index, transcriptRowKey("asst-ans", "text:ans-text"))).toBe(answer);
    expect(itemOfRow(index, transcriptRowKey("asst-ans", "non-existent"))).toBeNull();

    // A follow-up agent message directly after the answer stays in the same section (no repeated moment).
    const withFollowUp = buildIndex([...messages, receivedMsg("follow-up", { offsetMs: 3000 })], {
      startLoaded: true,
    });
    expect(withFollowUp.sections).toHaveLength(1);
    expect(withFollowUp.sections[0]!.items).toHaveLength(3);
  });

  it("Should resolve talkOfTurn for agent turns, batched turns and clarify turns, and return null for operator or unloaded turns", () => {
    const messages: AgentMessageSourceMessage[] = [
      receivedMsg("batch-1", { offsetMs: 0, turnId: "turn-agent" }),
      receivedMsg("batch-2", { offsetMs: 100, turnId: "turn-agent" }),
      {
        id: "asst-agent",
        role: "assistant",
        metadata: { custom: { turn_id: "turn-agent" } },
        content: [{ type: "text", id: "t-a", text: "Checking...", turnId: "turn-agent" }],
      },
      {
        id: "asst-clarify-agent",
        role: "assistant",
        metadata: { custom: { turn_id: "clarify:req-agent" } },
        content: [
          {
            type: "data-compozy-event",
            id: "cl-1",
            turnId: "clarify:req-agent",
            data: { type: CLARIFY_EVENT_TYPE, request_id: "req-agent", status: "pending" },
          },
        ],
      },
      operatorMsg("op-turn", "Do this instead", 500, "turn-op"),
      {
        id: "asst-op",
        role: "assistant",
        metadata: { custom: { turn_id: "turn-op" } },
        content: [{ type: "text", id: "t-o", text: "On it", turnId: "turn-op" }],
      },
      {
        id: "asst-clarify-op",
        role: "assistant",
        metadata: { custom: { turn_id: "clarify:req-op" } },
        content: [
          {
            type: "data-compozy-event",
            id: "cl-2",
            turnId: "clarify:req-op",
            data: { type: CLARIFY_EVENT_TYPE, request_id: "req-op", status: "pending" },
          },
        ],
      },
    ];

    const index = buildIndex(messages);
    const firstBatch = itemOfRow(index, transcriptRowKey("batch-1", null))!;
    expect(talkOfTurn(index, messages, "turn-agent")).toBe(firstBatch);
    expect(talkOfTurn(index, messages, "clarify:req-agent")).toBe(firstBatch);
    expect(talkOfTurn(index, messages, "turn-op")).toBeNull();
    expect(talkOfTurn(index, messages, "clarify:req-op")).toBeNull();
    expect(talkOfTurn(index, messages, "turn-unloaded")).toBeNull();
  });

  it("AM-14: Should veto synthetic clarify fallback for an operator turn with an intervening steer or an unloaded start", () => {
    const operatorSteered: AgentMessageSourceMessage[] = [
      operatorMsg("op-start", "Run the migration", 0, "turn-op-steered"),
      {
        id: "asst-op-1",
        role: "assistant",
        metadata: { custom: { turn_id: "turn-op-steered" } },
        content: [{ type: "text", id: "t-1", text: "Working...", turnId: "turn-op-steered" }],
      },
      receivedMsg("steer-mid", { offsetMs: 100 }),
      {
        id: "asst-op-2",
        role: "assistant",
        metadata: { custom: { turn_id: "turn-op-steered" } },
        content: [{ type: "text", id: "t-2", text: "Need a choice.", turnId: "turn-op-steered" }],
      },
      {
        id: "clarify:req-steered",
        role: "assistant",
        metadata: { custom: { turn_id: "clarify:req-steered" } },
        content: [
          {
            type: "data-compozy-event",
            id: "cl-steered",
            turnId: "clarify:req-steered",
            data: { type: CLARIFY_EVENT_TYPE, request_id: "req-steered", status: "pending" },
          },
        ],
      },
    ];
    const steeredIndex = buildIndex(operatorSteered, { startLoaded: true });
    expect(talkOfTurn(steeredIndex, operatorSteered, "turn-op-steered")).toBeNull();
    expect(talkOfTurn(steeredIndex, operatorSteered, "clarify:req-steered")).toBeNull();

    // Unloaded start: loaded window begins at an assistant message before a steer and clarify.
    const unloadedStart: AgentMessageSourceMessage[] = [
      {
        id: "asst-unloaded-1",
        role: "assistant",
        metadata: { custom: { turn_id: "turn-unloaded-start" } },
        content: [
          { type: "text", id: "t-u1", text: "Continuing...", turnId: "turn-unloaded-start" },
        ],
      },
      receivedMsg("steer-unloaded", { offsetMs: 100 }),
      {
        id: "asst-unloaded-2",
        role: "assistant",
        metadata: { custom: { turn_id: "turn-unloaded-start" } },
        content: [{ type: "text", id: "t-u2", text: "Checking...", turnId: "turn-unloaded-start" }],
      },
      {
        id: "clarify:req-unloaded",
        role: "assistant",
        metadata: { custom: { turn_id: "clarify:req-unloaded" } },
        content: [
          {
            type: "data-compozy-event",
            id: "cl-unloaded",
            turnId: "clarify:req-unloaded",
            data: { type: CLARIFY_EVENT_TYPE, request_id: "req-unloaded", status: "pending" },
          },
        ],
      },
    ];
    const unloadedIndex = buildIndex(unloadedStart, { startLoaded: false });
    expect(talkOfTurn(unloadedIndex, unloadedStart, "turn-unloaded-start")).toBeNull();
    expect(talkOfTurn(unloadedIndex, unloadedStart, "clarify:req-unloaded")).toBeNull();
  });

  it("Should return null from talkOfTurn when an unloaded window begins with an inbound steer without a turn boundary", () => {
    const windowStartsAtSteer: AgentMessageSourceMessage[] = [
      receivedMsg("steer-unloaded", { offsetMs: 100 }),
      {
        id: "asst-unloaded-2",
        role: "assistant",
        metadata: { custom: { turn_id: "turn-unloaded-start" } },
        content: [{ type: "text", id: "t-u2", text: "Checking...", turnId: "turn-unloaded-start" }],
      },
      {
        id: "clarify:req-unloaded",
        role: "assistant",
        metadata: { custom: { turn_id: "clarify:req-unloaded" } },
        content: [
          {
            type: "data-compozy-event",
            id: "cl-unloaded",
            turnId: "clarify:req-unloaded",
            data: { type: CLARIFY_EVENT_TYPE, request_id: "req-unloaded", status: "pending" },
          },
        ],
      },
    ];
    const unloadedIndex = buildIndex(windowStartsAtSteer, { startLoaded: false });
    expect(talkOfTurn(unloadedIndex, windowStartsAtSteer, "turn-unloaded-start")).toBeNull();
    expect(talkOfTurn(unloadedIndex, windowStartsAtSteer, "clarify:req-unloaded")).toBeNull();

    // Positive control: once a prior turn boundary is loaded inside an unloaded window, the
    // following agent-started turn still resolves to its opening agent message.
    const boundedAfterPrevTurn: AgentMessageSourceMessage[] = [
      {
        id: "asst-prev",
        role: "assistant",
        metadata: { custom: { turn_id: "turn-prev" } },
        content: [{ type: "text", id: "t-prev", text: "Earlier done.", turnId: "turn-prev" }],
      },
      receivedMsg("agent-start", { offsetMs: 200, turnId: "turn-curr" }),
      {
        id: "asst-curr",
        role: "assistant",
        metadata: { custom: { turn_id: "turn-curr" } },
        content: [{ type: "text", id: "t-curr", text: "Working...", turnId: "turn-curr" }],
      },
    ];
    const boundedIndex = buildIndex(boundedAfterPrevTurn, { startLoaded: false });
    const startingItem = itemOfRow(boundedIndex, transcriptRowKey("agent-start", null));
    expect(startingItem).not.toBeNull();
    expect(talkOfTurn(boundedIndex, boundedAfterPrevTurn, "turn-curr")).toBe(startingItem);
  });

  it("Should resolve talkOfTurn when a synthetic clarify message precedes the assistant turn that holds the tool call", () => {
    const clarifyFirstMessages: AgentMessageSourceMessage[] = [
      operatorMsg("op-hello", "hello reviewer", 0, "turn-hello"),
      {
        id: "turn-hello",
        role: "assistant",
        content: [{ type: "text", id: "t-hello", text: "Ready to review.", turnId: "turn-hello" }],
      },
      receivedMsg("am-clarify-q", { offsetMs: 100, turnId: "turn-clarify" }),
      {
        id: "clarify:req-first",
        role: "assistant",
        content: [
          {
            type: "data",
            name: "compozy-event",
            data: {
              type: CLARIFY_EVENT_TYPE,
              turn_id: "clarify:req-first",
              request_id: "req-first",
              raw: { status: "pending", request: { request_id: "req-first" } },
            },
          },
        ],
      },
      {
        id: "turn-clarify",
        role: "assistant",
        content: [
          {
            type: "tool-call",
            toolCallId: "am-clarify-tier",
            toolName: "compozy__clarify",
            turnId: "turn-clarify",
          },
        ],
      },
    ];
    const index = buildIndex(clarifyFirstMessages, { startLoaded: true });
    const initiating = itemOfRow(index, transcriptRowKey("am-clarify-q", null))!;
    expect(talkOfTurn(index, clarifyFirstMessages, "turn-clarify")).toBe(initiating);
    expect(talkOfTurn(index, clarifyFirstMessages, "clarify:req-first")).toBe(initiating);

    // Operator-started clarify-first turn stays vetoed.
    const operatorClarifyFirst: AgentMessageSourceMessage[] = [
      operatorMsg("op-clarify", "Ask me", 0, "turn-op-clarify"),
      {
        id: "clarify:req-op-first",
        role: "assistant",
        content: [
          {
            type: "data",
            name: "compozy-event",
            data: {
              type: CLARIFY_EVENT_TYPE,
              turn_id: "clarify:req-op-first",
              request_id: "req-op-first",
              raw: { status: "pending", request: { request_id: "req-op-first" } },
            },
          },
        ],
      },
      {
        id: "turn-op-clarify",
        role: "assistant",
        content: [
          {
            type: "tool-call",
            toolCallId: "op-clarify-call",
            toolName: "compozy__clarify",
            turnId: "turn-op-clarify",
          },
        ],
      },
    ];
    const opIndex = buildIndex(operatorClarifyFirst, { startLoaded: true });
    expect(talkOfTurn(opIndex, operatorClarifyFirst, "turn-op-clarify")).toBeNull();
    expect(talkOfTurn(opIndex, operatorClarifyFirst, "clarify:req-op-first")).toBeNull();
  });

  it("AM-16: Should compute inferred context in one chronological pass with multi-peer transcript order", () => {
    // Part 1: linear scaling on alternating one-way timestamped items from distinct peers.
    let peerSessionIdReads = 0;
    const countPeer = (sessionId: string): AgentMessagePeer => ({
      get sessionId() {
        peerSessionIdReads += 1;
        return sessionId;
      },
      workspaceId: "ws_1",
      agentName: "claude",
      titleAtSend: sessionId,
    });

    const totalItems = 120;
    const items: AgentMessageItem[] = [];
    const itemByKey = new Map<string, AgentMessageItem>();
    for (let i = 0; i < totalItems; i += 1) {
      const direction = i % 2 === 0 ? "in" : "out";
      const key = `item-${i}`;
      const item: AgentMessageItem = {
        key,
        source: direction === "in" ? "received" : "sent",
        direction,
        verb: "tells",
        peers: [countPeer(`${direction}-peer-${i}`)],
        timestampMs: AT + i * 1_000,
        row: transcriptRowKey(`m-${i}`, null),
        answers: [],
        wait: null,
        interim: false,
        held: false,
        send: direction === "out" ? "sent" : null,
        receipt: null,
      };
      items.push(item);
      itemByKey.set(key, item);
    }
    const oneWayIndex: AgentMessageIndex = {
      marks: [],
      sections: [{ moment: null, items }],
      markByAnchor: new Map(),
      hidden: new Set(),
      markOfItem: new Map(),
      itemByKey,
      textByRow: new Map(),
    };

    const rows = buildAgentMessageDrawerRows(oneWayIndex, false);
    expect(rows).toHaveLength(totalItems);
    for (const row of rows) {
      expect(row.kind === "item" ? row.quote : null).toBeNull();
    }
    // Linear one-pass reads each peer at most twice (lookup + record) plus samePeers continuation
    // checks; quadratic scans would perform thousands of peer reads.
    expect(peerSessionIdReads).toBeLessThanOrEqual(totalItems * 5);

    // Part 2: multi-peer context picks the last opposite-direction candidate in transcript order,
    // and respects a null timestamp on that latest candidate.
    const peerA: AgentMessagePeer = {
      sessionId: "sess-a",
      workspaceId: "ws_1",
      agentName: "claude",
      titleAtSend: "Alpha",
    };
    const peerB: AgentMessagePeer = {
      sessionId: "sess-b",
      workspaceId: "ws_1",
      agentName: "claude",
      titleAtSend: "Beta",
    };
    const fromA: AgentMessageItem = {
      key: "in-a",
      source: "received",
      direction: "in",
      verb: "tells",
      peers: [peerA],
      timestampMs: AT,
      row: transcriptRowKey("m-a", null),
      answers: [],
      wait: null,
      interim: false,
      held: false,
      send: null,
      receipt: null,
    };
    const fromB: AgentMessageItem = {
      key: "in-b",
      source: "received",
      direction: "in",
      verb: "tells",
      peers: [peerB],
      timestampMs: AT + 1_000,
      row: transcriptRowKey("m-b", null),
      answers: [],
      wait: null,
      interim: false,
      held: false,
      send: null,
      receipt: null,
    };
    const outBoth: AgentMessageItem = {
      key: "out-both",
      source: "sent",
      direction: "out",
      verb: "tells",
      peers: [peerA, peerB],
      timestampMs: AT + 2_000,
      row: transcriptRowKey("m-out", "session-message:c1"),
      answers: [],
      wait: null,
      interim: false,
      held: false,
      send: "sent",
      receipt: null,
    };
    const fromBNoTime: AgentMessageItem = {
      ...fromB,
      key: "in-b-null",
      timestampMs: null,
      row: transcriptRowKey("m-b-null", null),
    };
    const outAfterNull: AgentMessageItem = {
      ...outBoth,
      key: "out-after-null",
      timestampMs: AT + 3_000,
      row: transcriptRowKey("m-out-2", "session-message:c2"),
    };
    const multiItems = [fromA, fromB, outBoth, fromBNoTime, outAfterNull];
    const multiIndex: AgentMessageIndex = {
      marks: [],
      sections: [{ moment: null, items: multiItems }],
      markByAnchor: new Map(),
      hidden: new Set(),
      markOfItem: new Map(),
      itemByKey: new Map(multiItems.map(item => [item.key, item])),
      textByRow: new Map(),
    };

    expect(contextOf(multiIndex, outBoth.key)).toBe(fromB);
    expect(contextOf(multiIndex, outAfterNull.key)).toBeNull();
  });

  it("AM-01 records exact steer receipt identity per item and null on non-steer items", () => {
    const messages: AgentMessageSourceMessage[] = [
      operatorMsg("op-am01", "Work", 0, "turn-am01"),
      receivedMsg("in-am01", { offsetMs: 100 }),
      {
        id: "asst-am01",
        role: "assistant",
        content: [
          sentPart({
            toolCallId: "call-am01",
            messageId: "m-sent-am01",
            replyWatchId: "rw-am01",
            offsetMs: 200,
            turnId: "turn-am01",
          }),
          steerReceiptPart({
            id: "steer-part-a",
            authoredId: "m-steer-a",
            authoredText: "First steer from same peer",
            offsetMs: 300,
            turnId: "turn-am01",
          }),
          steerReceiptPart({
            id: "steer-part-b",
            authoredId: "m-steer-b",
            authoredText: "Second steer from same peer",
            offsetMs: 400,
            turnId: "turn-am01",
          }),
          steerReceiptPart({
            id: "steer-part-c",
            authoredId: "m-steer-c",
            kind: "transcript_marker.prompt_superseded",
            authoredText: "Superseded steer from same peer",
            offsetMs: 500,
            turnId: "turn-am01",
          }),
        ],
      },
      replyWakeMsg("wake-am01", { watchId: "rw-am01", offsetMs: 600 }),
    ];

    const index = buildIndex(messages);
    const items = index.sections[0]!.items;
    expect(items.map(item => item.source)).toEqual([
      "received",
      "sent",
      "steer",
      "steer",
      "steer",
      "reply",
    ]);
    expect(items[0]!.receipt).toBeNull();
    expect(items[1]!.receipt).toBeNull();
    expect(items[2]!.receipt).toEqual({ messageId: "m-steer-a", partId: "steer-part-a" });
    expect(items[3]!.receipt).toEqual({ messageId: "m-steer-b", partId: "steer-part-b" });
    expect(items[4]!.receipt).toEqual({ messageId: "m-steer-c", partId: "steer-part-c" });
    expect(items[5]!.receipt).toBeNull();
  });

  it("AM-02 keeps session steers across nested subagent parts and splits mixed session and operator steer rows", () => {
    // Nested provider-subagent part between two same-kind session steers: both steers stay indexed.
    const acrossNested = buildIndex([
      operatorMsg("op-nested", "Work", 0, "turn-nested"),
      {
        id: "asst-nested",
        role: "assistant",
        content: [
          {
            type: "tool-call",
            id: "sub-call-am02",
            toolCallId: "sub-call-am02",
            toolName: "Agent",
            args: { prompt: "Inspect" },
            state: "output-available",
            result: { ok: true },
            turnId: "turn-nested",
          },
          {
            type: "data-compozy-subagent",
            id: "sub-card-am02",
            turnId: "turn-nested",
            data: {
              subagent_id: "sub-am02",
              tool_call_id: "sub-call-am02",
              turn_id: "turn-nested",
              origin: "provider_native",
            },
          },
          steerReceiptPart({
            id: "st-nested-1",
            authoredId: "m-nested-1",
            authoredText: "First steer",
            offsetMs: 100,
            turnId: "turn-nested",
          }),
          {
            type: "text",
            id: "sub-txt-am02",
            text: "Nested subagent prose",
            parentToolCallId: "sub-call-am02",
            turnId: "turn-nested",
          },
          steerReceiptPart({
            id: "st-nested-2",
            authoredId: "m-nested-2",
            authoredText: "Second steer after nested part",
            offsetMs: 200,
            turnId: "turn-nested",
          }),
        ],
      },
    ]);

    expect(acrossNested.marks).toHaveLength(1);
    expect(acrossNested.sections[0]!.items.map(item => item.receipt)).toEqual([
      { messageId: "m-nested-1", partId: "st-nested-1" },
      { messageId: "m-nested-2", partId: "st-nested-2" },
    ]);

    // Mixed sequence of session and operator steers splits into separate rows so the operator
    // receipt remains visible and ends the mark while both session steers are indexed.
    const mixed = buildIndex([
      operatorMsg("op-mixed", "Work", 0, "turn-mixed"),
      {
        id: "asst-mixed",
        role: "assistant",
        content: [
          steerReceiptPart({
            id: "st-sess-1",
            authoredId: "m-sess-1",
            authoredText: "Session steer one",
            offsetMs: 100,
            turnId: "turn-mixed",
          }),
          operatorSteerPart({
            id: "st-op-1",
            authoredId: "m-op-1",
            authoredText: "Operator steer in between",
            offsetMs: 200,
            turnId: "turn-mixed",
          }),
          steerReceiptPart({
            id: "st-sess-2",
            authoredId: "m-sess-2",
            authoredText: "Session steer two",
            offsetMs: 300,
            turnId: "turn-mixed",
          }),
        ],
      },
    ]);

    expect(mixed.marks).toHaveLength(2);
    expect(mixed.marks[0]!.anchor).toBe(transcriptRowKey("asst-mixed", "data:st-sess-1"));
    expect(mixed.marks[1]!.anchor).toBe(transcriptRowKey("asst-mixed", "data:st-sess-2"));
    expect(mixed.hidden.has(transcriptRowKey("asst-mixed", "data:st-op-1"))).toBe(false);
    expect([...mixed.itemByKey.values()].map(item => item.receipt)).toEqual([
      { messageId: "m-sess-1", partId: "st-sess-1" },
      { messageId: "m-sess-2", partId: "st-sess-2" },
    ]);
  });

  it("AM-23 parses valid transcript row keys and rejects malformed keys", () => {
    expect(parseTranscriptRowKey(transcriptRowKey("msg-1", "text:t1"))).toEqual({
      messageId: "msg-1",
      rowId: "text:t1",
    });
    expect(parseTranscriptRowKey(transcriptRowKey("msg-2", null))).toEqual({
      messageId: "msg-2",
      rowId: null,
    });
    expect(parseTranscriptRowKey("not-json" as never)).toBeNull();
    expect(parseTranscriptRowKey(JSON.stringify(["only-one"]) as never)).toBeNull();
    expect(parseTranscriptRowKey(JSON.stringify(["", "row"]) as never)).toBeNull();
    expect(parseTranscriptRowKey(JSON.stringify(["msg-1", 42]) as never)).toBeNull();
  });

  it("AM-04 matches remote interim and final reply wakes via reply_watch_ids scoped by computer", () => {
    const base: AgentMessageSourceMessage[] = [
      operatorMsg("op-am04", "Ask three peers", 0, "turn-am04"),
      {
        id: "asst-am04",
        role: "assistant",
        content: [
          sentPart({
            toolCallId: "send-cmp-a",
            targetSessionId: target.sessionId,
            targetComputerId: STUDIO_ID,
            targetComputerName: "Mac Studio",
            replyWatchId: "rw-shared",
            offsetMs: 100,
            turnId: "turn-am04",
          }),
          sentPart({
            toolCallId: "send-cmp-b",
            targetSessionId: target.sessionId,
            targetComputerId: "cmp_other",
            targetComputerName: "Linux Box",
            replyWatchId: "rw-shared",
            offsetMs: 200,
            turnId: "turn-am04",
          }),
          sentPart({
            toolCallId: "send-local",
            targetSessionId: target.sessionId,
            replyWatchId: "rw-shared",
            offsetMs: 300,
            turnId: "turn-am04",
          }),
        ],
      },
    ];

    const interimWake = replyWakeMsg("wake-remote-rev1", {
      watchId: "remote-rev:1",
      watchIds: ["rw-shared"],
      interim: true,
      computerId: STUDIO_ID,
      computerName: "Mac Studio",
      title: "Studio worker",
      reason: "completed",
      summary: "Working on it",
      offsetMs: 400,
    });

    const afterInterim = buildIndex([...base, interimWake]);
    const sendAInterim = itemOfRow(
      afterInterim,
      transcriptRowKey("asst-am04", "session-message:send-cmp-a")
    )!;
    const sendBInterim = itemOfRow(
      afterInterim,
      transcriptRowKey("asst-am04", "session-message:send-cmp-b")
    )!;
    const sendLocalInterim = itemOfRow(
      afterInterim,
      transcriptRowKey("asst-am04", "session-message:send-local")
    )!;
    const interimItem = itemOfRow(afterInterim, transcriptRowKey("wake-remote-rev1", null))!;

    expect(interimItem.interim).toBe(true);
    expect(interimItem.answers).toEqual([sendAInterim.key]);
    expect(sendAInterim.wait).toBe("open");
    expect(sendBInterim.wait).toBe("open");
    expect(sendLocalInterim.wait).toBe("open");
    expect(sendAInterim.peers[0]!.titleAtSend).toBe("Studio worker");

    const finalWake = replyWakeMsg("wake-remote-rev2", {
      watchId: "remote-rev:2",
      watchIds: ["rw-shared"],
      computerId: STUDIO_ID,
      computerName: "Mac Studio",
      title: "Studio worker",
      reason: "completed",
      summary: "Done.",
      offsetMs: 500,
    });

    const afterFinal = buildIndex([...base, interimWake, finalWake]);
    const sendAFinal = itemOfRow(
      afterFinal,
      transcriptRowKey("asst-am04", "session-message:send-cmp-a")
    )!;
    const sendBFinal = itemOfRow(
      afterFinal,
      transcriptRowKey("asst-am04", "session-message:send-cmp-b")
    )!;
    const sendLocalFinal = itemOfRow(
      afterFinal,
      transcriptRowKey("asst-am04", "session-message:send-local")
    )!;
    const finalItem = itemOfRow(afterFinal, transcriptRowKey("wake-remote-rev2", null))!;

    expect(finalItem.answers).toEqual([sendAFinal.key]);
    expect(sendAFinal.wait).toBe("completed");
    expect(sendBFinal.wait).toBe("open");
    expect(sendLocalFinal.wait).toBe("open");
  });

  it("AM-05 counts only successful owning sends for explicit answer resolution while keeping failed reply links", () => {
    const incoming = receivedMsg("q-am05", {
      authoredId: "q-am05",
      notifyOnComplete: true,
      replyWatchId: "rw-am05",
      turnId: "turn-am05",
      offsetMs: 0,
    });

    // Running explicit reply: received question stays open, attempted reply keeps its link.
    const runningIndex = buildIndex([
      incoming,
      {
        id: "asst-am05",
        role: "assistant",
        status: { type: "running" },
        metadata: { custom: { turn_id: "turn-am05" } },
        content: [
          sentPart({
            toolCallId: "reply-1",
            targetSessionId: SENDER_ID,
            inReplyTo: "q-am05",
            state: "running",
            offsetMs: 100,
            turnId: "turn-am05",
          }),
        ],
      },
    ]);
    const qRunning = itemOfRow(runningIndex, transcriptRowKey("q-am05", null))!;
    const ansRunning = itemOfRow(
      runningIndex,
      transcriptRowKey("asst-am05", "session-message:reply-1")
    )!;
    expect(qRunning.wait).toBe("open");
    expect(ansRunning.send).toBe("sending");
    expect(ansRunning.answers).toEqual([qRunning.key]);

    // Failed explicit reply: received question stays open, failed reply keeps its link and state.
    const failedIndex = buildIndex([
      incoming,
      {
        id: "asst-am05",
        role: "assistant",
        status: { type: "running" },
        metadata: { custom: { turn_id: "turn-am05" } },
        content: [
          sentPart({
            toolCallId: "reply-1",
            targetSessionId: SENDER_ID,
            inReplyTo: "q-am05",
            state: "error",
            offsetMs: 100,
            turnId: "turn-am05",
          }),
        ],
      },
    ]);
    const qFailed = itemOfRow(failedIndex, transcriptRowKey("q-am05", null))!;
    const ansFailed = itemOfRow(
      failedIndex,
      transcriptRowKey("asst-am05", "session-message:reply-1")
    )!;
    expect(qFailed.wait).toBe("open");
    expect(ansFailed.send).toBe("failed");
    expect(ansFailed.answers).toEqual([qFailed.key]);

    // Non-owner duplicate part from a split call must not resolve the received request when the owner failed.
    const splitFailedIndex = buildIndex([
      incoming,
      {
        id: "asst-am05-part1",
        role: "assistant",
        metadata: { custom: { turn_id: "turn-am05" } },
        content: [
          sentPart({
            toolCallId: "reply-split",
            targetSessionId: SENDER_ID,
            inReplyTo: "q-am05",
            state: "done",
            offsetMs: 100,
            turnId: "turn-am05",
          }),
        ],
      },
      {
        id: "asst-am05-part2",
        role: "assistant",
        status: { type: "running" },
        metadata: { custom: { turn_id: "turn-am05" } },
        content: [
          sentPart({
            toolCallId: "reply-split",
            targetSessionId: SENDER_ID,
            inReplyTo: "q-am05",
            state: "error",
            offsetMs: 150,
            turnId: "turn-am05",
          }),
        ],
      },
    ]);
    expect(itemOfRow(splitFailedIndex, transcriptRowKey("q-am05", null))!.wait).toBe("open");

    // Subsequent successful explicit reply resolves the received request before the incoming turn ends.
    const succeededIndex = buildIndex([
      incoming,
      {
        id: "asst-am05",
        role: "assistant",
        status: { type: "running" },
        metadata: { custom: { turn_id: "turn-am05" } },
        content: [
          sentPart({
            toolCallId: "reply-1",
            targetSessionId: SENDER_ID,
            inReplyTo: "q-am05",
            state: "error",
            offsetMs: 100,
            turnId: "turn-am05",
          }),
          sentPart({
            toolCallId: "reply-2",
            targetSessionId: SENDER_ID,
            inReplyTo: "q-am05",
            state: "done",
            offsetMs: 200,
            turnId: "turn-am05",
          }),
        ],
      },
    ]);
    const qSucceeded = itemOfRow(succeededIndex, transcriptRowKey("q-am05", null))!;
    const ansSucceeded = itemOfRow(
      succeededIndex,
      transcriptRowKey("asst-am05", "session-message:reply-2")
    )!;
    expect(qSucceeded.wait).toBeNull();
    expect(ansSucceeded.send).toBe("sent");
    expect(ansSucceeded.answers).toEqual([qSucceeded.key]);
  });

  it("AM-08 keeps two sends split across an operator permission before approval, after approval, and after reload while automatic approvals stay neutral", () => {
    const makeTranscript = (opts: {
      decision?: string;
      resolvedBy?: string;
      toolState: "input-available" | "output-available";
    }): AgentMessageSourceMessage[] => [
      operatorMsg("op-am08", "Run and notify", 0, "turn-am08"),
      {
        id: "asst-am08",
        role: "assistant",
        content: [
          sentPart({
            toolCallId: "send-before",
            messageId: "m-before",
            offsetMs: 100,
            turnId: "turn-am08",
          }),
          {
            type: "tool-call",
            id: "bash-am08",
            toolCallId: "bash-am08",
            toolName: "Bash",
            args: { command: "rm -rf tmp" },
            state: opts.toolState,
            ...(opts.toolState === "output-available" ? { result: { ok: true } } : {}),
            turnId: "turn-am08",
          },
          {
            type: "data-compozy-permission",
            id: "perm-am08",
            turnId: "turn-am08",
            data: {
              type: "permission_request",
              request_id: "req-am08",
              tool_name: "Bash",
              tool_call_id: "bash-am08",
              turn_id: "turn-am08",
              ...(opts.decision ? { decision: opts.decision } : {}),
              ...(opts.resolvedBy ? { resolved_by: opts.resolvedBy } : {}),
            },
          },
          sentPart({
            toolCallId: "send-after",
            messageId: "m-after",
            offsetMs: 300,
            turnId: "turn-am08",
          }),
        ],
      },
    ];

    const pending = buildIndex(makeTranscript({ toolState: "input-available" }));
    const approved = buildIndex(
      makeTranscript({
        decision: "allow-once",
        resolvedBy: "operator",
        toolState: "input-available",
      })
    );
    const reloaded = buildIndex(
      makeTranscript({
        decision: "allow-once",
        resolvedBy: "operator",
        toolState: "output-available",
      })
    );
    const automatic = buildIndex(
      makeTranscript({
        decision: "allow-always",
        resolvedBy: "policy",
        toolState: "output-available",
      })
    );

    for (const [label, index] of [
      ["pending", pending],
      ["approved", approved],
      ["reloaded", reloaded],
    ] as const) {
      expect(index.marks, label).toHaveLength(2);
      expect(index.marks[0]!.anchor, label).toBe(
        transcriptRowKey("asst-am08", "session-message:send-before")
      );
      expect(index.marks[1]!.anchor, label).toBe(
        transcriptRowKey("asst-am08", "session-message:send-after")
      );
    }

    expect(automatic.marks).toHaveLength(1);
    expect(automatic.marks[0]!.itemKeys).toHaveLength(2);
  });

  it("AM-15 skips settled-prefix row rebuilds on live text deltas and keeps agentMessageSourcesById stable across streaming", () => {
    const settledPrefix: AgentMessageSourceMessage[] = [
      operatorMsg("op-am15-1", "Check peers", 0, "turn-1"),
      receivedMsg("in-am15", { offsetMs: 100, turnId: "turn-1" }),
      {
        id: "asst-am15-settled",
        role: "assistant",
        content: [
          sentPart({
            toolCallId: "send-am15",
            messageId: "m-am15",
            replyWatchId: "rw-am15",
            offsetMs: 200,
            turnId: "turn-1",
          }),
          {
            type: "text",
            id: "prose-am15",
            text: "Waiting on peer.",
            timestamp: isoAt(300),
            turnId: "turn-1",
          },
        ],
      },
      replyWakeMsg("wake-am15", { watchId: "rw-am15", offsetMs: 400 }),
      operatorMsg("op-am15-2", "Summarize", 500, "turn-2"),
    ];
    const makeLive = (text: string): AgentMessageSourceMessage => ({
      id: "asst-am15-live",
      role: "assistant",
      status: { type: "running" },
      content: [{ type: "text", id: "live-am15", text, state: "streaming", turnId: "turn-2" }],
    });

    const settledIds = new Set(settledPrefix.map(message => message.id));
    let settledRowCalls = 0;
    const runWithSpy = (messages: readonly AgentMessageSourceMessage[]) => {
      const inner = createAgentMessageRows(messages, {
        provenance: steerProvenanceForMessages(messages, "en"),
      });
      return agentMessageIndex(messages, {
        startLoaded: true,
        rowsOf: message => {
          if (settledIds.has(message.id)) settledRowCalls += 1;
          return inner(message);
        },
      });
    };

    const firstMessages = [...settledPrefix, makeLive("tok-0")];
    const firstIndex = runWithSpy(firstMessages);
    expect(settledRowCalls).toBe(settledPrefix.length);

    const firstSources = agentMessageSourcesById(firstMessages, firstIndex);
    expect(firstSources.has("asst-am15-live")).toBe(false);
    expect(firstSources.has("in-am15")).toBe(true);
    expect(firstSources.has("asst-am15-settled")).toBe(true);
    expect(firstSources.has("wake-am15")).toBe(true);
    expect(firstSources.has("op-am15-1")).toBe(true);

    let heldSources = firstSources;
    for (let step = 1; step <= 100; step += 1) {
      const nextMessages = [...settledPrefix, makeLive(`tok-${step}`)];
      const nextIndex = runWithSpy(nextMessages);
      expect(nextIndex).toBe(firstIndex);
      const nextSources = agentMessageSourcesById(nextMessages, nextIndex, heldSources);
      expect(nextSources).toBe(firstSources);
      heldSources = nextSources;
    }

    // Settled prefix rows were never recomputed across the 100 streaming deltas.
    expect(settledRowCalls).toBe(settledPrefix.length);

    // Updating a referenced message yields a new Map with the updated object.
    const updatedOp = operatorMsg("op-am15-1", "Check peers (edited)", 0, "turn-1");
    const updatedMessages = [updatedOp, ...settledPrefix.slice(1), makeLive("tok-101")];
    const updatedSources = agentMessageSourcesById(updatedMessages, firstIndex, heldSources);
    expect(updatedSources).not.toBe(firstSources);
    expect(updatedSources.get("op-am15-1")).toBe(updatedOp);
  });

  it("AM-17 keeps a watched question open across an explicit answer and interim wake until the final watch outcome, and completes unwatched questions on explicit answer", () => {
    const watchedAsk: AgentMessageSourceMessage[] = [
      operatorMsg("op-am17", "Ask peer", 0, "turn-am17"),
      {
        id: "asst-am17",
        role: "assistant",
        content: [
          sentPart({
            toolCallId: "ask-watched",
            targetSessionId: SENDER_ID,
            messageId: "q-watched",
            replyWatchId: "rw-watched",
            state: "done",
            offsetMs: 100,
            turnId: "turn-am17",
          }),
        ],
      },
      receivedMsg("ans-watched", {
        sessionId: SENDER_ID,
        inReplyTo: "q-watched",
        offsetMs: 200,
      }),
      replyWakeMsg("wake-interim-watched", {
        watchId: "rw-watched",
        sessionId: SENDER_ID,
        interim: true,
        offsetMs: 300,
      }),
    ];

    const withExplicitAndInterim = buildIndex(watchedAsk);
    const askOpen = itemOfRow(
      withExplicitAndInterim,
      transcriptRowKey("asst-am17", "session-message:ask-watched")
    )!;
    const explicitAns = itemOfRow(withExplicitAndInterim, transcriptRowKey("ans-watched", null))!;
    expect(explicitAns.answers).toEqual([askOpen.key]);
    expect(askOpen.wait).toBe("open");

    const withExpired = buildIndex([
      ...watchedAsk,
      replyWakeMsg("wake-expired-watched", {
        watchId: "rw-watched",
        sessionId: SENDER_ID,
        reason: "expired",
        offsetMs: 400,
      }),
    ]);
    expect(
      itemOfRow(withExpired, transcriptRowKey("asst-am17", "session-message:ask-watched"))!.wait
    ).toBe("expired");

    const withFailed = buildIndex([
      ...watchedAsk,
      replyWakeMsg("wake-failed-watched", {
        watchId: "rw-watched",
        sessionId: SENDER_ID,
        reason: "failed",
        offsetMs: 400,
      }),
    ]);
    expect(
      itemOfRow(withFailed, transcriptRowKey("asst-am17", "session-message:ask-watched"))!.wait
    ).toBe("failed");

    // Without a watch, a successful explicit answer completes the question.
    const unwatched = buildIndex([
      operatorMsg("op-am17-nw", "Ask without watch", 0, "turn-nw"),
      {
        id: "asst-am17-nw",
        role: "assistant",
        content: [
          {
            type: "tool-call",
            id: "ask-unwatched",
            toolCallId: "ask-unwatched",
            toolName: "compozy__session_prompt",
            args: { session_id: SENDER_ID, message: "Ping?", notify_on_complete: true },
            state: "output-available",
            result: { ok: true },
            turnId: "turn-nw",
          },
          sentPart({
            toolCallId: "ask-unwatched",
            targetSessionId: SENDER_ID,
            messageId: "q-unwatched",
            state: "done",
            offsetMs: 100,
            turnId: "turn-nw",
          }),
        ],
      },
      receivedMsg("ans-unwatched", {
        sessionId: SENDER_ID,
        inReplyTo: "q-unwatched",
        offsetMs: 200,
      }),
    ]);
    const askUnwatched = itemOfRow(
      unwatched,
      transcriptRowKey("asst-am17-nw", "session-message:ask-unwatched")
    )!;
    const ansUnwatched = itemOfRow(unwatched, transcriptRowKey("ans-unwatched", null))!;
    expect(ansUnwatched.answers).toEqual([askUnwatched.key]);
    expect(askUnwatched.wait).toBe("completed");
  });

  it("AM-02 splits inherited-origin session supersession from a following operator supersession with and without the drawer", () => {
    const asstInitial: AgentMessageSourceMessage = {
      id: "asst-am02-inh-1",
      role: "assistant",
      content: [
        steerReceiptPart({
          id: "st-inh-initial",
          authoredId: "m-inh-sess",
          authoredText: "Use v2 endpoint",
          offsetMs: 100,
          turnId: "turn-inh-1",
        }),
      ],
    };
    const asstSuperseded: AgentMessageSourceMessage = {
      id: "asst-am02-inh-2",
      role: "assistant",
      content: [
        {
          type: "data-compozy-event",
          id: "st-inh-sup",
          timestamp: isoAt(200),
          turnId: "turn-inh-2",
          data: {
            type: "transcript_marker.created",
            turn_id: "turn-inh-2",
            timestamp: isoAt(200),
            marker: {
              kind: PROMPT_SUPERSEDED_MARKER,
              occurred_at: isoAt(200),
              evidence: {
                message_id: "m-inh-sess",
                target_turn_id: "turn-inh-2",
              },
            },
          },
        },
        operatorSteerPart({
          id: "st-op-sup",
          authoredId: "m-inh-op",
          authoredText: "Operator replacement",
          kind: PROMPT_SUPERSEDED_MARKER,
          offsetMs: 300,
          turnId: "turn-inh-2",
        }),
      ],
    };
    const messages: AgentMessageSourceMessage[] = [
      operatorMsg("op-am02-inh", "Work", 0, "turn-inh-1"),
      asstInitial,
      asstSuperseded,
    ];

    const provenance = steerProvenanceForMessages(messages, "en");
    const transcriptRows = deriveSessionRows(
      toTimelineParts(asstSuperseded),
      { steerProvenance: provenance },
      "en"
    );
    expect(transcriptRows.map(row => row.id)).toEqual(["data:st-inh-sup", "data:st-op-sup"]);

    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useAgentMessageIndex(), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>
          <SessionTranscriptThreadProvider
            messages={messages as unknown as readonly ThreadMessage[]}
            status="success"
            error={null}
            hasOlder={false}
            retry={() => undefined}
          >
            <SteerProvenanceProvider>{children}</SteerProvenanceProvider>
          </SessionTranscriptThreadProvider>
        </QueryClientProvider>
      ),
    });

    const index = result.current;
    expect(index.marks).toHaveLength(1);
    expect(index.marks[0]!.anchor).toBe(transcriptRowKey("asst-am02-inh-2", "data:st-inh-sup"));
    expect(index.hidden.has(transcriptRowKey("asst-am02-inh-2", "data:st-op-sup"))).toBe(false);
    expect([...index.itemByKey.values()].map(item => item.receipt)).toEqual([
      { messageId: "m-inh-sess", partId: "st-inh-sup" },
    ]);
  });

  it("AM-08 separates two same-kind session steers across a removed operator permission while automatic approvals stay neutral", () => {
    const makeSteerTranscript = (opts: {
      decision?: string;
      resolvedBy?: string;
      toolState: "input-available" | "output-available";
    }): AgentMessageSourceMessage[] => [
      operatorMsg("op-am08-st", "Run and steer", 0, "turn-am08-st"),
      {
        id: "asst-am08-st",
        role: "assistant",
        content: [
          {
            type: "tool-call",
            id: "bash-am08-st",
            toolCallId: "bash-am08-st",
            toolName: "Bash",
            args: { command: "rm -rf tmp" },
            state: opts.toolState,
            ...(opts.toolState === "output-available" ? { result: { ok: true } } : {}),
            turnId: "turn-am08-st",
          },
          steerReceiptPart({
            id: "st-before-perm",
            authoredId: "m-st-before",
            authoredText: "First session steer",
            offsetMs: 100,
            turnId: "turn-am08-st",
          }),
          {
            type: "data-compozy-permission",
            id: "perm-am08-st",
            turnId: "turn-am08-st",
            data: {
              type: "permission_request",
              request_id: "req-am08-st",
              tool_name: "Bash",
              tool_call_id: "bash-am08-st",
              turn_id: "turn-am08-st",
              ...(opts.decision ? { decision: opts.decision } : {}),
              ...(opts.resolvedBy ? { resolved_by: opts.resolvedBy } : {}),
            },
          },
          {
            type: "data-compozy-event",
            id: "tick-am08-st",
            turnId: "turn-am08-st",
            data: { type: "runtime_progress" },
          },
          steerReceiptPart({
            id: "st-after-perm",
            authoredId: "m-st-after",
            authoredText: "Second session steer",
            offsetMs: 300,
            turnId: "turn-am08-st",
          }),
        ],
      },
    ];

    for (const [label, opts] of [
      ["pending", { toolState: "input-available" as const }],
      [
        "approved",
        { decision: "allow-once", resolvedBy: "operator", toolState: "input-available" as const },
      ],
      [
        "reloaded",
        { decision: "allow-once", resolvedBy: "operator", toolState: "output-available" as const },
      ],
    ] as const) {
      const messages = makeSteerTranscript(opts);
      const provenance = steerProvenanceForMessages(messages, "en");
      const rows = deriveSessionRows(
        toTimelineParts(messages[1]!),
        { steerProvenance: provenance },
        "en"
      );
      const dataRowIds = rows.filter(row => row.kind === "data").map(row => row.id);
      expect(dataRowIds, label).toContain("data:st-before-perm");
      expect(dataRowIds, label).toContain("data:st-after-perm");

      const index = buildIndex(messages);
      expect(index.marks, label).toHaveLength(2);
      expect(index.marks[0]!.anchor, label).toBe(
        transcriptRowKey("asst-am08-st", "data:st-before-perm")
      );
      expect(index.marks[1]!.anchor, label).toBe(
        transcriptRowKey("asst-am08-st", "data:st-after-perm")
      );
    }

    const automaticMessages = makeSteerTranscript({
      decision: "allow-always",
      resolvedBy: "policy",
      toolState: "output-available",
    });
    const automatic = buildIndex(automaticMessages);
    expect(automatic.marks).toHaveLength(1);
    expect(automatic.marks[0]!.itemKeys).toHaveLength(2);
  });

  it("AM-03 exposes derived textByRow for answers joined across a late component and for agent moments using one timestamp rule", () => {
    const t1 = AT + 100;
    const t2 = AT + 200;
    const t3 = AT + 300;
    const t4 = AT + 400;
    const messages: AgentMessageSourceMessage[] = [
      receivedMsg("in-am03", {
        sessionId: SENDER_ID,
        authoredId: "q-am03",
        replyWatchId: "rw-am03",
        offsetMs: 0,
      }),
      {
        id: "asst-am03",
        role: "assistant",
        metadata: {
          custom: {
            sent_replies: [
              {
                watch_id: "rw-am03",
                message_id: "q-am03",
                sender_session_id: SENDER_ID,
                sender_workspace_id: WS,
                sender_agent_name: "claude",
                sender_title: sender.title,
                interim: false,
              },
            ],
          },
        },
        content: [
          {
            type: "tool-call",
            id: "tool-pre-am03",
            toolCallId: "tool-pre-am03",
            toolName: "linear_get_issue",
            args: { id: "ENG-1" },
            state: "output-available",
            result: { ok: true },
            turnId: "turn-am03",
          },
          {
            type: "text",
            id: "t-mom-1",
            text: "Checking issue ",
            timestamp: new Date(t1).toISOString(),
            turnId: "turn-am03",
          },
          {
            type: "data-compozy-component",
            id: "comp-pre-am03",
            turnId: "turn-am03",
            data: {
              block_id: "blk-pre-am03",
              origin: "tool",
              component_id: "ext.linear.issue",
              title: "Linear issue",
              extension: "linear",
              tool_call_id: "tool-pre-am03",
              status: "ok",
              block: { block: "v1", root: { type: "text", value: "ENG-1" } },
            },
          },
          {
            type: "text",
            id: "t-mom-2",
            text: "ENG-1 first.",
            timestamp: new Date(t2).toISOString(),
            turnId: "turn-am03",
          },
          sentPart({
            toolCallId: "send-am03",
            messageId: "m-am03-side",
            offsetMs: 250,
            turnId: "turn-am03",
          }),
          {
            type: "tool-call",
            id: "tool-ans-am03",
            toolCallId: "tool-ans-am03",
            toolName: "linear_get_issue",
            args: { id: "ENG-2" },
            state: "output-available",
            result: { ok: true },
            turnId: "turn-am03",
          },
          {
            type: "text",
            id: "t-ans-1",
            text: "First half of answer. ",
            timestamp: new Date(t3).toISOString(),
            turnId: "turn-am03",
          },
          {
            type: "data-compozy-component",
            id: "comp-ans-am03",
            turnId: "turn-am03",
            data: {
              block_id: "blk-ans-am03",
              origin: "tool",
              component_id: "ext.linear.issue",
              title: "Linear issue",
              extension: "linear",
              tool_call_id: "tool-ans-am03",
              status: "ok",
              block: { block: "v1", root: { type: "text", value: "ENG-2" } },
            },
          },
          {
            type: "text",
            id: "t-ans-2",
            text: "Second half of answer.",
            timestamp: new Date(t4).toISOString(),
            turnId: "turn-am03",
          },
        ],
      },
    ];

    const index = buildIndex(messages);
    const answerRow = transcriptRowKey("asst-am03", "text:t-ans-1");
    const momentRow = transcriptRowKey("asst-am03", "text:t-mom-1");
    const answerItem = itemOfRow(index, answerRow);
    expect(answerItem?.source).toBe("answer");
    expect(answerItem?.timestampMs).toBe(t4);
    expect(index.textByRow.get(answerRow)).toEqual({
      text: "First half of answer. Second half of answer.",
      timestampMs: t4,
    });
    expect(index.sections.some(section => section.moment?.row === momentRow)).toBe(true);
    expect(index.textByRow.get(momentRow)).toEqual({
      text: "Checking issue ENG-1 first.",
      timestampMs: t2,
    });

    const editedTextByRow = new Map(index.textByRow);
    editedTextByRow.set(answerRow, { text: "Changed text", timestampMs: t4 });
    expect(sameAgentMessageIndex(index, { ...index, textByRow: editedTextByRow })).toBe(false);
  });

  it("AM-25 invalidates both tail caches when an empty running assistant changes ID or primary turn ID", () => {
    const question = receivedMsg("in-am25", {
      sessionId: SENDER_ID,
      authoredId: "q-am25",
      replyWatchId: "rw-am25",
      turnId: "turn-T",
      offsetMs: 0,
    });
    const tailT: AgentMessageSourceMessage = {
      id: "turn-T",
      role: "assistant",
      status: { type: "running" },
      content: [],
    };
    const tailU: AgentMessageSourceMessage = {
      id: "turn-U",
      role: "assistant",
      status: { type: "running" },
      content: [],
    };

    const warm1 = buildIndex([question, tailT]);
    expect(itemOfRow(warm1, transcriptRowKey("in-am25", null))?.wait).toBe("open");

    const warm2 = buildIndex([question, tailU]);
    const fresh2 = buildIndex([{ ...question }, tailU]);
    expect(itemOfRow(fresh2, transcriptRowKey("in-am25", null))?.wait).toBeNull();
    expect(itemOfRow(warm2, transcriptRowKey("in-am25", null))?.wait).toBe(
      itemOfRow(fresh2, transcriptRowKey("in-am25", null))?.wait
    );

    // Same invariant through the real useAgentMessageIndex hook cache (and primary turn_id change).
    const sameIdTurnT: AgentMessageSourceMessage = {
      id: "asst-am25",
      role: "assistant",
      status: { type: "running" },
      metadata: { custom: { turn_id: "turn-T" } },
      content: [],
    };
    const sameIdTurnU: AgentMessageSourceMessage = {
      id: "asst-am25",
      role: "assistant",
      status: { type: "running" },
      metadata: { custom: { turn_id: "turn-U" } },
      content: [],
    };
    const hookQuestion = receivedMsg("in-am25-hook", {
      sessionId: SENDER_ID,
      authoredId: "q-am25-hook",
      replyWatchId: "rw-am25-hook",
      turnId: "turn-T",
      offsetMs: 0,
    });
    let currentMessages = [hookQuestion, tailT] as unknown as readonly ThreadMessage[];
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const hook = renderHook(() => useAgentMessageIndex(), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>
          <SessionTranscriptThreadProvider
            messages={currentMessages}
            status="success"
            error={null}
            hasOlder={false}
            retry={() => undefined}
          >
            {children}
          </SessionTranscriptThreadProvider>
        </QueryClientProvider>
      ),
    });
    expect(itemOfRow(hook.result.current, transcriptRowKey("in-am25-hook", null))?.wait).toBe(
      "open"
    );

    currentMessages = [hookQuestion, tailU] as unknown as readonly ThreadMessage[];
    hook.rerender();
    expect(itemOfRow(hook.result.current, transcriptRowKey("in-am25-hook", null))?.wait).toBeNull();

    currentMessages = [hookQuestion, sameIdTurnT] as unknown as readonly ThreadMessage[];
    hook.rerender();
    expect(itemOfRow(hook.result.current, transcriptRowKey("in-am25-hook", null))?.wait).toBe(
      "open"
    );

    currentMessages = [hookQuestion, sameIdTurnU] as unknown as readonly ThreadMessage[];
    hook.rerender();
    expect(itemOfRow(hook.result.current, transcriptRowKey("in-am25-hook", null))?.wait).toBeNull();
  });

  it("AM-15 keeps index, sourcesById, and mark renders stable when prose streams after an unchanged send in the live tail", () => {
    const settledPrefix: AgentMessageSourceMessage[] = [
      operatorMsg("op-am15-mixed", "Ask peer then write", 0, "turn-mixed"),
    ];
    const makeMixedLive = (
      prose: string,
      opts: { body?: string; sendState?: "running" | "done" | "error"; errorText?: string } = {}
    ): AgentMessageSourceMessage => ({
      id: "asst-am15-mixed",
      role: "assistant",
      status: { type: "running" },
      content: [
        {
          type: "tool-call",
          id: "call-am15-mixed",
          toolCallId: "call-am15-mixed",
          toolName: "compozy__session_prompt",
          args: { session_id: target.sessionId, message: opts.body ?? "Check retry budget" },
          state: opts.sendState === "running" ? "input-available" : "output-available",
          ...(opts.sendState === "error"
            ? { isError: true, errorText: opts.errorText ?? "Peer unavailable" }
            : opts.sendState === "running"
              ? {}
              : { result: { message_id: "m-am15-mixed" } }),
          timestamp: isoAt(100),
          turnId: "turn-mixed",
        },
        sentPart({
          toolCallId: "call-am15-mixed",
          messageId: "m-am15-mixed",
          replyWatchId: "rw-am15-mixed",
          state: opts.sendState ?? "done",
          offsetMs: 100,
          turnId: "turn-mixed",
        }),
        {
          type: "text",
          id: "live-prose-am15-mixed",
          text: prose,
          state: "streaming",
          timestamp: isoAt(200),
          turnId: "turn-mixed",
        },
      ],
    });

    let settledRowCalls = 0;
    const runWithSpy = (messages: readonly AgentMessageSourceMessage[]) => {
      const inner = createAgentMessageRows(messages, {
        provenance: steerProvenanceForMessages(messages, "en"),
      });
      return agentMessageIndex(messages, {
        startLoaded: true,
        rowsOf: message => {
          if (message.id === "op-am15-mixed") settledRowCalls += 1;
          return inner(message);
        },
      });
    };

    const firstMessages = [...settledPrefix, makeMixedLive("tok-0")];
    const firstIndex = runWithSpy(firstMessages);
    expect(settledRowCalls).toBe(1);
    const firstSources = agentMessageSourcesById(firstMessages, firstIndex);
    expect(firstSources.has("asst-am15-mixed")).toBe(true);

    let heldSources = firstSources;
    for (let step = 1; step <= 20; step += 1) {
      const nextMessages = [...settledPrefix, makeMixedLive(`tok-${step}`)];
      const nextIndex = runWithSpy(nextMessages);
      expect(nextIndex).toBe(firstIndex);
      const nextSources = agentMessageSourcesById(nextMessages, nextIndex, heldSources);
      expect(nextSources).toBe(firstSources);
      heldSources = nextSources;
    }
    expect(settledRowCalls).toBe(1);

    // Changing the send's body text invalidates sourcesById so the drawer sees the new text.
    const editedBodyMessages = [
      ...settledPrefix,
      makeMixedLive("tok-21", { body: "Check updated retry budget" }),
    ];
    const editedSources = agentMessageSourcesById(editedBodyMessages, firstIndex, heldSources);
    expect(editedSources).not.toBe(firstSources);

    // Real transcript provider: count mark renders for both plain prose and prose after a send.
    let markRenders = 0;
    const MarkProbe = memo(function MarkProbe({ index }: { index: AgentMessageIndex }) {
      markRenders += 1;
      const mark = index.marks[0];
      return mark ? <AgentMessageMark mark={mark} /> : null;
    });
    function ProviderProbe() {
      const index = useAgentMessageIndex();
      return <MarkProbe index={index} />;
    }

    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const renderProbe = (messages: readonly AgentMessageSourceMessage[]) => (
      <QueryClientProvider client={queryClient}>
        <LocaleProvider locale="en">
          <UIProvider>
            <TooltipProvider>
              <SessionTranscriptThreadProvider
                messages={messages as unknown as readonly ThreadMessage[]}
                status="success"
                error={null}
                hasOlder={false}
                retry={() => undefined}
              >
                <SteerProvenanceProvider>
                  <ProviderProbe />
                </SteerProvenanceProvider>
              </SessionTranscriptThreadProvider>
            </TooltipProvider>
          </UIProvider>
        </LocaleProvider>
      </QueryClientProvider>
    );

    const { rerender, unmount } = render(
      renderProbe([...settledPrefix, makeMixedLive("stream-0")])
    );
    const rendersAfterMount = markRenders;
    for (let step = 1; step <= 5; step += 1) {
      rerender(renderProbe([...settledPrefix, makeMixedLive(`stream-${step}`)]));
    }
    expect(markRenders).toBe(rendersAfterMount);
    unmount();

    // Plain prose tail after an earlier marked message also triggers zero extra mark renders.
    const plainPrefix: AgentMessageSourceMessage[] = [
      operatorMsg("op-am15-plain", "Ask peer", 0, "turn-p1"),
      receivedMsg("in-am15-plain", { offsetMs: 100, turnId: "turn-p1" }),
      operatorMsg("op-am15-plain-2", "Answer me", 200, "turn-p2"),
    ];
    const makePlainLive = (prose: string): AgentMessageSourceMessage => ({
      id: "asst-am15-plain-live",
      role: "assistant",
      status: { type: "running" },
      content: [
        {
          type: "text",
          id: "plain-prose-am15",
          text: prose,
          state: "streaming",
          timestamp: isoAt(300),
          turnId: "turn-p2",
        },
      ],
    });
    markRenders = 0;
    const plainView = render(renderProbe([...plainPrefix, makePlainLive("plain-0")]));
    const plainAfterMount = markRenders;
    for (let step = 1; step <= 5; step += 1) {
      plainView.rerender(renderProbe([...plainPrefix, makePlainLive(`plain-${step}`)]));
    }
    expect(markRenders).toBe(plainAfterMount);
  });
});

describe("SessionMessageCard", () => {
  it("Should name the article by its sender and show the mark, link, chips, time and body (UT-061)", () => {
    render(
      <SessionMessageCard
        sender={sender}
        delivery="steered"
        replyRequested
        timestampMs={AT}
        onOpenSender={vi.fn()}
      >
        Is the retry budget per request or per job?
      </SessionMessageCard>,
      { wrapper }
    );
    const card = screen.getByRole("article", { name: "Message from Refactor billing" });
    expect(card.querySelector('[data-slot="agent-avatar"]')).not.toBeNull();
    expect(within(card).getByText("From")).toBeInTheDocument();
    expect(within(card).getByRole("button", { name: "Refactor billing" })).toBeInTheDocument();
    expect(within(card).getByText("Steered")).toBeInTheDocument();
    expect(within(card).getByText("Reply requested")).toBeInTheDocument();
    expect(within(card).getByTestId("session-message-time")).toHaveAttribute(
      "datetime",
      "2026-10-09T22:30:00.000Z"
    );
    expect(within(card).getByText("Is the retry budget per request or per job?")).toBeVisible();
  });

  it("Should clamp a long body behind Show more and lift it on demand (UT-061)", async () => {
    vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockReturnValue(900);
    render(
      <SessionMessageCard sender={sender} delivery={null} replyRequested={false} timestampMs={AT}>
        {Array.from({ length: 30 }, (_, line) => `line ${line}`).join("\n")}
      </SessionMessageCard>,
      { wrapper }
    );
    const body = screen.getByTestId("session-message-body");
    expect(body).toHaveAttribute("data-clamped", "true");
    await userEvent.click(screen.getByRole("button", { name: "Show more" }));
    expect(body).not.toHaveAttribute("data-clamped");
    expect(screen.getByRole("button", { name: "Show less" })).toHaveAttribute(
      "aria-expanded",
      "true"
    );
  });

  it("Should open the sender in this window, or a new one with ⌘ (UT-062)", () => {
    const onOpen = vi.fn();
    render(
      <SessionMessageCard
        sender={sender}
        delivery={null}
        replyRequested={false}
        timestampMs={AT}
        onOpenSender={onOpen}
      >
        Hi
      </SessionMessageCard>,
      { wrapper }
    );
    const link = screen.getByRole("button", { name: "Refactor billing" });
    fireEvent.click(link);
    fireEvent.click(link, { metaKey: true });
    expect(onOpen).toHaveBeenNthCalledWith(1, sender, { newWindow: false });
    expect(onOpen).toHaveBeenNthCalledWith(2, sender, { newWindow: true });
  });

  it("Should route the open through the window's openSession with the party's workspace (UT-062)", () => {
    const openSession = vi.fn();
    const { result } = renderHook(() => useSessionMessageOpen(), {
      wrapper: ({ children }) => (
        <SubagentNavigationContext value={{ openSession }}>{children}</SubagentNavigationContext>
      ),
    });
    result.current?.({ ...sender, workspaceId: "ws_site" }, { newWindow: true });
    expect(openSession).toHaveBeenCalledWith(
      { sessionId: SENDER_ID, agentName: "claude", workspaceId: "ws_site" },
      { newWindow: true }
    );
    expect(renderHook(() => useSessionMessageOpen()).result.current).toBeUndefined();
  });

  it("Should open a sender on its own computer, also from the window of another one", () => {
    const openSession = vi.fn();
    const onStudio = {
      ...sender,
      computer: { id: STUDIO_ID, name: "Mac Studio", addressed: true },
    };
    const here = { ...sender, computer: { id: "local", name: "MacBook Pro", addressed: true } };
    const { result } = renderHook(() => useSessionMessageOpen(), {
      wrapper: ({ children }) => (
        <ComputerScopeContext value="cmp_other">
          <SubagentNavigationContext value={{ openSession }}>{children}</SubagentNavigationContext>
        </ComputerScopeContext>
      ),
    });
    for (const party of [onStudio, here, sender]) result.current?.(party, { newWindow: false });
    expect(openSession.mock.calls.map(([target]) => target.computerId)).toEqual([
      STUDIO_ID,
      "local",
      "cmp_other",
    ]);
  });

  it("Should name the computer of the sender, and say when no reply can reach a device", () => {
    const card = (computer: SessionMessageParty["computer"], ownerResolved: boolean) => (
      <SessionMessageCard
        sender={{ ...sender, computer, ownerResolved }}
        delivery={null}
        replyRequested={false}
        timestampMs={AT}
        onOpenSender={vi.fn()}
      >
        Hi
      </SessionMessageCard>
    );
    const view = render(card({ id: STUDIO_ID, name: "Mac Studio", addressed: true }, true), {
      wrapper,
    });
    const known = screen.getByRole("article", {
      name: "Message from Refactor billing on Mac Studio",
    });
    expect(within(known).getByTestId("session-message-party-computer")).toHaveTextContent(
      "Mac Studio"
    );
    expect(within(known).getByRole("button", { name: "Refactor billing" })).toBeInTheDocument();
    expect(within(known).queryByTestId("session-message-no-reply")).toBeNull();

    view.rerender(card({ id: null, name: "Office phone", addressed: false }, false));
    const device = screen.getByRole("article", {
      name: "Message from Refactor billing on Office phone",
    });
    expect(within(device).queryByRole("button")).toBeNull();
    expect(within(device).getByTestId("session-message-no-reply")).toHaveTextContent(
      "Refactor billing on Office phone. You can't reply to it from here."
    );
  });

  it("Should show the agent of another computer with the face that it has there", () => {
    const here = { version: 1 as const, avatar: "emoji" as const, emoji: "🏠", color: "#22a06b" };
    const studio = { ...here, emoji: "🔍" };
    const card = (computer: SessionMessageParty["computer"]) => (
      <AgentIdentityCatalogContext
        value={({ computerId }) => [
          {
            name: "claude",
            label: "Claude",
            resolved_appearance: computerId === STUDIO_ID ? studio : here,
          },
        ]}
      >
        <SessionMessageCard
          sender={{ ...sender, computer }}
          delivery={null}
          replyRequested={false}
          timestampMs={AT}
        >
          Hi
        </SessionMessageCard>
      </AgentIdentityCatalogContext>
    );
    const view = render(card(null), { wrapper });
    expect(screen.getByText("🏠")).toBeInTheDocument();

    view.rerender(card({ id: STUDIO_ID, name: "Mac Studio", addressed: true }));
    expect(screen.getByText("🔍")).toBeInTheDocument();

    view.rerender(card({ id: null, name: "Office phone", addressed: false }));
    expect(screen.queryByText(/🏠|🔍/u)).toBeNull();
  });

  it("Should take the face of the sender from its own profile, never from the one of the reader", () => {
    const reader = { version: 1 as const, avatar: "emoji" as const, emoji: "🏠", color: "#22a06b" };
    const research = { ...reader, emoji: "🔬" };
    const card = (party: Partial<SessionMessageParty>) => (
      <AgentIdentityCatalogContext
        value={({ enabled = true, profile }) =>
          enabled
            ? [
                {
                  name: "claude",
                  label: "Claude",
                  resolved_appearance: profile === "research" ? research : reader,
                },
              ]
            : undefined
        }
      >
        <AgentIdentityScopeContext value={{ workspace: WS, profile: "default", enabled: true }}>
          <SessionMessageCard
            sender={{ ...sender, ...party }}
            delivery={null}
            replyRequested={false}
            timestampMs={AT}
          >
            Hi
          </SessionMessageCard>
        </AgentIdentityScopeContext>
      </AgentIdentityCatalogContext>
    );
    const studio = { id: STUDIO_ID, name: "Mac Studio", addressed: true };
    const view = render(card({ profileName: "research", computer: studio }), { wrapper });
    expect(screen.getByText("🔬")).toBeInTheDocument();
    view.rerender(card({ profileName: "research" }));
    expect(screen.getByText("🔬")).toBeInTheDocument();
    view.rerender(card({ profileName: "default" }));
    expect(screen.getByText("🏠")).toBeInTheDocument();

    view.rerender(card({ computer: studio }));
    expect(screen.queryByText(/🏠|🔬/u)).toBeNull();
    view.rerender(card({}));
    expect(screen.queryByText(/🏠|🔬/u)).toBeNull();
  });

  it("Should read a deleted sender plainly with no link (UT-063)", () => {
    render(
      <SessionMessageCard
        sender={{ ...sender, title: null }}
        delivery={null}
        replyRequested={false}
        timestampMs={AT}
        onOpenSender={vi.fn()}
      >
        Hi
      </SessionMessageCard>,
      { wrapper }
    );
    const card = screen.getByRole("article", { name: "Message from a deleted session" });
    expect(within(card).getByText("a deleted session")).toBeInTheDocument();
    expect(within(card).queryByRole("button")).not.toBeInTheDocument();
  });
});

// The clipped layout itself (ellipsis, nothing under the reply state or time) is owned by the
// browser suite, `web/e2e/__tests__/session-messages.spec.ts` E2E-004: jsdom has no layout.
describe("long party titles (#1097)", () => {
  const LONG = "Preparar BnUI para migração do AdvOS (tema AdvOS + base-ui 1.8 + ícones)";
  const long = (party: SessionMessageParty) => ({ ...party, title: LONG });

  it("Should keep the full title as the link's name and tooltip on every card", () => {
    const crossWorkspace = {
      ...long(sender),
      workspaceId: "ws_site",
      workspaceName: "compozy-site",
    };
    const onOpenSender = vi.fn();
    render(
      <>
        <SessionSentCard
          target={long(target)}
          callState="sent"
          mode="steer"
          text="Converse em português brasileiro."
          error={null}
          reply="waiting"
          timestampMs={AT}
          onOpenTarget={vi.fn()}
        />
        <SessionMessageCard
          sender={crossWorkspace}
          delivery="steered"
          replyRequested
          timestampMs={AT}
          onOpenSender={onOpenSender}
        >
          Hi
        </SessionMessageCard>
        <SessionReplyCard
          target={long(target)}
          outcome="completed"
          text="Done."
          truncated={false}
          timestampMs={AT}
          onOpenTarget={vi.fn()}
        />
      </>,
      { wrapper }
    );
    const links = screen.getAllByRole("button", { name: LONG });
    expect(links).toHaveLength(3);
    for (const link of links) expect(link).toHaveAttribute("title", LONG);
    expect(screen.getByTestId("session-message-party-workspace")).toHaveAttribute(
      "title",
      "compozy-site"
    );
    const incoming = within(screen.getByRole("article", { name: `Message from ${LONG}` }));
    expect(incoming.getByText("Steered")).toBeVisible();
    expect(incoming.getByText("Reply requested")).toBeVisible();
    fireEvent.click(incoming.getByRole("button", { name: LONG }), { ctrlKey: true });
    expect(onOpenSender).toHaveBeenCalledWith(crossWorkspace, { newWindow: true });
  });

  it("Should keep the full title as the tooltip when the title is not a link", () => {
    render(
      <SessionMessageCard
        sender={long(sender)}
        delivery={null}
        replyRequested={false}
        timestampMs={AT}
      >
        Hi
      </SessionMessageCard>,
      { wrapper }
    );
    expect(screen.getByText(LONG)).toHaveAttribute("title", LONG);
    expect(screen.queryByRole("button", { name: LONG })).not.toBeInTheDocument();
  });
});

describe("agent message marks", () => {
  function markItem(
    key: string,
    peer: AgentMessagePeer,
    overrides: Partial<AgentMessageItem> = {}
  ): AgentMessageItem {
    return {
      key,
      source: "received",
      direction: "in",
      verb: "tells",
      peers: [peer],
      timestampMs: AT,
      row: transcriptRowKey(key, null),
      answers: [],
      wait: null,
      interim: false,
      held: false,
      send: null,
      receipt: null,
      ...overrides,
    };
  }

  function markIndex(items: readonly AgentMessageItem[], anchorKey?: string): AgentMessageIndex {
    const anchor = anchorKey
      ? transcriptRowKey(anchorKey, null)
      : (items[0]?.row ?? transcriptRowKey("anchor", null));
    const mark: AgentMessageMarkModel = {
      anchor,
      itemKeys: items.map(item => item.key),
    };
    const hidden = new Set(items.slice(1).map(item => item.row));
    return {
      marks: [mark],
      sections: [{ moment: null, items }],
      markByAnchor: new Map([[anchor, mark]]),
      hidden,
      markOfItem: new Map(items.map(item => [item.key, mark])),
      itemByKey: new Map(items.map(item => [item.key, item])),
      textByRow: new Map(),
    };
  }

  function renderMark(index: AgentMessageIndex, drawer = sessionWindowDrawerLogic.createStore()) {
    const mark = index.marks[0]!;
    const view = render(
      <TooltipProvider>
        <SessionRuntimeRenderContext
          value={{
            durableMessageIds: new Set(),
            expiredInteractions: new Map(),
            resolvedInteractions: new Map(),
            sessionId: primarySessionFixture.id,
            workspaceId: WS,
          }}
        >
          <AgentMessagesDrawerContext value={drawer}>
            <AgentMessageIndexContext value={index}>
              <AgentMessageMark mark={mark} />
            </AgentMessageIndexContext>
          </AgentMessagesDrawerContext>
        </SessionRuntimeRenderContext>
      </TooltipProvider>,
      { wrapper }
    );
    return { ...view, drawer, mark };
  }

  it("UT-012 renders cards and no mark in a nested transcript inside a window with marks", async () => {
    stubDetailReads({
      [SENDER_ID]: sessionDetail(SENDER_ID, "Refactor billing", "claude"),
      [target.sessionId]: sessionDetail(target.sessionId, "Billing reviewer", "codex"),
    });
    const peerMessage = (
      id: string,
      peerSessionId: string,
      title: string,
      agent: string,
      text: string
    ): SessionMessage =>
      ({
        id,
        role: "user",
        metadata: {
          origin: {
            kind: "session",
            session_id: peerSessionId,
            workspace_id: WS,
            agent_name: agent,
            title_at_send: title,
            hop: 1,
            notify_on_complete: false,
          },
        },
        parts: [{ type: "text", text, state: "done" }],
      }) as SessionMessage;

    const messages = toReadonlyThreadMessages([
      peerMessage("nested-1", SENDER_ID, "Refactor billing", "claude", "First nested message"),
      peerMessage(
        "nested-2",
        target.sessionId,
        "Billing reviewer",
        "codex",
        "Second nested message"
      ),
    ]);
    const outerDrawer = sessionWindowDrawerLogic.createStore();
    const outerIndex = markIndex(
      [
        markItem("nested-1", {
          sessionId: SENDER_ID,
          workspaceId: WS,
          agentName: "claude",
          titleAtSend: "Refactor billing",
        }),
        markItem("nested-2", {
          sessionId: target.sessionId,
          workspaceId: WS,
          agentName: "codex",
          titleAtSend: "Billing reviewer",
        }),
      ],
      "nested-1"
    );

    render(
      <TooltipProvider>
        <AgentMessagesDrawerContext value={outerDrawer}>
          <AgentMessageIndexContext value={outerIndex}>
            <SessionChatRuntimeProvider
              sessionId={primarySessionFixture.id}
              workspaceId={WS}
              liveTailEnabled={false}
              readOnly
            >
              <SessionTranscriptThreadProvider
                messages={messages}
                status="success"
                error={null}
                retry={vi.fn()}
              >
                <SessionThread
                  sessionId={primarySessionFixture.id}
                  agentName="claude"
                  canPrompt={false}
                  readOnly
                  liveDataEnabled={false}
                />
              </SessionTranscriptThreadProvider>
            </SessionChatRuntimeProvider>
          </AgentMessageIndexContext>
        </AgentMessagesDrawerContext>
      </TooltipProvider>,
      { wrapper }
    );

    expect(
      await screen.findByRole("article", { name: "Message from Refactor billing" })
    ).toHaveTextContent("First nested message");
    expect(
      await screen.findByRole("article", { name: "Message from Billing reviewer" })
    ).toHaveTextContent("Second nested message");
    expect(screen.queryByTestId("agent-message-mark")).not.toBeInTheDocument();
  });

  it("UT-013 caps faces at six with overflow, separates sessions of one agent, singularizes one message, flags failed sends, and drives drawer actions", async () => {
    const sessions = Array.from({ length: 8 }, (_, index) => ({
      id: `sess-mark-${index + 1}`,
      name: `Session ${index + 1}`,
      agent: index % 2 === 0 ? "claude" : "codex",
    }));
    stubDetailReads(
      Object.fromEntries(
        sessions.map(session => [
          session.id,
          sessionDetail(session.id, session.name, session.agent),
        ])
      )
    );

    const eightItems = sessions.map((session, index) =>
      markItem(`item-${index + 1}`, {
        sessionId: session.id,
        workspaceId: WS,
        agentName: session.agent,
        titleAtSend: session.name,
      })
    );
    const eightView = renderMark(markIndex(eightItems));
    const faces = screen.getAllByTestId("agent-message-face");
    expect(faces).toHaveLength(6);
    expect(screen.getByTestId("agent-message-mark")).toHaveAttribute(
      "data-anchor",
      eightView.mark.anchor
    );
    const countButton = screen.getByTestId("agent-message-count");
    expect(countButton).toHaveTextContent("+2 · 8 messages");
    expect(countButton).toHaveAttribute("data-item-key", "item-1");
    expect(countButton).toHaveAttribute("aria-expanded", "false");
    expect(faces[1]).toHaveAttribute("data-item-key", "item-2");

    await userEvent.click(faces[1]!);
    expect(eightView.drawer.getSnapshot().context.messages.target).toEqual({
      itemKey: "item-2",
      ring: true,
      needles: undefined,
      seq: expect.any(Number),
    });
    expect(countButton).toHaveAttribute("aria-expanded", "true");

    await userEvent.click(countButton);
    expect(eightView.drawer.getSnapshot().context.messages.target).toBeNull();
    expect(countButton).toHaveAttribute("aria-expanded", "false");

    await userEvent.click(countButton);
    expect(eightView.drawer.getSnapshot().context.messages.target).toEqual({
      itemKey: "item-1",
      ring: false,
      needles: undefined,
      seq: expect.any(Number),
    });
    expect(countButton).toHaveAttribute("aria-expanded", "true");
    eightView.unmount();

    // Two distinct sessions of the same agent render two separate faces.
    const sameAgent = renderMark(
      markIndex([
        markItem("same-1", {
          sessionId: "sess-mark-1",
          workspaceId: WS,
          agentName: "claude",
          titleAtSend: "Session 1",
        }),
        markItem("same-2", {
          sessionId: "sess-mark-3",
          workspaceId: WS,
          agentName: "claude",
          titleAtSend: "Session 3",
        }),
      ])
    );
    expect(screen.getAllByTestId("agent-message-face")).toHaveLength(2);
    expect(screen.getByTestId("agent-message-count")).toHaveTextContent("2 messages");
    sameAgent.unmount();

    // One message uses singular wording with no failed-send badge.
    const single = renderMark(
      markIndex([
        markItem("single-1", {
          sessionId: "sess-mark-1",
          workspaceId: WS,
          agentName: "claude",
          titleAtSend: "Session 1",
        }),
      ])
    );
    expect(screen.getByTestId("agent-message-count")).toHaveTextContent("1 message");
    expect(screen.queryByTestId("agent-message-not-sent")).not.toBeInTheDocument();
    single.unmount();

    // One failed send adds "1 not sent" alongside the total count, and a deleted sender keeps its label.
    const failedAndDeleted = renderMark(
      markIndex([
        markItem(
          "fail-1",
          {
            sessionId: "sess-mark-1",
            workspaceId: WS,
            agentName: "claude",
            titleAtSend: "Session 1",
          },
          { source: "sent", direction: "out", send: "failed" }
        ),
        markItem("deleted-1", {
          sessionId: "sess-deleted-gone",
          workspaceId: WS,
          agentName: "codex",
          titleAtSend: null,
        }),
      ])
    );
    expect(screen.getByTestId("agent-message-count")).toHaveTextContent("2 messages");
    expect(screen.getByTestId("agent-message-not-sent")).toHaveTextContent("1 not sent");
    expect(screen.getByTestId("agent-message-not-sent")).toHaveClass("text-destructive");
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: "a deleted session, 1 message" })
      ).toBeInTheDocument()
    );
    failedAndDeleted.unmount();
  });

  it("AM-20 gives mark count buttons and pending faces distinct localized accessible names while keeping compact visible copy", async () => {
    stubDetailReads({
      [SENDER_ID]: sessionDetail(SENDER_ID, "Refactor billing", "claude"),
      [target.sessionId]: sessionDetail(target.sessionId, "Billing reviewer", "codex"),
    });
    const drawer = sessionWindowDrawerLogic.createStore();
    const billingItems = [
      markItem("b-1", {
        sessionId: SENDER_ID,
        workspaceId: WS,
        agentName: "claude",
        titleAtSend: "Refactor billing",
      }),
      markItem("b-2", {
        sessionId: SENDER_ID,
        workspaceId: WS,
        agentName: "claude",
        titleAtSend: "Refactor billing",
      }),
    ];
    const reviewerItems = [
      markItem("r-1", {
        sessionId: target.sessionId,
        workspaceId: WS,
        agentName: "codex",
        titleAtSend: "Billing reviewer",
      }),
      markItem("r-2", {
        sessionId: target.sessionId,
        workspaceId: WS,
        agentName: "codex",
        titleAtSend: "Billing reviewer",
      }),
    ];
    const markA: AgentMessageMarkModel = {
      anchor: transcriptRowKey("b-1", null),
      itemKeys: ["b-1", "b-2"],
    };
    const markB: AgentMessageMarkModel = {
      anchor: transcriptRowKey("r-1", null),
      itemKeys: ["r-1", "r-2"],
    };
    const allItems = [...billingItems, ...reviewerItems];
    const twoMarkIndex: AgentMessageIndex = {
      marks: [markA, markB],
      sections: [{ moment: null, items: allItems }],
      markByAnchor: new Map([
        [markA.anchor, markA],
        [markB.anchor, markB],
      ]),
      hidden: new Set([transcriptRowKey("b-2", null), transcriptRowKey("r-2", null)]),
      markOfItem: new Map([
        ["b-1", markA],
        ["b-2", markA],
        ["r-1", markB],
        ["r-2", markB],
      ]),
      itemByKey: new Map(allItems.map(item => [item.key, item])),
      textByRow: new Map(),
    };

    const renderMarks = (locale: "en" | "pt-BR") => (
      <LocaleProvider locale={locale}>
        <TooltipProvider>
          <SessionRuntimeRenderContext
            value={{
              durableMessageIds: new Set(),
              expiredInteractions: new Map(),
              resolvedInteractions: new Map(),
              sessionId: primarySessionFixture.id,
              workspaceId: WS,
            }}
          >
            <AgentMessagesDrawerContext value={drawer}>
              <AgentMessageIndexContext value={twoMarkIndex}>
                <AgentMessageMark mark={markA} />
                <AgentMessageMark mark={markB} />
              </AgentMessageIndexContext>
            </AgentMessagesDrawerContext>
          </SessionRuntimeRenderContext>
        </TooltipProvider>
      </LocaleProvider>
    );

    const view = render(renderMarks("en"), { wrapper });
    const enCountA = screen.getByRole("button", {
      name: "Agent messages with Refactor billing, 2 messages",
    });
    const enCountB = screen.getByRole("button", {
      name: "Agent messages with Billing reviewer, 2 messages",
    });
    expect(enCountA).toHaveTextContent("2 messages");
    expect(enCountB).toHaveTextContent("2 messages");

    view.rerender(renderMarks("pt-BR"));
    const ptCountA = screen.getByRole("button", {
      name: "Mensagens de agentes com Refactor billing, 2 mensagens",
    });
    const ptCountB = screen.getByRole("button", {
      name: "Mensagens de agentes com Billing reviewer, 2 mensagens",
    });
    expect(ptCountA).toHaveTextContent("2 mensagens");
    expect(ptCountB).toHaveTextContent("2 mensagens");
    view.unmount();

    // Multi-peer, overflow, failure count, and pending fallbacks in both locales.
    const pendingParty: SessionMessageParty = {
      sessionId: "sess-pending",
      workspaceId: WS,
      title: null,
      agentName: "claude",
      pending: true,
    };
    const renderViews = (locale: "en" | "pt-BR") => (
      <LocaleProvider locale={locale}>
        <TooltipProvider>
          <AgentMessageMarkView
            anchor="pending-one"
            firstItemKey="p-1"
            faces={[{ key: "p-1", party: pendingParty, count: 1, firstItemKey: "p-1" }]}
            total={1}
            open={false}
            onToggle={vi.fn()}
            onSelectFace={vi.fn()}
          />
          <AgentMessageMarkView
            anchor="multi-fail"
            firstItemKey="m-1"
            faces={[
              { key: "billing", party: sender, count: 2, firstItemKey: "m-1" },
              { key: "reviewer", party: target, count: 2, firstItemKey: "m-2" },
            ]}
            total={6}
            overflowCount={2}
            failedCount={1}
            open={false}
            onToggle={vi.fn()}
            onSelectFace={vi.fn()}
          />
        </TooltipProvider>
      </LocaleProvider>
    );

    const extra = render(renderViews("en"), { wrapper });
    expect(screen.getByRole("button", { name: "another session, 1 message" })).toHaveAttribute(
      "aria-busy",
      "true"
    );
    expect(
      screen.getByRole("button", { name: "Agent messages with another session, 1 message" })
    ).toHaveTextContent("1 message");
    expect(
      screen.getByRole("button", {
        name: "Agent messages with Refactor billing, Billing reviewer, and 2 other sessions, 6 messages, 1 not sent",
      })
    ).toHaveTextContent("+2 · 6 messages·1 not sent");

    extra.rerender(renderViews("pt-BR"));
    expect(screen.getByRole("button", { name: "outra sessão, 1 mensagem" })).toHaveAttribute(
      "aria-busy",
      "true"
    );
    expect(
      screen.getByRole("button", { name: "Mensagens de agentes com outra sessão, 1 mensagem" })
    ).toHaveTextContent("1 mensagem");
    expect(
      screen.getByRole("button", {
        name: "Mensagens de agentes com Refactor billing, Billing reviewer e mais 2 sessões, 6 mensagens, 1 não enviada",
      })
    ).toHaveTextContent("+2 · 6 mensagens·1 não enviada");
    extra.unmount();
  });

  it("AM-23 ignores unsupported authored-id and steer-prefixed keys and matches only data:<partId>", () => {
    stubDetailReads({ [SENDER_ID]: sessionDetail(SENDER_ID, "Refactor billing", "claude") });
    const messageId = "asst-steer-collision";
    const partId = "steer-part-1";
    const authoredMessageId = "row-collide";
    const markerData = {
      type: "transcript_marker.created",
      turn_id: messageId,
      timestamp: new Date(AT).toISOString(),
      marker: {
        kind: PROMPT_STEERED_MARKER,
        summary: "Steered into live turn.",
        occurred_at: new Date(AT).toISOString(),
        evidence: {
          message_id: authoredMessageId,
          authored_text: "Check retry budget before merging",
          steer_delivery: "pending_injection",
          origin: {
            kind: "session",
            session_id: SENDER_ID,
            workspace_id: WS,
            agent_name: "claude",
            title_at_send: "Refactor billing",
            hop: 1,
            notify_on_complete: false,
          },
        },
      },
    };
    const steerPart = {
      id: partId,
      type: "data-compozy-event",
      timestamp: new Date(AT).toISOString(),
      data: markerData,
    };
    const assistantMsg = {
      id: messageId,
      role: "assistant",
      content: [steerPart],
    };
    const provenance = steerProvenanceForMessages([assistantMsg], "en");
    const unsupportedOnlyIndex: AgentMessageIndex = {
      marks: [],
      sections: [],
      markByAnchor: new Map(),
      hidden: new Set([
        transcriptRowKey(messageId, authoredMessageId),
        transcriptRowKey(messageId, `steer:${authoredMessageId}`),
      ]),
      markOfItem: new Map(),
      itemByKey: new Map(),
      textByRow: new Map(),
    };

    const unsupportedParts = agentMessagePartsOf(assistantMsg, provenance, unsupportedOnlyIndex);
    expect(unsupportedParts.hiddenParts.size).toBe(0);
    expect(unsupportedParts.anchorParts.size).toBe(0);
    expect(
      assistantDataPartMarkRole(
        { kind: "data", id: partId, name: "data-compozy-event", data: markerData },
        messageId,
        unsupportedOnlyIndex
      )
    ).toBeNull();

    const drawer = sessionWindowDrawerLogic.createStore();
    const renderReceipt = provenance.renderFor(markerData);
    expect(renderReceipt?.kind).toBe("receipt");
    if (renderReceipt?.kind === "receipt") {
      const view = render(
        <TimelineMessageIdContext value={messageId}>
          <AgentMessagesDrawerContext value={drawer}>
            <AgentMessageIndexContext value={unsupportedOnlyIndex}>
              <SessionSteerReceipt provenance={renderReceipt.provenance} />
            </AgentMessageIndexContext>
          </AgentMessagesDrawerContext>
        </TimelineMessageIdContext>,
        { wrapper }
      );
      expect(screen.getByText("Check retry budget before merging")).toBeInTheDocument();
      view.unmount();
    }

    const realKeyIndex: AgentMessageIndex = {
      ...unsupportedOnlyIndex,
      hidden: new Set([transcriptRowKey(messageId, `data:${partId}`)]),
    };
    expect(
      agentMessagePartsOf(assistantMsg, provenance, realKeyIndex).hiddenParts.has(steerPart)
    ).toBe(true);
    expect(
      assistantDataPartMarkRole(
        { kind: "data", id: partId, name: "data-compozy-event", data: markerData },
        messageId,
        realKeyIndex
      )
    ).toBe("hidden");
  });

  it("Should hide clustered session steer receipts across skipped progress ticks and partitioned parts without leaving an empty assistant shell", () => {
    const makeSteerPart = (id: string, authoredId: string, text: string, offsetMs: number) => ({
      id,
      type: "data-compozy-event",
      turnId: "turn-clustered",
      timestamp: new Date(AT + offsetMs).toISOString(),
      data: {
        type: "transcript_marker.created",
        turn_id: "turn-clustered",
        timestamp: new Date(AT + offsetMs).toISOString(),
        marker: {
          kind: PROMPT_STEERED_MARKER,
          summary: "Steered into live turn.",
          occurred_at: new Date(AT + offsetMs).toISOString(),
          evidence: {
            message_id: authoredId,
            authored_text: text,
            steer_delivery: "pending_injection",
            origin: {
              kind: "session",
              session_id: SENDER_ID,
              workspace_id: WS,
              agent_name: "claude",
              title_at_send: "Refactor billing",
              hop: 1,
              notify_on_complete: false,
            },
          },
        },
      },
    });

    const steerFirst = makeSteerPart("steer-1", "msg-steer-1", "First steer note", 1_000);
    const progressTick = {
      id: "tick-1",
      type: "data-compozy-event",
      turnId: "turn-clustered",
      timestamp: new Date(AT + 1_500).toISOString(),
      data: { type: "runtime_progress", turn_id: "turn-clustered" },
    };
    const steerSecond = makeSteerPart("steer-2", "msg-steer-2", "Second steer note", 2_000);
    const nestedChildTick = {
      id: "nested-1",
      type: "data-compozy-event",
      turnId: "turn-clustered",
      parentToolCallId: "sub-call-1",
      timestamp: new Date(AT + 2_500).toISOString(),
      data: { type: "tool_call", parent_tool_call_id: "sub-call-1" },
    };
    const steerThird = makeSteerPart("steer-3", "msg-steer-3", "Third steer note", 3_000);

    const messages = [
      {
        id: "op-open",
        role: "user" as const,
        content: [{ type: "text", text: "Kick off" }],
        metadata: { custom: { message_id: "op-open", origin: { kind: "operator" } } },
      },
      {
        id: "recv-anchor",
        role: "user" as const,
        content: [{ type: "text", text: "Initial peer note" }],
        metadata: {
          custom: {
            message_id: "recv-anchor",
            origin: {
              kind: "session",
              session_id: SENDER_ID,
              workspace_id: WS,
              agent_name: "claude",
              title_at_send: "Refactor billing",
              hop: 1,
              notify_on_complete: false,
            },
          },
        },
      },
      {
        id: "asst-clustered-steers",
        role: "assistant" as const,
        metadata: { custom: { turn_id: "turn-clustered" } },
        content: [steerFirst, progressTick, steerSecond, nestedChildTick, steerThird],
      },
    ];

    const provenance = steerProvenanceForMessages(messages, "en");
    const rowsOf = createAgentMessageRows(messages, { locale: "en", provenance });
    const index = agentMessageIndex(messages, { startLoaded: true, rowsOf });
    const assistantMsg = messages[2]!;

    // Row derivation merges all three receipts into one `data:steer-1` row hidden under `recv-anchor`.
    expect(index.hidden.has(transcriptRowKey(assistantMsg.id, "data:steer-1"))).toBe(true);

    const parts = agentMessagePartsOf(assistantMsg, provenance, index);
    expect(parts.hiddenParts.has(steerFirst)).toBe(true);
    expect(parts.hiddenParts.has(steerSecond)).toBe(true);
    expect(parts.hiddenParts.has(steerThird)).toBe(true);

    const placement = assistantMessagePlacement(
      messages,
      assistantMsg.id,
      provenance,
      undefined,
      undefined,
      index
    );
    expect(placement.hasRenderableContent).toBe(false);
    expect(placement.renders).toBe(false);
  });

  it("Should share one unfolded row cache between row indexing and placement while tracking the current mark index", () => {
    const steerPart = {
      id: "steer-shared-1",
      type: "data-compozy-event",
      turnId: "turn-shared",
      timestamp: new Date(AT + 1_000).toISOString(),
      data: {
        type: "transcript_marker.created",
        turn_id: "turn-shared",
        timestamp: new Date(AT + 1_000).toISOString(),
        marker: {
          kind: PROMPT_STEERED_MARKER,
          summary: "Steered into live turn.",
          occurred_at: new Date(AT + 1_000).toISOString(),
          evidence: {
            message_id: "msg-steer-shared",
            authored_text: "Reuse the unfolded cache",
            steer_delivery: "pending_injection",
            origin: {
              kind: "session",
              session_id: SENDER_ID,
              workspace_id: WS,
              agent_name: "claude",
              title_at_send: "Refactor billing",
              hop: 1,
              notify_on_complete: false,
            },
          },
        },
      },
    };
    const sharedContent = [steerPart];
    const messages = [
      {
        id: "op-shared",
        role: "user" as const,
        content: [{ type: "text", text: "Start" }],
        metadata: { custom: { message_id: "op-shared", origin: { kind: "operator" } } },
      },
      {
        id: "asst-shared",
        role: "assistant" as const,
        metadata: { custom: { turn_id: "turn-shared" } },
        content: sharedContent,
      },
    ];
    const provenance = steerProvenanceForMessages(messages, "en");
    const rowsOf = createAgentMessageRows(messages, { locale: "en", provenance });
    const deriveSpy = vi.spyOn(sessionTimelineLogicModule, "deriveSessionRowsForIndex");
    try {
      const index = agentMessageIndex(messages, { startLoaded: true, rowsOf });
      const assistantMsg = messages[1]!;

      // Placement reuses the exact unfolded rows derived during indexing (no second derivation).
      const anchorParts = agentMessagePartsOf(assistantMsg, provenance, index);
      expect(anchorParts.anchorParts.has(steerPart)).toBe(true);
      expect(anchorParts.hiddenParts.has(steerPart)).toBe(false);
      expect(deriveSpy).toHaveBeenCalledTimes(1);

      // Re-evaluating with a different mark index still reads the new index without re-deriving rows.
      const rowKey = transcriptRowKey(assistantMsg.id, "data:steer-shared-1");
      const hiddenIndex: AgentMessageIndex = {
        ...index,
        markByAnchor: new Map(),
        hidden: new Set([rowKey]),
      };
      const hiddenParts = agentMessagePartsOf(
        { id: assistantMsg.id, content: sharedContent },
        provenance,
        hiddenIndex
      );
      expect(hiddenParts.hiddenParts.has(steerPart)).toBe(true);
      expect(hiddenParts.anchorParts.has(steerPart)).toBe(false);
      expect(deriveSpy).toHaveBeenCalledTimes(1);

      // A new content array (live stream delta) invalidates the cache and derives once more.
      const nextContent = [steerPart];
      agentMessagePartsOf({ id: assistantMsg.id, content: nextContent }, provenance, hiddenIndex);
      expect(deriveSpy).toHaveBeenCalledTimes(2);
    } finally {
      deriveSpy.mockRestore();
    }
  });
});

describe("useSessionLabel", () => {
  beforeEach(() => {
    alwaysOn.instances = [];
    stubDetailReads({ [SENDER_ID]: sessionDetail(SENDER_ID, "Billing refactor · PR split") });
  });

  it("Should reuse a title after remount until its exact detail is invalidated", async () => {
    const client = new QueryClient();
    const shared = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>
        <UIProvider>{children}</UIProvider>
      </QueryClientProvider>
    );
    const useSender = () =>
      useSessionLabel({
        sessionId: SENDER_ID,
        workspaceId: WS,
        currentWorkspaceId: WS,
        agentName: null,
      });
    const first = renderHook(useSender, { wrapper: shared });
    await waitFor(() => expect(first.result.current.title).toBe("Billing refactor · PR split"));
    first.unmount();
    const now = Date.now();
    vi.spyOn(Date, "now").mockReturnValue(now + 30_000);
    stubDetailReads({ [SENDER_ID]: sessionDetail(SENDER_ID, "After rename") });
    const next = renderHook(useSender, { wrapper: shared });
    expect(next.result.current.title).toBe("Billing refactor · PR split");
    expect(fetch).not.toHaveBeenCalled();
    next.unmount();
    await client.invalidateQueries({
      queryKey: sessionDetailOptions(WS, SENDER_ID).queryKey,
      exact: true,
    });
    const updated = renderHook(useSender, { wrapper: shared });
    await waitFor(() => expect(updated.result.current.title).toBe("After rename"));
    expect(fetch).toHaveBeenCalledTimes(1);
  });

  it("Should open a resolved User sender and drop the link when the owner disappears", async () => {
    const client = new QueryClient();
    const openSession = vi.fn();
    let deleted = false;
    vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
      const url = new URL(input instanceof Request ? input.url : String(input), "http://x");
      if (url.pathname.endsWith("/owner") && !deleted) {
        return Response.json({ session_id: SENDER_ID, workspace_id: "" });
      }
      if (decodeURIComponent(url.pathname) === `/api/workspaces/@user/sessions/${SENDER_ID}`) {
        const { session } = sessionDetail(SENDER_ID, "Personal review");
        return Response.json({ session: { ...session, workspace_id: "" } });
      }
      return Response.json(
        { error: "Session not found", code: "session_not_found" },
        { status: 404 }
      );
    });

    function IncomingMessage() {
      const party = useSessionLabel({
        sessionId: SENDER_ID,
        workspaceId: "",
        currentWorkspaceId: WS,
        agentName: "claude",
        titleAtSend: "Refactor billing",
      });
      const onOpen = useSessionMessageOpen();
      return (
        <SessionMessageCard
          sender={party}
          delivery="steered"
          replyRequested
          timestampMs={AT}
          onOpenSender={onOpen}
        >
          Check the retry budget.
        </SessionMessageCard>
      );
    }

    render(
      <QueryClientProvider client={client}>
        <UIProvider>
          <SubagentNavigationContext value={{ openSession }}>
            <IncomingMessage />
          </SubagentNavigationContext>
        </UIProvider>
      </QueryClientProvider>
    );
    expect(screen.getByText("Refactor billing")).toBeVisible();
    expect(screen.queryByRole("button")).toBeNull();
    fireEvent.click(await screen.findByRole("button", { name: "Personal review" }), {
      metaKey: true,
    });
    expect(openSession).toHaveBeenCalledWith(
      { sessionId: SENDER_ID, agentName: "claude", workspaceId: "" },
      { newWindow: true }
    );
    deleted = true;
    await client.invalidateQueries({ queryKey: sessionOwnerKeys.detail(SENDER_ID) });
    expect(await screen.findByText("a deleted session")).toBeVisible();
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("Should name an always-on agent's current main by the agent, not its session (UT-080)", async () => {
    alwaysOn.instances = [
      agentInstanceFixture({
        id: "ainst-1",
        agent_name: INSTANCE_AGENT,
        label: "Triage Lead",
        main_session_id: SENDER_ID,
      }),
    ];
    const { result } = renderHook(
      () =>
        useSessionLabel({
          sessionId: SENDER_ID,
          workspaceId: WS,
          currentWorkspaceId: WS,
          agentName: "claude",
          titleAtSend: "Refactor billing",
        }),
      { wrapper }
    );
    await waitFor(() => expect(result.current.title).toBe("Triage Lead"));
    expect(result.current.alwaysOn?.label).toBe("Triage Lead");
  });

  it("Should show the current title once the detail read lands, not the recorded one (UT-063)", async () => {
    const { result } = renderHook(
      () =>
        useSessionLabel({
          sessionId: SENDER_ID,
          workspaceId: WS,
          currentWorkspaceId: WS,
          agentName: "claude",
          titleAtSend: "Refactor billing",
        }),
      { wrapper }
    );
    expect(result.current.title).toBe("Refactor billing");
    await waitFor(() => expect(result.current.title).toBe("Billing refactor · PR split"));
    expect(result.current.workspaceName).toBeNull();
  });

  it.each(["issue-triage", "automation-agent"])(
    "Should name an automation sender by its job, not New session, when its agent is %s (#1388)",
    async fetchedAgent => {
      const automation = sessionDetail(SENDER_ID, "issue-triage", fetchedAgent);
      stubDetailReads({ [SENDER_ID]: { session: { ...automation.session, type: "system" } } });
      const { result } = renderHook(
        () =>
          useSessionLabel({
            sessionId: SENDER_ID,
            workspaceId: WS,
            currentWorkspaceId: WS,
            agentName: "recorded-agent",
          }),
        { wrapper }
      );
      await waitFor(() => expect(result.current.pending).toBeUndefined());
      expect(result.current.title).toBe("issue-triage");
    }
  );

  it("Should name nothing while the read is in flight and no title was recorded (m-13)", async () => {
    const { result } = renderHook(
      () =>
        useSessionLabel({
          sessionId: SENDER_ID,
          workspaceId: WS,
          currentWorkspaceId: WS,
          agentName: null,
        }),
      { wrapper }
    );
    expect(result.current).toMatchObject({ title: null, pending: true });
    await waitFor(() => expect(result.current.title).toBe("Billing refactor · PR split"));
    expect(result.current.pending).toBeUndefined();
  });

  it("Should draw a custom agent with its runtime provider's mark (UT-063)", async () => {
    const custom = sessionDetail(SENDER_ID, "Billing reviewer", "billing-reviewer");
    stubDetailReads({
      [SENDER_ID]: {
        session: {
          ...custom.session,
          runtime: {
            ...custom.session.runtime,
            effective: { ...custom.session.runtime.effective, provider: "claude" },
          },
        },
      },
    });
    const { result } = renderHook(
      () =>
        useSessionLabel({
          sessionId: SENDER_ID,
          workspaceId: WS,
          currentWorkspaceId: WS,
          agentName: "billing-reviewer",
        }),
      { wrapper }
    );
    await waitFor(() => expect(result.current.title).toBe("Billing reviewer"));
    expect(result.current.agentName).toBe("billing-reviewer");
    expect(sessionPartyMark(result.current)).toBe("claude");
  });

  it("Should read a 404 with session_not_found as a deleted session (UT-063)", async () => {
    alwaysOn.instances = [
      agentInstanceFixture({
        id: "ainst-1",
        agent_name: INSTANCE_AGENT,
        label: "Triage Lead",
        main_session_id: "sess-gone",
      }),
    ];
    const { result } = renderHook(
      () =>
        useSessionLabel({
          sessionId: "sess-gone",
          workspaceId: WS,
          currentWorkspaceId: WS,
          agentName: "claude",
          titleAtSend: "Docs sweep",
        }),
      { wrapper }
    );
    await waitFor(() => expect(result.current.title).toBeNull());
    expect(result.current.agentName).toBe("claude");
  });

  it.each([
    { destination: "ws_site", workspaceAvailable: true, workspaceName: "Current project" },
    { destination: "ws_site", workspaceAvailable: false, workspaceName: "compozy-site" },
    { destination: "@user", workspaceAvailable: false, workspaceName: "User" },
  ])(
    "Should resolve $destination with workspaceAvailable=$workspaceAvailable before reading details",
    async ({ destination, workspaceAvailable, workspaceName }) => {
      const requestedPaths: string[] = [];
      vi.stubGlobal(
        "fetch",
        vi.fn(async (input: RequestInfo | URL) => {
          const url = new URL(input instanceof Request ? input.url : String(input), "http://x");
          requestedPaths.push(decodeURIComponent(url.pathname));
          if (url.pathname.endsWith("/owner")) {
            return Response.json({
              session_id: SENDER_ID,
              workspace_id: destination === "@user" ? "" : destination,
              workspace_name: "compozy-site",
            });
          }
          if (decodeURIComponent(url.pathname) === `/api/workspaces/${destination}`) {
            return workspaceAvailable
              ? Response.json({ workspace: { id: "ws_site", name: "Current project" } })
              : Response.json({ error: "Workspace unavailable" }, { status: 403 });
          }
          if (
            decodeURIComponent(url.pathname) ===
            `/api/workspaces/${destination}/sessions/${SENDER_ID}`
          ) {
            return Response.json(sessionDetail(SENDER_ID, "Live peer"));
          }
          return Response.json({ error: "Wrong workspace" }, { status: 404 });
        })
      );
      const { result } = renderHook(
        () =>
          useSessionLabel({
            sessionId: SENDER_ID,
            workspaceId: "",
            currentWorkspaceId: WS,
            agentName: null,
          }),
        { wrapper }
      );
      await waitFor(() => expect(result.current.title).toBe("Live peer"));
      // Navigation consumes the stored owner ID, while API reads use the @user selector.
      expect(result.current.workspaceId).toBe(destination === "@user" ? "" : destination);
      await waitFor(() => expect(result.current.workspaceName).toBe(workspaceName));
      expect(requestedPaths).not.toContain("/api/workspaces/@user");
    }
  );

  it("Should name a sender in another workspace and keep that workspace (UT-063)", async () => {
    const { result } = renderHook(
      () =>
        useSessionLabel({
          sessionId: SENDER_ID,
          workspaceId: "ws_site",
          currentWorkspaceId: WS,
          agentName: "claude",
        }),
      { wrapper }
    );
    await waitFor(() => expect(result.current.workspaceName).toBe("compozy-site"));
    expect(result.current.workspaceId).toBe("ws_site");
  });

  const labelFrom = (address: SessionPeerAddress) =>
    renderHook(
      () =>
        useSessionLabel({
          sessionId: SENDER_ID,
          workspaceId: WS,
          currentWorkspaceId: "ws_here",
          agentName: "claude",
          titleAtSend: "Refactor billing",
          address,
        }),
      { wrapper }
    ).result;

  it("Should read a sender on a known computer from that computer and name it", async () => {
    const reads = stubComputerReads();
    const label = labelFrom({ computerId: STUDIO_ID, computerName: "Old name" });
    await waitFor(() => expect(label.current.title).toBe("Billing on the studio"));
    expect(label.current).toMatchObject({
      ownerResolved: true,
      workspaceName: null,
      computer: { id: STUDIO_ID, name: "Mac Studio", addressed: true },
    });
    expect(new Set(reads)).toEqual(
      new Set([`/c/${STUDIO_ID}/api/workspaces/${WS}/sessions/${SENDER_ID}`])
    );
  });

  it("Should name the profile that the message recorded when its session is gone", async () => {
    vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
      const { pathname } = new URL(
        input instanceof Request ? input.url : String(input),
        "http://x"
      );
      return pathname === "/api/profiles"
        ? Response.json([marketingProfileFixture])
        : Response.json({ error: "Session not found", code: "session_not_found" }, { status: 404 });
    });
    const { result } = renderHook(
      () =>
        useSessionLabel({
          sessionId: SENDER_ID,
          workspaceId: WS,
          currentWorkspaceId: WS,
          agentName: "claude",
          profileId: marketingProfileFixture.id,
        }),
      { wrapper }
    );
    await waitFor(() => expect(result.current.profileName).toBe(marketingProfileFixture.name));
  });

  it("Should find the target of a send by the ID that got it, not by a name that moved", async () => {
    const reads = stubComputerReads();
    const targetOf = (computer: Record<string, string>) => {
      const part = sessionSentMessagePart("data-compozy-session-message", {
        tool_call_id: "call",
        target_session_id: SENDER_ID,
        target_workspace_id: WS,
        state: "done",
        ...computer,
      })!;
      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const { result } = renderHook(() => useSessionSentTarget({ part, currentWorkspaceId: WS }), {
        wrapper: ({ children }) => (
          <QueryClientProvider client={client}>{children}</QueryClientProvider>
        ),
      });
      const settled = () =>
        waitFor(() =>
          expect(client.getQueryState(computersListOptions().queryKey)?.status).toBe("success")
        );
      return { result, settled };
    };
    // "Mac Studio" got the message as "Office". The rename keeps the link on the same computer.
    const renamed = targetOf({
      target_computer: "Office",
      target_computer_id: STUDIO_ID,
      target_computer_name: "Office",
    });
    await waitFor(() => expect(renamed.result.current.target.title).toBe("Billing on the studio"));
    expect(renamed.result.current.target.computer?.id).toBe(STUDIO_ID);

    // Another computer got the message as "Mac Studio", so the computer with that name now is not it.
    reads.length = 0;
    const moved = targetOf({
      target_computer: "Mac Studio",
      target_computer_id: "cmp_gone",
      target_computer_name: "Mac Studio",
    });
    const older = targetOf({ target_computer: "Mac Studio" });
    await Promise.all([moved.settled(), older.settled()]);
    for (const { result } of [moved, older]) {
      expect(result.current.target).toMatchObject({
        ownerResolved: false,
        computer: { id: null, name: "Mac Studio" },
      });
    }
    expect(reads).toEqual([]);
  });

  it("Should read a sender with the address of this computer as a local one", async () => {
    const reads = stubComputerReads();
    const label = labelFrom({ computerId: LOCAL_ID, computerName: "MacBook Pro" });
    await waitFor(() => expect(label.current.title).toBe("Billing on the studio"));
    expect(label.current.computer).toBeUndefined();
    expect(new Set(reads)).toEqual(new Set([`/api/workspaces/${WS}/sessions/${SENDER_ID}`]));
  });

  it("Should keep the recorded title of a sender on an unknown computer without a read", async () => {
    const reads = stubComputerReads();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(
      () =>
        useSessionLabel({
          sessionId: SENDER_ID,
          workspaceId: WS,
          currentWorkspaceId: WS,
          agentName: "claude",
          titleAtSend: "Refactor billing",
          address: { computerId: "cmp_gone", computerName: "Old Mac" },
        }),
      {
        wrapper: ({ children }) => (
          <QueryClientProvider client={client}>{children}</QueryClientProvider>
        ),
      }
    );
    await waitFor(() =>
      expect(client.getQueryState(computersListOptions().queryKey)?.status).toBe("success")
    );
    expect(result.current).toMatchObject({
      title: "Refactor billing",
      ownerResolved: false,
      computer: { id: null, name: "Old Mac", addressed: true },
    });
    expect(reads).toEqual([]);
  });

  it("Should keep the recorded title of a sender on a device without a read", () => {
    const reads = stubComputerReads();
    expect(labelFrom({ computerName: "Office phone" }).current).toMatchObject({
      title: "Refactor billing",
      ownerResolved: false,
      computer: { id: null, name: "Office phone", addressed: false },
    });
    expect(reads).toEqual([]);
  });
});

describe("SessionReplyCard", () => {
  it("Should keep the answer readable without title or full-turn links until the owner resolves", () => {
    const onOpenTarget = vi.fn();
    const user = { ...target, workspaceId: "", ownerResolved: true };
    const reply = (party: SessionMessageParty) => (
      <SessionReplyCard
        target={party}
        outcome="completed"
        text="Per job."
        truncated
        timestampMs={AT}
        onOpenTarget={onOpenTarget}
      />
    );
    const { rerender } = render(reply({ ...user, ownerResolved: false }), { wrapper });
    expect(screen.getByText("Billing reviewer")).toBeVisible();
    expect(screen.getByText("Per job.")).toBeVisible();
    expect(screen.queryByRole("button")).toBeNull();
    rerender(reply(user));
    fireEvent.click(screen.getByRole("button", { name: "Read the full turn" }));
    expect(onOpenTarget).toHaveBeenCalledWith(user, { newWindow: false });
    rerender(reply({ ...user, title: null }));
    expect(screen.queryByRole("button")).toBeNull();
  });
  it("Should show the outcome word and the answer, with a truncation note (UT-066)", () => {
    render(
      <SessionReplyCard
        target={target}
        outcome="completed"
        text="Per job."
        truncated
        timestampMs={AT}
        onOpenTarget={vi.fn()}
      />,
      { wrapper }
    );
    const card = screen.getByRole("article", {
      name: "Reply from Billing reviewer, completed, truncated",
    });
    expect(within(card).getByTestId("session-reply-outcome")).toHaveTextContent("Completed");
    expect(within(card).getByText("Per job.")).toBeInTheDocument();
    expect(within(card).getByTestId("session-reply-truncated")).toHaveTextContent(
      "Reply truncated"
    );
    expect(within(card).getByRole("button", { name: "Read the full turn" })).toBeInTheDocument();
  });

  // UT-044 (#1167). Invariant: a reply card carries another session's text, so its paths
  // never open in the editor, even on the desktop app.
  it("Should not offer Open in editor for paths in a reply, even on desktop", () => {
    window.compozyShell = {
      platform: "darwin",
      files: { openInEditor: vi.fn() },
    } as unknown as NonNullable<typeof window.compozyShell>;
    try {
      render(
        <SessionReplyCard
          target={target}
          outcome="completed"
          text="Changed `internal/a.go:42`."
          truncated={false}
          timestampMs={AT}
        />,
        { wrapper }
      );
      expect(screen.getByText("internal/a.go:42")).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: /in editor/ })).toBeNull();
    } finally {
      delete window.compozyShell;
    }
  });

  it("Should read an expired watch as No reply with its fixed body (#760)", () => {
    render(
      <SessionReplyCard
        target={target}
        outcome="expired"
        text="No reply arrived within 1h0m0s, so the reply watch expired."
        truncated={false}
        timestampMs={AT}
      />,
      { wrapper }
    );
    const card = screen.getByRole("article", { name: "Reply from Billing reviewer, no reply" });
    expect(within(card).getByTestId("session-reply-outcome")).toHaveTextContent("No reply");
    expect(card).toHaveTextContent(
      "No reply arrived in time. The message may still be pending; check the target session."
    );
  });

  it("Should keep a pending target busy and unnamed instead of guessing a title (m-13)", () => {
    render(
      <SessionReplyCard
        target={{ ...target, title: null, pending: true }}
        outcome="completed"
        text="Per job."
        truncated={false}
        timestampMs={AT}
        onOpenTarget={vi.fn()}
      />,
      { wrapper }
    );
    const card = screen.getByRole("article", { name: "Reply, completed" });
    expect(card).toHaveAttribute("aria-busy", "true");
    expect(within(card).queryByText("a deleted session")).not.toBeInTheDocument();
    expect(
      within(card).queryByRole("button", { name: /Billing reviewer/ })
    ).not.toBeInTheDocument();
  });

  it("Should name pending message and sent cards as standalone phrases (N-4)", () => {
    const pending = { ...target, title: null, pending: true };
    render(
      <>
        <SessionMessageCard
          sender={pending}
          delivery={null}
          replyRequested={false}
          timestampMs={AT}
        >
          Hi
        </SessionMessageCard>
        <SessionSentCard
          target={pending}
          callState="sent"
          mode="queue"
          text="Hi"
          error={null}
          reply="waiting"
          timestampMs={AT}
        />
        <SessionSentCard
          target={pending}
          callState="failed"
          mode="queue"
          text="Hi"
          error="Message chain limit reached."
          reply="none"
          timestampMs={AT}
        />
      </>,
      { wrapper }
    );
    for (const name of ["Message", "Sent message, waiting for reply", "Message not sent"]) {
      expect(screen.getByRole("article", { name })).toHaveAttribute("aria-busy", "true");
    }
  });

  it.each([
    ["completed", "", "No reply text."],
    ["dropped", "ignored", "The message was removed from the queue before it ran."],
    ["unknown", "", "The message may not have been delivered; check the target session."],
    [
      "unknown",
      "The reply could not be read. Check the target session.",
      "The reply could not be read. Check the target session.",
    ],
    [
      "failed",
      "Provider error: rate limit exceeded (429).",
      "Provider error: rate limit exceeded (429).",
    ],
  ] as const)(
    "Should render the %s body as its fixed sentence or text (UT-066)",
    (outcome, text, body) => {
      render(
        <SessionReplyCard
          target={target}
          outcome={outcome}
          text={text}
          truncated={false}
          timestampMs={AT}
        />,
        { wrapper }
      );
      expect(screen.getByTestId("session-message-body")).toHaveTextContent(body);
    }
  );
});

describe("agent messages list", () => {
  const peerBilling: AgentMessagePeer = {
    sessionId: SENDER_ID,
    workspaceId: WS,
    agentName: "claude",
    titleAtSend: "Refactor billing",
  };
  const peerReviewer: AgentMessagePeer = {
    sessionId: target.sessionId,
    workspaceId: WS,
    agentName: "codex",
    titleAtSend: "Billing reviewer",
  };
  const peerDocs: AgentMessagePeer = {
    sessionId: "sess-91d0aa3c55e7b201",
    workspaceId: WS,
    agentName: "gemini",
    titleAtSend: "Docs sweep",
  };

  function makeThreadMessage(
    id: string,
    role: "user" | "assistant" | "system",
    content: unknown[],
    custom?: Record<string, unknown>
  ): ThreadMessage {
    return {
      id,
      role,
      content,
      createdAt: new Date(AT),
      metadata: { custom: custom ?? {} },
    } as unknown as ThreadMessage;
  }

  function makeDrawerIndex(
    sections: readonly AgentMessageSection[],
    textByRow: ReadonlyMap<
      ReturnType<typeof transcriptRowKey>,
      { text: string; timestampMs: number | null }
    > = new Map()
  ): AgentMessageIndex {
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
      textByRow,
    };
  }

  function listIndexes(messages: readonly ThreadMessage[]) {
    return {
      replyIndex: sessionMessageReplyIndex(messages),
      steerProvenance: steerProvenanceForMessages(messages, "en"),
    };
  }

  function deriveTextByRow(messages: readonly AgentMessageSourceMessage[]) {
    const map = new Map<
      ReturnType<typeof transcriptRowKey>,
      { text: string; timestampMs: number | null }
    >();
    for (const message of messages) {
      if (message.role !== "assistant") continue;
      const { rows } = deriveSessionRowsForIndex(toTimelineParts(message), "en");
      for (const row of rows) {
        if (row.kind !== "text") continue;
        let latestMs: number | null = null;
        for (const part of row.parts) {
          const parsed = part.timestamp ? Date.parse(part.timestamp) : Number.NaN;
          if (Number.isFinite(parsed)) latestMs = parsed;
        }
        map.set(transcriptRowKey(message.id, row.id), {
          text: row.part.text,
          timestampMs: latestMs,
        });
      }
    }
    return map;
  }

  function makeDrawerItem(
    overrides: Partial<AgentMessageItem> & Pick<AgentMessageItem, "key" | "row">
  ): AgentMessageItem {
    return {
      source: "received",
      direction: "in",
      verb: "tells",
      peers: [peerBilling],
      timestampMs: AT,
      answers: [],
      wait: null,
      interim: false,
      held: false,
      send: null,
      receipt: null,
      ...overrides,
    };
  }

  const idleOlder = { available: false, loading: false, error: null, onLoad: vi.fn() };
  const renderContextValue = {
    durableMessageIds: new Set<string>(),
    expiredInteractions: new Map<string, never>(),
    resolvedInteractions: new Map<string, never>(),
    sessionId: "sess-lead",
    workspaceId: WS,
  };

  beforeEach(() => {
    alwaysOn.instances = [];
    stubDetailReads({
      [peerBilling.sessionId]: sessionDetail(peerBilling.sessionId, "Refactor billing", "claude"),
      [peerReviewer.sessionId]: sessionDetail(peerReviewer.sessionId, "Billing reviewer", "codex"),
      [peerDocs.sessionId]: sessionDetail(peerDocs.sessionId, "Docs sweep", "gemini"),
    });
  });

  afterEach(() => {
    alwaysOn.instances = [];
  });

  it("UT-022: places outgoing messages on the right, omits a repeated header within 4 minutes, and names both sessions on a shared answer", async () => {
    const openSession = vi.fn();
    const firstOut = makeThreadMessage("m-out-1", "assistant", [
      {
        type: "tool-call",
        toolCallId: "call-1",
        toolName: "compozy__session_prompt",
        args: { message: "Check retry.go first." },
      },
      {
        type: "data-compozy-session-message",
        data: {
          tool_call_id: "call-1",
          target_session_id: peerBilling.sessionId,
          target_workspace_id: WS,
          state: "done",
        },
      },
    ]);
    const secondOut = makeThreadMessage("m-out-2", "assistant", [
      {
        type: "tool-call",
        toolCallId: "call-2",
        toolName: "compozy__session_prompt",
        args: { message: "Keep the shared counter per job." },
      },
      {
        type: "data-compozy-session-message",
        data: {
          tool_call_id: "call-2",
          target_session_id: peerBilling.sessionId,
          target_workspace_id: WS,
          state: "done",
        },
      },
    ]);
    const sharedAnswer = makeThreadMessage("m-ans-both", "assistant", [
      { type: "text", id: "txt-both", text: "Per job; both PRs can proceed." },
    ]);

    const index = makeDrawerIndex(
      [
        {
          moment: null,
          items: [
            makeDrawerItem({
              key: "out-1",
              source: "sent",
              direction: "out",
              verb: "tells",
              peers: [peerBilling],
              timestampMs: AT,
              row: transcriptRowKey(firstOut.id, "session-message:call-1"),
              send: "sent",
            }),
            makeDrawerItem({
              key: "out-2",
              source: "sent",
              direction: "out",
              verb: "tells",
              peers: [peerBilling],
              timestampMs: AT + 2 * 60_000,
              row: transcriptRowKey(secondOut.id, "session-message:call-2"),
              send: "sent",
            }),
            makeDrawerItem({
              key: "ans-both",
              source: "answer",
              direction: "out",
              verb: "answers",
              peers: [peerBilling, peerDocs],
              timestampMs: AT + 6 * 60_000,
              row: transcriptRowKey(sharedAnswer.id, "txt-both"),
            }),
          ],
        },
      ],
      new Map([
        [
          transcriptRowKey(sharedAnswer.id, "txt-both"),
          { text: "Per job; both PRs can proceed.", timestampMs: AT + 6 * 60_000 },
        ],
      ])
    );

    const listMessages = [firstOut, secondOut, sharedAnswer];
    render(
      <SubagentNavigationContext.Provider value={{ openSession }}>
        <SessionRuntimeRenderContext.Provider value={renderContextValue}>
          <AgentMessageList
            index={index}
            messages={listMessages}
            {...listIndexes(listMessages)}
            agentName="general"
            target={{ itemKey: "out-1", ring: false, seq: 1 }}
            older={idleOlder}
            onTarget={vi.fn()}
            onView={vi.fn()}
          />
        </SessionRuntimeRenderContext.Provider>
      </SubagentNavigationContext.Provider>,
      { wrapper }
    );

    const bubbles = screen.getAllByTestId("agent-message-bubble");
    expect(bubbles).toHaveLength(3);
    expect(bubbles[0]).toHaveAttribute("data-direction", "out");
    expect(bubbles[0]).toHaveClass("flex-row-reverse");
    expect(within(bubbles[0]!).getByTestId("agent-message-header")).toBeInTheDocument();

    // Second message within 4 minutes has no header.
    expect(bubbles[1]).toHaveAttribute("data-direction", "out");
    expect(within(bubbles[1]!).queryByTestId("agent-message-header")).toBeNull();

    // One answer to two sessions names both with clickable links.
    const sharedHeader = within(bubbles[2]!).getByTestId("agent-message-header");
    expect(within(sharedHeader).getByRole("button", { name: "Refactor billing" })).toBeVisible();
    expect(within(sharedHeader).getByRole("button", { name: "Docs sweep" })).toBeVisible();
  });

  it("UT-023: gives question boxes and context lines different roles and names, and rings the question on press", async () => {
    const user = userEvent.setup();
    const onTarget = vi.fn();

    const questionMsg = makeThreadMessage("m-q1", "user", [
      { type: "text", text: "Is retry_budget per request or per job?" },
    ]);
    const docsMsg = makeThreadMessage("m-docs1", "user", [
      { type: "text", text: "Docs currently list 5 retries per job." },
    ]);
    const answerMsg = makeThreadMessage("m-a1", "assistant", [
      { type: "text", id: "txt-a1", text: "Per job across all requests." },
    ]);
    const contextFollowMsg = makeThreadMessage("m-t1", "assistant", [
      {
        type: "tool-call",
        toolCallId: "call-docs",
        toolName: "compozy__session_prompt",
        args: { message: "Keep that table until PR 2 merges." },
      },
      {
        type: "data-compozy-session-message",
        data: {
          tool_call_id: "call-docs",
          target_session_id: peerDocs.sessionId,
          target_workspace_id: WS,
          state: "done",
        },
      },
    ]);

    const index = makeDrawerIndex(
      [
        {
          moment: null,
          items: [
            makeDrawerItem({
              key: "q-1",
              source: "received",
              direction: "in",
              verb: "asks",
              peers: [peerBilling],
              timestampMs: AT,
              row: transcriptRowKey(questionMsg.id, null),
            }),
            makeDrawerItem({
              key: "c-1",
              source: "received",
              direction: "in",
              verb: "tells",
              peers: [peerDocs],
              timestampMs: AT + 60_000,
              row: transcriptRowKey(docsMsg.id, null),
            }),
            makeDrawerItem({
              key: "a-1",
              source: "answer",
              direction: "out",
              verb: "answers",
              peers: [peerBilling],
              timestampMs: AT + 2 * 60_000,
              row: transcriptRowKey(answerMsg.id, "txt-a1"),
              answers: ["q-1"],
            }),
            makeDrawerItem({
              key: "t-1",
              source: "sent",
              direction: "out",
              verb: "tells",
              peers: [peerDocs],
              timestampMs: AT + 3 * 60_000,
              row: transcriptRowKey(contextFollowMsg.id, "session-message:call-docs"),
              send: "sent",
            }),
          ],
        },
      ],
      new Map([
        [
          transcriptRowKey(answerMsg.id, "txt-a1"),
          { text: "Per job across all requests.", timestampMs: AT + 2 * 60_000 },
        ],
      ])
    );

    const messages = [questionMsg, docsMsg, answerMsg, contextFollowMsg];
    const indexes = listIndexes(messages);
    const { rerender } = render(
      <AgentMessageList
        index={index}
        messages={messages}
        {...indexes}
        agentName="general"
        target={{ itemKey: "a-1", ring: false, seq: 1 }}
        older={idleOlder}
        onTarget={onTarget}
        onView={vi.fn()}
      />,
      { wrapper }
    );

    const questionBox = screen.getByTestId("agent-message-question");
    const contextLine = screen.getByTestId("agent-message-context");

    expect(questionBox.tagName).toBe("BLOCKQUOTE");
    expect(contextLine).toHaveAttribute("role", "note");

    const questionButton = within(questionBox).getByRole("button", {
      name: "Answers Refactor billing: go to the question",
    });
    const contextButton = within(contextLine).getByRole("button", {
      name: "Go to what Docs sweep said",
    });
    expect(questionButton.getAttribute("aria-label")).not.toBe(
      contextButton.getAttribute("aria-label")
    );

    await user.click(questionButton);
    expect(onTarget).toHaveBeenCalledWith({ itemKey: "q-1", ring: true });

    rerender(
      <AgentMessageList
        index={index}
        messages={messages}
        {...indexes}
        agentName="general"
        target={{ itemKey: "q-1", ring: true, seq: 1 }}
        older={idleOlder}
        onTarget={onTarget}
        onView={vi.fn()}
      />
    );

    const questionBubble = screen
      .getAllByTestId("agent-message-bubble")
      .find(el => el.getAttribute("data-item-key") === "q-1");
    expect(questionBubble).toHaveAttribute("data-ring", "true");
  });

  it("UT-026: follows a new item when at the end and stays still when 200 px above the end", () => {
    const buildState = (count: number) => {
      const messages = Array.from({ length: count }, (_, idx) =>
        makeThreadMessage(`m-seq-${idx}`, "user", [{ type: "text", text: `Message ${idx}` }])
      );
      const items = messages.map((msg, idx) =>
        makeDrawerItem({
          key: `item-${idx}`,
          source: "received",
          direction: "in",
          verb: "tells",
          peers: [peerBilling],
          timestampMs: AT + idx * 5 * 60_000,
          row: transcriptRowKey(msg.id, null),
        })
      );
      return { messages, index: makeDrawerIndex([{ moment: null, items }]) };
    };

    const initial = buildState(4);
    const stableTarget: MessagesDrawerTarget = { itemKey: "item-3", ring: false, seq: 1 };
    const { rerender } = render(
      <AgentMessageList
        index={initial.index}
        messages={initial.messages}
        {...listIndexes(initial.messages)}
        agentName="general"
        target={stableTarget}
        older={idleOlder}
        onTarget={vi.fn()}
        onView={vi.fn()}
      />,
      { wrapper }
    );

    const viewport = screen.getByTestId("agent-message-list");
    Object.defineProperty(viewport, "clientHeight", { configurable: true, value: 500 });
    Object.defineProperty(viewport, "scrollHeight", { configurable: true, value: 1200 });

    // At the end (0 px from bottom): appending moves the list down.
    fireEvent.wheel(viewport, { deltaY: 120 });
    viewport.scrollTop = 700;
    fireEvent.scroll(viewport);

    const afterFirstAppend = buildState(5);
    Object.defineProperty(viewport, "scrollHeight", { configurable: true, value: 1320 });
    rerender(
      <AgentMessageList
        index={afterFirstAppend.index}
        messages={afterFirstAppend.messages}
        {...listIndexes(afterFirstAppend.messages)}
        agentName="general"
        target={stableTarget}
        older={idleOlder}
        onTarget={vi.fn()}
        onView={vi.fn()}
      />
    );
    expect(viewport.scrollTop).toBeGreaterThan(700);

    // 200 px above the end: appending does not move the list.
    fireEvent.wheel(viewport, { deltaY: -80 });
    viewport.scrollTop = 620;
    fireEvent.scroll(viewport);

    const afterSecondAppend = buildState(6);
    Object.defineProperty(viewport, "scrollHeight", { configurable: true, value: 1440 });
    rerender(
      <AgentMessageList
        index={afterSecondAppend.index}
        messages={afterSecondAppend.messages}
        {...listIndexes(afterSecondAppend.messages)}
        agentName="general"
        target={stableTarget}
        older={idleOlder}
        onTarget={vi.fn()}
        onView={vi.fn()}
      />
    );
    expect(viewport.scrollTop).toBe(620);
  });

  it("UT-026: keeps the active sticky moment mounted past overscan, preserves row offsets, and lands targets below it", () => {
    const moment1Msg = makeThreadMessage("m-op-1", "user", [
      { type: "text", text: "First milestone" },
    ]);
    const moment2Msg = makeThreadMessage("m-op-2", "user", [
      { type: "text", text: "Second milestone" },
    ]);
    const s1Messages = Array.from({ length: 24 }, (_, idx) =>
      makeThreadMessage(`m-s1-${idx}`, "user", [{ type: "text", text: `Section 1 note ${idx}` }])
    );
    const s2Messages = Array.from({ length: 15 }, (_, idx) =>
      makeThreadMessage(`m-s2-${idx}`, "user", [{ type: "text", text: `Section 2 note ${idx}` }])
    );
    const s1Items = s1Messages.map((msg, idx) =>
      makeDrawerItem({
        key: `s1-${idx}`,
        source: "received",
        direction: "in",
        verb: "tells",
        peers: [peerBilling],
        timestampMs: AT + (idx + 1) * 5 * 60_000,
        row: transcriptRowKey(msg.id, null),
      })
    );
    const s2Items = s2Messages.map((msg, idx) =>
      makeDrawerItem({
        key: `s2-${idx}`,
        source: "received",
        direction: "in",
        verb: "tells",
        peers: [peerReviewer],
        timestampMs: AT + (idx + 30) * 5 * 60_000,
        row: transcriptRowKey(msg.id, null),
      })
    );
    const index = makeDrawerIndex([
      {
        moment: { row: transcriptRowKey(moment1Msg.id, null), writer: "operator" },
        items: s1Items,
      },
      {
        moment: { row: transcriptRowKey(moment2Msg.id, null), writer: "operator" },
        items: s2Items,
      },
    ]);
    const messages = [moment1Msg, ...s1Messages, moment2Msg, ...s2Messages];
    const indexes = listIndexes(messages);
    const onView = vi.fn();
    const scrollToSpy = vi.spyOn(Element.prototype, "scrollTo");

    try {
      const { rerender } = render(
        <AgentMessageList
          index={index}
          messages={messages}
          {...indexes}
          agentName="general"
          target={{ itemKey: "s1-0", ring: false, seq: 1 }}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={onView}
        />,
        { wrapper }
      );

      const viewport = screen.getByTestId("agent-message-list");
      const content = viewport.firstElementChild as HTMLElement;
      Object.defineProperty(viewport, "clientHeight", { configurable: true, value: 640 });
      Object.defineProperty(viewport, "scrollHeight", { configurable: true, value: 4440 });

      // Scroll deep into section 1 (row 13 visible, overscan starts at row 7): row 0 stays mounted
      // with a 672 px spacer (6 unmounted rows * 112 px) so row 7 stays at 708 px.
      fireEvent.wheel(viewport, { deltaY: 200 });
      viewport.scrollTop = 1400;
      fireEvent.scroll(viewport);

      const section1Moments = screen.getAllByTestId("agent-message-moment");
      expect(section1Moments).toHaveLength(1);
      expect(section1Moments[0]).toHaveTextContent("First milestone");
      expect(content.style.paddingTop).toBe("0px");
      expect(screen.getByTestId("agent-message-virtual-gap")).toHaveStyle({ height: "672px" });
      expect(viewport.querySelector('[data-item-key="s1-0"]')).toBeNull();
      expect(viewport.querySelector('[data-item-key="s1-12"]')).not.toBeNull();

      // Scroll deep into section 2 (row 34 visible, overscan starts at row 28): moment 1 unmounts
      // and moment 2 (row 25, start 2744 including section 1's 20 px end padding) stays mounted
      // with a 224 px spacer (2 rows * 112 px).
      fireEvent.wheel(viewport, { deltaY: 200 });
      viewport.scrollTop = 3700;
      fireEvent.scroll(viewport);

      const section2Moments = screen.getAllByTestId("agent-message-moment");
      expect(section2Moments).toHaveLength(1);
      expect(section2Moments[0]).toHaveTextContent("Second milestone");
      expect(content.style.paddingTop).toBe("2744px");
      expect(screen.getByTestId("agent-message-virtual-gap")).toHaveStyle({ height: "224px" });
      expect(onView).toHaveBeenCalled();
      for (const [key] of onView.mock.calls) {
        expect(String(key)).toMatch(/^s[12]-/);
      }

      // Landing on a target inside section 1 offsets by the 36 px sticky moment height
      // (row 13 start = 1380 -> scroll target = 1344) so the bubble never sits under the moment.
      scrollToSpy.mockClear();
      rerender(
        <AgentMessageList
          index={index}
          messages={messages}
          {...indexes}
          agentName="general"
          target={{ itemKey: "s1-12", ring: false, seq: 2 }}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={onView}
        />
      );
      expect(scrollToSpy).toHaveBeenLastCalledWith(expect.objectContaining({ top: 1344 }));
    } finally {
      scrollToSpy.mockRestore();
    }
  });

  it("UT-018: renders words and actions for waiting, held, sending, failed send, interim and cut replies", async () => {
    const user = userEvent.setup();
    const openSession = vi.fn();
    alwaysOn.instances = [
      agentInstanceFixture({
        id: "ainst-paused",
        agent_name: INSTANCE_AGENT,
        label: "Triage Lead",
        main_session_id: peerReviewer.sessionId,
        state: "paused",
      }),
    ];

    const waitingMsg = makeThreadMessage("m-wait", "assistant", [
      {
        type: "tool-call",
        toolCallId: "call-wait",
        toolName: "compozy__session_prompt",
        args: { message: "Hold until triage resumes." },
      },
      {
        type: "data-compozy-session-message",
        data: {
          tool_call_id: "call-wait",
          target_session_id: peerReviewer.sessionId,
          target_workspace_id: WS,
          delivery: "held",
          state: "done",
        },
      },
    ]);
    const sendingMsg = makeThreadMessage("m-sending", "assistant", [
      {
        type: "tool-call",
        toolCallId: "call-sending",
        toolName: "compozy__session_prompt",
        args: { message: "Sending now." },
      },
      {
        type: "data-compozy-session-message",
        data: {
          tool_call_id: "call-sending",
          target_session_id: peerBilling.sessionId,
          target_workspace_id: WS,
          state: "running",
        },
      },
    ]);
    const failedSendMsg = makeThreadMessage("m-failed-send", "assistant", [
      {
        type: "tool-call",
        toolCallId: "call-failed-send",
        toolName: "compozy__session_prompt",
        args: { message: "Should not go through." },
        isError: true,
        result: { error: { message: "Target session is closed." } },
      },
      {
        type: "data-compozy-session-message",
        data: {
          tool_call_id: "call-failed-send",
          target_session_id: peerBilling.sessionId,
          target_workspace_id: WS,
          state: "error",
        },
      },
    ]);
    const makeReply = (id: string, reason: string, summary: string, truncated = false) =>
      makeThreadMessage(id, "system", [], {
        synthetic: {
          kind: "session_reply",
          wake_event_id: `rw-${id}`,
          child_session_id: peerBilling.sessionId,
          child_workspace_id: WS,
          child_agent_name: peerBilling.agentName,
          child_title: peerBilling.titleAtSend,
          reason,
          summary,
          reply_truncated: truncated,
        },
      });

    const interimReply = makeReply("m-interim", "completed", "Working on it.");
    const cutReply = makeReply("m-cut", "completed", "First half of the answer.", true);

    const index = makeDrawerIndex([
      {
        moment: null,
        items: [
          makeDrawerItem({
            key: "wait-held",
            source: "sent",
            direction: "out",
            verb: "asks",
            peers: [peerReviewer],
            timestampMs: AT,
            row: transcriptRowKey(waitingMsg.id, "session-message:call-wait"),
            wait: "open",
            held: true,
            send: "sent",
          }),
          makeDrawerItem({
            key: "sending",
            source: "sent",
            direction: "out",
            verb: "tells",
            peers: [peerBilling],
            timestampMs: AT + 5 * 60_000,
            row: transcriptRowKey(sendingMsg.id, "session-message:call-sending"),
            send: "sending",
          }),
          makeDrawerItem({
            key: "failed-send",
            source: "sent",
            direction: "out",
            verb: "tells",
            peers: [peerBilling],
            timestampMs: AT + 10 * 60_000,
            row: transcriptRowKey(failedSendMsg.id, "session-message:call-failed-send"),
            send: "failed",
          }),
          makeDrawerItem({
            key: "interim",
            source: "reply",
            direction: "in",
            verb: "answers",
            peers: [peerBilling],
            timestampMs: AT + 15 * 60_000,
            row: transcriptRowKey(interimReply.id, null),
            interim: true,
          }),
          makeDrawerItem({
            key: "cut",
            source: "reply",
            direction: "in",
            verb: "answers",
            peers: [peerBilling],
            timestampMs: AT + 20 * 60_000,
            row: transcriptRowKey(cutReply.id, null),
          }),
        ],
      },
    ]);

    const statusMessages = [waitingMsg, sendingMsg, failedSendMsg, interimReply, cutReply];
    render(
      <SubagentNavigationContext.Provider value={{ openSession }}>
        <SessionRuntimeRenderContext.Provider value={renderContextValue}>
          <AgentMessageList
            index={index}
            messages={statusMessages}
            {...listIndexes(statusMessages)}
            agentName="general"
            target={{ itemKey: "wait-held", ring: false, seq: 1 }}
            older={idleOlder}
            onTarget={vi.fn()}
            onView={vi.fn()}
          />
        </SessionRuntimeRenderContext.Provider>
      </SubagentNavigationContext.Provider>,
      { wrapper }
    );

    await waitFor(() => expect(screen.getByText("Held until it resumes")).toBeVisible());
    expect(screen.getByTestId("agent-message-waiting")).toHaveTextContent(
      "Triage Lead has not answered yet"
    );
    expect(screen.getByText("Sending…")).toBeVisible();
    expect(screen.getByText("Could not send")).toBeVisible();
    expect(screen.getByText("Target session is closed.")).toBeVisible();
    expect(screen.getByText("Interim reply")).toBeVisible();

    expect(screen.getByText("Reply truncated")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Read the full turn" }));
    expect(openSession).toHaveBeenCalledWith(
      { sessionId: peerBilling.sessionId, agentName: "claude", workspaceId: WS },
      { newWindow: false }
    );
  });

  it("UT-018: renders words and fixed sentences for failed, canceled, dropped, expired and unknown reply outcomes", () => {
    const makeReply = (id: string, reason: string, summary: string) =>
      makeThreadMessage(id, "system", [], {
        synthetic: {
          kind: "session_reply",
          wake_event_id: `rw-${id}`,
          child_session_id: peerBilling.sessionId,
          child_workspace_id: WS,
          child_agent_name: peerBilling.agentName,
          child_title: peerBilling.titleAtSend,
          reason,
          summary,
        },
      });

    const failedReply = makeReply(
      "m-r-fail",
      "failed",
      "Provider error: rate limit exceeded (429)."
    );
    const canceledReply = makeReply("m-r-cancel", "canceled", "Stopped early.");
    const droppedReply = makeReply("m-r-drop", "dropped", "");
    const expiredReply = makeReply("m-r-exp", "expired", "");
    const unknownReply = makeReply("m-r-unk", "unknown", "");

    const index = makeDrawerIndex([
      {
        moment: null,
        items: [
          makeDrawerItem({
            key: "r-fail",
            source: "reply",
            direction: "in",
            verb: "answers",
            peers: [peerBilling],
            timestampMs: AT,
            row: transcriptRowKey(failedReply.id, null),
            wait: "failed",
          }),
          makeDrawerItem({
            key: "r-cancel",
            source: "reply",
            direction: "in",
            verb: "answers",
            peers: [peerBilling],
            timestampMs: AT + 5 * 60_000,
            row: transcriptRowKey(canceledReply.id, null),
            wait: "canceled",
          }),
          makeDrawerItem({
            key: "r-drop",
            source: "reply",
            direction: "in",
            verb: "answers",
            peers: [peerBilling],
            timestampMs: AT + 10 * 60_000,
            row: transcriptRowKey(droppedReply.id, null),
            wait: "dropped",
          }),
          makeDrawerItem({
            key: "r-exp",
            source: "reply",
            direction: "in",
            verb: "answers",
            peers: [peerBilling],
            timestampMs: AT + 15 * 60_000,
            row: transcriptRowKey(expiredReply.id, null),
            wait: "expired",
          }),
          makeDrawerItem({
            key: "r-unk",
            source: "reply",
            direction: "in",
            verb: "answers",
            peers: [peerBilling],
            timestampMs: AT + 20 * 60_000,
            row: transcriptRowKey(unknownReply.id, null),
            wait: "unknown",
          }),
        ],
      },
    ]);

    const outcomeMessages = [failedReply, canceledReply, droppedReply, expiredReply, unknownReply];
    render(
      <AgentMessageList
        index={index}
        messages={outcomeMessages}
        {...listIndexes(outcomeMessages)}
        agentName="general"
        target={{ itemKey: "r-fail", ring: false, seq: 1 }}
        older={idleOlder}
        onTarget={vi.fn()}
        onView={vi.fn()}
      />,
      { wrapper }
    );

    expect(screen.getByText("Failed")).toBeVisible();
    expect(screen.getByText("Provider error: rate limit exceeded (429).")).toBeVisible();
    expect(screen.getByText("Canceled")).toBeVisible();
    expect(screen.getByText("Dropped")).toBeVisible();
    expect(screen.getByText("The message was removed from the queue before it ran.")).toBeVisible();
    expect(screen.getByText("No reply")).toBeVisible();
    expect(
      screen.getByText(
        "No reply arrived in time. The message may still be pending; check the target session."
      )
    ).toBeVisible();
    expect(screen.getByText("Unknown")).toBeVisible();
    expect(
      screen.getByText("The message may not have been delivered; check the target session.")
    ).toBeVisible();
  });

  it("AM-01: resolves each steer receipt text, delivery and timestamp by receipt identity without sender fallback", () => {
    const t1 = AT + 60_000;
    const t2 = AT + 120_000;
    const t3 = AT + 180_000;
    const makeSteerPart = (
      id: string,
      kind: "transcript_marker.prompt_steered" | "transcript_marker.prompt_superseded",
      messageId: string,
      authoredText: string,
      occurredAt: number
    ) => ({
      type: "data-compozy-event",
      id,
      timestamp: new Date(occurredAt).toISOString(),
      data: {
        type: "transcript_marker",
        marker: {
          kind,
          occurred_at: new Date(occurredAt).toISOString(),
          evidence: {
            message_id: messageId,
            authored_text: authoredText,
            origin_kind: "session",
            origin_session_id: peerBilling.sessionId,
            origin_workspace_id: WS,
            origin_agent_name: peerBilling.agentName,
            origin_title_at_send: peerBilling.titleAtSend,
          },
        },
      },
    });

    const clusteredMsg = makeThreadMessage("m-steer-cluster", "assistant", [
      makeSteerPart(
        "p-steer-1",
        "transcript_marker.prompt_steered",
        "sm-1",
        "First steer guidance",
        t1
      ),
      makeSteerPart(
        "p-steer-2",
        "transcript_marker.prompt_superseded",
        "sm-2",
        "Second steer guidance",
        t2
      ),
    ]);
    const separateMsg = makeThreadMessage("m-steer-separate", "assistant", [
      makeSteerPart(
        "p-steer-3",
        "transcript_marker.prompt_steered",
        "sm-3",
        "Third steer in later row",
        t3
      ),
    ]);
    const messages = [clusteredMsg, separateMsg];
    const messagesById = indexMessagesById(messages);
    const replyIndex = sessionMessageReplyIndex(messages);
    const provenance = steerProvenanceForMessages(messages, "en");

    const item1 = makeDrawerItem({
      key: "steer-1",
      source: "steer",
      direction: "in",
      verb: "tells",
      peers: [peerBilling],
      timestampMs: t1,
      row: transcriptRowKey(clusteredMsg.id, "data:p-steer-1"),
      receipt: { messageId: "sm-1", partId: "p-steer-1" },
    });
    const item2 = makeDrawerItem({
      key: "steer-2",
      source: "steer",
      direction: "in",
      verb: "tells",
      peers: [peerBilling],
      timestampMs: t1,
      row: transcriptRowKey(clusteredMsg.id, "data:p-steer-1"),
      receipt: { messageId: "sm-2", partId: "p-steer-2" },
    });
    const item3 = makeDrawerItem({
      key: "steer-3",
      source: "steer",
      direction: "in",
      verb: "tells",
      peers: [peerBilling],
      timestampMs: t3,
      row: transcriptRowKey(separateMsg.id, "data:p-steer-3"),
      receipt: { messageId: "sm-3", partId: "p-steer-3" },
    });
    const missingItem = makeDrawerItem({
      key: "steer-missing",
      source: "steer",
      direction: "in",
      verb: "tells",
      peers: [peerBilling],
      timestampMs: null,
      row: transcriptRowKey(separateMsg.id, "data:p-missing"),
      receipt: { messageId: "sm-missing", partId: "p-missing" },
    });

    const content1 = resolveAgentMessageContent(item1, messagesById, replyIndex, provenance);
    const content2 = resolveAgentMessageContent(item2, messagesById, replyIndex, provenance);
    const content3 = resolveAgentMessageContent(item3, messagesById, replyIndex, provenance);
    const contentMissing = resolveAgentMessageContent(
      missingItem,
      messagesById,
      replyIndex,
      provenance
    );

    expect(content1.text).toBe("First steer guidance");
    expect(content1.delivery).toBe("steered");
    expect(content2.text).toBe("Second steer guidance");
    expect(content2.delivery).toBe("superseded");
    expect((content2 as { timestampMs?: number | null }).timestampMs).toBe(t2);
    expect(content3.text).toBe("Third steer in later row");
    expect(content3.delivery).toBe("steered");
    expect(contentMissing.text).toBe("");
  });

  it("AM-03: resolves exact derived assistant text row and timestamp across tool boundary, invisible events and nested subagent text", () => {
    const t1 = AT + 60_000;
    const t2 = AT + 120_000;
    const t3 = AT + 180_000;
    const t4 = AT + 240_000;
    const assistantMsg = makeThreadMessage("m-asst-multi", "assistant", [
      {
        type: "text",
        id: "t-progress",
        text: "Checking billing first...",
        timestamp: new Date(t1).toISOString(),
      },
      {
        type: "data-compozy-subagent",
        id: "d-sub-1",
        data: { subagent_id: "sub-1", tool_call_id: "task-1", origin: "provider_native" },
      },
      {
        type: "text",
        id: "t-nested",
        parentToolCallId: "task-1",
        text: "Nested subagent draft",
        timestamp: new Date(t2).toISOString(),
      },
      {
        type: "tool-call",
        toolCallId: "tool-1",
        toolName: "read_file",
        args: { path: "billing.go" },
      },
      {
        type: "text",
        id: "t-ans-a",
        text: "Final answer: ",
        timestamp: new Date(t3).toISOString(),
      },
      {
        type: "data-compozy-event",
        id: "ev-tick",
        data: { type: "runtime_progress" },
      },
      {
        type: "text",
        id: "t-ans-b",
        text: "budget split is 3/2.",
        timestamp: new Date(t4).toISOString(),
      },
    ]);
    const messages = [assistantMsg];
    const messagesById = indexMessagesById(messages);
    const replyIndex = sessionMessageReplyIndex(messages);
    const provenance = steerProvenanceForMessages(messages, "en");
    const textByRow = deriveTextByRow(messages);

    const answerItem = makeDrawerItem({
      key: "ans-final",
      source: "answer",
      direction: "out",
      verb: "answers",
      peers: [peerBilling],
      timestampMs: t4,
      row: transcriptRowKey(assistantMsg.id, "text:t-ans-a"),
    });
    const answerContent = resolveAgentMessageContent(
      answerItem,
      messagesById,
      replyIndex,
      provenance,
      textByRow
    );
    expect(answerContent.text).toBe("Final answer: budget split is 3/2.");
    expect(answerContent.timestampMs).toBe(t4);
    expect(answerContent.text).not.toContain("Checking billing first");
    expect(answerContent.text).not.toContain("Nested subagent draft");

    const missingRowItem = makeDrawerItem({
      key: "ans-missing",
      source: "answer",
      direction: "out",
      verb: "answers",
      peers: [peerBilling],
      timestampMs: t4,
      row: transcriptRowKey(assistantMsg.id, "text:nonexistent"),
    });
    expect(
      resolveAgentMessageContent(missingRowItem, messagesById, replyIndex, provenance, textByRow)
        .text
    ).toBe("");

    const moment1 = resolveAgentMomentContent(
      { row: transcriptRowKey(assistantMsg.id, "text:t-progress"), writer: "agent" },
      messagesById,
      textByRow
    );
    const moment2 = resolveAgentMomentContent(
      { row: transcriptRowKey(assistantMsg.id, "text:t-ans-a"), writer: "agent" },
      messagesById,
      textByRow
    );
    expect(moment1).toEqual({ text: "Checking billing first...", timestampMs: t1 });
    expect(moment2).toEqual({ text: "Final answer: budget split is 3/2.", timestampMs: t4 });
  });

  it("AM-06: failed send renders error alongside clearly labeled unsent attempted body findable by search", () => {
    const failedSendMsg = makeThreadMessage("m-failed-body", "assistant", [
      {
        type: "tool-call",
        toolCallId: "call-failed-body",
        toolName: "compozy__session_prompt",
        args: { message: "Retry budget split needs canary approval." },
        isError: true,
        result: { error: { message: "Target session is closed." } },
      },
      {
        type: "data-compozy-session-message",
        data: {
          tool_call_id: "call-failed-body",
          target_session_id: peerBilling.sessionId,
          target_workspace_id: WS,
          state: "error",
        },
      },
    ]);
    const index = makeDrawerIndex([
      {
        moment: null,
        items: [
          makeDrawerItem({
            key: "failed-body",
            source: "sent",
            direction: "out",
            verb: "tells",
            peers: [peerBilling],
            timestampMs: AT,
            row: transcriptRowKey(failedSendMsg.id, "session-message:call-failed-body"),
            send: "failed",
          }),
        ],
      },
    ]);

    render(
      <AgentMessageList
        index={index}
        messages={[failedSendMsg]}
        {...listIndexes([failedSendMsg])}
        agentName="general"
        target={{ itemKey: "failed-body", ring: false, needles: ["canary"], seq: 1 }}
        older={idleOlder}
        onTarget={vi.fn()}
        onView={vi.fn()}
      />,
      { wrapper }
    );

    expect(screen.getByText("Could not send")).toBeVisible();
    expect(screen.getByTestId("agent-message-error")).toHaveTextContent(
      "Target session is closed."
    );
    const unsent = screen.getByTestId("agent-message-unsent-body");
    expect(unsent).toHaveTextContent("Message not sent");
    expect(unsent).toHaveTextContent("Retry budget split needs canary approval.");

    const bubble = screen.getByTestId("agent-message-bubble");
    const matchRange = firstFindRange(bubble, ["canary"]);
    expect(matchRange).not.toBeNull();
    expect(matchRange?.toString()).toBe("canary");
  });

  it("AM-09: ignores programmatic target positioning scroll events and reports onView only on reader scrolls", () => {
    const messages = Array.from({ length: 15 }, (_, idx) =>
      makeThreadMessage(`m-am09-${idx}`, "user", [{ type: "text", text: `Entry ${idx}` }])
    );
    const items = messages.map((msg, idx) =>
      makeDrawerItem({
        key: `am09-${idx}`,
        source: "received",
        direction: "in",
        verb: "tells",
        peers: [peerBilling],
        timestampMs: AT + idx * 5 * 60_000,
        row: transcriptRowKey(msg.id, null),
      })
    );
    const index = makeDrawerIndex([{ moment: null, items }]);
    const indexes = listIndexes(messages);
    const onView = vi.fn();

    const { rerender } = render(
      <AgentMessageList
        index={index}
        messages={messages}
        {...indexes}
        agentName="general"
        target={{ itemKey: "am09-2", ring: false, seq: 1 }}
        older={idleOlder}
        onTarget={vi.fn()}
        onView={onView}
      />,
      { wrapper }
    );

    const viewport = screen.getByTestId("agent-message-list");
    Object.defineProperty(viewport, "clientHeight", { configurable: true, value: 640 });
    Object.defineProperty(viewport, "scrollHeight", { configurable: true, value: 1800 });

    // Programmatic scroll event at target landing must not override visible mark.
    fireEvent.scroll(viewport);
    expect(onView).not.toHaveBeenCalled();

    // Jumping to the final face and receiving the programmatic scroll event must not call onView.
    rerender(
      <AgentMessageList
        index={index}
        messages={messages}
        {...indexes}
        agentName="general"
        target={{ itemKey: "am09-14", ring: true, seq: 2 }}
        older={idleOlder}
        onTarget={vi.fn()}
        onView={onView}
      />
    );
    fireEvent.scroll(viewport);
    expect(onView).not.toHaveBeenCalled();

    // A genuine reader scroll away from the landing offset reports the middle bubble.
    fireEvent.wheel(viewport, { deltaY: 120 });
    viewport.scrollTop = 700;
    fireEvent.scroll(viewport);
    expect(onView).toHaveBeenCalled();
  });

  it("AM-11: temporarily reveals clamped body for active find target and scrolls matched range into view", async () => {
    const longMsg = makeThreadMessage("m-am11-long", "user", [
      { type: "text", text: `${"Long paragraph line.\n".repeat(40)}Found needle-at-bottom here.` },
    ]);
    const index = makeDrawerIndex([
      {
        moment: null,
        items: [
          makeDrawerItem({
            key: "am11-long",
            source: "received",
            direction: "in",
            verb: "tells",
            peers: [peerBilling],
            timestampMs: AT,
            row: transcriptRowKey(longMsg.id, null),
          }),
        ],
      },
    ]);

    const scrollHeightDescriptor = Object.getOwnPropertyDescriptor(
      HTMLElement.prototype,
      "scrollHeight"
    );
    const rangeRectSpy = vi.spyOn(Range.prototype, "getBoundingClientRect").mockReturnValue({
      top: 900,
      bottom: 920,
      left: 0,
      right: 100,
      width: 100,
      height: 20,
      x: 0,
      y: 900,
      toJSON: () => ({}),
    });

    try {
      Object.defineProperty(HTMLElement.prototype, "scrollHeight", {
        configurable: true,
        get() {
          return (this as HTMLElement).dataset?.testid === "agent-message-body" ? 600 : 1200;
        },
      });

      const longIndexes = listIndexes([longMsg]);
      const { rerender } = render(
        <AgentMessageList
          index={index}
          messages={[longMsg]}
          {...longIndexes}
          agentName="general"
          target={{ itemKey: "am11-long", ring: false, seq: 1 }}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={vi.fn()}
        />,
        { wrapper }
      );

      const viewport = screen.getByTestId("agent-message-list");
      vi.spyOn(viewport, "getBoundingClientRect").mockReturnValue({
        top: 0,
        bottom: 500,
        left: 0,
        right: 540,
        width: 540,
        height: 500,
        x: 0,
        y: 0,
        toJSON: () => ({}),
      });
      Object.defineProperty(viewport, "clientHeight", { configurable: true, value: 500 });

      expect(screen.getByTestId("agent-message-body")).toHaveAttribute("data-clamped", "true");

      // Active find match lifts clamp temporarily and scrolls to the matched range.
      rerender(
        <AgentMessageList
          index={index}
          messages={[longMsg]}
          {...longIndexes}
          agentName="general"
          target={{ itemKey: "am11-long", ring: true, needles: ["needle-at-bottom"], seq: 2 }}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={vi.fn()}
        />
      );

      expect(screen.getByTestId("agent-message-body")).not.toHaveAttribute("data-clamped");
      await waitFor(() => expect(viewport.scrollTop).toBeGreaterThan(0));

      // Clearing needles restores the clamp.
      rerender(
        <AgentMessageList
          index={index}
          messages={[longMsg]}
          {...longIndexes}
          agentName="general"
          target={{ itemKey: "am11-long", ring: false, seq: 2 }}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={vi.fn()}
        />
      );
      expect(screen.getByTestId("agent-message-body")).toHaveAttribute("data-clamped", "true");
    } finally {
      rangeRectSpy.mockRestore();
      if (scrollHeightDescriptor) {
        Object.defineProperty(HTMLElement.prototype, "scrollHeight", scrollHeightDescriptor);
      } else {
        Reflect.deleteProperty(HTMLElement.prototype, "scrollHeight");
      }
    }
  });

  it("AM-12: preserves visible bubble pixel offset on transcript-initiated older load and prepend larger than overscan", async () => {
    const ROW_H = 112;
    const makeBatch = (startIdx: number, endIdx: number) => {
      const messages = Array.from({ length: endIdx - startIdx }, (_, offset) => {
        const idx = startIdx + offset;
        return makeThreadMessage(`m-am12-${idx}`, "user", [
          { type: "text", text: `History message ${idx}` },
        ]);
      });
      const items = messages.map((msg, offset) => {
        const idx = startIdx + offset;
        return makeDrawerItem({
          key: `am12-${idx}`,
          source: "received",
          direction: "in",
          verb: "tells",
          peers: [peerBilling],
          timestampMs: AT + idx * 5 * 60_000,
          row: transcriptRowKey(msg.id, null),
        });
      });
      return { messages, index: makeDrawerIndex([{ moment: null, items }]) };
    };

    const initial = makeBatch(20, 32);
    const stableTarget: MessagesDrawerTarget = { itemKey: "am12-20", ring: false, seq: 1 };
    const origRect = HTMLElement.prototype.getBoundingClientRect;
    let viewportEl: HTMLElement | null = null;

    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (
      this: HTMLElement
    ) {
      if (this === viewportEl) {
        return {
          top: 0,
          bottom: 640,
          left: 0,
          right: 540,
          width: 540,
          height: 640,
          x: 0,
          y: 0,
          toJSON: () => ({}),
        };
      }
      if (this.dataset?.testid === "agent-message-bubble") {
        const wrapperRow = this.parentElement;
        const rowIndex = Number(wrapperRow?.dataset?.index ?? "0");
        const top = rowIndex * ROW_H - (viewportEl?.scrollTop ?? 0);
        return {
          top,
          bottom: top + ROW_H,
          left: 0,
          right: 540,
          width: 540,
          height: ROW_H,
          x: 0,
          y: top,
          toJSON: () => ({}),
        };
      }
      return origRect.call(this);
    });

    try {
      const { rerender } = render(
        <AgentMessageList
          index={initial.index}
          messages={initial.messages}
          {...listIndexes(initial.messages)}
          agentName="general"
          target={stableTarget}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={vi.fn()}
        />,
        { wrapper }
      );

      viewportEl = screen.getByTestId("agent-message-list");
      Object.defineProperty(viewportEl, "clientHeight", { configurable: true, value: 640 });
      Object.defineProperty(viewportEl, "scrollHeight", { configurable: true, value: 12 * ROW_H });

      // Reader scrolls so am12-24 (row 4, y=448) sits at offsetTop = 48 px (scrollTop = 400).
      fireEvent.wheel(viewportEl, { deltaY: 120 });
      viewportEl.scrollTop = 400;
      fireEvent.scroll(viewportEl);
      const beforeBubble = viewportEl.querySelector<HTMLElement>('[data-item-key="am12-24"]')!;
      expect(beforeBubble).not.toBeNull();
      const expectedOffset = beforeBubble.getBoundingClientRect().top;
      expect(expectedOffset).toBe(48);

      // Transcript loads 20 older messages (> overscan=6) while a scrollbar drag is active
      // (#174 regression 2): pointerHeld must survive the prepend so continued dragging still
      // reports onView without requiring a new pointerdown.
      fireEvent.pointerDown(viewportEl);
      const onViewAfterPrepend = vi.fn();
      const prepended = makeBatch(0, 32);
      Object.defineProperty(viewportEl, "scrollHeight", { configurable: true, value: 32 * ROW_H });
      rerender(
        <AgentMessageList
          index={prepended.index}
          messages={prepended.messages}
          {...listIndexes(prepended.messages)}
          agentName="general"
          target={stableTarget}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={onViewAfterPrepend}
        />
      );

      await waitFor(() => {
        const afterBubble = viewportEl?.querySelector<HTMLElement>('[data-item-key="am12-24"]');
        expect(afterBubble).not.toBeNull();
        expect(
          Math.abs(afterBubble!.getBoundingClientRect().top - expectedOffset)
        ).toBeLessThanOrEqual(1);
      });

      viewportEl.scrollTop += 300;
      fireEvent.scroll(viewportEl);
      expect(onViewAfterPrepend).toHaveBeenCalled();
      fireEvent.pointerUp(viewportEl);
    } finally {
      vi.restoreAllMocks();
    }
  });

  it("AM-13: follows the first append that transitions a short list to overflow without any prior scroll event", () => {
    const buildState = (count: number) => {
      const messages = Array.from({ length: count }, (_, idx) =>
        makeThreadMessage(`m-am13-${idx}`, "user", [{ type: "text", text: `Short ${idx}` }])
      );
      const items = messages.map((msg, idx) =>
        makeDrawerItem({
          key: `am13-${idx}`,
          source: "received",
          direction: "in",
          verb: "tells",
          peers: [peerBilling],
          timestampMs: AT + idx * 5 * 60_000,
          row: transcriptRowKey(msg.id, null),
        })
      );
      return { messages, index: makeDrawerIndex([{ moment: null, items }]) };
    };

    const initial = buildState(2);
    const stableTarget: MessagesDrawerTarget = { itemKey: "am13-0", ring: false, seq: 1 };
    const { rerender } = render(
      <AgentMessageList
        index={initial.index}
        messages={initial.messages}
        {...listIndexes(initial.messages)}
        agentName="general"
        target={stableTarget}
        older={idleOlder}
        onTarget={vi.fn()}
        onView={vi.fn()}
      />,
      { wrapper }
    );

    const viewport = screen.getByTestId("agent-message-list");
    Object.defineProperty(viewport, "clientHeight", { configurable: true, value: 500 });
    Object.defineProperty(viewport, "scrollHeight", { configurable: true, value: 224 });

    // No scroll event occurs. One append makes the list exceed the viewport by 100 px.
    const afterOverflow = buildState(3);
    Object.defineProperty(viewport, "scrollHeight", { configurable: true, value: 600 });
    rerender(
      <AgentMessageList
        index={afterOverflow.index}
        messages={afterOverflow.messages}
        {...listIndexes(afterOverflow.messages)}
        agentName="general"
        target={stableTarget}
        older={idleOlder}
        onTarget={vi.fn()}
        onView={vi.fn()}
      />
    );

    expect(viewport.scrollTop).toBeGreaterThanOrEqual(100);
  });

  it("AM-15: does not re-render AgentMessageList when unrelated live prose deltas leave index and sourcesById unchanged", () => {
    const msg = makeThreadMessage("m-am15-1", "user", [{ type: "text", text: "Pinned message" }]);
    const index = makeDrawerIndex([
      {
        moment: null,
        items: [
          makeDrawerItem({
            key: "am15-1",
            source: "received",
            direction: "in",
            verb: "tells",
            peers: [peerBilling],
            timestampMs: AT,
            row: transcriptRowKey(msg.id, null),
          }),
        ],
      },
    ]);
    const sourcesById: ReadonlyMap<string, AgentMessageSourceMessage> = new Map([[msg.id, msg]]);
    const stableIndexes = listIndexes([msg]);
    const stableTarget: MessagesDrawerTarget = { itemKey: "am15-1", ring: false, seq: 1 };
    const stableOnTarget = vi.fn();
    const stableOnView = vi.fn();
    const resolveSpy = vi.spyOn(agentMessageContentModule, "resolveAgentMessageContent");

    function Host({ proseDelta }: { proseDelta: number }) {
      return (
        <div data-prose-delta={proseDelta}>
          <AgentMessageList
            index={index}
            sourcesById={sourcesById}
            replyIndex={stableIndexes.replyIndex}
            steerProvenance={stableIndexes.steerProvenance}
            agentName="general"
            target={stableTarget}
            older={idleOlder}
            onTarget={stableOnTarget}
            onView={stableOnView}
          />
        </div>
      );
    }

    try {
      const { rerender } = render(<Host proseDelta={0} />, { wrapper });
      expect(screen.getByText("Pinned message")).toBeVisible();
      const initialCalls = resolveSpy.mock.calls.length;
      expect(initialCalls).toBeGreaterThan(0);

      for (let delta = 1; delta <= 5; delta += 1) {
        rerender(<Host proseDelta={delta} />);
      }

      expect(resolveSpy.mock.calls.length).toBe(initialCalls);
    } finally {
      resolveSpy.mockRestore();
    }
  });

  it("AM-23: parses transcript row keys from agent-message-types and shares resolveSessionReplyBody", () => {
    const row = transcriptRowKey("msg-1", "text:part-1");
    expect(parseTranscriptRowKey(row)).toEqual({ messageId: "msg-1", rowId: "text:part-1" });
    expect(parseTranscriptRowKey(transcriptRowKey("msg-2", null))).toEqual({
      messageId: "msg-2",
      rowId: null,
    });
    expect(parseTranscriptRowKey("not-json" as ReturnType<typeof transcriptRowKey>)).toBeNull();
    expect(parseTranscriptRowKey('["only-one"]' as ReturnType<typeof transcriptRowKey>)).toBeNull();

    expect(resolveSessionReplyBody("completed", "Done.", "en")).toEqual({
      kind: "answer",
      text: "Done.",
    });
    expect(resolveSessionReplyBody("completed", "  ", "en")).toEqual({
      kind: "fixed",
      text: "No reply text.",
    });
    expect(resolveSessionReplyBody("dropped", "ignored", "en")).toEqual({
      kind: "fixed",
      text: "The message was removed from the queue before it ran.",
    });
    expect(resolveSessionReplyBody("expired", "", "pt-BR")).toEqual({
      kind: "fixed",
      text: "Nenhuma resposta chegou a tempo. A mensagem pode estar pendente. Confira a sessão de destino.",
    });
    expect(resolveSessionReplyBody("unknown", "Custom unknown note", "en")).toEqual({
      kind: "fixed",
      text: "Custom unknown note",
    });
    expect(resolveSessionReplyBody("unknown", "", "en")).toEqual({
      kind: "fixed",
      text: "The message may not have been delivered; check the target session.",
    });
  });

  it("AM-03 (derived text): reads full joined answer and moment from textByRow across a late tool component", () => {
    const t1 = AT + 60_000;
    const t2 = AT + 120_000;
    const t3 = AT + 180_000;
    const assistantMsg = makeThreadMessage(
      "m-am03-component",
      "assistant",
      [
        {
          type: "tool-call",
          toolCallId: "tool-chart",
          toolName: "query_metrics",
          args: { metric: "retries" },
          result: { ok: true },
        },
        {
          type: "text",
          id: "t-half-1",
          text: "First half of answer. ",
          timestamp: new Date(t1).toISOString(),
        },
        {
          type: "data-compozy-component",
          id: "comp-1",
          data: {
            block_id: "blk-1",
            origin: "tool",
            status: "ok",
            tool_call_id: "tool-chart",
            component_id: "ext.metrics.chart",
            title: "Metrics",
            extension: "metrics",
          },
        },
        {
          type: "text",
          id: "t-half-2",
          text: "Second half after component.",
          timestamp: new Date(t2).toISOString(),
        },
      ],
      {
        sent_replies: [
          {
            sender_session_id: peerBilling.sessionId,
            sender_workspace_id: WS,
            sender_agent_name: peerBilling.agentName ?? undefined,
            sender_title: peerBilling.titleAtSend ?? "",
            message_id: "ans-comp-1",
            interim: false,
          },
        ],
      }
    );
    const messages = [assistantMsg];
    const replyIndex = sessionMessageReplyIndex(messages);
    const provenance = steerProvenanceForMessages(messages, "en");
    const derivedIndex = agentMessageIndex(messages, {
      startLoaded: true,
      rowsOf: createAgentMessageRows(messages, { locale: "en", provenance }),
    });
    const answerItem = derivedIndex.sections.flatMap(section => section.items)[0]!;
    expect(answerItem).toBeDefined();
    expect(answerItem.source).toBe("answer");

    // Derive `textByRow` from the transcript's own `deriveSessionRowsForIndex` (Contract #1).
    const textByRow = derivedIndex.textByRow ?? deriveTextByRow(messages);
    const indexWithText: AgentMessageIndex = { ...derivedIndex, textByRow };
    const sourcesById = agentMessageSourcesById(messages, indexWithText);

    const resolvedAnswer = resolveAgentMessageContent(
      answerItem,
      sourcesById,
      replyIndex,
      provenance,
      textByRow
    );

    expect(resolvedAnswer.text).toBe("First half of answer. Second half after component.");
    expect(resolvedAnswer.timestampMs).toBe(t2);

    const resolvedMoment = resolveAgentMomentContent(
      { row: answerItem.row, writer: "agent" },
      sourcesById,
      textByRow
    );
    expect(resolvedMoment).toEqual({
      text: "First half of answer. Second half after component.",
      timestampMs: t2,
    });

    // Missing row in textByRow must not fall back to raw part partitioning.
    const missingAnswer = makeDrawerItem({
      key: "ans-missing-derived",
      source: "answer",
      direction: "out",
      verb: "answers",
      peers: [peerBilling],
      timestampMs: t3,
      row: transcriptRowKey(assistantMsg.id, "text:not-in-map"),
    });
    expect(
      resolveAgentMessageContent(missingAnswer, sourcesById, replyIndex, provenance, textByRow).text
    ).toBe("");

    render(
      <AgentMessageList
        index={indexWithText}
        sourcesById={sourcesById}
        replyIndex={replyIndex}
        steerProvenance={provenance}
        agentName="general"
        target={{ itemKey: answerItem.key, ring: false, seq: 1 }}
        older={idleOlder}
        onTarget={vi.fn()}
        onView={vi.fn()}
      />,
      { wrapper }
    );
    expect(screen.getByText("First half of answer. Second half after component.")).toBeVisible();
  });

  it("AM-24 (full-thread indexes): renders split-send body, quote preview and inherited steer text when sourcesById omits earlier records", () => {
    const t1 = AT + 60_000;
    const t2 = AT + 120_000;
    const t3 = AT + 180_000;
    const t4 = AT + 240_000;

    // Record A: holds the tool args and initial send part, no prose -> omitted from sourcesById.
    const recordA = makeThreadMessage("m-split-a", "assistant", [
      {
        type: "tool-call",
        toolCallId: "call-split",
        toolName: "compozy__session_prompt",
        turnId: "turn-split",
        args: { message: "Split send body from record A." },
      },
      {
        type: "data-compozy-session-message",
        id: "sm-part-a",
        turnId: "turn-split",
        data: {
          tool_call_id: "call-split",
          message_id: "sent-split-1",
          target_session_id: peerBilling.sessionId,
          target_workspace_id: WS,
          notify_on_complete: true,
          state: "running",
        },
      },
    ]);
    // Record B: owns the final send part for the same turn and call, with NO copy of the args.
    const recordB = makeThreadMessage("m-split-b", "assistant", [
      {
        type: "data-compozy-session-message",
        id: "sm-part-b",
        turnId: "turn-split",
        timestamp: new Date(t1).toISOString(),
        data: {
          tool_call_id: "call-split",
          message_id: "sent-split-1",
          target_session_id: peerBilling.sessionId,
          target_workspace_id: WS,
          notify_on_complete: true,
          state: "done",
        },
      },
    ]);
    // Intervening message from another peer so the reply below renders a question quote box.
    const interveningDocs = makeThreadMessage(
      "m-split-intervening",
      "user",
      [{ type: "text", text: "Docs sweep note in between." }],
      {
        timestamp: new Date(t1 + 30_000).toISOString(),
        origin: {
          kind: "session",
          session_id: peerDocs.sessionId,
          workspace_id: WS,
          agent_name: peerDocs.agentName,
          title_at_send: peerDocs.titleAtSend,
        },
      }
    );
    // Reply quoting the split send (separated by `interveningDocs` so the quote box renders).
    const replyToSplit = makeThreadMessage(
      "m-split-reply",
      "user",
      [{ type: "text", text: "Acknowledged split send." }],
      {
        timestamp: new Date(t2).toISOString(),
        origin: {
          kind: "session",
          session_id: peerBilling.sessionId,
          workspace_id: WS,
          agent_name: peerBilling.agentName,
          title_at_send: peerBilling.titleAtSend,
          in_reply_to: "sent-split-1",
        },
      }
    );
    // Record C: earlier steer marker carrying authored_text and sender (dropped by real projection).
    const recordC = makeThreadMessage("m-steer-early", "assistant", [
      {
        type: "data-compozy-event",
        id: "p-steer-early",
        timestamp: new Date(t3).toISOString(),
        data: {
          type: "transcript_marker.created",
          timestamp: new Date(t3).toISOString(),
          marker: {
            kind: "transcript_marker.prompt_steered",
            summary: "Steered into live turn.",
            occurred_at: new Date(t3).toISOString(),
            evidence: {
              message_id: "sm-inherited-24",
              steer_delivery: "pending_injection",
              authored_text: "Steer body from earlier record C.",
              origin: {
                kind: "session",
                session_id: peerBilling.sessionId,
                workspace_id: WS,
                agent_name: peerBilling.agentName,
                title_at_send: peerBilling.titleAtSend,
              },
            },
          },
        },
      },
    ]);
    // Record D: later supersession with only message_id (inherits text and sender from record C).
    const recordD = makeThreadMessage("m-steer-late", "assistant", [
      {
        type: "data-compozy-event",
        id: "p-steer-late",
        timestamp: new Date(t4).toISOString(),
        data: {
          type: "transcript_marker.created",
          timestamp: new Date(t4).toISOString(),
          marker: {
            kind: "transcript_marker.prompt_superseded",
            summary: "Superseded before delivery.",
            occurred_at: new Date(t4).toISOString(),
            evidence: {
              message_id: "sm-inherited-24",
            },
          },
        },
      },
    ]);

    const fullThread = [recordA, recordB, interveningDocs, replyToSplit, recordC, recordD];
    const replyIndex = sessionMessageReplyIndex(fullThread);
    const steerProvenance = steerProvenanceForMessages(fullThread, "en");
    const derivedIndex = agentMessageIndex(fullThread, {
      startLoaded: true,
      rowsOf: createAgentMessageRows(fullThread, { locale: "en", provenance: steerProvenance }),
    });
    const projectedSources = agentMessageSourcesById(fullThread, derivedIndex);
    // Real projection drops both recordA (non-owner) and recordC (superseded earlier steer marker).
    expect(projectedSources.has(recordA.id)).toBe(false);
    expect(projectedSources.has(recordC.id)).toBe(false);

    const items = derivedIndex.sections.flatMap(section => section.items);
    const firstKey = items[0]!.key;

    render(
      <AgentMessageList
        index={derivedIndex}
        sourcesById={projectedSources}
        replyIndex={replyIndex}
        steerProvenance={steerProvenance}
        agentName="general"
        target={{ itemKey: firstKey, ring: false, seq: 1 }}
        older={idleOlder}
        onTarget={vi.fn()}
        onView={vi.fn()}
      />,
      { wrapper }
    );

    // Split send body renders from full-thread replyIndex, and the reply's quote box previews it too.
    expect(screen.getAllByText("Split send body from record A.").length).toBeGreaterThanOrEqual(2);
    expect(screen.getByTestId("agent-message-question")).toHaveTextContent(
      "Split send body from record A."
    );
    // Inherited steer supersession renders text from full-thread steerProvenance.
    expect(screen.getByText("Steer body from earlier record C.")).toBeVisible();
  });

  it("AM-11 (highlight-only seq): keeps reader scroll position when needles clear with same seq and jumps on a new seq", () => {
    const messages = Array.from({ length: 20 }, (_, idx) =>
      makeThreadMessage(`m-am11-seq-${idx}`, "user", [
        { type: "text", text: idx === 0 ? "Alpha target body" : `Later item ${idx}` },
      ])
    );
    const items = messages.map((msg, idx) =>
      makeDrawerItem({
        key: `am11-seq-${idx}`,
        source: "received",
        direction: "in",
        verb: "tells",
        peers: [peerBilling],
        timestampMs: AT + idx * 5 * 60_000,
        row: transcriptRowKey(msg.id, null),
      })
    );
    const index = makeDrawerIndex([{ moment: null, items }]);
    const replyIndex = sessionMessageReplyIndex(messages);
    const steerProvenance = steerProvenanceForMessages(messages, "en");
    const onView = vi.fn();
    const scrollToSpy = vi.spyOn(Element.prototype, "scrollTo");

    try {
      const { rerender } = render(
        <AgentMessageList
          index={index}
          messages={messages}
          replyIndex={replyIndex}
          steerProvenance={steerProvenance}
          agentName="general"
          target={{ itemKey: "am11-seq-0", ring: true, needles: ["Alpha"], seq: 1 }}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={onView}
        />,
        { wrapper }
      );

      const viewport = screen.getByTestId("agent-message-list");
      Object.defineProperty(viewport, "clientHeight", { configurable: true, value: 640 });
      Object.defineProperty(viewport, "scrollHeight", { configurable: true, value: 2400 });

      // Reader scrolls away from item 0 to item 8.
      fireEvent.wheel(viewport, { deltaY: 120 });
      viewport.scrollTop = 900;
      fireEvent.scroll(viewport);
      scrollToSpy.mockClear();
      onView.mockClear();

      // Find closes (messagesHighlighted({ needles: null })): new target object, SAME seq=1.
      rerender(
        <AgentMessageList
          index={index}
          messages={messages}
          replyIndex={replyIndex}
          steerProvenance={steerProvenance}
          agentName="general"
          target={{ itemKey: "am11-seq-0", ring: true, needles: undefined, seq: 1 }}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={onView}
        />
      );

      expect(scrollToSpy).not.toHaveBeenCalled();
      expect(viewport.scrollTop).toBe(900);

      // Intentional repeated jump to the SAME item 0 with incremented seq=2 DOES scroll back.
      rerender(
        <AgentMessageList
          index={index}
          messages={messages}
          replyIndex={replyIndex}
          steerProvenance={steerProvenance}
          agentName="general"
          target={{ itemKey: "am11-seq-0", ring: true, needles: ["Alpha"], seq: 2 }}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={onView}
        />
      );

      expect(scrollToSpy).toHaveBeenCalled();
    } finally {
      scrollToSpy.mockRestore();
    }
  });

  it("AM-12 (obsolete request anchor and variable-height prepend): ignores stale Load older anchor after no-item page and preserves exact pixel offset across variable heights", async () => {
    const HEIGHTS = [72, 168, 224, 96, 196];
    const rowHeightForItem = (itemIdx: number) => HEIGHTS[itemIdx % HEIGHTS.length]!;
    const OLDER_BTN_H = 48;

    const MOMENT_H = 36;
    const momentMessage = makeThreadMessage("m-am12v-moment", "user", [
      { type: "text", text: "Earlier plain conversation" },
    ]);
    const moment = {
      row: transcriptRowKey(momentMessage.id, null),
      writer: "operator" as const,
    };

    const makeBatch = (startIdx: number, endIdx: number, withMoment = false) => {
      const messages = Array.from({ length: endIdx - startIdx }, (_, offset) => {
        const idx = startIdx + offset;
        return makeThreadMessage(`m-am12v-${idx}`, "user", [
          { type: "text", text: `Variable history ${idx}` },
        ]);
      });
      const items = messages.map((msg, offset) => {
        const idx = startIdx + offset;
        return makeDrawerItem({
          key: `am12v-${idx}`,
          source: "received",
          direction: "in",
          verb: "tells",
          peers: [peerBilling],
          timestampMs: AT + idx * 5 * 60_000,
          row: transcriptRowKey(msg.id, null),
        });
      });
      return {
        messages: withMoment ? [momentMessage, ...messages] : messages,
        index: makeDrawerIndex([{ moment: withMoment ? moment : null, items }]),
      };
    };

    let currentStart = 20;
    let momentRows = 0;
    const heightForRowIndex = (rowIndex: number) => {
      if (rowIndex === 0) return OLDER_BTN_H;
      if (rowIndex <= momentRows) return MOMENT_H;
      return rowHeightForItem(currentStart + rowIndex - momentRows - 1);
    };

    const origRect = HTMLElement.prototype.getBoundingClientRect;
    const origOffsetHeight = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "offsetHeight");
    let viewportEl: HTMLElement | null = null;

    Object.defineProperty(HTMLElement.prototype, "offsetHeight", {
      configurable: true,
      get(this: HTMLElement) {
        if (this.dataset?.index !== undefined && viewportEl?.contains(this)) {
          return heightForRowIndex(Number(this.dataset.index));
        }
        return origOffsetHeight?.get ? origOffsetHeight.get.call(this) : 0;
      },
    });

    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (
      this: HTMLElement
    ) {
      if (this === viewportEl) {
        return {
          top: 0,
          bottom: 640,
          left: 0,
          right: 540,
          width: 540,
          height: 640,
          x: 0,
          y: 0,
          toJSON: () => ({}),
        };
      }
      if (this.dataset?.testid === "agent-message-bubble" && viewportEl) {
        const wrapperRow = this.parentElement!;
        const contentEl = wrapperRow.parentElement!;
        const paddingTop = Number.parseFloat(contentEl.style.paddingTop || "0") || 0;
        let offsetInContent = paddingTop;
        for (const child of Array.from(contentEl.children)) {
          const el = child as HTMLElement;
          if (el === wrapperRow) break;
          if (el.dataset?.index !== undefined) {
            offsetInContent += heightForRowIndex(Number(el.dataset.index));
          } else {
            offsetInContent += Number.parseFloat(el.style.height || "0") || 0;
          }
        }
        const h = heightForRowIndex(Number(wrapperRow.dataset.index ?? "0"));
        const top = offsetInContent - viewportEl.scrollTop;
        return {
          top,
          bottom: top + h,
          left: 0,
          right: 540,
          width: 540,
          height: h,
          x: 0,
          y: top,
          toJSON: () => ({}),
        };
      }
      return origRect.call(this);
    });

    const user = userEvent.setup();
    const onLoad = vi.fn();

    try {
      const initial = makeBatch(20, 34);
      const replyIndex0 = sessionMessageReplyIndex(initial.messages);
      const steer0 = steerProvenanceForMessages(initial.messages, "en");
      const stableTarget: MessagesDrawerTarget = { itemKey: "am12v-20", ring: false, seq: 1 };
      const olderAvailable = { available: true, loading: false, error: null, onLoad };

      const { rerender } = render(
        <AgentMessageList
          index={initial.index}
          messages={initial.messages}
          replyIndex={replyIndex0}
          steerProvenance={steer0}
          agentName="general"
          target={stableTarget}
          older={olderAvailable}
          onTarget={vi.fn()}
          onView={vi.fn()}
        />,
        { wrapper }
      );

      viewportEl = screen.getByTestId("agent-message-list");
      Object.defineProperty(viewportEl, "clientHeight", { configurable: true, value: 640 });
      Object.defineProperty(viewportEl, "scrollHeight", { configurable: true, value: 3000 });

      // Step 1: Click the drawer's "Load older" button while reading am12v-20.
      const loadOlderBtn = screen.getByRole("button", { name: /load older/i });
      await user.click(loadOlderBtn);
      expect(onLoad).toHaveBeenCalledTimes(1);

      // Step 2: Older page returns only regular conversation. It adds a moment above the first
      // bubble without a new item, so the bubble must keep its place on screen.
      const firstBubbleTop = () =>
        viewportEl!
          .querySelector<HTMLElement>('[data-item-key="am12v-20"]')!
          .getBoundingClientRect().top;
      const firstTopBefore = firstBubbleTop();
      rerender(
        <AgentMessageList
          index={initial.index}
          messages={initial.messages}
          replyIndex={replyIndex0}
          steerProvenance={steer0}
          agentName="general"
          target={stableTarget}
          older={{ available: true, loading: true, error: null, onLoad }}
          onTarget={vi.fn()}
          onView={vi.fn()}
        />
      );
      momentRows = 1;
      const withText = makeBatch(20, 34, true);
      rerender(
        <AgentMessageList
          index={withText.index}
          messages={withText.messages}
          replyIndex={replyIndex0}
          steerProvenance={steer0}
          agentName="general"
          target={stableTarget}
          older={olderAvailable}
          onTarget={vi.fn()}
          onView={vi.fn()}
        />
      );

      expect(screen.getByText("Earlier plain conversation")).toBeInTheDocument();
      expect(viewportEl.scrollTop).toBe(MOMENT_H);
      expect(firstBubbleTop()).toBe(firstTopBefore);

      // Step 3: Reader scrolls down to am12v-26 (row 7) and reads it at an exact pixel offset.
      fireEvent.wheel(viewportEl, { deltaY: 120 });
      viewportEl.scrollTop = 980;
      fireEvent.scroll(viewportEl);
      const beforeBubble = viewportEl.querySelector<HTMLElement>('[data-item-key="am12v-26"]');
      expect(beforeBubble).not.toBeNull();
      const expectedOffset = beforeBubble!.getBoundingClientRect().top;

      // Step 4: Transcript prepends 20 variable-height older agent messages (> overscan=6).
      currentStart = 0;
      const prepended = makeBatch(0, 34, true);
      const replyIndex1 = sessionMessageReplyIndex(prepended.messages);
      const steer1 = steerProvenanceForMessages(prepended.messages, "en");
      Object.defineProperty(viewportEl, "scrollHeight", { configurable: true, value: 6500 });
      rerender(
        <AgentMessageList
          index={prepended.index}
          messages={prepended.messages}
          replyIndex={replyIndex1}
          steerProvenance={steer1}
          agentName="general"
          target={stableTarget}
          older={olderAvailable}
          onTarget={vi.fn()}
          onView={vi.fn()}
        />
      );

      // Step 5: Must stay anchored on am12v-26 (NOT obsolete am12v-20) at the exact same pixel offset.
      await waitFor(() => {
        const afterBubble = viewportEl?.querySelector<HTMLElement>('[data-item-key="am12v-26"]');
        expect(afterBubble).not.toBeNull();
        expect(
          Math.abs(afterBubble!.getBoundingClientRect().top - expectedOffset)
        ).toBeLessThanOrEqual(1);
      });
    } finally {
      vi.restoreAllMocks();
      if (origOffsetHeight) {
        Object.defineProperty(HTMLElement.prototype, "offsetHeight", origOffsetHeight);
      } else {
        Reflect.deleteProperty(HTMLElement.prototype, "offsetHeight");
      }
    }
  });

  it("V1/V2/V3: derives writer ink from generated and character faces, keeps readers quiet, and pads section ends", () => {
    const ledgerInk = agentMessageWriterInk({
      avatar: "generated",
      seed: "ledger-queue",
      generation: 1,
    });
    const harborInk = agentMessageWriterInk({
      avatar: "generated",
      seed: "harbor-lead",
      generation: 1,
    });
    expect(ledgerInk).toMatch(/^color-mix\(in srgb, #[0-9a-f]{6} 66%, var\(--color-fg\)\)$/i);
    expect(harborInk).toMatch(/^color-mix\(in srgb, #[0-9a-f]{6} 66%, var\(--color-fg\)\)$/i);
    expect(ledgerInk).not.toBe(harborInk);
    expect(agentMessageWriterInk({ avatar: "character", character: "robots/bolt" })).toBe(
      "color-mix(in srgb, #4f8fe0 66%, var(--color-fg))"
    );
    expect(
      agentMessageWriterInk({
        avatar: "icon",
        icon: "sparkles",
        color: "#8a8f98",
        background: "none",
      })
    ).toBe("var(--color-fg)");
    expect(agentMessageWriterInk(null)).toBe("var(--color-fg)");

    const peerLedger: AgentMessagePeer = {
      sessionId: "sess-ledger",
      workspaceId: WS,
      agentName: "ledger-queue",
      titleAtSend: "Ledger queue",
    };
    const mMoment1 = makeThreadMessage("m-v1-m1", "user", [
      { type: "text", text: "Kick off audit" },
    ]);
    const mIn1 = makeThreadMessage("m-v1-in1", "user", [
      { type: "text", text: "First batch is clean." },
    ]);
    const mIn2 = makeThreadMessage("m-v1-in2", "user", [
      { type: "text", text: "Ready for sign-off." },
    ]);
    const mMoment2 = makeThreadMessage("m-v1-m2", "user", [
      { type: "text", text: "Follow up on billing" },
    ]);
    const mOut1 = makeThreadMessage("m-v1-out1", "assistant", [
      {
        type: "tool-call",
        toolCallId: "call-v1-out1",
        toolName: "compozy__session_prompt",
        args: { message: "Hold invoice 42 until ledger settles." },
      },
      {
        type: "data-compozy-session-message",
        data: {
          tool_call_id: "call-v1-out1",
          target_session_id: peerLedger.sessionId,
          target_workspace_id: WS,
          state: "done",
        },
      },
    ]);

    stubDetailReads({
      [peerLedger.sessionId]: {
        ...sessionDetail(peerLedger.sessionId, "Ledger queue", "ledger-queue"),
        session: {
          ...sessionDetail(peerLedger.sessionId, "Ledger queue", "ledger-queue").session,
          profile_name: "default",
        },
      },
    });

    const index = makeDrawerIndex([
      {
        moment: { row: transcriptRowKey(mMoment1.id, null), writer: "operator" },
        items: [
          makeDrawerItem({
            key: "v1-in-1",
            source: "received",
            direction: "in",
            verb: "tells",
            peers: [peerLedger],
            timestampMs: AT,
            row: transcriptRowKey(mIn1.id, null),
          }),
          makeDrawerItem({
            key: "v1-in-2",
            source: "received",
            direction: "in",
            verb: "tells",
            peers: [peerLedger],
            timestampMs: AT + 10 * 60_000,
            row: transcriptRowKey(mIn2.id, null),
          }),
        ],
      },
      {
        moment: { row: transcriptRowKey(mMoment2.id, null), writer: "operator" },
        items: [
          makeDrawerItem({
            key: "v1-out-1",
            source: "sent",
            direction: "out",
            verb: "asks",
            peers: [peerLedger],
            timestampMs: AT + 20 * 60_000,
            row: transcriptRowKey(mOut1.id, "call-v1-out1"),
          }),
        ],
      },
    ]);
    const listMessages = [mMoment1, mIn1, mIn2, mMoment2, mOut1];
    render(
      <SubagentNavigationContext.Provider value={{ openSession: vi.fn() }}>
        <SessionRuntimeRenderContext.Provider value={renderContextValue}>
          <AgentMessageList
            index={index}
            messages={listMessages}
            {...listIndexes(listMessages)}
            agentName="harbor-lead"
            target={{ itemKey: "v1-in-1", ring: true, seq: 1 }}
            older={idleOlder}
            onTarget={vi.fn()}
            onView={vi.fn()}
          />
        </SessionRuntimeRenderContext.Provider>
      </SubagentNavigationContext.Provider>,
      { wrapper }
    );

    const bubbles = screen.getAllByTestId("agent-message-bubble");
    expect(bubbles).toHaveLength(3);

    // V2/V3: only the last bubble of each section gets `pb-5` matching the `pt-5` start.
    expect(bubbles[0]).not.toHaveAttribute("data-ends-section");
    expect(bubbles[0]).not.toHaveClass("pb-5");
    expect(bubbles[1]).toHaveAttribute("data-ends-section", "true");
    expect(bubbles[1]).toHaveClass("pb-5");
    expect(bubbles[2]).toHaveAttribute("data-ends-section", "true");
    expect(bubbles[2]).toHaveClass("pb-5");

    // V1 incoming: writer uses `--writer-ink` custom property (not `text-current`) tinted from
    // its generated face; reader sits in quiet `text-fg-2`.
    const inHeader = within(bubbles[0]!).getByTestId("agent-message-header");
    const inWriterWrap = inHeader.firstElementChild as HTMLElement;
    expect(inWriterWrap.style.getPropertyValue("--writer-ink")).toBe(ledgerInk);
    expect(inWriterWrap.className).toContain("[color:var(--writer-ink)]");
    expect(inWriterWrap.className).not.toContain("text-current");
    const inReader = within(inHeader).getByText("Harbor Lead");
    expect(inReader).toHaveClass("text-fg-2");
    expect(inReader).not.toHaveClass("text-fg-strong");

    // V1 outgoing: writer wears its generated face's ink; reader stays in `text-fg-2`.
    const outHeader = within(bubbles[2]!).getByTestId("agent-message-header");
    const outWriter = within(outHeader).getByText("Harbor Lead");
    expect(outWriter.style.color).toBe(harborInk);
    const outReaderWrap = outHeader.querySelector("[data-slot='session-message-party']")
      ?.parentElement as HTMLElement;
    expect(outReaderWrap.className).toContain("text-fg-2");
  });

  it("5099856077: keeps writer ink at or above 4.5:1 contrast in both themes and falls back when tint cannot clear it", () => {
    const darkCanvas = parseHexColor("#131313")!;
    const darkSurface = parseHexColor(IDENTITY_SURFACE_VALUES.dark)!;
    const darkFg = parseHexColor("#ececec")!;
    const lightSurface = parseHexColor(IDENTITY_SURFACE_VALUES.light)!;
    const lightFg = parseHexColor("#1a1a1a")!;

    const expectAccessibleInk = (ink: string) => {
      if (ink === "var(--color-fg)") return;
      const match = ink.match(/^color-mix\(in srgb, (#[0-9a-f]{6}) (\d+)%, var\(--color-fg\)\)$/i);
      expect(match).not.toBeNull();
      const rgb = parseHexColor(match![1]!)!;
      const fgWeight = 1 - Number(match![2]!) / 100;
      const darkMixed = parseHexColor(formatHexColor(mixColors(rgb, darkFg, fgWeight)))!;
      const lightMixed = parseHexColor(formatHexColor(mixColors(rgb, lightFg, fgWeight)))!;
      expect(contrastRatio(darkMixed, darkCanvas)).toBeGreaterThanOrEqual(AA_TEXT_CONTRAST);
      expect(contrastRatio(darkMixed, darkSurface)).toBeGreaterThanOrEqual(AA_TEXT_CONTRAST);
      expect(contrastRatio(lightMixed, lightSurface)).toBeGreaterThanOrEqual(AA_TEXT_CONTRAST);
    };

    const yellow = agentMessageWriterInk({ avatar: "icon", icon: "sparkles", color: "#ffff00" });
    expect(yellow).toMatch(/^color-mix\(in srgb, #ffff00 \d+%, var\(--color-fg\)\)$/);
    expectAccessibleInk(yellow);

    const navy = agentMessageWriterInk({ avatar: "icon", icon: "sparkles", color: "#000080" });
    expect(navy).toMatch(/^color-mix\(in srgb, #000080 \d+%, var\(--color-fg\)\)$/);
    expectAccessibleInk(navy);

    for (const appearance of [
      { avatar: "icon", icon: "sparkles", color: "#00ff00" } as const,
      { avatar: "icon", icon: "sparkles", color: "#00ffff" } as const,
      { avatar: "character", character: "robots/bolt" } as const,
      { avatar: "character", character: "gadgets/bulb" } as const,
      { avatar: "generated", seed: "ledger-queue", generation: 1 } as const,
    ]) {
      const ink = agentMessageWriterInk(appearance);
      expect(ink).toMatch(/^color-mix\(in srgb, #[0-9a-f]{6} \d+%, var\(--color-fg\)\)$/);
      expectAccessibleInk(ink);
    }

    expect(agentMessageWriterInk({ avatar: "icon", icon: "sparkles", color: "#fefefe" })).toBe(
      "var(--color-fg)"
    );
    expect(agentMessageWriterInk({ avatar: "icon", icon: "sparkles", color: "#010101" })).toBe(
      "var(--color-fg)"
    );
    expect(agentMessageWriterInk({ avatar: "icon", icon: "sparkles", color: "invalid" })).toBe(
      "var(--color-fg)"
    );
  });

  it("5099856102: reports newly visible item via onView after automatic end-follow while keeping intentional jumps intact", () => {
    const buildState = (count: number) => {
      const messages = Array.from({ length: count }, (_, idx) =>
        makeThreadMessage(`m-f5102-${idx}`, "user", [{ type: "text", text: `Follow ${idx}` }])
      );
      const items = messages.map((msg, idx) =>
        makeDrawerItem({
          key: `f5102-${idx}`,
          source: "received",
          direction: "in",
          verb: "tells",
          peers: [peerBilling],
          timestampMs: AT + idx * 5 * 60_000,
          row: transcriptRowKey(msg.id, null),
        })
      );
      return { messages, index: makeDrawerIndex([{ moment: null, items }]) };
    };

    const ROW_HEIGHT = 112;
    let viewportEl: HTMLElement | null = null;
    const origGetRect = HTMLElement.prototype.getBoundingClientRect;
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (
      this: HTMLElement
    ) {
      if (this === viewportEl) {
        return {
          top: 0,
          bottom: 500,
          left: 0,
          right: 540,
          width: 540,
          height: 500,
          x: 0,
          y: 0,
          toJSON: () => ({}),
        } as DOMRect;
      }
      if (this.dataset?.testid === "agent-message-bubble") {
        const key = this.dataset.itemKey ?? "";
        const idx = Number.parseInt(key.replace("f5102-", ""), 10);
        const scrollTop = viewportEl?.scrollTop ?? 0;
        const top = idx * ROW_HEIGHT - scrollTop;
        return {
          top,
          bottom: top + ROW_HEIGHT,
          left: 0,
          right: 540,
          width: 540,
          height: ROW_HEIGHT,
          x: 0,
          y: top,
          toJSON: () => ({}),
        } as DOMRect;
      }
      return origGetRect.call(this);
    });

    try {
      const initial = buildState(4);
      const onView = vi.fn();
      const target1: MessagesDrawerTarget = { itemKey: "f5102-0", ring: false, seq: 1 };
      const { rerender } = render(
        <AgentMessageList
          index={initial.index}
          messages={initial.messages}
          {...listIndexes(initial.messages)}
          agentName="general"
          target={target1}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={onView}
        />,
        { wrapper }
      );

      viewportEl = screen.getByTestId("agent-message-list");
      Object.defineProperty(viewportEl, "clientHeight", { configurable: true, value: 500 });
      Object.defineProperty(viewportEl, "scrollHeight", {
        configurable: true,
        value: 4 * ROW_HEIGHT,
      });

      // Append a batch while at the end (no manual scroll): automatic follow moves to the bottom
      // and must report the newly visible item through onView.
      const afterAppend = buildState(12);
      Object.defineProperty(viewportEl, "scrollHeight", {
        configurable: true,
        value: 12 * ROW_HEIGHT,
      });
      rerender(
        <AgentMessageList
          index={afterAppend.index}
          messages={afterAppend.messages}
          {...listIndexes(afterAppend.messages)}
          agentName="general"
          target={target1}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={onView}
        />
      );

      expect(viewportEl.scrollTop).toBeGreaterThan(0);
      expect(onView).toHaveBeenCalled();
      const reportedKey = onView.mock.calls.at(-1)?.[0] as string;
      expect(Number.parseInt(reportedKey.replace("f5102-", ""), 10)).toBeGreaterThanOrEqual(8);

      // Intentional jump (new seq) keeps its target and does not report via automatic follow.
      onView.mockClear();
      const afterJumpAppend = buildState(13);
      Object.defineProperty(viewportEl, "scrollHeight", {
        configurable: true,
        value: 13 * ROW_HEIGHT,
      });
      rerender(
        <AgentMessageList
          index={afterJumpAppend.index}
          messages={afterJumpAppend.messages}
          {...listIndexes(afterJumpAppend.messages)}
          agentName="general"
          target={{ itemKey: "f5102-1", ring: true, seq: 2 }}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={onView}
        />
      );
      expect(onView).not.toHaveBeenCalled();
    } finally {
      vi.restoreAllMocks();
    }
  });

  it("5099856085: keeps find alignment retry alive when a message arrives before the unmounted target mounts", () => {
    const buildState = (count: number) => {
      const messages = Array.from({ length: count }, (_, idx) =>
        makeThreadMessage(`m-f5085-${idx}`, "user", [
          {
            type: "text",
            text:
              idx === 24
                ? `${"Long line.\n".repeat(36)}quasar-deep-needle sits at the bottom.`
                : `Routine message ${idx}`,
          },
        ])
      );
      const items = messages.map((msg, idx) =>
        makeDrawerItem({
          key: `f5085-${idx}`,
          source: "received",
          direction: "in",
          verb: "tells",
          peers: [peerBilling],
          timestampMs: AT + idx * 5 * 60_000,
          row: transcriptRowKey(msg.id, null),
        })
      );
      return { messages, index: makeDrawerIndex([{ moment: null, items }]) };
    };

    const queuedFrames = new Map<number, FrameRequestCallback>();
    let nextFrameId = 1;
    vi.spyOn(window, "requestAnimationFrame").mockImplementation(cb => {
      const id = nextFrameId++;
      queuedFrames.set(id, cb);
      return id;
    });
    vi.spyOn(window, "cancelAnimationFrame").mockImplementation(id => {
      queuedFrames.delete(id);
    });

    const flushOneFrame = () => {
      const entries = [...queuedFrames.entries()];
      queuedFrames.clear();
      for (const [, cb] of entries) cb(performance.now());
    };

    let viewportEl: HTMLElement | null = null;
    vi.spyOn(Element.prototype, "scrollTo").mockImplementation(function (
      this: Element,
      arg?: ScrollToOptions | number,
      y?: number
    ) {
      const top = typeof arg === "number" ? (y ?? 0) : (arg?.top ?? 0);
      (this as HTMLElement).scrollTop = top;
    });

    const origGetRect = HTMLElement.prototype.getBoundingClientRect;
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (
      this: HTMLElement
    ) {
      if (this === viewportEl) {
        return {
          top: 0,
          bottom: 500,
          left: 0,
          right: 540,
          width: 540,
          height: 500,
          x: 0,
          y: 0,
          toJSON: () => ({}),
        } as DOMRect;
      }
      return origGetRect.call(this);
    });

    const MATCH_ABS_TOP = 3400;
    vi.spyOn(Range.prototype, "getBoundingClientRect").mockImplementation(() => {
      const top = MATCH_ABS_TOP - (viewportEl?.scrollTop ?? 0);
      return {
        top,
        bottom: top + 20,
        left: 0,
        right: 120,
        width: 120,
        height: 20,
        x: 0,
        y: top,
        toJSON: () => ({}),
      } as DOMRect;
    });

    try {
      const initial = buildState(28);
      const { rerender } = render(
        <AgentMessageList
          index={initial.index}
          messages={initial.messages}
          {...listIndexes(initial.messages)}
          agentName="general"
          target={{ itemKey: "f5085-0", ring: false, seq: 1 }}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={vi.fn()}
        />,
        { wrapper }
      );

      viewportEl = screen.getByTestId("agent-message-list");
      Object.defineProperty(viewportEl, "clientHeight", { configurable: true, value: 500 });
      Object.defineProperty(viewportEl, "scrollHeight", { configurable: true, value: 4000 });

      // Target f5085-24 is far below the initial overscan and not yet mounted.
      expect(viewportEl.querySelector('[data-item-key="f5085-24"]')).toBeNull();
      queuedFrames.clear();

      // Jump Find to unmounted f5085-24: initial alignRange returns null and queues a retry frame.
      const findTarget: MessagesDrawerTarget = {
        itemKey: "f5085-24",
        ring: true,
        needles: ["quasar-deep-needle"],
        seq: 2,
      };
      rerender(
        <AgentMessageList
          index={initial.index}
          messages={initial.messages}
          {...listIndexes(initial.messages)}
          agentName="general"
          target={findTarget}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={vi.fn()}
        />
      );
      expect(queuedFrames.size).toBeGreaterThanOrEqual(1);
      const initialRetryIds = [...queuedFrames.keys()];

      // A new message arrives BEFORE the retry frame runs (rebuilding `rows` with same target.seq
      // and a fresh needles array carrying the same values).
      const withAppended = buildState(29);
      rerender(
        <AgentMessageList
          index={withAppended.index}
          messages={withAppended.messages}
          {...listIndexes(withAppended.messages)}
          agentName="general"
          target={{ ...findTarget, needles: [...(findTarget.needles ?? [])] }}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={vi.fn()}
        />
      );

      // The pending retry frame must stay queued across the rows change.
      expect(initialRetryIds.some(id => queuedFrames.has(id))).toBe(true);

      // Fire the programmatic scroll event matching the virtualizer's scrollTo landing so the
      // virtualizer mounts f5085-24 while the deep match is still below the 500 px viewport.
      fireEvent.scroll(viewportEl);
      expect(viewportEl.querySelector('[data-item-key="f5085-24"]')).not.toBeNull();
      expect(MATCH_ABS_TOP - viewportEl.scrollTop).toBeGreaterThan(500);

      // Flushing the surviving retry frame aligns the deep match into view.
      flushOneFrame();

      const alignedTop = MATCH_ABS_TOP - viewportEl.scrollTop;
      expect(alignedTop).toBeGreaterThanOrEqual(0);
      expect(alignedTop + 20).toBeLessThanOrEqual(500);

      // Clearing needles with the same seq cancels any remaining retry frames.
      expect(queuedFrames.size).toBeGreaterThanOrEqual(1);
      rerender(
        <AgentMessageList
          index={withAppended.index}
          messages={withAppended.messages}
          {...listIndexes(withAppended.messages)}
          agentName="general"
          target={{ ...findTarget, needles: [] }}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={vi.fn()}
        />
      );
      expect(queuedFrames.size).toBe(0);

      // R4-05: jump back to top so f5085-24 unmounts again, jump Find to unmounted f5085-24, then
      // replace needles with a different nonempty query under the same seq BEFORE f5085-24 mounts.
      rerender(
        <AgentMessageList
          index={withAppended.index}
          messages={withAppended.messages}
          {...listIndexes(withAppended.messages)}
          agentName="general"
          target={{ itemKey: "f5085-0", ring: false, seq: 3 }}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={vi.fn()}
        />
      );
      fireEvent.scroll(viewportEl);
      expect(viewportEl.querySelector('[data-item-key="f5085-24"]')).toBeNull();
      queuedFrames.clear();

      const supersededTarget: MessagesDrawerTarget = {
        itemKey: "f5085-24",
        ring: true,
        needles: ["quasar-deep-needle"],
        seq: 4,
      };
      rerender(
        <AgentMessageList
          index={withAppended.index}
          messages={withAppended.messages}
          {...listIndexes(withAppended.messages)}
          agentName="general"
          target={supersededTarget}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={vi.fn()}
        />
      );
      expect(viewportEl.querySelector('[data-item-key="f5085-24"]')).toBeNull();
      expect(queuedFrames.size).toBeGreaterThanOrEqual(1);
      const scrollTopBeforeReplace = viewportEl.scrollTop;

      // Replace with a different nonempty query on the same seq before the target mounts.
      rerender(
        <AgentMessageList
          index={withAppended.index}
          messages={withAppended.messages}
          {...listIndexes(withAppended.messages)}
          agentName="general"
          target={{ ...supersededTarget, needles: ["different-query"] }}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={vi.fn()}
        />
      );
      expect(queuedFrames.size).toBe(0);

      // Mounting the target and flushing frames must keep the reader's position (no scroll to
      // the superseded "quasar-deep-needle" match) until another explicit jump arrives.
      fireEvent.scroll(viewportEl);
      expect(viewportEl.querySelector('[data-item-key="f5085-24"]')).not.toBeNull();
      flushOneFrame();
      expect(viewportEl.scrollTop).toBe(scrollTopBeforeReplace);

      // Another explicit jump (new seq) aligns normally again.
      rerender(
        <AgentMessageList
          index={withAppended.index}
          messages={withAppended.messages}
          {...listIndexes(withAppended.messages)}
          agentName="general"
          target={{ ...supersededTarget, seq: 5 }}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={vi.fn()}
        />
      );
      const explicitJumpTop = MATCH_ABS_TOP - viewportEl.scrollTop;
      expect(explicitJumpTop).toBeGreaterThanOrEqual(0);
      expect(explicitJumpTop + 20).toBeLessThanOrEqual(500);
    } finally {
      vi.restoreAllMocks();
    }
  });

  it("#114: waits past unready sheet frames and settled row measurements before ending find alignment", () => {
    const longBody =
      "Review the initial records.\n" +
      "Each row has one field.\n".repeat(35) +
      "Please verify the quasarbudget threshold before release.";
    const messages: ThreadMessage[] = [
      makeThreadMessage("m-long-0", "user", [{ type: "text", text: "Earlier note" }]),
      makeThreadMessage("m-long-1", "user", [{ type: "text", text: "Second earlier note" }]),
      makeThreadMessage("m-long-target", "user", [{ type: "text", text: longBody }]),
    ];
    const items: AgentMessageItem[] = [
      makeDrawerItem({
        key: "narrow-0",
        source: "received",
        direction: "in",
        verb: "tells",
        peers: [peerBilling],
        row: transcriptRowKey("m-long-0", null),
        timestampMs: AT,
      }),
      makeDrawerItem({
        key: "narrow-1",
        source: "received",
        direction: "in",
        verb: "tells",
        peers: [peerBilling],
        row: transcriptRowKey("m-long-1", null),
        timestampMs: AT + 5 * 60_000,
      }),
      makeDrawerItem({
        key: "narrow-target",
        source: "received",
        direction: "in",
        verb: "tells",
        peers: [peerBilling],
        row: transcriptRowKey("m-long-target", null),
        timestampMs: AT + 10 * 60_000,
      }),
    ];
    const index = makeDrawerIndex([{ moment: null, items }]);

    const originalResizeObserver = window.ResizeObserver;
    const resizeCallbacks = new Map<
      Element,
      { cb: ResizeObserverCallback; observer: ResizeObserver }
    >();
    class TestResizeObserver implements ResizeObserver {
      private cb: ResizeObserverCallback;
      constructor(cb: ResizeObserverCallback) {
        this.cb = cb;
      }
      observe(target: Element) {
        resizeCallbacks.set(target, { cb: this.cb, observer: this });
      }
      unobserve(target: Element) {
        resizeCallbacks.delete(target);
      }
      disconnect() {
        for (const [el, entry] of resizeCallbacks) {
          if (entry.observer === this) resizeCallbacks.delete(el);
        }
      }
    }
    window.ResizeObserver = TestResizeObserver;
    const triggerRowResize = (rowEl: Element, blockSize: number) => {
      const entry = resizeCallbacks.get(rowEl);
      expect(entry).toBeDefined();
      entry!.cb(
        [
          {
            target: rowEl,
            borderBoxSize: [{ blockSize, inlineSize: 390 }],
          } as unknown as ResizeObserverEntry,
        ],
        entry!.observer
      );
    };

    // Manual RAF queue so we control each frame of sheet opening and row measurement.
    let nextFrameId = 1;
    const queuedFrames = new Map<number, FrameRequestCallback>();
    vi.spyOn(window, "requestAnimationFrame").mockImplementation(callback => {
      const id = nextFrameId;
      nextFrameId += 1;
      queuedFrames.set(id, callback);
      return id;
    });
    vi.spyOn(window, "cancelAnimationFrame").mockImplementation(id => {
      queuedFrames.delete(id);
    });
    const flushOneFrame = () => {
      const batch = [...queuedFrames.entries()];
      queuedFrames.clear();
      for (const [, cb] of batch) cb(performance.now());
    };

    // Simulate a narrow sheet opening: 0-height viewport -> empty range rect -> sliding sheet with
    // growing scrollHeight as rows measure -> settled layout.
    let viewportHeight = 0;
    let viewportLeft = 40;
    let rangeHeight = 0;
    let matchAbsTop = 920;
    let scrollHeight = 1600;
    let viewportEl: HTMLElement | null = null;

    vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (
      this: Element
    ) {
      if (viewportEl && this === viewportEl) {
        return {
          x: viewportLeft,
          y: 164,
          top: 164,
          left: viewportLeft,
          right: viewportLeft + 390,
          bottom: 164 + viewportHeight,
          width: 390,
          height: viewportHeight,
          toJSON: () => ({}),
        };
      }
      if (this instanceof HTMLElement && this.dataset.itemKey === "narrow-0") {
        return {
          x: viewportLeft,
          y: 200,
          top: 200,
          left: viewportLeft,
          right: viewportLeft + 390,
          bottom: 600,
          width: 390,
          height: 400,
          toJSON: () => ({}),
        };
      }
      return {
        x: 0,
        y: 0,
        top: 0,
        left: 0,
        right: 390,
        bottom: 40,
        width: 390,
        height: 40,
        toJSON: () => ({}),
      };
    });
    vi.spyOn(Range.prototype, "getBoundingClientRect").mockImplementation(() => {
      if (rangeHeight <= 0) {
        return {
          x: 0,
          y: 0,
          top: 0,
          left: 0,
          right: 0,
          bottom: 0,
          width: 0,
          height: 0,
          toJSON: () => ({}),
        };
      }
      const scrollTop = viewportEl?.scrollTop ?? 0;
      const top = 164 + matchAbsTop - scrollTop;
      return {
        x: viewportLeft + 24,
        y: top,
        top,
        left: viewportLeft + 24,
        right: viewportLeft + 200,
        bottom: top + rangeHeight,
        width: 176,
        height: rangeHeight,
        toJSON: () => ({}),
      };
    });
    vi.spyOn(Element.prototype, "scrollTo").mockImplementation(function (
      this: Element,
      optionsOrX?: ScrollToOptions | number,
      y?: number
    ) {
      const nextTop =
        typeof optionsOrX === "number" ? (y ?? 0) : (optionsOrX?.top ?? this.scrollTop);
      this.scrollTop = Math.max(0, nextTop);
    });

    const onView = vi.fn();

    try {
      const { rerender } = render(
        <AgentMessageList
          index={index}
          messages={messages}
          {...listIndexes(messages)}
          agentName="general"
          target={{
            itemKey: "narrow-target",
            ring: true,
            needles: ["quasarbudget"],
            seq: 1,
          }}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={onView}
        />,
        { wrapper }
      );

      viewportEl = screen.getByTestId("agent-message-list");
      const contentEl = viewportEl.firstElementChild as HTMLElement;
      Object.defineProperty(viewportEl, "clientHeight", {
        configurable: true,
        get: () => viewportHeight,
      });
      Object.defineProperty(viewportEl, "scrollHeight", {
        configurable: true,
        get: () => scrollHeight,
      });

      // Unit checks on `findRangeScrollTop`: unready states must return null, never scrollTop.
      expect(
        findRangeScrollTop(viewportEl, contentEl, "narrow-target", ["quasarbudget"])
      ).toBeNull();
      viewportHeight = 623;
      expect(
        findRangeScrollTop(viewportEl, contentEl, "narrow-target", ["quasarbudget"])
      ).toBeNull();
      rangeHeight = 16;
      expect(
        findRangeScrollTop(viewportEl, contentEl, "narrow-target", ["missing-needle"])
      ).toBeNull();

      // Reset to unready (0-height viewport + 0-height range) and run 6 consecutive frames:
      // none of those unready frames may count as stable and terminate the loop early.
      viewportHeight = 0;
      rangeHeight = 0;
      for (let i = 0; i < 6; i += 1) {
        expect(queuedFrames.size).toBeGreaterThanOrEqual(1);
        flushOneFrame();
      }
      expect(queuedFrames.size).toBeGreaterThanOrEqual(1);

      // Sheet finishes opening with real height (623 px) while still sliding horizontally and
      // rows above measure (pushing matchAbsTop deeper and growing scrollHeight).
      viewportHeight = 623;
      rangeHeight = 16;
      viewportLeft = 24;
      flushOneFrame();
      expect(queuedFrames.size).toBeGreaterThanOrEqual(1);

      // Rows above finish measuring, pushing the match below the sheet again while sliding ends.
      viewportLeft = 0;
      scrollHeight = 2400;
      matchAbsTop = 1480;
      flushOneFrame();

      const alignedTop = 164 + matchAbsTop - viewportEl.scrollTop;
      expect(alignedTop).toBeGreaterThanOrEqual(164);
      expect(alignedTop + rangeHeight).toBeLessThanOrEqual(164 + viewportHeight);

      // Once layout stops changing, 4 settled frames finish alignment cleanly so a subsequent
      // layout shift no longer pulls the viewport.
      for (let i = 0; i < 6; i += 1) {
        flushOneFrame();
      }
      const settledScrollTop = viewportEl.scrollTop;
      matchAbsTop = 2100;
      flushOneFrame();
      expect(viewportEl.scrollTop).toBe(settledScrollTop);

      // Start a fresh Find alignment while the alignment loop is active, then simulate a slow
      // reader wheeling 1 px per event: the reader gesture cancels alignment and reports `onView`.
      matchAbsTop = 1600;
      onView.mockClear();
      rerender(
        <AgentMessageList
          index={index}
          messages={messages}
          {...listIndexes(messages)}
          agentName="general"
          target={{
            itemKey: "narrow-target",
            ring: true,
            needles: ["quasarbudget"],
            seq: 2,
          }}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={onView}
        />
      );
      const writtenTop = viewportEl.scrollTop;
      expect(writtenTop).toBeGreaterThan(10);
      for (const delta of [1, 2, 3]) {
        fireEvent.wheel(viewportEl, { deltaY: -1 });
        viewportEl.scrollTop = writtenTop - delta;
        fireEvent.scroll(viewportEl);
      }
      expect(onView).toHaveBeenCalledWith("narrow-0");
      matchAbsTop = 2300;
      flushOneFrame();
      expect(viewportEl.scrollTop).toBe(writtenTop - 3);

      // R4-06: start a Find alignment on a visible match with both DOM and virtualizer at the
      // same offset, then grow a row above during alignment (+120 px) and another row above
      // after alignment settles (+10 px). The DOM and virtualizer offsets must stay in lockstep
      // so the second resize moves by 10 px rather than 130 px.
      matchAbsTop = 1300;
      rerender(
        <AgentMessageList
          index={index}
          messages={messages}
          {...listIndexes(messages)}
          agentName="general"
          target={{
            itemKey: "narrow-target",
            ring: true,
            needles: ["quasarbudget"],
            seq: 3,
          }}
          older={idleOlder}
          onTarget={vi.fn()}
          onView={onView}
        />
      );
      // Sync virtualizer's scrollOffset to the programmatic write (matches programmaticScrollTopRef,
      // so Find alignment stays active).
      fireEvent.scroll(viewportEl);
      expect(queuedFrames.size).toBeGreaterThanOrEqual(1);

      const row0 = contentEl
        .querySelector('[data-item-key="narrow-0"]')
        ?.closest<HTMLElement>("[data-index]");
      const row1 = contentEl
        .querySelector('[data-item-key="narrow-1"]')
        ?.closest<HTMLElement>("[data-index]");
      expect(row0).not.toBeNull();
      expect(row1).not.toBeNull();

      const beforeDuringTop = viewportEl.scrollTop;
      const matchTopBeforeDuring = 164 + matchAbsTop - beforeDuringTop;
      // Row 0 above the fold grows by +120 px (112 -> 232) during active Find alignment.
      matchAbsTop += 120;
      triggerRowResize(row0!, 232);
      expect(viewportEl.scrollTop - beforeDuringTop).toBeCloseTo(120, 1);
      expect(
        Math.abs(164 + matchAbsTop - viewportEl.scrollTop - matchTopBeforeDuring)
      ).toBeLessThanOrEqual(1);

      // Let Find alignment settle cleanly.
      for (let i = 0; i < 6; i += 1) {
        flushOneFrame();
      }
      const afterSettleTop = viewportEl.scrollTop;
      const matchTopAfterSettle = 164 + matchAbsTop - afterSettleTop;

      // Row 1 above the fold grows by +10 px (112 -> 122) after Find alignment settles.
      matchAbsTop += 10;
      triggerRowResize(row1!, 122);
      expect(viewportEl.scrollTop - afterSettleTop).toBeCloseTo(10, 1);
      expect(
        Math.abs(164 + matchAbsTop - viewportEl.scrollTop - matchTopAfterSettle)
      ).toBeLessThanOrEqual(10);
    } finally {
      window.ResizeObserver = originalResizeObserver;
      vi.restoreAllMocks();
    }
  });
});

describe("SessionSentCard", () => {
  const base: SessionSentCardProps = {
    target,
    callState: "sent",
    mode: "queue",
    text: "Is the retry budget per request or per job?",
    error: null,
    reply: "waiting",
    timestampMs: AT,
  };

  it("Should keep a fallback session ID readable without opening an unknown workspace", () => {
    const unresolved = {
      ...target,
      workspaceId: "",
      title: target.sessionId,
      ownerResolved: false,
    };
    render(<SessionSentCard {...base} target={unresolved} onOpenTarget={vi.fn()} />, { wrapper });
    expect(screen.getByText(target.sessionId)).toBeVisible();
    expect(screen.queryByRole("button", { name: target.sessionId })).toBeNull();
    expect(screen.getByText("Waiting for reply")).toBeVisible();
  });

  it.each([
    ["waiting", "Waiting for reply", "Sent to Billing reviewer, waiting for reply"],
    ["completed", "Replied", "Sent to Billing reviewer, replied"],
    ["failed", "Failed", "Sent to Billing reviewer, failed"],
    ["canceled", "Canceled", "Sent to Billing reviewer, canceled"],
    ["dropped", "Dropped", "Sent to Billing reviewer, dropped"],
    ["expired", "No reply", "Sent to Billing reviewer, no reply"],
  ] as const)("Should read the %s reply state as words (UT-067)", (reply, word, name) => {
    render(<SessionSentCard {...base} reply={reply} />, { wrapper });
    const card = screen.getByRole("article", { name });
    expect(within(card).getByTestId("session-sent-reply-state")).toHaveTextContent(word);
  });

  it("Should show no reply state when none was asked for, and the chip for a steer (UT-067)", () => {
    render(<SessionSentCard {...base} reply="none" mode="steer" />, { wrapper });
    expect(screen.getByRole("article", { name: "Sent to Billing reviewer" })).toBeInTheDocument();
    expect(screen.queryByTestId("session-sent-reply-state")).not.toBeInTheDocument();
    expect(screen.getByText("Steered")).toBeInTheDocument();
  });

  it("Should say a message to a paused always-on agent is held (UT-080)", () => {
    const part = sessionSentMessagePart("data-compozy-session-message", {
      tool_call_id: "call-held",
      target_session_id: target.sessionId,
      delivery: "held",
      state: "done",
    });
    expect(part?.held).toBe(true);
    render(<SessionSentCard {...base} reply="none" held={part?.held} />, { wrapper });
    const card = screen.getByRole("article", {
      name: "Sent to Billing reviewer, held until it resumes",
    });
    expect(within(card).getByText("Held until it resumes")).toBeInTheDocument();
  });

  it("Should read a failed call as Could not send with the error in place of the message (UT-067)", () => {
    render(
      <SessionSentCard
        {...base}
        callState="failed"
        error="Message chain limit reached (8 hops). Ask the operator to continue."
      />,
      { wrapper }
    );
    const card = screen.getByRole("article", { name: "Could not send to Billing reviewer" });
    expect(within(card).getByTestId("session-sent-line-two")).toHaveTextContent(
      "Message chain limit reached (8 hops). Ask the operator to continue."
    );
    expect(within(card).queryByTestId("session-sent-reply-state")).not.toBeInTheDocument();
  });
});

describe("SessionQueueEntryRow session message", () => {
  const prompt: QueuedPrompt = {
    id: "inp-41aa",
    owner: null,
    position: 2,
    status: "queued",
    text: "Is the retry budget in billing.toml per request or per job?",
    sender: {
      sessionId: SENDER_ID,
      workspaceId: WS,
      agentName: "claude",
      titleAtSend: "Refactor billing",
      hop: 1,
      notifyOnComplete: true,
      replyWatchId: "rw-6e2d81a0",
    },
  };

  it("Should show an always-on sender by the agent's name and mark (UT-080)", async () => {
    alwaysOn.instances = [
      agentInstanceFixture({
        id: "ainst-1",
        agent_name: INSTANCE_AGENT,
        label: "Triage Lead",
        main_session_id: SENDER_ID,
      }),
    ];
    stubDetailReads({ [SENDER_ID]: sessionDetail(SENDER_ID, "Refactor billing") });
    render(
      <SessionQueueEntryRow
        prompt={prompt}
        disabled={false}
        actionsHidden={false}
        onSteer={vi.fn()}
        onRemove={vi.fn()}
      />,
      { wrapper }
    );
    const sender = screen.getByTestId("composer-queued-sender");
    await waitFor(() => expect(sender).toHaveTextContent(/From\s*Triage Lead$/));
    alwaysOn.instances = [];
  });

  it("Should name no owner on a daemon wake (UT-080)", () => {
    render(
      <SessionQueueEntryRow
        prompt={{
          id: "inp-wake",
          owner: { kind: "synthetic", id: null },
          position: 1,
          status: "queued",
          text: "1 monitor fired",
          held: true,
        }}
        disabled={false}
        actionsHidden={false}
        onSteer={vi.fn()}
        onRemove={vi.fn()}
      />,
      { wrapper }
    );
    const row = screen.getByTestId("composer-queued-prompt-row");
    expect(within(row).queryByTestId("composer-queued-owner")).not.toBeInTheDocument();
    expect(row).not.toHaveTextContent("synthetic");
    expect(within(row).queryByRole("button")).not.toBeInTheDocument();
    expect(within(row).getByTestId("composer-queued-held")).toHaveTextContent(
      "Held until it resumes"
    );
  });

  it("Should show the sender and offer Steer and Remove, never Edit (UT-064, #760)", async () => {
    stubDetailReads({ [SENDER_ID]: sessionDetail(SENDER_ID, "Refactor billing") });
    const onRemove = vi.fn();
    const onSteer = vi.fn();
    render(
      <SessionQueueEntryRow
        prompt={prompt}
        disabled={false}
        actionsHidden={false}
        onSteer={onSteer}
        onEdit={vi.fn()}
        onRemove={onRemove}
      />,
      { wrapper }
    );
    const row = screen.getByTestId("composer-queued-prompt-row");
    expect(row).toHaveAttribute("data-origin", "session");
    const senderLabel = within(row).getByTestId("composer-queued-sender");
    expect(senderLabel).toHaveTextContent(/From\s*Refactor billing$/);
    // The full sender rides on hover so truncated rows from different senders stay apart.
    expect(senderLabel).toHaveAttribute("title", "From Refactor billing");
    expect(within(row).queryByTestId("composer-queued-edit")).not.toBeInTheDocument();
    await userEvent.click(
      within(row).getByRole("button", { name: "Steer message from Refactor billing" })
    );
    expect(onSteer).toHaveBeenCalledWith(prompt);
    await userEvent.click(
      within(row).getByRole("button", { name: "Remove message from Refactor billing" })
    );
    expect(onRemove).toHaveBeenCalledWith("inp-41aa");
  });

  it("Should offer Steer on a session message that carries files", () => {
    stubDetailReads({ [SENDER_ID]: sessionDetail(SENDER_ID, "Refactor billing") });
    render(
      <SessionQueueEntryRow
        prompt={{ ...prompt, attachments: { fileCount: 1, imageCount: 0 } }}
        disabled={false}
        actionsHidden={false}
        onSteer={vi.fn()}
        onRemove={vi.fn()}
      />,
      { wrapper }
    );
    expect(screen.getByTestId("composer-queued-steer")).toBeEnabled();
  });

  it("Should name a sender's workspace when it is not the viewing session's (n-10)", async () => {
    stubDetailReads({ [SENDER_ID]: sessionDetail(SENDER_ID, "Docs sweep") });
    render(
      <SessionRuntimeRenderContext
        value={{
          durableMessageIds: new Set(),
          expiredInteractions: new Map(),
          resolvedInteractions: new Map(),
          sessionId: "sess-c03f9d61b2e84a07",
          workspaceId: "ws_other",
        }}
      >
        <SessionQueueEntryRow
          prompt={prompt}
          disabled={false}
          actionsHidden={false}
          onSteer={vi.fn()}
          onRemove={vi.fn()}
        />
      </SessionRuntimeRenderContext>,
      { wrapper }
    );
    expect(await screen.findByTestId("composer-queued-sender-workspace")).toHaveTextContent(
      "compozy-site"
    );
  });

  it("Should name the computer of a queued sender and open it there", async () => {
    stubComputerReads();
    const openSession = vi.fn();
    render(
      <SubagentNavigationContext value={{ openSession }}>
        <SessionQueueEntryRow
          prompt={{
            ...prompt,
            sender: { ...prompt.sender!, computerId: STUDIO_ID, computerName: "Mac Studio" },
          }}
          disabled={false}
          actionsHidden={false}
          onSteer={vi.fn()}
          onRemove={vi.fn()}
        />
      </SubagentNavigationContext>,
      { wrapper }
    );
    fireEvent.click(await screen.findByRole("button", { name: "Open Billing on the studio" }));
    expect(screen.getByTestId("composer-queued-sender-computer")).toHaveTextContent("Mac Studio");
    expect(openSession).toHaveBeenCalledWith(
      expect.objectContaining({ sessionId: SENDER_ID, computerId: STUDIO_ID }),
      { newWindow: false }
    );
  });

  it("Should open a User sender only after resolving the owner, keeping the empty workspace ID", async () => {
    const openSession = vi.fn();
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = new URL(input instanceof Request ? input.url : String(input), "http://x");
        if (url.pathname.endsWith("/owner")) {
          return Response.json({ session_id: SENDER_ID, workspace_id: "" });
        }
        if (decodeURIComponent(url.pathname) === `/api/workspaces/@user/sessions/${SENDER_ID}`) {
          const { session } = sessionDetail(SENDER_ID, "Personal review");
          return Response.json({ session: { ...session, workspace_id: "" } });
        }
        return Response.json({ error: "Unexpected scope" }, { status: 404 });
      })
    );
    render(
      <SubagentNavigationContext value={{ openSession }}>
        <SessionQueueEntryRow
          prompt={{ ...prompt, sender: { ...prompt.sender!, workspaceId: "" } }}
          disabled={false}
          actionsHidden={false}
          onSteer={vi.fn()}
          onRemove={vi.fn()}
        />
      </SubagentNavigationContext>,
      { wrapper }
    );

    const label = within(screen.getByTestId("composer-queued-sender"));
    expect(label.getByText("Refactor billing")).toBeVisible();
    expect(label.queryByRole("button")).toBeNull();
    const link = await label.findByRole("button", { name: "Open Personal review" });
    fireEvent.click(link, { ctrlKey: true });
    expect(openSession).toHaveBeenCalledWith(
      { sessionId: SENDER_ID, agentName: "claude", workspaceId: "" },
      { newWindow: true }
    );
  });

  it("Should read a deleted sender in the row (UT-064)", async () => {
    stubDetailReads({});
    render(
      <SubagentNavigationContext value={{ openSession: vi.fn() }}>
        <SessionQueueEntryRow
          prompt={prompt}
          disabled={false}
          actionsHidden={false}
          onSteer={vi.fn()}
          onRemove={vi.fn()}
        />
      </SubagentNavigationContext>,
      { wrapper }
    );
    await waitFor(() =>
      expect(screen.getByTestId("composer-queued-sender")).toHaveTextContent(
        /From\s*a deleted session$/
      )
    );
    expect(within(screen.getByTestId("composer-queued-sender")).queryByRole("button")).toBeNull();
    expect(
      screen.getByRole("button", { name: "Remove message from a deleted session" })
    ).toBeInTheDocument();
  });
});
