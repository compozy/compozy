import type { ThreadMessage } from "@assistant-ui/react";
import type { ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, renderHook, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { computersListOptions } from "@/systems/computers";
import { DEFAULT_COMPUTERS_LIST } from "@/systems/computers/mocks/handlers";
import type { SessionPeerAddress } from "@/systems/session/lib/session-peer-computer";
import { SubagentNavigationContext } from "@/systems/session/contexts/session-subagents-context-value";
import { sessionDetailOptions, sessionOwnerKeys } from "@/systems/session/lib/query-options";
import { SessionRuntimeRenderContext } from "@/systems/session/lib/session-runtime-render-context-value";
import { sentReplyRecipients } from "@/systems/session/lib/session-sent-replies";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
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

import { AgentMessageList } from "../../agent-messages/agent-message-list";
import {
  transcriptRowKey,
  type AgentMessageIndex,
  type AgentMessageItem,
  type AgentMessagePeer,
  type AgentMessageSection,
} from "@/systems/session/lib/agent-message-types";
import type { MessagesDrawerTarget } from "@/systems/session/contexts/session-window-drawer-store";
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

  function makeDrawerIndex(sections: readonly AgentMessageSection[]): AgentMessageIndex {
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

    const index = makeDrawerIndex([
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
    ]);

    render(
      <SubagentNavigationContext.Provider value={{ openSession }}>
        <SessionRuntimeRenderContext.Provider value={renderContextValue}>
          <AgentMessageList
            index={index}
            messages={[firstOut, secondOut, sharedAnswer]}
            agentName="general"
            target={{ itemKey: "out-1", ring: false }}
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

    const index = makeDrawerIndex([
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
    ]);

    const messages = [questionMsg, docsMsg, answerMsg, contextFollowMsg];
    const { rerender } = render(
      <AgentMessageList
        index={index}
        messages={messages}
        agentName="general"
        target={{ itemKey: "a-1", ring: false }}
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
        agentName="general"
        target={{ itemKey: "q-1", ring: true }}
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
    const stableTarget: MessagesDrawerTarget = { itemKey: "item-3", ring: false };
    const { rerender } = render(
      <AgentMessageList
        index={initial.index}
        messages={initial.messages}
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
    viewport.scrollTop = 700;
    fireEvent.scroll(viewport);

    const afterFirstAppend = buildState(5);
    Object.defineProperty(viewport, "scrollHeight", { configurable: true, value: 1320 });
    rerender(
      <AgentMessageList
        index={afterFirstAppend.index}
        messages={afterFirstAppend.messages}
        agentName="general"
        target={stableTarget}
        older={idleOlder}
        onTarget={vi.fn()}
        onView={vi.fn()}
      />
    );
    expect(viewport.scrollTop).toBeGreaterThan(700);

    // 200 px above the end: appending does not move the list.
    viewport.scrollTop = 620;
    fireEvent.scroll(viewport);

    const afterSecondAppend = buildState(6);
    Object.defineProperty(viewport, "scrollHeight", { configurable: true, value: 1440 });
    rerender(
      <AgentMessageList
        index={afterSecondAppend.index}
        messages={afterSecondAppend.messages}
        agentName="general"
        target={stableTarget}
        older={idleOlder}
        onTarget={vi.fn()}
        onView={vi.fn()}
      />
    );
    expect(viewport.scrollTop).toBe(620);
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

    render(
      <SubagentNavigationContext.Provider value={{ openSession }}>
        <SessionRuntimeRenderContext.Provider value={renderContextValue}>
          <AgentMessageList
            index={index}
            messages={[waitingMsg, sendingMsg, failedSendMsg, interimReply, cutReply]}
            agentName="general"
            target={{ itemKey: "wait-held", ring: false }}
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

    render(
      <AgentMessageList
        index={index}
        messages={[failedReply, canceledReply, droppedReply, expiredReply, unknownReply]}
        agentName="general"
        target={{ itemKey: "r-fail", ring: false }}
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
