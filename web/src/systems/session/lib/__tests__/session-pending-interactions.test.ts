import { permissionOccurrenceKey } from "../session-pending-interactions";
// Suite: session-pending-interactions
// Invariant: the needs-you reason quotes the newest pending interaction, prefers
// a permission over a later question, and rewrites only terminal actions with
// dedicated approval copy.
// Owning layer: unit (systems/session/lib)
import { describe, expect, it } from "vitest";

import { sessionRuntime } from "../../mocks/fixtures";
import type {
  SessionInteractionRecord,
  SessionPayload,
  SessionPendingInteraction,
} from "../../types";
import { earlierQuestionTurn } from "../earlier-questions";
import {
  credentialAttentionLabel,
  expiredInteractionsByRequest,
  interactionExpiredByRestart,
  pendingInteractionReason,
  permissionDecisionActor,
  resolvedInteractionsByRequest,
} from "../session-pending-interactions";
import { sessionPermissionDefaults } from "@/systems/session/mocks/fixtures";

function interaction(
  overrides: Partial<SessionPendingInteraction> & Pick<SessionPendingInteraction, "kind">
): SessionPendingInteraction {
  return {
    session_id: "sess-1",
    interaction_id: "int-1",
    provider_request_id: "req-1",
    status: "pending",
    created_at: "2026-07-20T12:00:00Z",
    ...overrides,
  };
}

function sessionWith(rows: SessionPendingInteraction[]): SessionPayload {
  return {
    board_column: "done",
    pull_request: null,
    pull_request_lookup: null,
    supervision: null,
    profile_id: "00000000000000000000000000",
    profile_name: "default",
    scope: "workspace",
    ...sessionPermissionDefaults,
    effective_workspace_access: "",
    id: "sess-1",
    name: "Review",
    agent_name: "coder",
    runtime: sessionRuntime("claude"),
    workspace_id: "ws-1",
    state: "active",
    type: "user",
    badge: "waiting-for-auth",
    attachable: true,
    archived_at: null,
    available_commands: [],
    pending_interactions: rows,
    created_at: "2026-07-20T12:00:00Z",
    updated_at: "2026-07-20T12:01:00Z",
  };
}

describe("pendingInteractionReason", () => {
  it("Should rewrite a terminal tool-id title as a plain ask", () => {
    expect(
      pendingInteractionReason(
        sessionWith([
          interaction({
            kind: "permission",
            title: "Terminal Exec",
            tool_id: "compozy__terminal_exec",
          }),
        ])
      )
    ).toBe("wants to run");
  });

  it("Should keep the title of a reach question, which names the place", () => {
    const title = "coder wants to work in ws-2";
    expect(
      pendingInteractionReason(
        sessionWith([
          interaction({
            kind: "permission",
            title,
            tool_id: "compozy__terminal_exec",
            decisions: ["allow-once", "allow-session", "reject-always"],
          }),
        ])
      )
    ).toBe(title);
  });

  it("Should name the place of a reach question when the daemon sends the names", () => {
    const reach = interaction({
      kind: "permission",
      title: "coder wants to work in computer cmp-1 in workspace ws-2",
      decisions: ["allow-once", "allow-session", "reject-always"],
      agent: "coder",
      place: {
        label: "computer cmp-1 in workspace ws-2",
        computer_id: "cmp-1",
        computer_name: "Mac Studio",
        workspace_id: "ws-2",
        workspace_name: "storefront",
      },
    });
    expect(pendingInteractionReason(sessionWith([reach]), "en")).toBe(
      "coder wants to work in Mac Studio · storefront"
    );
    expect(pendingInteractionReason(sessionWith([reach]), "pt-BR")).toBe(
      "coder quer trabalhar em Mac Studio · storefront"
    );
  });

  it("Should say in each language that a reach question covers every project", () => {
    const reach = interaction({
      kind: "permission",
      title: "coder wants to work in all projects",
      decisions: ["allow-once", "allow-session", "reject-always"],
      agent: "coder",
      place: { label: "all projects", all_profiles: "true" },
    });
    expect(pendingInteractionReason(sessionWith([reach]), "en")).toBe(
      "coder wants to work in All projects"
    );
    expect(pendingInteractionReason(sessionWith([reach]), "pt-BR")).toBe(
      "coder quer trabalhar em Todos os projetos"
    );
  });

  it("Should leave a human pending title untouched", () => {
    expect(
      pendingInteractionReason(
        sessionWith([
          interaction({
            kind: "clarify",
            title: "Should I drop the legacy column?",
          }),
        ])
      )
    ).toBe("Should I drop the legacy column?");
  });

  it("Should prefer a pending permission over a later question", () => {
    expect(
      pendingInteractionReason(
        sessionWith([
          interaction({
            session_id: "sess-1",
            interaction_id: "int-q",
            kind: "clarify",
            title: "Should I drop the legacy column?",
          }),
          interaction({
            session_id: "sess-1",
            interaction_id: "int-p",
            kind: "permission",
            title: "Terminal Write",
            tool_id: "compozy__terminal_write",
          }),
        ])
      )
    ).toBe("Terminal Write");
  });

  it("Should return null when nothing is pending", () => {
    expect(pendingInteractionReason(sessionWith([]))).toBeNull();
  });
});

