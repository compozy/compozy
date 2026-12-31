import { describeTotalWork } from "@/systems/session/lib/session-activity-view";
import { describe, expect, it } from "vitest";

import {
  agentCountLabel,
  deriveWorkingStatus,
  formatFrozenDuration,
  formatWorkingElapsed,
  runningAgentCount,
  runningTurnStart,
  stopAttributionDetail,
} from "../session-working-status";
import type { SubagentView } from "../../components/subagents/types";

// Suite: working-status derivation (S3, US-027, UT-109, UT-110).
// Invariant: the status row reads "Working for {elapsed}" from the daemon's
// durable turn start plus a pending decision and children (the running tool is
// the transcript live row's), stays working while children run, and after a
// stop or failure speaks only when it adds attribution or cause the turn fold
// does not already say. A quiet in-flight turn adds "quiet for {d}". Elapsed derives from `turn_started_at`, never a browser stopwatch.
const NOW = Date.parse("2026-09-06T12:02:14Z");

function session(overrides: Partial<Parameters<typeof deriveWorkingStatus>[0]["session"]> = {}) {
  return {
    activity: {
      current_tool: "Bash",
      elapsed_ms: 0,
      elapsed_seconds: 0,
      idle_seconds: 0,
      iteration_current: 1,
      iteration_max: 1,
      turn_id: "turn_1",
      turn_started_at: "2026-09-06T12:00:00Z",
    },
    pending_interactions: [],
    supervision: null,
    ...overrides,
  } as Parameters<typeof deriveWorkingStatus>[0]["session"];
}

