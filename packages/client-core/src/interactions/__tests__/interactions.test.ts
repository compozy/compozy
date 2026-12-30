// Suite: needs-you queue, interaction cards, and outcome mapping (UT-064–UT-067)
// Invariant: the queue orders pending requests oldest first across online computers; cards keep
// the agent's choices and free-text rule; late answers map to the resolver named by resolved_by.
// Boundary IN: pure models over PendingInteractionPayload and the answer/read responses.
// Boundary OUT: HTTP calls to the computer and the cloud device list.

import { describe, expect, it } from "vitest";

import {
  permissionCardModel,
  permissionFieldLabel,
  permissionDecisionBody,
  questionAnswerBody,
  questionCardModel,
  questionSetBody,
  type ClarificationPending,
} from "../interaction-cards";
import { permissionDecisionOptions } from "../../messages/permission-parts";
import { reachQuestion } from "../../messages/reach-question";
import {
  interactionAnswerState,
  interactionReadState,
  interactionStateForRefusal,
  type InteractionResolver,
} from "../interaction-outcome";
import { buildNeedsYouQueue } from "../needs-you-queue";
import {
  blockingQuestionPending,
  pendingInteractionPermission,
  pendingInteractions,
  type PendingInteraction,
} from "../pending-interactions";

function interaction(
  overrides: Partial<PendingInteraction> & Pick<PendingInteraction, "kind">
): PendingInteraction {
  return {
    session_id: "sess-1",
    interaction_id: "int-1",
    provider_request_id: "req-1",
    status: "pending",
    created_at: "2026-12-12T10:00:00Z",
    ...overrides,
  };
}

describe("buildNeedsYouQueue", () => {
  it("UT-064: Should order requests by creation time ascending across computers", () => {
    const queue = buildNeedsYouQueue([
      {
        computer: { id: "cmp_a", name: "devbox", status: "online" },
        interactions: [
          interaction({
            kind: "permission",
            interaction_id: "a-2",
            created_at: "2026-12-12T10:00:30Z",
          }),
          interaction({
            kind: "clarify",
            interaction_id: "a-1",
            created_at: "2026-12-12T10:00:10Z",
          }),
          interaction({ kind: "permission", interaction_id: "a-done", status: "resolved" }),
        ],
      },
      {
        computer: { id: "cmp_b", name: "studio", status: "online" },
        interactions: [
          interaction({
            kind: "permission",
            interaction_id: "b-1",
            status: "orphaned",
            created_at: "2026-12-12T10:00:20Z",
          }),
        ],
        sessions: new Map([["sess-1", { id: "sess-1", name: "Release" }]]),
      },
    ]);

    expect(queue.items.map(item => [item.computerName, item.interaction.interaction_id])).toEqual([
      ["devbox", "a-1"],
      ["studio", "b-1"],
      ["devbox", "a-2"],
    ]);
    expect(queue.items[1]?.session).toEqual({ id: "sess-1", name: "Release" });
    expect(queue.count).toBe(3);
  });

  it("Should hide the items of an offline computer and name it (US-017.EC-2)", () => {
    const queue = buildNeedsYouQueue([
      {
        computer: { id: "cmp_a", name: "devbox", status: "offline" },
        interactions: [interaction({ kind: "permission" })],
      },
    ]);

    expect(queue.items).toEqual([]);
    expect(queue.offlineComputers).toEqual([{ id: "cmp_a", name: "devbox" }]);
    expect(queue.count).toBe(0);
  });
});

