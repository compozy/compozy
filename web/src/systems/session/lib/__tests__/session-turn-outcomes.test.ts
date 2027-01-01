import { deriveTurnOutcomes } from "@compozy/client-core/transcript";
import { describe, expect, it } from "vitest";

// Suite: turn outcomes across the loaded thread (task_07 US-022, US-027).
// Invariant: a turn's end is read from the daemon's own records wherever they
// were projected — the verified `session.turn_quiesced` receipt outranks the
// operator's cancel/interrupt markers — keyed by the turn id, never by message
// adjacency, and with the recording event's own time. Owning layer: pure lib.
function event(data: Record<string, unknown>) {
  return { type: "data-compozy-event", data };
}

describe("turn outcomes", () => {
  // Invariant: returned mutable values cannot corrupt cached facts or later
  // verified precedence. Owner: pure projection; canonical suite: this file.
  it("Should isolate cached outcomes from mutations of a previous result", () => {
    const message = {
      role: "assistant",
      content: [
        event({
          type: "session.turn_quiesced",
          turn_id: "turn-a",
          timestamp: "2026-10-17T12:00:00Z",
          raw: { scope: "turn", verified: true },
        }),
      ],
    };
    const first = deriveTurnOutcomes([message]).get("turn-a");
    if (!first) throw new Error("Expected the verified turn outcome");
    first.kind = "stopped";
    first.verified = false;
    first.endedAtMs = 0;

    const laterMarker = {
      role: "assistant",
      content: [event({ type: "session_stopped", turn_id: "turn-a" })],
    };
    expect(deriveTurnOutcomes([message, laterMarker]).get("turn-a")).toEqual({
      turnId: "turn-a",
      kind: "interrupted",
      stopCause: "user",
      verified: true,
      endedAtMs: Date.parse("2026-10-17T12:00:00Z"),
    });
  });

  // Invariant: immutable content replacements and history removal recompute
  // the current thread; cached facts never keep a removed or superseded end.
  // Owning layer: pure turn projection; canonical suite: this file.
  it("Should follow replaced content and release outcomes removed from the thread", () => {
    const content = [event({ type: "session_stopped", turn_id: "turn-a" })];
    const original = { role: "assistant", content };
    expect(deriveTurnOutcomes([original]).get("turn-a")?.kind).toBe("stopped");

    const replacement = {
      ...original,
      content: [
        event({
          type: "session.turn_quiesced",
          turn_id: "turn-b",
          timestamp: "2026-10-17T12:00:00Z",
          raw: { scope: "turn", verified: true },
        }),
      ],
    };
    const outcomes = deriveTurnOutcomes([replacement, original]);
    expect([...outcomes.keys()]).toEqual(["turn-b", "turn-a"]);
    expect(deriveTurnOutcomes([replacement]).has("turn-a")).toBe(false);
    expect(deriveTurnOutcomes([{ role: "user", content }]).size).toBe(0);
    expect(deriveTurnOutcomes([]).size).toBe(0);
  });

  it("Should read a turn's end from a later projected message and prefer the verified receipt", () => {
    const outcomes = deriveTurnOutcomes([
      {
        role: "assistant",
        content: [{ type: "tool-Write", toolCallId: "t1", state: "input-streaming" }],
      },
      {
        role: "assistant",
        content: [
          event({
            type: "transcript_marker.created",
            turn_id: "turn-a",
            timestamp: "2026-09-06T10:25:58.936Z",
            marker: {
              kind: "transcript_marker.prompt_cancel",
              summary: "Prompt canceled by operator.",
              occurred_at: "2026-09-06T10:25:58.936Z",
            },
          }),
        ],
      },
      {
        role: "assistant",
        content: [
          event({
            type: "session.turn_quiesced",
            turn_id: "turn-a",
            timestamp: "2026-09-06T10:25:59.057Z",
            raw: {
              scope: "turn",
              turn_id: "turn-a",
              verified: true,
              escalated: false,
              phase: "cooperative",
              elapsed_ms: 98,
              stop_cause: "user_requested",
            },
          }),
        ],
      },
    ]);
    expect(outcomes.get("turn-a")).toEqual({
      turnId: "turn-a",
      kind: "interrupted",
      stopCause: "user",
      endedAtMs: Date.parse("2026-09-06T10:25:59.057Z"),
      verified: true,
    });
  });

  it.each([
    ["quota_wait", "quota_wait"],
    ["spawn_ttl_expired", "other"],
  ])("Should not name the operator for a %s receipt", (cause, stopCause) => {
    const receipt = event({
      type: "session.turn_quiesced",
      turn_id: "turn-a",
      raw: { scope: "turn", turn_id: "turn-a", verified: true, stop_cause: cause },
    });
    const outcomes = deriveTurnOutcomes([{ role: "assistant", content: [receipt] }]);
    expect(outcomes.get("turn-a")?.stopCause).toBe(stopCause);
  });

  it("Should apply a separate session stop to the pending tool turn and leave resumed calls live", () => {
    const call = (turnId: string) => ({
      role: "assistant",
      id: `${turnId}-segment`,
      content: [{ type: "tool-call", turnId, toolCallId: turnId, state: "input-available" }],
    });
    const stop = {
      role: "assistant",
      content: [
        event({ type: "session.stop_escalated", turn_id: "stop" }),
        event({
          type: "session_stopped",
          turn_id: "stop",
          timestamp: "2026-09-06T10:01:00Z",
          stop_reason: "user_canceled",
        }),
      ],
    };
    const prompt = { role: "user", content: [{ type: "text", text: "Inspect the checks" }] };
    const outcomes = deriveTurnOutcomes([
      call("older"),
      prompt,
      call("pending"),
      stop,
      call("resumed"),
    ]);
    expect(outcomes.get("pending")).toEqual({
      turnId: "pending",
      kind: "stopped",
      stopCause: "user",
      endedAtMs: Date.parse("2026-09-06T10:01:00Z"),
      verified: false,
    });
    expect(outcomes.has("older")).toBe(false);
    expect(outcomes.has("resumed")).toBe(false);
    expect(deriveTurnOutcomes([call("older"), prompt, stop]).has("older")).toBe(false);
  });

  it("Should keep turns apart, read a session stop, and ignore status events", () => {
    const outcomes = deriveTurnOutcomes([
      {
        role: "assistant",
        content: [
          event({
            type: "usage",
            turn_id: "turn-b",
            timestamp: "2026-09-06T10:00:00Z",
            usage: { context_used: 1 },
          }),
          event({
            type: "session_stopped",
            turn_id: "turn-c",
            timestamp: "2026-09-06T10:01:00Z",
            stop_reason: "user_canceled",
          }),
          event({
            type: "transcript_marker.created",
            turn_id: "turn-d",
            timestamp: "2026-09-06T10:02:00Z",
            marker: {
              kind: "transcript_marker.prompt_interrupted",
              summary: "Replaced.",
              occurred_at: "2026-09-06T10:02:00Z",
            },
          }),
        ],
      },
      { role: "user", content: [{ type: "text", text: "next" }] },
    ]);
    expect(outcomes.has("turn-b")).toBe(false);
    expect(outcomes.get("turn-c")).toMatchObject({ kind: "stopped", verified: false });
    expect(outcomes.get("turn-d")).toMatchObject({
      kind: "interrupted",
      endedAtMs: Date.parse("2026-09-06T10:02:00Z"),
    });
    expect(deriveTurnOutcomes([]).size).toBe(0);
  });
});
