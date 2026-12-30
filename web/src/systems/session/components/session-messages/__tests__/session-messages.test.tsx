import type { ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, renderHook, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { TooltipProvider, UIProvider } from "@compozy/ui";

import { SessionThread } from "@/components/assistant-ui/session-thread";
import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { computersListOptions } from "@/systems/computers";
import { DEFAULT_COMPUTERS_LIST } from "@/systems/computers/mocks/handlers";
import { SessionChatRuntimeProvider } from "@/systems/session/components/session-chat-runtime-provider";
import {
  AgentMessageIndexContext,
  AgentMessagesDrawerContext,
} from "@/systems/session/contexts/agent-messages-context-value";
import { sessionWindowDrawerLogic } from "@/systems/session/contexts/session-window-drawer-store";
import {
  transcriptRowKey,
  type AgentMessageIndex,
  type AgentMessageItem,
  type AgentMessageMark as AgentMessageMarkModel,
  type AgentMessagePeer,
} from "@/systems/session/lib/agent-message-types";
import type { SessionPeerAddress } from "@/systems/session/lib/session-peer-computer";
import { SubagentNavigationContext } from "@/systems/session/contexts/session-subagents-context-value";
import { sessionDetailOptions, sessionOwnerKeys } from "@/systems/session/lib/query-options";
import { SessionRuntimeRenderContext } from "@/systems/session/lib/session-runtime-render-context-value";
import { toReadonlyThreadMessages } from "@/systems/session/lib/session-thread-repository";
import { SessionTranscriptThreadProvider } from "@/systems/session/lib/session-transcript-thread-context";
import { sentReplyRecipients } from "@/systems/session/lib/session-sent-replies";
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

import { AgentMessageMark } from "../../agent-messages/agent-message-mark";
import { SessionQueueEntryRow } from "../../session-queue-strip-row";
import { SessionMessageCard } from "../session-message-card";
import type { SessionMessageParty } from "../session-message-party";
import { SessionReplyCard } from "../session-reply-card";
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
        : Response.json({ error: `Session not found: ${id}` }, { status: 404 });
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
      return Response.json({ error: "Session not found" }, { status: 404 });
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

  it("Should read a 404 as a deleted session (UT-063)", async () => {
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
        : Response.json({ error: "Session not found" }, { status: 404 });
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