describe("pendingInteractions", () => {
  it("Should read orphaned as pending and skip settled rows", () => {
    const rows = [
      interaction({ kind: "permission", interaction_id: "p" }),
      interaction({ kind: "permission", interaction_id: "o", status: "orphaned" }),
      interaction({ kind: "permission", interaction_id: "r", status: "resolved" }),
    ];
    expect(
      pendingInteractions({ pending_interactions: rows }).map(row => row.interaction_id)
    ).toEqual(["p", "o"]);
  });

  it("Should report a waiting question as blocking unless the agent asked it as nonblocking", () => {
    const sessionWith = (rows: PendingInteraction[]) => ({ pending_interactions: rows });
    expect(blockingQuestionPending(sessionWith([interaction({ kind: "clarify" })]))).toBe(true);
    expect(
      blockingQuestionPending(sessionWith([interaction({ kind: "clarify", mode: "blocking" })]))
    ).toBe(true);
    expect(
      blockingQuestionPending(sessionWith([interaction({ kind: "clarify", mode: "nonblocking" })]))
    ).toBe(false);
    expect(
      blockingQuestionPending(sessionWith([interaction({ kind: "clarify", status: "resolved" })]))
    ).toBe(false);
    expect(blockingQuestionPending(sessionWith([interaction({ kind: "permission" })]))).toBe(false);
  });
});

describe("pendingInteractionPermission", () => {
  it("Should lead with the title that names the place of a reach question", () => {
    const ask = interaction({
      kind: "permission",
      title: "coder wants to work in ws_web",
      tool_id: "compozy__terminal_open",
      decisions: ["allow-once", "allow-session", "reject-always"],
    });
    expect(pendingInteractionPermission(ask).toolName).toBe("coder wants to work in ws_web");
    expect(
      pendingInteractionPermission({ ...ask, decisions: ["allow-once", "reject-once"] }).toolName
    ).toBe("compozy__terminal_open");
  });

  it("Should carry the named place and the action of a reach question", () => {
    const ask = interaction({
      kind: "permission",
      title: "coder wants to work in ws_web",
      tool_id: "compozy__terminal_exec",
      decisions: ["allow-once", "allow-session", "reject-always"],
      agent: "coder",
      place: {
        label: "computer cmp_studio in workspace ws_web",
        computer_id: "cmp_studio",
        computer_name: "Mac Studio",
        workspace_id: "ws_web",
        workspace_name: "storefront",
        all_profiles: "true",
      },
      action: { command: "git", args: ["status"] },
      action_complete: true,
    });
    expect(reachQuestion(pendingInteractionPermission(ask))).toMatchObject({
      agent: "coder",
      place: {
        computerId: "cmp_studio",
        computerName: "Mac Studio",
        workspaceId: "ws_web",
        workspaceName: "storefront",
        sessionId: null,
        allProjects: true,
      },
      action: { toolName: "compozy__terminal_exec", toolInput: ask.action },
    });
  });

  it("Should carry the input and the file of an ordinary request", () => {
    const request = pendingInteractionPermission(
      interaction({
        kind: "permission",
        decisions: ["allow-once", "reject-once"],
        action: { command: "make build" },
        action_complete: true,
        resource: "Makefile",
      })
    );
    expect(request).toMatchObject({ toolInput: { command: "make build" }, resource: "Makefile" });
    expect(request.incomplete).toBeUndefined();
    expect(permissionDecisionOptions(request)).toEqual(["allow-once", "reject-once"]);
  });

  it.each<[string, Partial<PendingInteraction>, string[]]>([
    ["a cut action", { action: { risk: "ordinary" }, action_hidden_fields: ["env"] }, ["env"]],
    ["a row from an older computer", {}, []],
    ["the mark of an unknown cut", { action: { truncated: true } }, []],
    [
      "an unknown place",
      { place: undefined, action: { command: "ls" }, action_complete: true },
      [],
    ],
  ])("Should allow nothing from %s", (_name, overrides, hiddenFields) => {
    const request = pendingInteractionPermission(
      interaction({
        kind: "permission",
        tool_id: "compozy__terminal_exec",
        decisions: ["allow-once", "allow-session", "reject-always"],
        place: { label: "computer cmp_studio", computer_id: "cmp_studio" },
        ...overrides,
      })
    );
    const asked = reachQuestion(request)?.action ?? request;
    expect(asked.incomplete).toEqual({ hiddenFields });
    expect(permissionDecisionOptions(asked)).toEqual(["reject-always"]);
  });
});

