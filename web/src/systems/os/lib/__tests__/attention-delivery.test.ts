// Suite: attention delivery engine
// Invariant: actionable needs-you transitions and explicit agent notifications
// micro-batch into one delivery call (so one chime) with per-session dedup,
// finished sessions stay silent on pop-up alerts (bell only), stale needs-you
// edges whose session already resolved are dropped, the focused session and
// muted workspaces deliver nothing while their counts remain, and decisions
// read the state at delivery time. An ended MCP sign-in delivers once per
// occurrence id and names only the server, the HTTP status and the OAuth code (#2141).
// Owning layer: unit (systems/os/lib) — pure policy with injected clock/timers.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { SessionAttentionEventPayload } from "@/systems/session";

import {
  AGENT_NOTIFICATION_DEDUP_MS,
  createAttentionDeliveryEngine,
  DELIVERY_BATCH_MS,
  NEEDS_YOU_DEDUP_MS,
  RESOLVE_GRACE_MS,
  SEEN_NOTIFICATION_IDS_CAP,
  takeMCPAuthDelivery,
  type AttentionDelivery,
  type AttentionDeliveryContext,
  type AttentionDeliveryEngine,
  type AttentionDeliveryTarget,
} from "../attention-delivery";
import { liveOperatorNoticeText, operatorNoticeText } from "../attention-notice-text";
import { systemNotificationContent } from "../attention-notification-content";

function target(overrides: Partial<AttentionDeliveryTarget> = {}): AttentionDeliveryTarget {
  return {
    id: "sess-1",
    title: "Refactor session store",
    agentName: "claude",
    workspaceId: "ws-compozy",
    workspaceLabel: "compozy",
    badge: "waiting-for-input",
    reason: "Should I drop the legacy column?",
    ...overrides,
  };
}

function edge(overrides: Partial<SessionAttentionEventPayload> = {}): SessionAttentionEventPayload {
  return {
    profile_name: "default",
    profile_id: "00000000000000000000000000",
    session_id: "sess-1",
    workspace_id: "ws-compozy",
    from: "running",
    to: "waiting-for-input",
    class: "needs-you",
    at: "2026-07-20T12:00:00Z",
    ...overrides,
  };
}

interface Harness {
  engine: AttentionDeliveryEngine;
  batches: AttentionDelivery[][];
  resolvedSessionIds: string[];
  setTargets: (targets: AttentionDeliveryTarget[]) => void;
  setContext: (patch: Partial<AttentionDeliveryContext>) => void;
}

function harness(initial: AttentionDeliveryTarget[] = [target()]): Harness {
  const batches: AttentionDelivery[][] = [];
  const resolvedSessionIds: string[] = [];
  let targets = new Map(initial.map(entry => [entry.id, entry]));
  let context: AttentionDeliveryContext = {
    mutedWorkspaceIds: new Set<string>(),
    focusedSessionId: null,
    appActive: true,
    resolve: id => targets.get(id) ?? null,
  };
  const engine = createAttentionDeliveryEngine({
    now: () => Date.now(),
    getContext: () => context,
    deliver: batch => batches.push(batch),
    onResolveNeedsYou: sessionId => resolvedSessionIds.push(sessionId),
  });
  return {
    engine,
    batches,
    resolvedSessionIds,
    setTargets: next => {
      targets = new Map(next.map(entry => [entry.id, entry]));
    },
    setContext: patch => {
      context = { ...context, ...patch };
    },
  };
}

beforeEach(() => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date("2026-07-20T12:00:00Z"));
});

afterEach(() => {
  vi.useRealTimers();
});

describe("terminal request notification", () => {
  it("Should name the session and quote the prompt", () => {
    expect(
      systemNotificationContent({
        kind: "terminal-input",
        key: "terminal-input:req-1",
        row: {
          kind: "terminal-input",
          id: "req-1",
          sessionId: "sess-atlas",
          title: "Atlas migration",
          agentName: "claude",
          terminalId: "term-1",
          workspaceId: "ws-atlas",
          workspaceLabel: "atlas",
          reason: "Password requested: [sudo] password for pedro:",
          requestedAt: "2026-11-13T09:00:00Z",
          redacted: true,
          stale: false,
        },
      })
    ).toEqual({
      title: "Atlas migration",
      body: "Password requested: [sudo] password for pedro:",
      tag: "terminal-input:req-1",
    });
  });
});

