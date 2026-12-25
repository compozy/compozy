import { describe, expect, it } from "vitest";

import {
  canEditQueuedPrompt,
  canSteerQueuedPrompt,
  coalescedWakesLabel,
  queueDeliveryLabel,
  operatorQueuedCount,
  queueCapFromInputs,
  queuedPromptOwner,
  queuedPromptsFromInputs,
  withCachedInputs,
} from "../queued-prompt";
import { queuedPromptPreview } from "../queued-prompt-preview";
import type { SessionInputPayload } from "../../types";

// Suite: queue strip read model (UT-101 preview flattening, owner attribution, positions).
// Invariant: every row is the daemon's entry in the daemon's order; the preview is one
// safe line derived from the text; attribution derives from the daemon's owner pair.
// Boundary IN: `GET …/prompt/queue` payloads. Boundary OUT: SessionQueueStrip props.
describe("queued prompt read model", () => {
  it("Should flatten headings, lists, and quotes to one safe preview line (UT-101)", () => {
    expect(queuedPromptPreview("# Ship it\n\nwith tests")).toEqual({
      kind: "text",
      text: "Ship it",
    });
    expect(queuedPromptPreview("\n\n- [ ] Update the changelog\n- second")).toEqual({
      kind: "text",
      text: "Update the changelog",
    });
    expect(queuedPromptPreview("> quoted first line\r\nsecond")).toEqual({
      kind: "text",
      text: "quoted first line",
    });
    expect(queuedPromptPreview("2) numbered")).toEqual({ kind: "text", text: "numbered" });
    expect(queuedPromptPreview("   \n\t")).toEqual({ kind: "text", text: "Queued message" });
    expect(queuedPromptPreview("###")).toEqual({ kind: "text", text: "Queued message" });
  });

  it("Should read a leading fence as code with the first line inside it", () => {
    expect(queuedPromptPreview("```go\nfunc TestRetry(t *testing.T) {\n```")).toEqual({
      kind: "code",
      text: "func TestRetry(t *testing.T) {",
    });
    expect(queuedPromptPreview("~~~\n\n~~~")).toEqual({ kind: "code", text: "Code block" });
  });

  it("Should attribute only other actors and never the operator to themselves", () => {
    expect(queuedPromptOwner(undefined, undefined)).toBeNull();
    expect(queuedPromptOwner("", "agent_1")).toBeNull();
    expect(queuedPromptOwner("user", "u_1")).toBeNull();
    expect(queuedPromptOwner("agent", " agent_42 ")).toEqual({ id: "agent_42", kind: "agent" });
    expect(queuedPromptOwner("coordinator", "")).toEqual({ id: null, kind: "coordinator" });
  });

  it("Should number rows by the daemon's list order without counting on its own", () => {
    const input = (id: string, status: SessionInputPayload["status"]): SessionInputPayload => ({
      delivery: "after_turn",
      held: false,
      enqueued_at: "2026-09-06T10:00:00Z",
      id,
      mode: "queue",
      queue_generation: 1,
      session_id: "sess-1",
      status,
      text: `${id} text`,
    });
    const rows = queuedPromptsFromInputs(
      [
        input("inq-b", "dispatching"),
        { ...input("inq-a", "queued"), owner_id: "reviewer", owner_kind: "agent" },
      ],
      "ws",
      "sess-1"
    );
    expect(rows.map(row => [row.id, row.position, row.status, row.owner])).toEqual([
      ["inq-b", 1, "dispatching", null],
      ["inq-a", 2, "queued", { id: "reviewer", kind: "agent" }],
    ]);
    expect(queuedPromptsFromInputs(undefined, "ws", "sess-1")).toEqual([]);
  });

  it("Should map a session message's origin to its sender and leave other rows without one (UT-064)", () => {
    const base: SessionInputPayload = {
      delivery: "after_turn",
      held: false,
      enqueued_at: "2026-10-09T22:30:12Z",
      id: "inp-41aa",
      mode: "queue",
      queue_generation: 1,
      session_id: "sess-c03f",
      status: "queued",
      text: "Is the retry budget per request or per job?",
    };
    const origin = {
      kind: "session",
      session_id: "sess-7f3a",
      workspace_id: "ws",
      agent_name: "claude",
      title_at_send: "Refactor billing",
      hop: 1,
      notify_on_complete: true,
      reply_watch_id: "rw-6e2d81a0",
    };
    const [sent, own] = queuedPromptsFromInputs(
      [
        { ...base, origin },
        { ...base, id: "inp-41ab" },
      ],
      "ws",
      "sess-c03f"
    );
    expect(sent?.sender).toMatchObject({
      sessionId: "sess-7f3a",
      agentName: "claude",
      titleAtSend: "Refactor billing",
    });
    expect(sent?.owner).toBeNull();
    expect(canEditQueuedPrompt(sent!)).toBe(false);
    expect(canSteerQueuedPrompt(sent!)).toBe(true);
    expect(canSteerQueuedPrompt({ ...sent!, held: true })).toBe(false);
    expect(own).not.toHaveProperty("sender");
  });

  it("Should keep identical text editable only on operator input and preserve daemon order", () => {
    const text = "[swarm sw_billing] Updates for the lead";
    const base: SessionInputPayload = {
      delivery: "after_turn",
      held: false,
      enqueued_at: "2026-10-09T22:30:12Z",
      id: "human",
      mode: "queue",
      queue_generation: 1,
      session_id: "sess-current",
      status: "queued",
      text,
    };
    const rows = queuedPromptsFromInputs(
      [
        base,
        { ...base, id: "notice", origin: { kind: "extension", provenance: "extension:swarm" } },
        {
          ...base,
          id: "future",
          origin: { kind: "unknown", session_id: "", workspace_id: "", hop: 0 },
        },
        { ...base, id: "wake", synthetic_kind: "subagent_wake" },
        {
          ...base,
          id: "component",
          origin: {
            kind: "component",
            provenance: "component:ext.billing",
            title_at_send: "Release review",
          },
        },
      ],
      "ws",
      base.session_id
    );
    expect(rows.map(row => [row.id, canEditQueuedPrompt(row), canSteerQueuedPrompt(row)])).toEqual([
      ["human", true, true],
      ["notice", false, false],
      ["future", false, false],
      ["wake", false, false],
      ["component", false, true],
    ]);
    expect(rows[1]?.owner).toEqual({ kind: "extension", id: "Swarm" });
    expect(rows[4]?.componentTitle).toBe("Release review");
    expect(operatorQueuedCount(rows)).toBe(2);
    const [operator] = queuedPromptsFromInputs(
      [{ ...base, origin: { kind: "operator", hop: 0, session_id: "", workspace_id: "" } }],
      "ws",
      base.session_id
    );
    expect(canEditQueuedPrompt(operator!)).toBe(true);
  });

  it("Should show only the user's words of a message that waits after a move", () => {
    const text = [
      "<compozy-environment-change>",
      "This session moved from MacBook to devbox.",
      "Working directory: /srv/project",
      "</compozy-environment-change>",
      "",
      "Run the e2e suite.",
    ].join("\n");
    expect(queuedPromptPreview(text)).toEqual({ kind: "text", text: "Run the e2e suite." });
    const [row] = queuedPromptsFromInputs(
      [
        {
          delivery: "after_turn",
          held: false,
          enqueued_at: "2026-10-09T22:30:12Z",
          id: "arrival",
          mode: "queue",
          queue_generation: 1,
          session_id: "sess-current",
          status: "queued",
          text,
        },
      ],
      "ws",
      "sess-current"
    );
    // The agent still needs the notice, and an edit would replace it.
    expect(row?.text).toBe(text);
    expect([canEditQueuedPrompt(row!), canSteerQueuedPrompt(row!)]).toEqual([false, true]);
  });

  it("Should not offer another promotion while a steer awaits the current tool", () => {
    const row = {
      id: "steer",
      text: "Continue",
      mode: "steer",
      owner: null,
      position: 1,
      steerDelivery: "pending_boundary" as const,
    };
    expect(canSteerQueuedPrompt(row)).toBe(false);
    expect(queueDeliveryLabel(row)).toBe("Waiting for the current tool");
    expect(queueDeliveryLabel({ ...row, status: "dispatching" })).toBeNull();
  });

  it("Should count only operator rows against the cap and label merged wakes", () => {
    const input = (overrides: Record<string, unknown>) =>
      ({ id: "row", status: "queued", text: "text", ...overrides }) as SessionInputPayload;
    const prompts = queuedPromptsFromInputs(
      [input({ owner_kind: "synthetic", coalesced_wakes: 12 }), input({ id: "operator" })],
      "ws",
      "sess"
    );
    expect(operatorQueuedCount(prompts)).toBe(1);
    expect(prompts[0].coalescedWakes).toBe(12);
    expect(coalescedWakesLabel(12)).toBe("12 monitors fired");
    expect(coalescedWakesLabel(1)).toBe("1 monitor fired");
    expect(coalescedWakesLabel(3, "en", "session_child")).toBe("3 child session updates");
  });

  it("Should read the cap only from the daemon's queue summary and never invent one", () => {
    expect(queueCapFromInputs(undefined)).toBeNull();
    expect(queueCapFromInputs({ inputs: [] })).toBeNull();
    expect(queueCapFromInputs({ inputs: [], queue: null })).toBeNull();
    expect(queueCapFromInputs({ inputs: [], queue: { cap: 0, entries: 0 } })).toBeNull();
    expect(queueCapFromInputs({ inputs: [], queue: { cap: 10, entries: 3 } })).toBe(10);
  });

  it("Should keep the daemon's queue summary across list-only cache writes", () => {
    const summary = { cap: 10, entries: 2 };
    expect(withCachedInputs({ inputs: [], queue: summary }, [])).toEqual({
      inputs: [],
      queue: summary,
    });
    // A response that predates the summary stays without one — nothing is fabricated.
    expect(withCachedInputs({ inputs: [] }, [])).toEqual({ inputs: [] });
    expect(withCachedInputs(undefined, [])).toEqual({ inputs: [] });
  });

  it("Should keep a held app entry in the operator cap without allowing edit or steer", () => {
    // The public queue does not carry AppIngress. A budget hold has no bearing on ownership.
    const entry: SessionInputPayload = {
      id: "app",
      session_id: "sess-main",
      mode: "queue",
      status: "queued",
      delivery: "after_turn",
      queue_generation: 1,
      enqueued_at: "2026-11-03T04:00:00Z",
      text: "Prepare the billing report.",
      held: true,
      held_reason: "daily_budget",
    };
    const rows = queuedPromptsFromInputs(
      [
        entry,
        { ...entry, id: "monitor", synthetic_kind: "monitor" },
        { ...entry, id: "notice", origin: { kind: "extension", provenance: "extension:swarm" } },
        { ...entry, id: "coalesced", coalesced_wakes: 2 },
      ],
      "ws",
      entry.session_id
    );
    expect(rows[0]).toMatchObject({ owner: null, held: true, heldReason: "daily_budget" });
    expect(rows.map(row => row.owner?.kind)).toEqual([
      undefined,
      "synthetic",
      "extension",
      "synthetic",
    ]);
    expect(operatorQueuedCount(rows)).toBe(1);
    expect(rows.some(canEditQueuedPrompt)).toBe(false);
    expect(rows.some(canSteerQueuedPrompt)).toBe(false);
    const [wake] = queuedPromptsFromInputs(
      [
        {
          ...entry,
          synthetic_kind: "monitor",
          held_reason: "provider_limit",
          held_until: "2026-11-03T09:00:00Z",
        },
      ],
      "ws",
      entry.session_id
    );
    expect(wake).toMatchObject({
      heldReason: "provider_limit",
      heldUntil: "2026-11-03T09:00:00Z",
    });
    const released = { ...rows[0]!, held: false };
    expect(canEditQueuedPrompt(released)).toBe(true);
    expect(canSteerQueuedPrompt(released)).toBe(true);
    expect(operatorQueuedCount([released])).toBe(1);
  });

  it("Should mark a row held only when the daemon says so (UT-080)", () => {
    const base: SessionInputPayload = {
      delivery: "after_turn",
      enqueued_at: "2026-11-03T04:00:00Z",
      id: "inp-held",
      mode: "queue",
      owner_kind: "agent",
      owner_id: "triage",
      queue_generation: 1,
      session_id: "sess-main",
      status: "queued",
      text: "Deploy 412 failed.",
      held: false,
    };
    const [held, plain] = queuedPromptsFromInputs(
      [
        { ...base, held: true },
        { ...base, id: "inp-plain" },
      ],
      "ws",
      "sess-main"
    );
    expect(held?.held).toBe(true);
    expect(plain?.held).toBeUndefined();
  });
});
