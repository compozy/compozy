// Suite: session-board-card
// Invariant: a board card shows at most one status — the needs-you reason in
// Needs you ("Back from Later" for a session its return date brought back), else
// the most actionable PR signal — and "Ready to merge" only
// when the daemon reports it on current facts; the meta row names the PR, the
// branch, or (All projects without a PR) the workspace; the child rollup counts
// the daemon's per-column children and flags a child that needs you; the
// lineage line names a child's parent but a fork's or continuation's source; the
// lead of an extension group names how the group ended, or its members while it runs.
// Owning layer: unit (systems/session/lib). Rendering lives in sessions-board.test.tsx.
import { describe, expect, it } from "vitest";

import { primarySessionFixture } from "../../testing";
import type { SessionPayload } from "../../types";
import {
  sessionBoardCardGroup,
  sessionBoardCardLineage,
  sessionBoardCardMeta,
  sessionBoardCardRollup,
  sessionBoardCardStatus,
  sessionBoardCardWaiting,
} from "../session-board-card";
import type { SessionPullRequest } from "../session-board-contract";

function pr(overrides: Partial<SessionPullRequest> = {}): SessionPullRequest {
  return {
    provider: "github",
    number: 931,
    url: "https://github.com/compozy/compozy/pull/931",
    state: "open",
    draft: false,
    head_sha: "c1d9e07b2a",
    checks: { state: "passing", passed: 14, failed: 0, pending: 0, failed_names: [] },
    review_decision: "review_required",
    mergeable: "mergeable",
    ready_to_merge: false,
    ...overrides,
  };
}

const OK_LOOKUP: NonNullable<SessionPayload["pull_request_lookup"]> = {
  state: "ok",
  cause: "",
  observed_at: "2026-10-23T18:02:11Z",
  stale: false,
};

function session(overrides: Partial<SessionPayload> = {}): SessionPayload {
  return {
    ...primarySessionFixture,
    badge: "idle",
    board_column: "in_review",
    branch: "feat/kanban",
    pull_request: pr(),
    pull_request_lookup: OK_LOOKUP,
    ...overrides,
  };
}

describe("sessionBoardCardStatus (UT-068)", () => {
  it("Should show the current tool until a request or PR status takes precedence", () => {
    const working = session({
      badge: "running",
      board_column: "working",
      pull_request: null,
      activity: {
        current_tool: "Inspect files",
        elapsed_ms: 300,
        elapsed_seconds: 0,
        idle_seconds: 0,
        iteration_current: 1,
        iteration_max: 5,
      },
    });
    expect(sessionBoardCardStatus(working)).toEqual({ label: "Inspect files", tone: "neutral" });
    expect(
      sessionBoardCardStatus({ ...working, badge: "waiting-for-input", board_column: "needs_you" })
        ?.label
    ).toBe("Input");
    expect(sessionBoardCardStatus({ ...working, pull_request: pr({ draft: true }) })?.label).toBe(
      "Draft"
    );
    expect(sessionBoardCardStatus({ ...working, badge: "idle" })).toBeNull();
  });

  it("Should read Back from Later in Needs you for a session its return date brought back", () => {
    expect(
      sessionBoardCardStatus(
        session({
          badge: "needs-attention",
          board_column: "needs_you",
          returned_from_later_at: "2026-10-30T09:00:00Z",
        })
      )
    ).toEqual({ label: "Back from Later", tone: "attn" });
  });

  it("Should let a live badge outrank Back from Later", () => {
    const returned = {
      board_column: "needs_you" as const,
      returned_from_later_at: "2026-10-30T09:00:00Z",
    };
    expect(sessionBoardCardStatus(session({ ...returned, badge: "failed" }))).toEqual({
      label: "Failed",
      tone: "destructive",
    });
    expect(sessionBoardCardStatus(session({ ...returned, badge: "waiting-for-auth" }))).toEqual({
      label: "Auth",
      tone: "attn",
    });
  });

  it("Should name the needs-you reason before any PR signal", () => {
    const failing = pr({ checks: { ...pr().checks, state: "failing", failed: 2 } });
    expect(
      sessionBoardCardStatus(
        session({ badge: "waiting-for-auth", board_column: "needs_you", pull_request: failing })
      )
    ).toEqual({ label: "Auth", tone: "attn" });
    expect(sessionBoardCardStatus(session({ badge: "failed", board_column: "needs_you" }))).toEqual(
      { label: "Failed", tone: "destructive" }
    );
    expect(
      sessionBoardCardStatus(session({ badge: "waiting-for-input", board_column: "needs_you" }))
    ).toEqual({ label: "Input", tone: "attn" });
    expect(
      sessionBoardCardStatus(
        session({ badge: "needs-attention", board_column: "needs_you", attention: "ended_early" })
      )
    ).toEqual({ label: "Stopped early", tone: "attn" });
    expect(
      sessionBoardCardStatus(
        session({ badge: "needs-attention", board_column: "needs_you", attention: "turn_failed" })
      )
    ).toEqual({ label: "Turn failed", tone: "attn" });
  });

  it("Should map the PR signal by precedence", () => {
    expect(
      sessionBoardCardStatus(
        session({ pull_request: pr({ review_decision: "changes_requested" }) })
      )
    ).toEqual({ label: "Changes requested", tone: "destructive" });
    expect(
      sessionBoardCardStatus(
        session({
          pull_request: pr({
            checks: { ...pr().checks, state: "failing", failed: 1 },
            review_decision: "changes_requested",
            mergeable: "conflicting",
          }),
        })
      )?.label
    ).toBe("Checks failing");
    expect(
      sessionBoardCardStatus(session({ pull_request: pr({ mergeable: "conflicting" }) }))?.label
    ).toBe("Conflicts");
    expect(sessionBoardCardStatus(session({ pull_request: pr({ draft: true }) }))).toEqual({
      label: "Draft",
      tone: "neutral",
    });
    expect(
      sessionBoardCardStatus(
        session({ board_column: "done", pull_request: pr({ state: "merged" }) })
      )
    ).toEqual({ label: "Merged", tone: "info" });
    expect(
      sessionBoardCardStatus(
        session({ board_column: "done", pull_request: pr({ state: "closed" }) })
      )?.label
    ).toBe("Closed");
  });

  it("Should show Ready to merge only on current facts the daemon marked ready", () => {
    const ready = pr({ review_decision: "approved", ready_to_merge: true });
    expect(sessionBoardCardStatus(session({ pull_request: ready }))).toEqual({
      label: "Ready to merge",
      tone: "success",
    });
    expect(
      sessionBoardCardStatus(
        session({ pull_request: ready, pull_request_lookup: { ...OK_LOOKUP, stale: true } })
      )
    ).toBeNull();
    expect(
      sessionBoardCardStatus(
        session({
          pull_request: ready,
          pull_request_lookup: { ...OK_LOOKUP, state: "error", cause: "rate_limited" },
        })
      )
    ).toBeNull();
  });

  it("Should give no pill when no facts are known", () => {
    expect(sessionBoardCardStatus(session({ pull_request: null }))).toBeNull();
    expect(sessionBoardCardStatus(session({ pull_request: pr() }))).toBeNull();
  });
});

