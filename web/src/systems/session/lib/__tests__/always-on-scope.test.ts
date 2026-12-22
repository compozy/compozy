// Suite: always-on scope signal (#2471 BR-3, BR-4)
// Invariant: a drawer or strip counts the non-archived instances of its scope (`""` is User) and
// reports needs you over working over none; a paused agent waiting on the operator is needs you.
// Owning layer: session lib; the instance list is plain fixture data.
import { describe, expect, it } from "vitest";

import { agentInstanceFixture } from "@/systems/agent/mocks";
import type { AgentInstancePayload } from "@/systems/agent";

import { alwaysOnScopeSignal } from "../always-on-scope";
import {
  alwaysOnShelfInstances,
  alwaysOnShelfSignal,
  computerReadsAlwaysOnShelf,
} from "../always-on-shelf";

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

// Invariant (US-007, BR-9): the Always-on shelf counts every computer's agents in the list's
// scope and never reads a daemon older than `kind=always_on` (v0.8.6, #2237).
describe("Always-on shelf scope", () => {
  it("UT-067: Should aggregate the agents in scope across computers", () => {
    const local = [
      instance("a", { workspace_id: "ws-alpha", needs_attention: true }),
      instance("b", { workspace_id: "ws-other" }),
    ];
    const remote = [instance("c", { workspace_id: "ws-remote-alpha", activity: "working" })];
    const scope = { kind: "project", workspaceId: "ws-alpha" } as const;
    expect(
      alwaysOnShelfSignal([
        alwaysOnShelfInstances(local, scope),
        // A remote computer's own workspaces matched to the focused project.
        alwaysOnShelfInstances(remote, scope, ["ws-remote-alpha"]),
      ])
    ).toEqual({ count: 2, signal: "needs_you", needsYou: 1, working: 1 });
    expect(alwaysOnShelfInstances(local, { kind: "all" })).toHaveLength(2);
    expect(
      alwaysOnShelfInstances([...local, instance("u", { workspace_id: "" })], { kind: "user" })
    ).toHaveLength(1);
    expect(alwaysOnShelfInstances(local, null)).toEqual([]);
  });

  it.each([
    { version: "0.8.5", reads: false },
    { version: "v0.7.9", reads: false },
    { version: "0.8.6", reads: true },
    { version: "0.10.0", reads: true },
    { version: "1.0.0-rc.1", reads: true },
    { version: "", reads: true },
    { version: "dev", reads: true },
  ])("UT-039: Should read $version: $reads", ({ version, reads }) => {
    expect(computerReadsAlwaysOnShelf(version)).toBe(reads);
  });
});
