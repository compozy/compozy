// Suite: idempotent prompt send (UT-063, Business Rule 23)
// Invariant: the idempotency key and message ID are minted once at the tap and every retry
// reuses both.
// Boundary IN: prompt send model and request body.
// Boundary OUT: the prompt HTTP call.

import { describe, expect, it } from "vitest";

import {
  canSendPrompt,
  createPromptSend,
  failPromptSend,
  promptSendBody,
  retryPromptSend,
  settlePromptSend,
  type SendPromptResult,
} from "../prompt-send";

function idSequence() {
  let next = 0;
  return () => `id-${++next}`;
}

function result(overrides: Partial<SendPromptResult>): SendPromptResult {
  return {
    delivery: "accepted",
    idempotency_key: "id-2",
    message_id: "id-1",
    queue_position: 0,
    replayed: false,
    status: "accepted",
    ...overrides,
  };
}

describe("prompt send", () => {
  it("UT-063: Should reuse the first idempotency_key and message_id on retry", () => {
    const createId = idSequence();
    const first = createPromptSend({ text: "continue" }, createId);
    const retried = retryPromptSend(failPromptSend(first));

    expect(retried).toMatchObject({ messageId: "id-1", idempotencyKey: "id-2", attempts: 2 });
    expect(promptSendBody(retried)).toEqual(promptSendBody(first));
    expect(promptSendBody(retried)).toEqual({
      message: "continue",
      message_id: "id-1",
      idempotency_key: "id-2",
    });
  });

  it.each(["queue", "steer", "interrupt"] as const)(
    "Should send the chosen mode %s on the first attempt and on a retry",
    mode => {
      const send = createPromptSend({ text: "next", mode }, idSequence());

      expect(promptSendBody(send)).toMatchObject({ mode });
      expect(promptSendBody(retryPromptSend(failPromptSend(send)))).toMatchObject({ mode });
    }
  );

  it("Should show a queued prompt with its position and ignore another send's result", () => {
    const send = createPromptSend({ text: "next" }, idSequence());

    expect(
      settlePromptSend(send, result({ disposition: "queued", queue_position: 2 }))
    ).toMatchObject({ status: "queued", queuePosition: 2 });
    expect(settlePromptSend(send, result({ disposition: "direct", replayed: true }))).toMatchObject(
      {
        status: "sent",
        queuePosition: null,
      }
    );
    expect(settlePromptSend(send, result({ idempotency_key: "other" }))).toBe(send);
  });

  it("Should settle a side command, whose result has no message ID", () => {
    const send = createPromptSend({ text: "/side why?" }, idSequence());

    expect(
      settlePromptSend(send, result({ message_id: "", status: "side_opened", delivery: "none" }))
    ).toMatchObject({ status: "sent", queuePosition: null });
  });

  it("Should allow send with text or an image only (US-014.EC-2)", () => {
    expect(canSendPrompt("   ")).toBe(false);
    expect(canSendPrompt("", [{}])).toBe(true);
    expect(canSendPrompt("hi")).toBe(true);
  });
});