describe("permissionFieldLabel", () => {
  it.each([
    ["subject", "Subject"],
    ["reply_to", "Reply to"],
    ["senderName", "Sender name"],
    ["message-id", "Message id"],
    ["/draft/ref~1id", "/draft/ref~1id"],
    ["mail.subject", "mail.subject"],
  ])("Should show %s as %s", (key, label) => {
    expect(permissionFieldLabel(key)).toBe(label);
  });
});

describe("permissionCardModel", () => {
  it("UT-065: Should keep the agent's choice order and mark destructive choices", () => {
    const card = permissionCardModel(
      interaction({
        kind: "permission",
        provider_request_id: "perm-1",
        turn_id: "turn-1",
        tool_id: "bash",
        title: "Run rm -rf build",
        action: { command: "rm -rf build" },
        action_complete: true,
        decisions: ["reject-once", "allow-once", "allow-always", "allow-once", " "],
      })
    );

    expect(card.choices).toEqual([
      { decision: "reject-once", destructive: true },
      { decision: "allow-once", destructive: false },
      { decision: "allow-always", destructive: false },
    ]);
    expect(card.title).toBe("Run rm -rf build");
    expect(permissionDecisionBody(card, "allow-once")).toEqual({
      request_id: "perm-1",
      turn_id: "turn-1",
      decision: "allow-once",
    });
  });

  it("Should show the exact command of the same request only (US-018.AC-1)", () => {
    const ask = interaction({ kind: "permission", provider_request_id: "perm-1" });
    const request = {
      requestId: "perm-1",
      toolName: "bash",
      toolInput: { command: "rm -rf build/" },
      action: "",
      resource: "",
    };

    expect(permissionCardModel(ask, request).subject).toBe("rm -rf build/");
    expect(permissionCardModel(ask, { ...request, requestId: "perm-2" }).subject).toBeNull();
    expect(permissionCardModel(ask).subject).toBeNull();
  });

  it("Should offer only denials until the transcript has the same request", () => {
    const ask = interaction({
      kind: "permission",
      provider_request_id: "perm-1",
      turn_id: "turn-2",
      decisions: ["allow-once", "allow-always", "reject-once"],
      action: { command: "deploy" },
      action_hidden_fields: ["env"],
    });
    const request = {
      requestId: "perm-1",
      turnId: "turn-2",
      toolName: "bash",
      toolInput: { command: "deploy", env: { STAGE: "production" } },
      action: "",
      resource: "",
    };
    const choices = (card: ReturnType<typeof permissionCardModel>) =>
      card.choices.map(({ decision }) => decision);

    const waiting = permissionCardModel(ask);
    expect(choices(waiting)).toEqual(["reject-once"]);
    expect(waiting.incomplete).toEqual({ hiddenFields: ["env"] });
    expect(choices(permissionCardModel(ask, { ...request, turnId: "turn-1" }))).toEqual([
      "reject-once",
    ]);

    const loaded = permissionCardModel(ask, request);
    expect(choices(loaded)).toEqual(["allow-once", "allow-always", "reject-once"]);
    expect(loaded.incomplete).toBeNull();
  });

  it("Should offer the four ACP decisions when the agent advertises none", () => {
    const card = permissionCardModel(interaction({ kind: "permission", action_complete: true }));
    expect(card.choices.map(choice => [choice.decision, choice.destructive])).toEqual([
      ["allow-once", false],
      ["allow-always", false],
      ["reject-once", true],
      ["reject-always", true],
    ]);
  });
});