// Invariant: a question asked as nonblocking never becomes the needs-you reason.
describe("pendingInteractionReason with optional questions", () => {
  it("Should keep optional questions out of the needs-you reason", () => {
    const optional = interaction({ kind: "clarify", title: "Which branch?", mode: "nonblocking" });
    expect(pendingInteractionReason(sessionWith([optional]))).toBeNull();
  });
});

// Invariant: a password that waits for an approval names itself, after a permission and before a
// question, as the badge of the session does.
describe("pendingInteractionReason with a password request", () => {
  const waiting = (interactions: SessionPendingInteraction[]) => ({
    ...sessionWith(interactions),
    pending_credential_count: 1,
  });

  it("Should name the password approval before a question", () => {
    const text = "Waiting for a password approval";
    const question = interaction({ kind: "clarify", title: "Which branch?" });
    expect(pendingInteractionReason(waiting([]))).toBe(text);
    expect(pendingInteractionReason(waiting([question]))).toBe(text);
    expect(credentialAttentionLabel(waiting([]), "waiting-for-auth", "en")).toBe(text);
  });

  it("Should let a permission speak first", () => {
    const permission = interaction({ kind: "permission", title: "Edit files" });
    expect(pendingInteractionReason(waiting([permission]))).toBe("Edit files");
    expect(credentialAttentionLabel(waiting([permission]), "waiting-for-auth", "en")).toBeNull();
    expect(credentialAttentionLabel(sessionWith([]), "waiting-for-auth", "en")).toBeNull();
  });
});