describe("needs-you delivery (UT-055)", () => {
  it("Should micro-batch near-simultaneous transitions in chronological order", () => {
    const targets = ["a", "b", "c", "d", "e"].map(id => target({ id: `sess-${id}` }));
    const world = harness(targets);
    for (const entry of targets) {
      world.engine.ingestEdge(edge({ session_id: entry.id }));
      vi.advanceTimersByTime(50);
    }

    vi.advanceTimersByTime(DELIVERY_BATCH_MS);

    expect(world.batches).toHaveLength(1);
    expect(world.batches[0]).toHaveLength(5);
    expect(world.batches[0]?.every(delivery => delivery.kind === "needs-you")).toBe(true);
    expect(world.batches[0]?.map(delivery => delivery.key)).toEqual(
      ["a", "b", "c", "d", "e"].map(id => `needs-you:sess-${id}`)
    );
  });

  it("Should absorb the same session flapping inside the dedup window", () => {
    const world = harness();
    world.engine.ingestEdge(edge());
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);
    world.setTargets([target({ badge: "waiting-for-auth", reason: "Permission required" })]);
    world.engine.ingestEdge(
      edge({
        from: "running",
        to: "waiting-for-auth",
      })
    );
    vi.advanceTimersByTime(NEEDS_YOU_DEDUP_MS - DELIVERY_BATCH_MS - 100);

    expect(world.batches).toHaveLength(1);
  });

  it("Should notify again under the same session key once the dedup window has passed", () => {
    const world = harness();
    world.engine.ingestEdge(edge());
    vi.advanceTimersByTime(NEEDS_YOU_DEDUP_MS + 1);
    world.setTargets([target({ badge: "waiting-for-auth", reason: "Permission required" })]);
    world.engine.ingestEdge(edge({ to: "waiting-for-auth" }));
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);

    expect(world.batches).toHaveLength(2);
    expect(world.batches[0]?.[0]?.key).toBe("needs-you:sess-1");
    expect(world.batches[1]?.[0]?.key).toBe("needs-you:sess-1");
  });

  it("Should wait for a stale done row to refresh into needs-you before dropping", () => {
    const world = harness([target({ id: "sess-1", badge: "done" })]);
    world.engine.ingestEdge(edge({ session_id: "sess-1" }));
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);
    expect(world.batches).toHaveLength(0);

    // Refetch catches up and reports the new needs-you badge inside the grace window.
    world.setTargets([target({ id: "sess-1", badge: "waiting-for-input" })]);
    world.engine.refresh();
    vi.advanceTimersByTime(1);
    expect(world.batches).toHaveLength(1);
    expect(world.batches[0]?.[0]?.key).toBe("needs-you:sess-1");

    // An edge whose row stays done until grace expires is dropped cleanly.
    world.setTargets([target({ id: "sess-stale", badge: "done" })]);
    world.engine.ingestEdge(edge({ session_id: "sess-stale" }));
    vi.advanceTimersByTime(RESOLVE_GRACE_MS + 500);
    expect(world.batches).toHaveLength(1);
  });

  it("Should cancel pending needs-you and invoke onResolveNeedsYou when a resolution edge arrives", () => {
    const world = harness([target({ id: "sess-1", badge: "waiting-for-input" })]);
    world.engine.ingestEdge(edge({ session_id: "sess-1" }));
    vi.advanceTimersByTime(50);
    world.engine.ingestEdge(
      edge({ session_id: "sess-1", from: "waiting-for-input", to: "running", class: "none" })
    );
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);

    expect(world.batches).toHaveLength(0);
    expect(world.resolvedSessionIds).toEqual(["sess-1"]);
  });

  it("Should keep newly arrived alerts micro-batched while another edge waits on resolve", () => {
    const world = harness([target({ id: "sess-ready" })]);
    world.engine.ingestEdge(edge({ session_id: "sess-unlisted" }));
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);
    expect(world.batches).toHaveLength(0);

    // A new burst arrives while sess-unlisted is waiting on a catalog refresh.
    world.engine.ingestEdge(edge({ session_id: "sess-ready" }));
    vi.advanceTimersByTime(50);
    world.engine.refresh();
    vi.advanceTimersByTime(1);
    // Refresh for sess-unlisted must not flush sess-ready before its 350ms batch window closes.
    expect(world.batches).toHaveLength(0);

    world.engine.ingestNotification({
      notification_id: "ntf-batched",
      session_id: "sess-ready",
      workspace_id: "ws-compozy",
      title: "Escalation",
      body: "Needs review",
      at: "2026-07-20T12:00:00Z",
      profile_id: "00000000000000000000000000",
      profile_name: "default",
    });
    vi.advanceTimersByTime(DELIVERY_BATCH_MS);

    expect(world.batches).toHaveLength(1);
    expect(world.batches[0]?.map(delivery => delivery.key)).toEqual([
      "needs-you:sess-ready",
      "agent:ntf-batched",
    ]);
  });

  it("Should wait for the refetch that names the session, then drop what never arrives", () => {
    const world = harness([]);
    world.engine.ingestEdge(edge());
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);
    expect(world.batches).toHaveLength(0);

    // The catalog wake lands and the session becomes describable.
    world.setTargets([target()]);
    world.engine.refresh();
    vi.advanceTimersByTime(1);
    expect(world.batches).toHaveLength(1);

    // A second edge that never resolves is dropped rather than rendered blank.
    world.setTargets([]);
    world.engine.ingestEdge(edge({ session_id: "sess-ghost" }));
    vi.advanceTimersByTime(RESOLVE_GRACE_MS + 500);
    expect(world.batches).toHaveLength(1);
  });
});