describe("questionCardModel", () => {
  it("Should submit ordered groups and reject missing, duplicate and out-of-range choices", () => {
    const multiple = {
      question: "Where?",
      choices: ["A", "B", "C"],
      multiple: true,
      choices_only: true,
    };
    const single = { question: "Branch?" };
    const source = { session_id: "session", questions: [single, multiple] };
    expect(questionSetBody(source, [{ text: " main " }, { choiceIndices: [2, 0] }])).toEqual({
      answers: [{ text: "main" }, { choice_indices: [0, 2] }],
    });
    expect(questionSetBody({ ...source, questions: [single] }, [{ text: "main" }])).toEqual({
      answers: [{ text: "main" }],
    });
    expect(
      questionSetBody({ ...multiple, session_id: "session" }, [{ choiceIndices: [0] }])
    ).toEqual({ choice_indices: [0] });
    expect(questionSetBody(source, [{ text: "main" }])).toBeNull();
    for (const answer of [
      { text: "one" },
      { choiceIndex: 0 },
      { choiceIndices: [1, 1] },
      { choiceIndices: [] },
      { choiceIndices: [3] },
    ]) {
      expect(questionSetBody(source, [{ text: "main" }, answer])).toBeNull();
    }
  });
  it("UT-067: Should enable free text only when the request allows it", () => {
    const choicesOnly = questionCardModel(
      interaction({
        kind: "clarify",
        title: "Pick a branch",
        choices: ["main", "dev"],
        choices_only: true,
      })
    );
    expect(choicesOnly.allowsFreeText).toBe(false);
    expect(questionAnswerBody(choicesOnly, { text: "release" })).toBeNull();
    expect(questionAnswerBody(choicesOnly, { choiceIndex: 1 })).toEqual({ choice_index: 1 });
    expect(questionAnswerBody(choicesOnly, { choiceIndex: 5 })).toBeNull();

    const openChoices = questionCardModel(
      interaction({ kind: "clarify", title: "Pick a branch", choices: ["main"], recommended: 0 })
    );
    expect(openChoices.allowsFreeText).toBe(true);
    expect(openChoices.choices).toEqual([
      { index: 0, label: "main", description: null, recommended: true },
    ]);
    expect(questionAnswerBody(openChoices, { text: "  release " })).toEqual({ text: "release" });

    const freeText = questionCardModel(interaction({ kind: "clarify", title: "Why?" }));
    expect(freeText.allowsFreeText).toBe(true);
    expect(freeText.question).toBe("Why?");
  });

  it("Should leave a questions batch to the computer, even with one question", () => {
    const questionnaire = questionCardModel(
      interaction({ kind: "clarify", questions: [{ question: "One?" }, { question: "Two?" }] })
    );
    expect(questionnaire.answerableOnPhone).toBe(false);
    expect(questionAnswerBody(questionnaire, { text: "yes" })).toBeNull();

    const single = questionCardModel(
      interaction({ kind: "clarify", questions: [{ question: "Which?", choices: ["a", "b"] }] })
    );
    expect(single).toMatchObject({ question: "Which?", answerableOnPhone: false });
    expect(single.choices.map(choice => choice.label)).toEqual(["a", "b"]);
    expect(questionAnswerBody(single, { choiceIndex: 0 })).toBeNull();
  });

  it("Should answer a multi-select question with text only, and only when it allows text", () => {
    const pending = interaction({ kind: "clarify", title: "Which files?", choices: ["a", "b"] });
    const clarification = {
      request_id: "req-1",
      session_id: "sess-1",
      question: "Which files?",
      choices: ["a", "b"],
      multiple: true,
    } as ClarificationPending;

    const open = questionCardModel(pending, clarification);
    expect(open).toMatchObject({
      allowsChoice: false,
      allowsFreeText: true,
      answerableOnPhone: true,
    });
    expect(questionAnswerBody(open, { choiceIndex: 0 })).toBeNull();
    expect(questionAnswerBody(open, { text: "both" })).toEqual({ text: "both" });

    const closed = questionCardModel({ ...pending, choices_only: true }, clarification);
    expect(closed.answerableOnPhone).toBe(false);
    expect(questionAnswerBody(closed, { text: "both" })).toBeNull();

    const other = questionCardModel(pending, { ...clarification, request_id: "req-2" });
    expect(other.allowsChoice).toBe(true);
  });
});