describe("working status", () => {
  it("Should derive Working for {elapsed} from the session payload, leaving the tool to the live row", () => {
    expect(
      deriveWorkingStatus({
        session: session(),
        running: true,
        thinking: false,
        lastTurn: null,
        nowMs: NOW,
      })
    ).toEqual({
      kind: "working",
      startedAtMs: Date.parse("2026-09-06T12:00:00Z"),
      elapsed: "2m 14s",
      activity: null,
      agentCount: 0,
      quietSinceMs: null,
      quietFor: null,
    });
  });

  // Invariant: the daemon's hung-turn quiet episode rides the working status as
  // a span counted from `quiet_since`; it never replaces "Working for".
  it("Should add the quiet span to a working turn while the daemon reports a quiet episode", () => {
    const quiet = session({
      supervision: {
        quiet_warning: {
          quiet_since: "2026-09-06T11:50:00Z",
          warned_at: "2026-09-06T12:00:00Z",
          stop_at: "2026-09-06T12:10:00Z",
        },
        sources: [],
        work_signals: [],
      },
    });
    expect(
      deriveWorkingStatus({
        session: {
          ...quiet,
          activity: { ...quiet.activity!, turn_started_at: "2026-09-06T11:40:00Z" },
        },
        running: true,
        thinking: false,
        lastTurn: null,
        nowMs: NOW,
      })
    ).toMatchObject({
      kind: "working",
      elapsed: "22m 14s",
      quietSinceMs: Date.parse("2026-09-06T11:50:00Z"),
      quietFor: "12m",
    });
  });

  it("Should show the quiet span instead of Thinking when a turn hangs before any content", () => {
    expect(
      deriveWorkingStatus({
        session: session({
          supervision: {
            quiet_warning: {
              quiet_since: "2026-09-06T12:00:30Z",
              warned_at: "2026-09-06T12:02:00Z",
              stop_at: null,
            },
            sources: [],
            work_signals: [],
          },
        }),
        running: true,
        thinking: true,
        lastTurn: null,
        nowMs: NOW,
      })
    ).toMatchObject({
      kind: "working",
      elapsed: "2m 14s",
      quietSinceMs: Date.parse("2026-09-06T12:00:30Z"),
      quietFor: "1m",
    });
  });

  it("Should leave parallel tools to the live row and surface a pending decision", () => {
    const parallel = session({
      supervision: {
        quiet_warning: null,
        sources: [],
        work_signals: [
          { kind: "tool_running", since: "2026-09-06T12:01:00Z" },
          { kind: "tool_running", since: "2026-09-06T12:01:01Z" },
          { kind: "tool_running", since: "2026-09-06T12:01:02Z" },
        ],
      },
    });
    const status = deriveWorkingStatus({
      session: parallel,
      running: true,
      thinking: false,
      lastTurn: null,
      nowMs: NOW,
    });
    expect(status).toMatchObject({ kind: "working", activity: null });

    const pending = {
      created_at: "2026-09-06T12:00:00Z",
      session_id: "s1",
      interaction_id: "i1",
      provider_request_id: "r1",
      status: "pending",
    };
    const waiting = session({
      pending_interactions: [{ ...pending, kind: "permission" }],
    });
    expect(
      deriveWorkingStatus({
        session: waiting,
        running: true,
        thinking: false,
        lastTurn: null,
        nowMs: NOW,
      })
    ).toMatchObject({ activity: "Waiting for your decision" });

    const blocking = session({
      pending_interactions: [{ ...pending, kind: "clarify", mode: "blocking" }],
    });
    for (const thinking of [true, false]) {
      expect(
        deriveWorkingStatus({
          session: blocking,
          running: true,
          thinking,
          lastTurn: null,
          nowMs: NOW,
        })
      ).toEqual({ kind: "hidden" });
    }
    const work = {
      active_duration_ms: 7_200_000,
      turn_count: 20,
      last_completed_turn_id: "previous",
    };
    expect(
      describeTotalWork(work, blocking.activity?.turn_id, runningTurnStart(blocking, true), NOW)
    ).toBe("Total work 2h 2m across 21 turns");
    expect(runningTurnStart(blocking, false)).toBeNull();
    const optional = session({
      pending_interactions: [{ ...pending, kind: "clarify", mode: "nonblocking" }],
    });
    expect(
      deriveWorkingStatus({
        session: optional,
        running: true,
        thinking: false,
        lastTurn: null,
        nowMs: NOW,
      })
    ).toMatchObject({ kind: "working", activity: null });
  });

  it("Should stay working with the children count while spawned agents run", () => {
    const children = session({
      activity: { ...session().activity!, current_tool: undefined },
      supervision: {
        quiet_warning: null,
        sources: [],
        work_signals: [
          { kind: "active_child", since: "2026-09-06T12:01:00Z", ref: "sess_child_1" },
          { kind: "active_child", since: "2026-09-06T12:01:30Z", ref: "sess_child_2" },
        ],
      },
    });
    expect(
      deriveWorkingStatus({
        session: children,
        running: true,
        thinking: false,
        lastTurn: null,
        nowMs: NOW,
      })
    ).toMatchObject({ kind: "working", activity: null, agentCount: 2 });
    expect(agentCountLabel(1)).toBe("1 agent running");
    expect(agentCountLabel(2)).toBe("2 agents running");
  });

  it("UT-W10: Should count live subagents of both origins with active children, once per child", () => {
    const row = (id: string, status: SubagentView["status"], child: string | null) =>
      ({
        id,
        parent_session_id: "sess_parent",
        child_session_id: child,
        origin: child ? "delegated" : "provider_native",
        title: id,
        status,
        progress: "",
        result_preview: "",
        error: null,
        runtime: { agent: "", provider: "", model: "", reasoning_effort: "", speed: "" },
        started_at: "2026-09-06T12:01:00Z",
        settled_at: null,
        created_at: "2026-09-06T12:01:00Z",
        updated_at: "2026-09-06T12:01:00Z",
        delivery: "none",
      }) satisfies SubagentView;
    const children = session({
      supervision: {
        quiet_warning: null,
        sources: [],
        work_signals: [
          { kind: "active_child", since: "2026-09-06T12:01:00Z", ref: "sess_child_1" },
          { kind: "active_child", since: "2026-09-06T12:01:30Z", ref: "sess_plain_spawn" },
        ],
      },
    });
    const subagents = [
      row("sub-delegated", "running", "sess_child_1"),
      row("sub-native", "waiting", null),
      row("sub-done", "completed", "sess_child_9"),
    ];
    expect(runningAgentCount(children, subagents)).toBe(3);
    // D-05: a settled subagent's child lingers as an idle session with an active_child signal.
    const lingering = session({
      supervision: {
        quiet_warning: null,
        sources: [],
        work_signals: [
          { kind: "active_child", since: "2026-09-06T12:01:00Z", ref: "sess_child_9" },
          { kind: "active_child", since: "2026-09-06T12:01:00Z", ref: "sess_plain_spawn" },
        ],
      },
    });
    expect(runningAgentCount(lingering, subagents)).toBe(3);
    expect(
      deriveWorkingStatus({
        session: children,
        running: true,
        thinking: false,
        lastTurn: null,
        nowMs: NOW,
        subagents: [row("sub-native", "running", null)],
      })
    ).toMatchObject({ kind: "working", agentCount: 3 });
  });

  it("Should read Thinking before content and freeze into a stop or failure after the turn", () => {
    expect(
      deriveWorkingStatus({
        session: session(),
        running: true,
        thinking: true,
        lastTurn: null,
        nowMs: NOW,
      })
    ).toEqual({ kind: "thinking" });
    const stopped = {
      startedAtMs: Date.parse("2026-09-06T12:00:00Z"),
      endedAtMs: Date.parse("2026-09-06T12:01:40Z"),
      cause: "stopped" as const,
      failureCause: null,
    };
    expect(
      deriveWorkingStatus({
        session: session(),
        running: false,
        thinking: false,
        lastTurn: stopped,
        nowMs: NOW,
      })
    ).toEqual({ kind: "hidden" });
    // Only the operator's own stop reads "by you"; the daemon's stops say what they were.
    expect(
      deriveWorkingStatus({
        session: session(),
        running: false,
        thinking: false,
        lastTurn: { ...stopped, stop: { kind: "inactivity", noWorkMs: 40 * 60_000 } },
        nowMs: NOW,
      })
    ).toEqual({
      kind: "stopped",
      duration: "1m 40s",
      byYou: false,
      detail: "no work for 40 minutes",
    });
    expect(stopAttributionDetail({ kind: "escalated" })).toBe(
      "the agent didn't answer the stop, so it was closed for you"
    );
    expect(stopAttributionDetail({ kind: "inactivity", noWorkMs: null })).toBe(
      "no work signal from the agent"
    );
    expect(stopAttributionDetail({ kind: "other", detail: "daemon shutdown" })).toBe(
      "daemon shutdown"
    );
    expect(stopAttributionDetail({ kind: "user" })).toBeNull();
    // The quota notice explains a wait for quota, so the row stays silent.
    expect(
      deriveWorkingStatus({
        session: session(),
        running: false,
        thinking: false,
        lastTurn: { ...stopped, stop: { kind: "quota_wait" } },
        nowMs: NOW,
      })
    ).toEqual({ kind: "hidden" });
    expect(
      deriveWorkingStatus({
        session: session(),
        running: false,
        thinking: false,
        lastTurn: { ...stopped, cause: "failed", failureCause: "rate limited" },
        nowMs: NOW,
      })
    ).toEqual({ kind: "failed", duration: "1m 40s", cause: "rate limited" });
    // The fold already reads "You stopped after …" / "Failed after …": the row
    // stays silent unless it adds who stopped the turn or why it failed.
    expect(
      deriveWorkingStatus({
        session: session(),
        running: false,
        thinking: false,
        lastTurn: { ...stopped, cause: "failed" },
        nowMs: NOW,
      })
    ).toEqual({ kind: "hidden" });
    expect(
      deriveWorkingStatus({
        session: session(),
        running: false,
        thinking: false,
        lastTurn: { ...stopped, cause: "completed" },
        nowMs: NOW,
      })
    ).toEqual({ kind: "hidden" });
  });

  it("Should derive elapsed from the durable turn start so a remount recomputes instead of resetting", () => {
    const started = Date.parse("2026-09-06T12:00:00Z");
    expect(formatWorkingElapsed(started, started + 12 * 60_000 + 4_000)).toBe("12m 4s");
    expect(formatWorkingElapsed(started, started + 3_600_000 + 120_000)).toBe("1h 2m");
    expect(formatWorkingElapsed(started, started - 5_000)).toBe("0s");
    expect(formatFrozenDuration(0)).toBe("1s");
    // The same payload read at two different instants yields the same start.
    const first = deriveWorkingStatus({
      session: session(),
      running: true,
      thinking: false,
      lastTurn: null,
      nowMs: NOW,
    });
    const later = deriveWorkingStatus({
      session: session(),
      running: true,
      thinking: false,
      lastTurn: null,
      nowMs: NOW + 9_000,
    });
    expect(
      first.kind === "working" &&
        later.kind === "working" &&
        first.startedAtMs === later.startedAtMs
    ).toBe(true);
    expect(later).toMatchObject({ elapsed: "2m 23s" });
  });
});