// Invariant: a child's Browser sign-in arrives on its parent's edge. The child names the alert and
// owns its key, dedup and resolution. The parent owns the focus rule and the conversation to open.
describe("a child's sign-in (US-016 AC-3)", () => {
  const reviewer = target({ id: "sess-reviewer", title: "Checkout reviewer", reason: "Sign in" });
  const auditor = target({ id: "sess-auditor", title: "Price auditor", reason: "Read prices" });
  const relayed = (source: string, overrides: Partial<SessionAttentionEventPayload> = {}) =>
    edge({ session_id: "sess-parent", source_session_id: source, ...overrides });

  it("Should deliver one alert for each child of a parent that does not wait itself", () => {
    const world = harness([reviewer, auditor]);
    world.engine.ingestEdge(relayed("sess-reviewer"));
    world.engine.ingestEdge(relayed("sess-auditor"));
    world.engine.ingestEdge(relayed("sess-reviewer"));
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);

    expect(world.batches).toEqual([
      [
        {
          kind: "needs-you",
          key: "needs-you:sess-reviewer",
          target: reviewer,
          parentSessionId: "sess-parent",
        },
        {
          kind: "needs-you",
          key: "needs-you:sess-auditor",
          target: auditor,
          parentSessionId: "sess-parent",
        },
      ],
    ]);
    expect(world.batches[0]?.map(delivery => systemNotificationContent(delivery).body)).toEqual([
      "Checkout reviewer: Sign in",
      "Price auditor: Read prices",
    ]);
  });

  it("Should stay silent only while the parent or the child is on screen", () => {
    const world = harness([reviewer, auditor]);
    for (const focusedSessionId of ["sess-parent", "sess-reviewer"]) {
      world.setContext({ focusedSessionId, appActive: true });
      world.engine.ingestEdge(relayed("sess-reviewer"));
      vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);
      expect(world.batches).toHaveLength(0);
    }

    world.setContext({ focusedSessionId: "sess-other" });
    world.engine.ingestEdge(relayed("sess-auditor"));
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);
    expect(world.batches[0]?.map(({ key }) => key)).toEqual(["needs-you:sess-auditor"]);
  });

  it("Should cancel only the child that has its answer", () => {
    const world = harness([reviewer, auditor]);
    world.engine.ingestEdge(relayed("sess-reviewer"));
    world.engine.ingestEdge(relayed("sess-auditor"));
    // The parent's own progress says nothing about its children.
    world.engine.ingestEdge(edge({ session_id: "sess-parent", to: "running", class: "none" }));
    world.engine.ingestEdge(relayed("sess-reviewer", { to: "running", class: "none" }));
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);

    expect(world.batches[0]?.map(({ key }) => key)).toEqual(["needs-you:sess-auditor"]);
    expect(world.resolvedSessionIds).toEqual(["sess-parent", "sess-reviewer"]);
  });

  it("Should drop a request that expired before its alert", () => {
    const world = harness([{ ...reviewer, badge: "running" }]);
    world.engine.ingestEdge(relayed("sess-reviewer"));
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + RESOLVE_GRACE_MS + 500);

    expect(world.batches).toHaveLength(0);
  });
});