describe("interaction outcome", () => {
  const devices = new Map([["dev_01", "iPhone 17 Pro"]]);
  const deviceNameOf = (id: string) => devices.get(id);
  const late = (resolvedBy: string) =>
    interactionAnswerState(
      {
        outcome: "already-resolved",
        decision: "allow-once",
        resolved_decision: "reject-once",
        resolved_by: resolvedBy,
        resolved_at: "2026-12-12T18:07:10Z",
      },
      { deviceNameOf }
    );
  const answeredFirstBy = (resolvedBy: InteractionResolver) => ({
    kind: "already-answered",
    decision: "reject-once",
    resolvedBy,
    resolvedAt: "2026-12-12T18:07:10Z",
  });

  it("UT-066: Should map an already-resolved 200 by resolved_by", () => {
    expect(late("device:dev_01")).toEqual(
      answeredFirstBy({ kind: "device", deviceId: "dev_01", deviceName: "iPhone 17 Pro" })
    );
    expect(late("device:dev_unknown")).toEqual(
      answeredFirstBy({ kind: "device", deviceId: "dev_unknown", deviceName: null })
    );
    expect(late("operator")).toEqual(answeredFirstBy({ kind: "computer" }));
    expect(late("operator:control")).toEqual(answeredFirstBy({ kind: "computer" }));
    expect(late("session:sess-7")).toEqual(answeredFirstBy({ kind: "agent", sessionId: "sess-7" }));
    expect(late("system")).toEqual({ kind: "expired" });
  });

  it("UT-066: Should keep the winning decision on an already-resolved answer", () => {
    expect(
      interactionAnswerState({
        outcome: "already-resolved",
        decision: "allow-once",
        resolved_decision: "reject-once",
        resolved_by: "operator",
        resolved_at: "2026-12-12T18:07:10Z",
      })
    ).toEqual({
      kind: "already-answered",
      decision: "reject-once",
      resolvedBy: { kind: "computer" },
      resolvedAt: "2026-12-12T18:07:10Z",
    });
    expect(
      interactionAnswerState({
        outcome: "applied",
        decision: "allow-once",
        resolved_by: "device:dev_01",
      })
    ).toMatchObject({ kind: "answered", decision: "allow-once" });
  });

  it("UT-066: Should read a win by this device as its own answer on a retry", () => {
    expect(
      interactionAnswerState(
        {
          outcome: "already-resolved",
          resolved_answer: "main",
          resolved_by: "device:dev_01",
        },
        { selfDeviceId: "dev_01", deviceNameOf }
      )
    ).toMatchObject({ kind: "answered", decision: "main" });
  });

  it("Should not read a full queue as an answer", () => {
    const state = interactionAnswerState({ outcome: "queue-full", decision: "allow-once" });
    expect(state).toEqual({ kind: "queue-full" });
  });

  it("Should read interaction_not_found as no longer available and leave other refusals", () => {
    const state = interactionStateForRefusal({ status: 404, code: "interaction_not_found" });
    expect(state).toEqual({ kind: "unavailable" });
    expect(interactionStateForRefusal({ status: 503, code: "access_unconfirmed" })).toBeNull();
  });

  it("UT-066: Should map interaction reads: orphaned to pending, timed_out and canceled to their states", () => {
    expect(interactionReadState({ status: "orphaned" })).toEqual({ kind: "pending" });
    expect(interactionReadState({ status: "pending" })).toEqual({ kind: "pending" });
    expect(interactionReadState({ status: "timed_out" })).toEqual({ kind: "expired" });
    expect(interactionReadState({ status: "canceled" })).toEqual({ kind: "canceled" });
    expect(
      interactionReadState(
        { status: "resolved", decision: "allow-once", resolved_by: "device:dev_01" },
        { selfDeviceId: "dev_01", deviceNameOf }
      )
    ).toMatchObject({ kind: "answered", decision: "allow-once" });
    expect(
      interactionReadState(
        { status: "resolved", decision: "allow-once", resolved_by: "device:dev_01" },
        { selfDeviceId: "dev_02", deviceNameOf }
      )
    ).toMatchObject({
      kind: "already-answered",
      decision: "allow-once",
      resolvedBy: { kind: "device", deviceName: "iPhone 17 Pro" },
    });
    expect(
      interactionReadState({ status: "resolved", answer: "main", resolved_by: "operator" })
    ).toMatchObject({ kind: "already-answered", decision: "main" });
    expect(interactionReadState({ status: "resolved", resolved_by: "system" })).toEqual({
      kind: "expired",
    });
  });
});