describe("sessionBoardCardMeta (UT-069)", () => {
  it("Should show the workspace name under All projects when there is no PR", () => {
    const bare = session({ branch: undefined, pull_request: null, pull_request_lookup: null });
    expect(sessionBoardCardMeta(bare, "polygo")).toEqual({
      shape: null,
      branch: null,
      number: null,
      workspaceName: "polygo",
    });
    expect(sessionBoardCardMeta(bare, null)).toMatchObject({ shape: null, workspaceName: null });
  });

  it("Should name the PR shape, branch and number, or the bare branch", () => {
    expect(sessionBoardCardMeta(session({ pull_request: pr({ draft: true }) }), "polygo")).toEqual({
      shape: "draft",
      branch: "feat/kanban",
      number: 931,
      workspaceName: null,
    });
    expect(sessionBoardCardMeta(session({ pull_request: null }), null)).toMatchObject({
      shape: "branch",
      branch: "feat/kanban",
      number: null,
    });
  });
});

describe("sessionBoardCardRollup (UT-070)", () => {
  it("Should count children per column and flag one that needs you", () => {
    const parent = session({
      children: { total: 3, needs_you: 1, working: 1, waiting: 1, in_review: 0, done: 0 },
    });
    expect(sessionBoardCardRollup(parent)).toEqual({
      total: 3,
      needsYou: true,
      breakdown: [
        { label: "Needs you", count: 1 },
        { label: "Working", count: 1 },
        { label: "Waiting", count: 1 },
        { label: "In review", count: 0 },
        { label: "Done", count: 0 },
      ],
    });
    expect(
      sessionBoardCardRollup(
        session({
          children: { total: 2, needs_you: 0, working: 2, waiting: 0, in_review: 0, done: 0 },
        })
      )?.needsYou
    ).toBe(false);
    expect(sessionBoardCardRollup(session({ children: null }))).toBeNull();
  });
});