describe("expiredInteractionsByRequest", () => {
  function record(overrides: Partial<SessionInteractionRecord>): SessionInteractionRecord {
    return {
      session_id: "sess-1",
      interaction_id: "int-1",
      kind: "permission",
      provider_request_id: "req-1",
      status: "canceled",
      created_at: "2026-09-05T10:00:00Z",
      resolution: "failed-by-restart",
      resolved_by: "system",
      ...overrides,
    };
  }

  it("Should key canceled and timed-out permissions by the occurrence the transcript carries", () => {
    const restartExpired = record({});
    const rows = [
      restartExpired,
      record({ interaction_id: "int-2", provider_request_id: "req-2", status: "resolved" }),
      record({ interaction_id: "int-3", provider_request_id: "req-3", status: "timed_out" }),
      record({ interaction_id: "int-4", provider_request_id: "req-4", status: "pending" }),
      record({ interaction_id: "int-5", provider_request_id: "  " }),
    ];

    const expired = expiredInteractionsByRequest(rows);

    expect(expired.size).toBe(2);
    expect(
      expired.get(
        permissionOccurrenceKey({ requestId: "req-3", timestamp: "2026-09-05T10:00:00Z" })
      )?.status
    ).toBe("timed_out");
    expect(
      expired.get(
        permissionOccurrenceKey({ requestId: "req-1", timestamp: "2026-09-05T10:00:00Z" })
      )
    ).toBe(restartExpired);
  });

  it("Should key only resolved rows by the provider request id for attribution", () => {
    const decided = record({
      status: "resolved",
      resolution: "reject-once",
      resolved_by: "timeout",
    });
    const rows = [
      decided,
      record({ interaction_id: "int-2", provider_request_id: "req-2" }),
      record({ interaction_id: "int-3", provider_request_id: "req-3", status: "timed_out" }),
      record({ interaction_id: "int-4", provider_request_id: " ", status: "resolved" }),
    ];

    const resolved = resolvedInteractionsByRequest(rows);

    expect([...resolved.keys()]).toEqual(["req-1"]);
    expect(resolved.get("req-1")).toBe(decided);
  });

  it("Should never let a resolved clarification sharing the request id overwrite the permission", () => {
    const permission = record({
      session_id: "sess-1",
      interaction_id: "int-perm",
      status: "resolved",
      resolution: "reject-once",
      resolved_by: "timeout",
    });
    const clarification = record({
      session_id: "sess-1",
      interaction_id: "int-clar",
      kind: "clarify",
      status: "resolved",
      resolution: "Fast",
      resolved_by: "operator",
    });

    expect(resolvedInteractionsByRequest([permission, clarification]).get("req-1")).toBe(
      permission
    );
    expect(resolvedInteractionsByRequest([clarification, permission]).get("req-1")).toBe(
      permission
    );
    expect(resolvedInteractionsByRequest([clarification]).has("req-1")).toBe(false);
  });

  it("Should read the daemon's resolved_by actor without inventing one", () => {
    const resolved = (resolvedBy: string, status = "resolved") =>
      permissionDecisionActor(
        record({ status, resolution: "reject-once", resolved_by: resolvedBy })
      );

    expect(resolved("operator")).toBe("you");
    expect(resolved("operator:control")).toBe("you");
    expect(resolved("agent_session:sess-reviewer")).toBe("agent");
    expect(resolved("timeout")).toBe("timeout");
    expect(resolved("provider")).toBe("runtime");
    expect(resolved("system")).toBe("runtime");
    expect(resolved("")).toBe("unknown");
    expect(resolved("bridge:acme")).toBe("unknown");
    expect(resolved("operator", "canceled")).toBe("unknown");
    expect(permissionDecisionActor(undefined)).toBe("unknown");
    expect(resolved("repeat_denied")).toBe("repeat");
    expect(resolved("rule")).toBe("rule");
    expect(resolved("policy")).toBe("policy");
  });

  it("Should prefer the decision's own actor over a row that shares its request id", () => {
    const earlier = record({
      status: "resolved",
      resolution: "reject-once",
      resolved_by: "operator",
    });
    expect(permissionDecisionActor(earlier, "repeat_denied")).toBe("repeat");
    expect(permissionDecisionActor(earlier, "timeout")).toBe("timeout");
    expect(permissionDecisionActor(earlier, "")).toBe("you");
  });

  it("Should attribute a canceled row to the restart only when the daemon says so", () => {
    expect(interactionExpiredByRestart(record({}))).toBe(true);
    expect(
      interactionExpiredByRestart(record({ kind: "clarify", resolution: "", resolved_by: "" }))
    ).toBe(false);
    expect(interactionExpiredByRestart(record({ status: "resolved" }))).toBe(false);
  });
});

// Invariant: an open question from before a restart names the interrupted turn, also when an
// earlier version stored the ID of the request in place of the turn.
describe("earlierQuestionTurn", () => {
  it.each([
    ["the stored turn", "turn-asked", "turn-asked"],
    ["the interrupted turn for an older record", "clarify:req-1", "turn-cut"],
    ["the interrupted turn for a record without a turn", undefined, "turn-cut"],
  ])("Should give %s", (_, turnId, expected) => {
    const session = sessionWith([
      interaction({ kind: "clarify", status: "orphaned", turn_id: turnId }),
    ]);
    session.restart = { state: "continuing", can_continue: false, turn_id: "turn-cut" };
    expect(earlierQuestionTurn(session)).toBe(expected);
  });

  it("Should give no turn while the question is live", () => {
    const session = sessionWith([interaction({ kind: "clarify", turn_id: "turn-asked" })]);
    session.restart = { state: "idle", can_continue: false, turn_id: "turn-cut" };
    expect(earlierQuestionTurn(session)).toBeUndefined();
  });
});
