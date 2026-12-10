// Suite: Home dashboard scope for the menubar destination
// Invariant: All projects reads the explicit aggregates (empty per-scope selector,
// aggregate loop target, `all_workspaces` summaries, `allWorkspaces` overview); a project
// reads its id; User reads `@user` and never the aggregate; an unsettled destination returns null.
import { describe, expect, it } from "vitest";

import { homeScopeForActiveWorkspace } from "../lib/home-scope";

describe("homeScopeForActiveWorkspace", () => {
  it("Should map All projects to the explicit aggregates", () => {
    const scope = homeScopeForActiveWorkspace({ kind: "all" });
    expect(scope).not.toBeNull();
    expect(scope?.dataScope).toEqual({ kind: "all" });
    expect(scope?.workspaceParam).toBe("");
    expect(scope?.loopTarget).toEqual({ kind: "aggregate", params: { all_workspaces: true } });
    expect(scope?.summaryScope).toEqual({ all_workspaces: true });
    expect(scope?.overview).toEqual({ allWorkspaces: true });
  });

  it("Should scope a project workspace by its id", () => {
    const scope = homeScopeForActiveWorkspace({ kind: "project", workspaceId: "ws-proj" });
    expect(scope?.workspaceParam).toBe("ws-proj");
    expect(scope?.loopTarget).toEqual({ kind: "workspace", workspaceId: "ws-proj" });
    expect(scope?.summaryScope).toEqual({ workspace_id: ["ws-proj"] });
    expect(scope?.overview).toEqual({ workspace: "ws-proj" });
  });

  it("Should read User through @user, never the aggregate", () => {
    const scope = homeScopeForActiveWorkspace({ kind: "user" });
    expect(scope?.dataScope).toEqual({ kind: "user" });
    expect(scope?.workspaceParam).toBe("@user");
    expect(scope?.loopTarget).toEqual({ kind: "workspace", workspaceId: "@user" });
    expect(scope?.summaryScope).toEqual({ workspace_id: ["@user"] });
    expect(scope?.overview).toEqual({ workspace: "@user" });
  });

  it("Should return null while the destination is unsettled", () => {
    expect(homeScopeForActiveWorkspace(null)).toBeNull();
  });
});
