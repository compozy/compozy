import { ComputerApiError } from "@/data/api-error";
import { agentMessage, fixtureTranscript, textPart } from "@/data/fixture-transcripts";
import type { QueuedInput, TranscriptMessagePart } from "@/data/sessions";

import { contextPercent } from "../context-usage";
import { isQueueFull, queuedFacts, queuedPreviewText, queuedPrompt } from "../queued-prompts";
import {
  isFinalRefusal,
  refusalFeedback,
  sendFeedback,
  sendFeedbackText,
  sendModeChoices,
} from "../send-feedback";
import { openCommands } from "../slash-commands";

describe("contextPercent", () => {
  const usage = (used: number, change: object = {}) =>
    ({
      type: "data-compozy-event",
      data: { type: "usage", usage: { context_used: used, context_size: 200_000 } },
      ...change,
    }) as TranscriptMessagePart;
  const compaction = {
    type: "data-compozy-compaction",
    data: {
      kind: "compaction",
      compaction_id: "cmp_1",
      status: "completed",
      started_at: "2026-12-01T10:00:00Z",
    },
  } as TranscriptMessagePart;
  const read = (...parts: TranscriptMessagePart[]) =>
    contextPercent(fixtureTranscript([agentMessage("msg_1", parts)]));

  it("Should use the last report of the session's own agent", () => {
    const subagent = usage(190_000, { parentToolCallId: "call_1" });
    expect(read(usage(20_000), usage(76_000), textPart("Done."), subagent)).toBe(38);
  });

  it("Should show nothing without a report or after a compaction", () => {
    expect(read(textPart("Done."))).toBeNull();
    expect(read(usage(190_000), compaction)).toBeNull();
    expect(read(compaction, usage(10_000))).toBe(5);
  });
});

describe("openCommands", () => {
  const commands = [
    { name: "code-review", description: "Review the current diff" },
    { name: "context", description: "Show what fills the context" },
    { name: "/review", description: "Look at a pull request" },
  ];
  const names = (text: string) => openCommands(commands, text).map(({ name }) => name);

  it("Should list the names that start with the text first", () => {
    expect(names("/")).toHaveLength(3);
    expect(names("/review")).toEqual(["/review", "code-review"]);
    expect(names("/CON")).toEqual(["context"]);
  });

  it("Should close for a complete command, its arguments, and other text", () => {
    expect(names("/context")).toEqual([]);
    expect(names("/review 42")).toEqual([]);
    expect(names("see /review")).toEqual([]);
    expect(names("/zzz")).toEqual([]);
  });
});

