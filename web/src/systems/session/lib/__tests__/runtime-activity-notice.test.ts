import type { AgentEventPayload, RuntimeActivityPayload } from "@compozy/client-core";
import {
  isOperationalStatusEvent,
  isRuntimeActivityEvent,
  isSessionCancellationEvent,
  isSessionErrorEvent,
  isTranscriptMarkerEvent,
} from "@compozy/client-core/transcript";
import { describe, expect, it } from "vitest";

const runtime: RuntimeActivityPayload = {
  turn_id: "turn_001",
  turn_source: "user",
  current_tool: "Bash",
  idle_seconds: 42,
  elapsed_ms: 660_000,
  elapsed_seconds: 660,
  last_activity_kind: "tool_call",
  last_activity_detail: "running command",
};

function providerErrorEvent(
  overrides: Partial<NonNullable<AgentEventPayload["provider_error"]>> = {}
): AgentEventPayload {
  return {
    type: "error",
    error: "provider authentication required",
    failure: { kind: "prompt_failure", summary: "provider authentication required" },
    provider_error: {
      code: "provider_auth_required",
      provider: "claude-code",
      next_action: "login",
      guidance: "run provider auth login for this provider",
      occurrence_count: 1,
      first_seen_at: "2026-09-05T14:02:00Z",
      last_seen_at: "2026-09-05T14:02:00Z",
      ...overrides,
    },
  };
}

describe("runtime activity predicates", () => {
  it("recognizes runtime progress and warning events only when activity exists", () => {
    expect(isRuntimeActivityEvent({ type: "runtime_progress", runtime })).toBe(true);
    expect(isRuntimeActivityEvent({ type: "runtime_warning", runtime })).toBe(true);
    expect(isRuntimeActivityEvent({ type: "runtime_progress" })).toBe(false);
    expect(isRuntimeActivityEvent({ type: "agent_message", runtime })).toBe(false);
  });

  it("recognizes fatal session errors when error or failure details exist", () => {
    expect(
      isSessionErrorEvent({
        type: "error",
        error: '{"code":-32603,"message":"Internal error"}',
      })
    ).toBe(true);
    expect(isSessionErrorEvent({ type: "error", failure: { kind: "process_exit" } })).toBe(false);
    expect(
      isSessionErrorEvent({
        type: "error",
        failure: { kind: "process_exit", summary: "peer disconnected before response" },
      })
    ).toBe(true);
    expect(isSessionErrorEvent({ type: "runtime_warning", error: "failed" })).toBe(false);
  });

  it("does not read a stop the daemon attributed as a session failure", () => {
    // The live tail carries a supervisor stop as an `error` event whose text is the stop detail.
    const inactivity: AgentEventPayload = {
      type: "error",
      stop_reason: "timeout",
      error: "inactivity",
      timestamp: "2026-09-06T13:55:28.539506Z",
    };
    expect(isSessionErrorEvent(inactivity)).toBe(false);
    expect(
      isSessionErrorEvent({ ...inactivity, stop_reason: "user_canceled", error: "stopped" })
    ).toBe(false);
    const ownerRelease: AgentEventPayload = {
      ...inactivity,
      stop_reason: "owner_released",
      error: "owner released",
    };
    expect(isSessionErrorEvent(ownerRelease)).toBe(false);
    // A failure stop reason, a failure record, or a provider diagnostic still is one.
    expect(isSessionErrorEvent({ ...inactivity, stop_reason: "agent_crashed" })).toBe(true);
    expect(
      isSessionErrorEvent({
        ...ownerRelease,
        failure: { kind: "provider_exit", summary: "exit 137" },
      })
    ).toBe(true);
  });

  // Invariant: typed cancellation remains a stop; genuine provider diagnostics remain errors.
  // Owner: runtime event classification; canonical suite: runtime-activity-notice.
  it("Should distinguish typed cancellation from actual failures", () => {
    const cancellation: AgentEventPayload = {
      type: "error",
      error: "context canceled",
      failure: { kind: "cancellation", summary: "Request cancelled" },
    };
    expect(isSessionErrorEvent(cancellation)).toBe(false);
    expect(isSessionErrorEvent({ ...cancellation, stop_reason: "user_canceled" })).toBe(false);
    // Any attached provider diagnostic remains a failure, including future codes.
    for (const code of ["provider_auth_required", "provider_backend_unavailable"]) {
      const diagnostic = {
        ...cancellation,
        provider_error: providerErrorEvent({ code }).provider_error,
      };
      expect(isSessionCancellationEvent(diagnostic)).toBe(false);
      expect(isSessionErrorEvent(diagnostic)).toBe(true);
    }
  });

  it("Should not read a refusal that started a quota wait as a session failure", () => {
    const refusal = providerErrorEvent({ code: "provider_rate_limited", quota_wait: true });
    expect(isSessionErrorEvent(refusal)).toBe(false);
    // The same refusal without a wait stays an error.
    expect(isSessionErrorEvent(providerErrorEvent({ code: "provider_rate_limited" }))).toBe(true);
  });

  it("recognizes an actionable provider error even without free-text detail", () => {
    const { error: _error, failure: _failure, ...bare } = providerErrorEvent();
    expect(isSessionErrorEvent(bare)).toBe(true);
    expect(
      isSessionErrorEvent({ ...bare, provider_error: { ...bare.provider_error!, code: "unknown" } })
    ).toBe(false);
  });

  it("recognizes transcript marker events", () => {
    expect(isTranscriptMarkerEvent({ type: "transcript_marker.created" })).toBe(true);
    expect(isTranscriptMarkerEvent({ type: "transcript_marker.redacted" })).toBe(true);
    expect(isTranscriptMarkerEvent({ type: "runtime_warning" })).toBe(false);
  });

  it("recognizes prompt lifecycle events as operational status", () => {
    for (const type of [
      "prompt_queued",
      "prompt_steered",
      "prompt_accepted",
      "prompt_dropped",
      "canceled",
    ]) {
      expect(isOperationalStatusEvent({ type })).toBe(true);
    }
    expect(isOperationalStatusEvent({ type: "runtime_warning" })).toBe(false);
  });

  it("recognizes text-only errors while preserving empty and attributed-stop filtering", () => {
    expect(isSessionErrorEvent({ type: "error", text: "peer disconnected" })).toBe(true);
    expect(isSessionErrorEvent({ type: "error", text: "  " })).toBe(false);
    expect(isSessionErrorEvent({ type: "error" })).toBe(false);
    expect(isSessionErrorEvent({ type: "agent_message", text: "peer disconnected" })).toBe(false);
    expect(isSessionErrorEvent({ type: "error", text: "stopped", stop_reason: "timeout" })).toBe(
      false
    );
  });
});
