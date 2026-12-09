import { describe, expect, it } from "vitest";

import {
  homeActivityTone,
  isQuietActivityEvent,
  isWorkLifecycleEvent,
} from "../lib/activity-classes";

describe("isQuietActivityEvent", () => {
  it("Should fold tool calls and config reads behind the quiet disclosure", () => {
    expect(isQuietActivityEvent({ type: "tool_call", outcome: "info" })).toBe(true);
    expect(isQuietActivityEvent({ type: "tool.call_completed", outcome: "success" })).toBe(true);
    expect(isQuietActivityEvent({ type: "config.read", outcome: "info" })).toBe(true);
    expect(isQuietActivityEvent({ type: "hook.dispatch.complete", outcome: "info" })).toBe(true);
  });

  it("Should keep lifecycle and problem events loud", () => {
    expect(isQuietActivityEvent({ type: "loop.execution.completed", outcome: "success" })).toBe(
      false
    );
    expect(isQuietActivityEvent({ type: "message", outcome: "info" })).toBe(false);
    expect(isQuietActivityEvent({ type: "memory.dream.completed", outcome: "info" })).toBe(false);
    expect(isQuietActivityEvent({ type: "tool.call_failed", outcome: "failure" })).toBe(false);
    expect(isQuietActivityEvent({ type: "hook.dispatch.complete", outcome: "warning" })).toBe(
      false
    );
  });
});

describe("homeActivityTone", () => {
  it("Should remap failure to destructive and default missing outcomes to neutral", () => {
    expect(homeActivityTone({ outcome: "failure" })).toBe("destructive");
    expect(homeActivityTone({ outcome: "info" })).toBe("neutral");
    expect(homeActivityTone({})).toBe("neutral");
  });
});

describe("isWorkLifecycleEvent", () => {
  it("Should match Loop and session lifecycle events without matching generic messages", () => {
    expect(isWorkLifecycleEvent({ type: "loop.execution.completed" })).toBe(true);
    expect(isWorkLifecycleEvent({ type: "loop.execution.failed" })).toBe(true);
    expect(isWorkLifecycleEvent({ type: "loop.request_opened" })).toBe(true);
    expect(isWorkLifecycleEvent({ type: "session.started" })).toBe(true);
    expect(isWorkLifecycleEvent({ type: "session.completed" })).toBe(true);
    expect(isWorkLifecycleEvent({ type: "message" })).toBe(false);
    expect(isWorkLifecycleEvent({ type: "tool.call_completed" })).toBe(false);
  });
});
