// Suite: permission message-part models
// Invariant: the latest permission part per request decides its state; undecided requests stay
// pending in first-seen order; decision options keep the canonical order.
// Boundary IN: permission part helpers and derivations over transcript messages.
// Boundary OUT: transcript fetch and rendering.

import { describe, expect, it } from "vitest";

import {
  deriveDecidedPermissionRequestIds,
  derivePendingPermissions,
} from "../pending-permissions";
import { permissionParameters } from "../permission-parameters";
import {
  normalizePermissionDecision,
  permissionCancellationStatus,
  permissionDecisionOptions,
  permissionSubject,
  toPermissionRequest,
  type PermissionRequest,
} from "../permission-parts";
import { reachQuestion } from "../reach-question";

function permissionPart(data: Record<string, unknown>) {
  return { type: "data-compozy-permission", data };
}

describe("toPermissionRequest", () => {
  it("Should read the tool, input, and advertised decisions from the raw part", () => {
    const request = toPermissionRequest({
      request_id: "perm-1",
      title: "Bash",
      action: "execute",
      resource: "/repo",
      turn_id: "turn-1",
      raw: {
        tool_id: " compozy__exec ",
        tool_input: { command: "rm -rf build" },
        options: [
          { decision: "allow-once" },
          { option_id: "reject-once" },
          { decision: "allow-once" },
        ],
      },
    });

    expect(request).toEqual({
      requestId: "perm-1",
      timestamp: undefined,
      toolId: "compozy__exec",
      toolName: "Bash",
      toolInput: { command: "rm -rf build" },
      action: "execute",
      resource: "/repo",
      supportedDecisions: ["allow-once", "reject-once"],
      turnId: "turn-1",
      toolCallId: undefined,
    });
    expect(permissionSubject(request)).toBe("rm -rf build");
  });

  it("Should keep an input that is not an object, and each file of the request", () => {
    const request = toPermissionRequest({
      request_id: "perm-1",
      resource: "a.txt",
      raw: {
        tool_input: ["a.txt", "b.txt"],
        tool_call: { locations: [{ path: "a.txt" }, { path: "b.txt" }] },
      },
    });
    expect(request.toolInput).toEqual({ input: ["a.txt", "b.txt"] });
    expect(request.resource).toBe("a.txt\nb.txt");
  });

  it("Should normalize decisions and classify cancellations", () => {
    expect(normalizePermissionDecision(" allow-always ")).toBe("allow-always");
    expect(normalizePermissionDecision("canceled")).toBeNull();
    expect(permissionCancellationStatus({ decision: "canceled", resolved_by: "timeout" })).toBe(
      "timed_out"
    );
    expect(permissionCancellationStatus({ decision: "canceled", resolved_by: "operator" })).toBe(
      "canceled"
    );
    expect(permissionCancellationStatus({ decision: "allow-once" })).toBeNull();
  });

  it("Should offer canonical decisions filtered by the advertisement", () => {
    const base: PermissionRequest = {
      requestId: "r",
      toolName: "t",
      toolInput: {},
      action: "",
      resource: "",
    };
    expect(permissionDecisionOptions(base)).toEqual([
      "allow-once",
      "allow-always",
      "reject-once",
      "reject-always",
    ]);
    expect(
      permissionDecisionOptions({ ...base, supportedDecisions: ["reject-once", "allow-once"] })
    ).toEqual(["allow-once", "reject-once"]);
    expect(permissionDecisionOptions({ ...base, supportedDecisions: ["custom"] })).toEqual([]);
    expect(
      permissionDecisionOptions({
        ...base,
        supportedDecisions: ["reject-always", "allow-session", "allow-once"],
      })
    ).toEqual(["allow-once", "allow-session", "reject-always"]);
  });
});

describe("permissionParameters", () => {
  it("Should name each other field and mark the values that the daemon protects", () => {
    const input = {
      command: "deploy",
      env: { STAGE: "production", TOKEN: "[REDACTED]" },
      url: "https://user:[REDACTED]@example.com",
      visible: false,
      worktree: "",
      cwd: null,
    };
    expect(permissionParameters(input, ["command"])).toEqual([
      { name: "env.STAGE", value: "production", protected: false },
      { name: "env.TOKEN", value: null, protected: true },
      { name: "url", value: "https://user:[REDACTED]@example.com", protected: true },
      { name: "visible", value: "false", protected: false },
      { name: "worktree", value: '""', protected: false },
    ]);
  });
});

describe("reachQuestion", () => {
  const input = {
    agent: "coder",
    place: "ws_web",
    target_workspace_id: "ws_web",
    tool_id: "compozy__terminal_exec",
    action: { command: "git", args: ["status"] },
  };
  const request = (toolInput: Record<string, unknown>, decisions: string[]): PermissionRequest => ({
    requestId: "reach-1",
    toolId: "compozy__terminal_exec",
    toolName: "coder wants to work in ws_web",
    toolInput,
    action: "",
    resource: "coder wants to work in ws_web",
    supportedDecisions: decisions,
  });
  const decisions = ["allow-once", "allow-session", "reject-always"];

  it("Should split one request into its place and the action of the tool", () => {
    expect(reachQuestion(request(input, decisions))).toMatchObject({
      agent: "coder",
      place: { label: "ws_web", workspaceId: "ws_web", computerId: null, allProjects: false },
      action: {
        requestId: "reach-1",
        toolName: "compozy__terminal_exec",
        toolInput: { command: "git", args: ["status"] },
        resource: "",
        supportedDecisions: decisions,
      },
    });
  });

  it("Should not read a tool with a `place` input, or a reach without its input, as a place", () => {
    expect(reachQuestion(request(input, ["allow-once", "reject-once"]))).toBeNull();
    expect(reachQuestion(request({}, decisions))).toBeNull();
  });
});

describe("derivePendingPermissions", () => {
  it("Should keep undecided requests and drop decided or canceled ones", () => {
    const messages = [
      {
        content: [
          permissionPart({ request_id: "a", title: "Bash" }),
          permissionPart({ request_id: "b", title: "Edit" }),
          permissionPart({ request_id: "c", title: "Read" }),
        ],
      },
      {
        content: [
          permissionPart({ request_id: "a", title: "Bash", decision: "allow-once" }),
          permissionPart({ request_id: "c", title: "Read", decision: "canceled" }),
        ],
      },
    ];

    expect(derivePendingPermissions(messages).map(request => request.requestId)).toEqual(["b"]);
    expect([...deriveDecidedPermissionRequestIds(messages)]).toEqual(["a"]);
    expect(derivePendingPermissions(messages)).toBe(derivePendingPermissions(messages));
  });
});