describe("focus suppression (UT-057)", () => {
  it("Should stay silent for the session already on screen", () => {
    const world = harness();
    world.setContext({ focusedSessionId: "sess-1", appActive: true });

    world.engine.ingestEdge(edge());
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);

    expect(world.batches).toHaveLength(0);
  });

  it("Should notify a focused session when the app itself is hidden", () => {
    // The window holds focus, but the operator is looking at something else.
    const world = harness();
    world.setContext({ focusedSessionId: "sess-1", appActive: false });

    world.engine.ingestEdge(edge());
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);

    expect(world.batches).toHaveLength(1);
  });
});

describe("workspace mute (UT-071)", () => {
  it("Should deliver nothing for a muted workspace", () => {
    const world = harness();
    world.setContext({ mutedWorkspaceIds: new Set(["ws-compozy"]) });

    world.engine.ingestEdge(edge());
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);

    expect(world.batches).toHaveLength(0);
  });

  it("Should drop a workspace muted mid-batch before delivery fires", () => {
    const world = harness([
      target({ id: "sess-a" }),
      target({ id: "sess-b", workspaceId: "ws-infra", workspaceLabel: "infra" }),
    ]);
    world.engine.ingestEdge(edge({ session_id: "sess-a" }));
    world.engine.ingestEdge(edge({ session_id: "sess-b", workspace_id: "ws-infra" }));

    // Muting after the batch window opened must change what the batch delivers.
    world.setContext({ mutedWorkspaceIds: new Set(["ws-infra"]) });
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);

    expect(world.batches).toHaveLength(1);
    expect(
      world.batches[0]?.map(delivery => (delivery.kind === "needs-you" ? delivery.target.id : ""))
    ).toEqual(["sess-a"]);
  });
});

describe("silent completions", () => {
  it("Should ignore finished transitions so completions stay in the bell without toasts", () => {
    const world = harness([
      target({ id: "sess-a", badge: "done" }),
      target({ id: "sess-b", badge: "done" }),
    ]);
    world.engine.ingestEdge(edge({ session_id: "sess-a", to: "done", class: "finished" }));
    world.engine.ingestEdge(edge({ session_id: "sess-b", to: "done", class: "finished" }));
    vi.advanceTimersByTime(NEEDS_YOU_DEDUP_MS + 1);

    expect(world.batches).toHaveLength(0);
  });

  it("Should deliver needs-you while ignoring simultaneous finished edges", () => {
    const world = harness([
      target({ id: "sess-blocked" }),
      target({ id: "sess-done", badge: "done" }),
    ]);
    world.engine.ingestEdge(edge({ session_id: "sess-blocked" }));
    world.engine.ingestEdge(edge({ session_id: "sess-done", to: "done", class: "finished" }));

    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);
    expect(world.batches).toHaveLength(1);
    expect(world.batches[0]).toHaveLength(1);
    expect(world.batches[0]?.[0]?.kind).toBe("needs-you");
  });
});

describe("stream lifecycle (UT-067)", () => {
  it("Should fire nothing after disposal, so a superseded stream cannot replay", () => {
    const world = harness();
    world.engine.dispose();

    world.engine.ingestEdge(edge());
    world.engine.ingestEdge(edge({ session_id: "sess-2", to: "done", class: "finished" }));
    vi.advanceTimersByTime(NEEDS_YOU_DEDUP_MS + 1);

    expect(world.batches).toHaveLength(0);
  });

  it("Should ignore transitions that leave the attention classes entirely", () => {
    const world = harness();
    world.engine.ingestEdge(edge({ from: "waiting-for-input", to: "idle", class: "none" }));
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);

    expect(world.batches).toHaveLength(0);
  });
});