describe("sessionBoardCardWaiting", () => {
  it("Should name why a parked card waits", () => {
    expect(sessionBoardCardWaiting(session({ badge: "waiting", waiting_on: "sessions" }))).toEqual({
      glyph: "delegated",
      word: "Waiting",
    });
    expect(sessionBoardCardWaiting(session({ badge: "waiting", waiting_on: "monitor" }))).toEqual({
      glyph: "monitoring",
      word: "Monitoring",
    });
    expect(sessionBoardCardWaiting(session({ badge: "running" }))).toBeNull();
  });

  it("Should give a wait for quota its return time, and no time when none is known", () => {
    const now = Date.parse("2026-12-30T14:00:00Z");
    const wait = {
      provider: "codex",
      since: "2026-12-30T13:55:00Z",
      attempt: 1,
      state: "waiting",
      message_waiting: false,
    } as const;
    const card = (until?: string) =>
      session({ badge: "waiting", waiting_on: "provider_quota", quota_wait: { ...wait, until } });
    const timed = sessionBoardCardWaiting(card("2026-12-30T14:41:00Z"), "en", now);
    expect(timed).toMatchObject({ glyph: "delegated", word: "Waiting for quota · 41m" });
    // The name holds the clock time, which stays true while the countdown moves.
    expect(timed?.spoken).toMatch(/^Waiting for quota until /);
    expect(timed?.spoken).not.toContain("41m");
    expect(sessionBoardCardWaiting(card("2026-12-30T15:52:00Z"), "pt-BR", now)?.word).toBe(
      "Aguardando cota · 1h 52min"
    );
    for (const until of [undefined, "2026-12-30T13:59:00Z"]) {
      expect(sessionBoardCardWaiting(card(until), "en", now)).toEqual({
        glyph: "delegated",
        word: "Waiting for quota",
        spoken: "Waiting for quota",
      });
    }
  });
});

// UT-060: the list row reads the same function. Its rendering lives in session-list.test.tsx.
describe("sessionBoardCardGroup (UT-060)", () => {
  const lead = { namespace: "swarm", key: "sw_1", kind: "lead", name: "lead", fold: false };
  const annotated = { total: 0, needs_you: 0, waiting: 0, working: 0 };

  it.each([
    [{ outcome: "delivered", left: 2 }, "Delivered · 2 left for you", "Entregue · 2 para você"],
    [
      { outcome: "partly", left: 1 },
      "Partly delivered · 1 left for you",
      "Entregue em parte · 1 para você",
    ],
    [{ outcome: "cancelled" }, "Cancelled", "Cancelado"],
    [{ outcome: "finished" }, "Finished", "Finalizado"],
  ])("Should name the outcome and the open items of %o", (facts, en, pt) => {
    const card = session({ annotation: { ...lead, ...facts }, annotated });
    expect(sessionBoardCardGroup(card, "en")).toMatchObject({ text: en, ended: true });
    expect(sessionBoardCardGroup(card, "pt-BR")).toMatchObject({ text: pt, ended: true });
  });

  it("Should keep the member counts while the group runs and stay absent on other rows", () => {
    const running = { total: 3, needs_you: 1, waiting: 0, working: 2 };
    expect(
      sessionBoardCardGroup(session({ annotation: lead, annotated: running }), "en")
    ).toMatchObject({ text: "3 members · 1 needs you · 2 working", ended: false });
    expect(sessionBoardCardGroup(session(), "en")).toBeNull();
  });
});

describe("sessionBoardCardLineage", () => {
  const lineage = primarySessionFixture.lineage!;

  it("Should name a child's parent and a fork's or continuation's source", () => {
    expect(sessionBoardCardLineage(session({ parent_title: " Coordinator " }))).toEqual({
      kind: "child",
      verb: "Child of",
      title: "Coordinator",
    });
    expect(
      sessionBoardCardLineage(
        session({ parent_title: "Coordinator", lineage: { ...lineage, kind: "fork" } })
      )
    ).toEqual({ kind: "fork", verb: "Forked from", title: "Coordinator" });
    expect(
      sessionBoardCardLineage(
        session({ parent_title: "Coordinator", lineage: { ...lineage, kind: "continue" } })
      )
    ).toEqual({ kind: "continue", verb: "Continued from", title: "Coordinator" });
    expect(sessionBoardCardLineage(session({ parent_title: "  " }))).toBeNull();
  });

  it("Should still name a fork's or continuation's source when its title is unreadable", () => {
    const source = { ...lineage, parent_session_id: "sess-source" };
    expect(
      sessionBoardCardLineage(session({ parent_title: "", lineage: { ...source, kind: "fork" } }))
    ).toEqual({ kind: "fork", verb: "Forked from", title: "sess-source" });
    expect(
      sessionBoardCardLineage(
        session({
          parent_title: "",
          lineage: { ...source, kind: "continue", origin_agent_name: "codex" },
        })
      )
    ).toEqual({ kind: "continue", verb: "Continued from", title: "Codex" });
  });
});