describe("total session work", () => {
  const work = {
    active_duration_ms: 7_200_000,
    turn_count: 20,
    last_completed_turn_id: "previous",
  };
  it("adds only the live own turn and advances with the existing clock", () => {
    expect(describeTotalWork(work, "current", NOW - 60_000, NOW)).toBe(
      "Total work 2h 1m across 21 turns"
    );
    expect(describeTotalWork(work, "current", NOW - 60_000, NOW + 60_000)).toBe(
      "Total work 2h 2m across 21 turns"
    );
  });
  it("freezes settled work and does not count the terminal turn twice", () => {
    expect(describeTotalWork(work, "previous", NOW - 60_000, NOW)).toBe(
      "Total work 2h across 20 turns"
    );
    expect(describeTotalWork(work, undefined, null, NOW + 3_600_000)).toBe(
      "Total work 2h across 20 turns"
    );
  });
  it("keeps unknown and empty history absent and clamps clock skew", () => {
    expect(describeTotalWork(undefined, "current", NOW, NOW)).toBeUndefined();
    expect(
      describeTotalWork({ active_duration_ms: 0, turn_count: 0 }, undefined, null, NOW)
    ).toBeUndefined();
    expect(
      describeTotalWork({ active_duration_ms: 0, turn_count: 0 }, "current", NOW + 1000, NOW)
    ).toBe("Total work 0s across 1 turn");
  });
});