describe("queued prompts", () => {
  const input = (change: Partial<QueuedInput>) =>
    queuedPrompt({ id: "input_1", text: "Continue", ...change } as QueuedInput);

  it.each([
    ["\n## Fix the totals\nmore", { preview: "Fix the totals", code: false }],
    ["```sql\nSELECT 1\n```", { preview: "SELECT 1", code: true }],
    ["> quoted\n\ntext", { preview: "quoted", code: false }],
  ])("Should show one line of %j", (text, expected) => {
    expect(input({ text })).toMatchObject(expected);
  });

  it("Should show the user's words of a message that waits after a move, and keep its notice", () => {
    const text =
      "<compozy-environment-change>\nThis session moved from MacBook to devbox.\n</compozy-environment-change>\n\nRun the e2e suite.";
    const waiting = input({ text, status: "queued" });
    expect(waiting).toMatchObject({ text, preview: "Run the e2e suite." });
    expect(waiting.actions).toEqual(["steer", "remove"]);
  });

  it("Should count only the user's own messages against the cap", () => {
    const queued = [
      input({}),
      input({ synthetic_kind: "monitor", coalesced_wakes: 2 }),
      input({ synthetic_kind: "session_child", coalesced_wakes: 3 }),
    ];
    expect(queued.map(({ source }) => source)).toEqual([null, { monitors: 2 }, { children: 3 }]);
    expect(isQueueFull(queued, 2)).toBe(false);
    expect(isQueueFull(queued, 1)).toBe(true);
    expect(isQueueFull(queued, undefined)).toBe(false);
  });

  it("Should count images and monitors in the grammar of the language", () => {
    const facts = (monitors: number, imageCount: number, locale: "en" | "pt-BR") =>
      queuedFacts({ source: { monitors }, imageCount, state: "held" }, locale);
    expect(facts(1, 2, "en")).toEqual(["1 monitor fired", "2 images", "Held until it resumes"]);
    expect(facts(1, 1, "pt-BR").slice(0, 2)).toEqual(["1 monitor acionado", "1 imagem"]);
    expect(facts(3, 2, "pt-BR").slice(0, 2)).toEqual(["3 monitores acionados", "2 imagens"]);
  });

  it("Should name a message without text, and keep the text of the user", () => {
    expect(queuedPreviewText(input({ text: "```\n```" }), "en")).toBe("Code block");
    expect(queuedPreviewText(input({ text: "  " }), "en")).toBe("Queued message");
    expect(queuedPreviewText(input({ text: "Ship it" }), "pt-BR")).toBe("Ship it");
  });

  it.each<[string, Partial<QueuedInput>, string[]]>([
    ["the user's own message", {}, ["edit", "steer", "remove"]],
    ["a message that already steers", { mode: "steer" }, ["edit", "remove"]],
    [
      "a message of another session",
      { origin: { kind: "session", title_at_send: "Checkout" } as QueuedInput["origin"] },
      ["steer", "remove"],
    ],
    ["a held message", { held: true }, ["remove"]],
    ["a message on its way to the agent", { status: "dispatching" }, []],
    ["a monitor", { synthetic_kind: "monitor" }, []],
  ])("Should offer only what the computer accepts for %s", (_name, change, actions) => {
    const queued = input({ status: "queued", mode: "queue", message_id: "msg_1", ...change });
    expect(queued).toMatchObject({ id: "msg_1", entryId: "input_1", actions });
  });
});

describe("send modes", () => {
  it("Should offer only what the computer accepts", () => {
    const modes = (stopping: boolean, queueFull: boolean) =>
      sendModeChoices({ stopping, queueFull });
    expect(modes(false, false)).toEqual(["queue", "steer", "interrupt"]);
    expect(modes(false, true)).toEqual(["steer", "interrupt"]);
    expect(modes(true, false)).toEqual(["queue"]);
    expect(modes(true, true)).toEqual([]);
  });

  it("Should keep a message with its retry when a later attempt can pass", () => {
    const lost = new ComputerApiError({ status: 0, code: "queue_full" });
    const broken = new ComputerApiError({ status: 500, message: "The store is busy." });
    expect(isFinalRefusal(lost)).toBe(false);
    expect(refusalFeedback(lost)).toBeNull();
    expect(isFinalRefusal(broken)).toBe(false);
    expect(refusalFeedback(broken)).toMatchObject({ rest: { text: "The store is busy." } });
  });

  it("Should say the place in the queue, and keep the computer's own reason", () => {
    const queued = sendFeedback({ mode: null }, { disposition: "queued", queue_position: 2 });
    expect(sendFeedbackText(queued!, "en").lead).toBe("Queued #2");
    expect(sendFeedbackText(queued!, "pt-BR").lead).toBe("Na fila, posição 2");
    const refused = refusalFeedback(new ComputerApiError({ status: 500, message: "Disk full." }));
    expect(sendFeedbackText(refused!, "pt-BR").rest).toBe("Disk full.");
  });

  it.each(["provider_not_authenticated", "provider_auth_required"])(
    "Should keep the provider message and translate the sign-in instruction for %s",
    code => {
      const error = new ComputerApiError({
        status: 409,
        code,
        providerError: "Claude is signed out.",
      });
      const feedback = refusalFeedback(error)!;
      expect(sendFeedbackText(feedback, "en", "Studio").rest).toBe(
        "Claude is signed out.\nSign in on Studio."
      );
      expect(sendFeedbackText(feedback, "pt-BR", "Studio").rest).toBe(
        "Claude is signed out.\nFaça login em Studio."
      );
    }
  );

  it("Should ask for another try when the computer refuses without a reason", () => {
    const refused = refusalFeedback(new ComputerApiError({ status: 500 }));
    expect(sendFeedbackText(refused!, "pt-BR").rest).toBe("Tente de novo.");
  });
});