describe("agent notifications (UT-083)", () => {
  const notification = {
    notification_id: "ntf-1",
    session_id: "sess-1",
    workspace_id: "ws-compozy",
    title: "Deps audit done",
    body: "3 findings, 1 high severity",
    at: "2026-07-20T12:00:00Z",
    profile_id: "00000000000000000000000000",
    profile_name: "default",
  };

  it.each([
    [
      "en",
      "Interrupted by CompozyOS restart.",
      "Automatic continuation paused. Review this session.",
    ],
    [
      "pt-BR",
      "Interrompido pela reinicialização do CompozyOS.",
      "Continuação automática em pausa. Revise esta sessão.",
    ],
  ] as const)("Should translate live and saved restart warnings in %s", (locale, title, body) => {
    const action = "review_restart";
    const live = { ...notification, kind: "warning" as const, action };
    expect(liveOperatorNoticeText(live, locale)).toEqual({ title, body });
    expect(
      operatorNoticeText({ detail_source: "warning", detail: live.body, action }, locale)
    ).toEqual({
      title,
      reason: body,
    });
  });

  it("Should deliver an agent notification with its sending session resolved", () => {
    const world = harness();
    world.engine.ingestNotification(notification);
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);

    const delivery = world.batches[0]?.[0];
    expect(delivery?.kind).toBe("agent");
    expect(delivery?.kind === "agent" ? delivery.target?.id : null).toBe("sess-1");
  });

  it("Should deduplicate repeated notification ids and identical copies within the cooldown", () => {
    const world = harness();
    world.engine.ingestNotification(notification);
    world.engine.ingestNotification(notification);
    world.engine.ingestNotification({ ...notification, notification_id: "ntf-duplicate-copy" });
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);
    expect(world.batches).toHaveLength(1);
    expect(world.batches[0]).toHaveLength(1);

    // Same notification_id stays suppressed even after cooldown; a fresh id after cooldown delivers.
    vi.advanceTimersByTime(AGENT_NOTIFICATION_DEDUP_MS + 1);
    world.engine.ingestNotification(notification);
    world.engine.ingestNotification({ ...notification, notification_id: "ntf-after-cooldown" });
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);
    expect(world.batches).toHaveLength(2);
    expect(world.batches[1]).toHaveLength(1);
  });

  it("Should bound remembered notification ids so long-lived tabs do not leak memory", () => {
    const world = harness();
    world.engine.ingestNotification({
      ...notification,
      notification_id: "ntf-0",
      title: "Title 0",
    });
    for (let i = 1; i <= SEEN_NOTIFICATION_IDS_CAP; i += 1) {
      world.engine.ingestNotification({
        ...notification,
        notification_id: `ntf-${i}`,
        title: `Title ${i}`,
      });
    }
    vi.advanceTimersByTime(AGENT_NOTIFICATION_DEDUP_MS + DELIVERY_BATCH_MS + 1);
    const before = world.batches.length;

    // ntf-0 was evicted once SEEN_NOTIFICATION_IDS_CAP newer ids arrived.
    world.engine.ingestNotification({
      ...notification,
      notification_id: "ntf-0",
      title: "Title 0",
    });
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);
    expect(world.batches).toHaveLength(before + 1);
  });

  it("Should apply the same focus and mute rules as any other delivery", () => {
    const world = harness();
    world.setContext({ focusedSessionId: "sess-1" });
    world.engine.ingestNotification(notification);
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);
    expect(world.batches).toHaveLength(0);

    world.setContext({ focusedSessionId: null, mutedWorkspaceIds: new Set(["ws-compozy"]) });
    world.engine.ingestNotification({
      ...notification,
      notification_id: "ntf-2",
      title: "Different title",
    });
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);
    expect(world.batches).toHaveLength(0);
  });

  it("Should preserve arrival order across mixed agent notices and needs-you edges in one batch", () => {
    const world = harness([target({ id: "sess-1" }), target({ id: "sess-2" })]);

    world.engine.ingestNotification({
      ...notification,
      notification_id: "ntf-first",
      session_id: "sess-1",
    });
    vi.advanceTimersByTime(50);
    world.engine.ingestEdge(edge({ session_id: "sess-2" }));
    vi.advanceTimersByTime(DELIVERY_BATCH_MS);

    expect(world.batches).toHaveLength(1);
    expect(world.batches[0]?.map(delivery => delivery.key)).toEqual([
      "agent:ntf-first",
      "needs-you:sess-2",
    ]);
  });

  it("Should suppress replayed operator notices already seen before reconnect while delivering missed ones", () => {
    const sharedSeen = new Set<string>();
    const batches: AttentionDelivery[][] = [];
    const context = {
      mutedWorkspaceIds: new Set<string>(),
      focusedSessionId: null,
      appActive: true,
      resolve: () => target(),
    };
    const first = createAttentionDeliveryEngine({
      now: () => Date.now(),
      getContext: () => context,
      deliver: batch => batches.push(batch),
      seenNotificationIds: sharedSeen,
    });

    first.ingestNotification({ ...notification, notification_id: "ntf-seen" });
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);
    first.ingestNotification({
      ...notification,
      notification_id: "ntf-inflight",
      title: "Dropped before batch flushed",
    });
    first.dispose();

    const reconnected = createAttentionDeliveryEngine({
      now: () => Date.now(),
      getContext: () => context,
      deliver: batch => batches.push(batch),
      seenNotificationIds: sharedSeen,
    });
    reconnected.ingestNotification({ ...notification, notification_id: "ntf-seen" });
    reconnected.ingestNotification({
      ...notification,
      notification_id: "ntf-inflight",
      title: "Dropped before batch flushed",
    });
    reconnected.ingestNotification({
      ...notification,
      notification_id: "ntf-missed",
      title: "Missed during disconnect",
    });
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);

    expect(batches).toHaveLength(2);
    expect(batches[1]?.map(delivery => delivery.key)).toEqual([
      "agent:ntf-inflight",
      "agent:ntf-missed",
    ]);
  });

  it("Should keep distinct approval-expiry notices separate by action/resource and not dedup against focus-suppressed notices", () => {
    const world = harness();

    // First notice is focus-suppressed; it must not spend the signature dedup slot.
    world.setContext({ focusedSessionId: "sess-1" });
    world.engine.ingestNotification({
      ...notification,
      notification_id: "ntf-focused-1",
      kind: "approval_expired",
      action: "exec",
      resource: "git push",
      title: "Approval expired",
      body: "Nobody answered before the deadline. The action was not approved.",
    });
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);
    expect(world.batches).toHaveLength(0);

    // Once focus moves away, the same action/resource delivers, and a distinct resource also delivers.
    world.setContext({ focusedSessionId: null });
    world.engine.ingestNotification({
      ...notification,
      notification_id: "ntf-unfocused-1",
      kind: "approval_expired",
      action: "exec",
      resource: "git push",
      title: "Approval expired",
      body: "Nobody answered before the deadline. The action was not approved.",
    });
    world.engine.ingestNotification({
      ...notification,
      notification_id: "ntf-unfocused-2",
      kind: "approval_expired",
      action: "exec",
      resource: "rm -rf build",
      title: "Approval expired",
      body: "Nobody answered before the deadline. The action was not approved.",
    });
    vi.advanceTimersByTime(DELIVERY_BATCH_MS + 1);

    expect(world.batches).toHaveLength(1);
    expect(world.batches[0]?.map(delivery => delivery.key)).toEqual([
      "agent:ntf-unfocused-1",
      "agent:ntf-unfocused-2",
    ]);
  });
});

