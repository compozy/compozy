// Suite: session display title
// Invariant: an operator session shows its earned name or reads as untitled; a session another
// origin started keeps its origin name, preferring the agent's catalog label.
// Boundary IN: resolveSessionTitle and sessionTitleNamesAgent.
// Boundary OUT: localization of the untitled label, owned by each client.

import { describe, expect, it } from "vitest";

import { resolveSessionTitle, sessionTitleNamesAgent } from "../display-title";

describe("resolveSessionTitle", () => {
  it("Should return the persisted name of an operator session", () => {
    expect(resolveSessionTitle({ id: "s1", name: " Fix login ", agent_name: "coder" })).toBe(
      "Fix login"
    );
  });

  it("Should read an operator session as untitled when its name is the ID or the agent", () => {
    expect(resolveSessionTitle({ id: "s1", name: "s1", agent_name: "coder" })).toBeNull();
    expect(resolveSessionTitle({ id: "s1", name: "coder", agent_name: "coder" })).toBeNull();
    expect(resolveSessionTitle({ id: "s1" })).toBeNull();
  });

  it("Should name a session another origin started after its agent label", () => {
    const labelOf = (name: string) => (name === "coder" ? "Coder" : null);
    expect(resolveSessionTitle({ id: "s1", agent_name: "coder", type: "spawned" }, labelOf)).toBe(
      "Coder"
    );
    expect(
      resolveSessionTitle({ id: "s1", agent_name: "ops", instance_id: "inst-1" }, labelOf)
    ).toBe("ops");
    expect(resolveSessionTitle({ id: "s1", type: "system" })).toBeNull();
  });

  it("Should need the agent catalog only when the title falls back to the agent", () => {
    expect(sessionTitleNamesAgent({ id: "s1", agent_name: "coder", type: "spawned" })).toBe(true);
    expect(
      sessionTitleNamesAgent({ id: "s1", name: "Named", agent_name: "coder", type: "spawned" })
    ).toBe(false);
    expect(sessionTitleNamesAgent({ id: "s1", agent_name: "coder", type: "user" })).toBe(false);
  });
});
