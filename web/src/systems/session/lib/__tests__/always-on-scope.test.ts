// Suite: always-on scope signal (#2471 BR-3, BR-4)
// Invariant: a drawer or strip counts the non-archived instances of its scope (`""` is User) and
// reports needs you over working over none; a paused agent waiting on the operator is needs you.
// Owning layer: session lib; the instance list is plain fixture data.
import { describe, expect, it } from "vitest";

import { agentInstanceFixture } from "@/systems/agent/mocks";
import type { AgentInstancePayload } from "@/systems/agent";

import { alwaysOnScopeSignal } from "../always-on-scope";

function instance(id: string, overrides: Partial<AgentInstancePayload> = {}): AgentInstancePayload {
  return agentInstanceFixture({ id, main_session_id: `sess-${id}`, ...overrides });
}

describe("alwaysOnScopeSignal", () => {
  it("UT-030: Should report needs you over working", () => {
    const instances = [
      instance("a", { activity: "working" }),
      instance("b", { needs_attention: true }),
      instance("c", { workspace_id: "ws-other", needs_attention: true }),
    ];
    expect(alwaysOnScopeSignal(instances, "ws-compozy")).toEqual({
      count: 2,
      signal: "needs_you",
      needsYou: 1,
      working: 1,
    });
  });

  it("UT-031: Should report working when no agent needs you", () => {
    const instances = [instance("a", { activity: "working" }), instance("b")];
    expect(alwaysOnScopeSignal(instances, "ws-compozy")).toMatchObject({
      count: 2,
      signal: "working",
    });
  });

  it("UT-032: Should report no signal for quiet or paused agents and count only live states", () => {
    const instances = [
      instance("a", { state: "paused", pause_reason: "manual" }),
      instance("b"),
      // An archived row the list may still carry never counts.
      instance("c", { state: "archived" as AgentInstancePayload["state"] }),
    ];
    expect(alwaysOnScopeSignal(instances, "ws-compozy")).toEqual({
      count: 2,
      signal: null,
      needsYou: 0,
      working: 0,
    });
  });

  it("Should count a paused agent waiting on the operator as needs you (US-004 EC-1)", () => {
    const instances = [instance("a", { state: "paused", needs_attention: true })];
    expect(alwaysOnScopeSignal(instances, "ws-compozy").signal).toBe("needs_you");
  });

  it("Should read User scope agents under @user", () => {
    const instances = [instance("a", { workspace_id: "" }), instance("b")];
    expect(alwaysOnScopeSignal(instances, "@user").count).toBe(1);
  });
});