describe("MCP sign-in notices (#2141)", () => {
  const notice = {
    occurrence_id: "mcp-occ-1",
    profile_id: "00000000000000000000000000",
    profile_name: "default",
    workspace_id: "ws-compozy",
    title: "linear sign-in ended",
    body: "The provider ended this sign-in for extension:linear (HTTP 400 invalid_grant). Sign in again.",
    at: "2026-12-09T12:00:00Z",
    mcp_auth: {
      target: {
        server_name: "linear",
        owner: "extension:linear",
        scope: "workspace",
        scope_id: "ws-compozy",
      },
      http_status: 400,
      oauth_error: "invalid_grant",
    },
  };
  const unmuted = { mutedWorkspaceIds: new Set<string>() };

  it("Should deliver each occurrence once, however often its event arrives", () => {
    const told = new Set<string>();

    expect(takeMCPAuthDelivery(notice, told, unmuted)).toEqual({
      kind: "mcp-auth",
      key: "mcp-auth:mcp-occ-1",
      notice,
    });
    expect(takeMCPAuthDelivery(notice, told, unmuted)).toBeNull();
    expect(takeMCPAuthDelivery({ ...notice, occurrence_id: "mcp-occ-2" }, told, unmuted)?.key).toBe(
      "mcp-auth:mcp-occ-2"
    );
  });

  it("Should count a muted workspace's occurrence as told without a notice", () => {
    const told = new Set<string>();
    const muted = { mutedWorkspaceIds: new Set(["ws-compozy"]) };

    expect(takeMCPAuthDelivery(notice, told, muted)).toBeNull();
    expect(takeMCPAuthDelivery(notice, told, unmuted)).toBeNull();
    // A personal grant has no workspace to mute.
    expect(
      takeMCPAuthDelivery(
        { ...notice, occurrence_id: "mcp-occ-user", workspace_id: "" },
        told,
        muted
      )
    ).not.toBeNull();
  });

  it("Should name the server and the status and code, never the owner's raw id", () => {
    const delivery = takeMCPAuthDelivery(notice, new Set(), unmuted);
    if (delivery === null) throw new Error("expected a delivery");

    expect(systemNotificationContent(delivery)).toEqual({
      title: "linear sign-in ended",
      body: "The provider ended this sign-in (HTTP 400 invalid_grant). Sign in again.",
      tag: "mcp-auth:mcp-occ-1",
    });
  });
});
