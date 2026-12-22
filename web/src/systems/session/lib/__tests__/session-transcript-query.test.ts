import { applyTranscriptDelta } from "@compozy/client-core";
import { swarmAndOperatorTranscript } from "../../mocks/session-message-transcripts";
import { extensionMessageSource, isOperatorPrompt } from "../session-message-payload";
import { describe, expect, it } from "vitest";

import { flattenTranscriptMessages, type SessionTranscriptData } from "../session-transcript-query";
import {
  threadMessagesForTranscript,
  toReadonlyThreadMessages,
} from "@/systems/session/lib/session-thread-repository";
import type { SessionMessage, SessionTranscriptPage } from "../../types";

function message(id: string, parts: NonNullable<SessionMessage["parts"]>): SessionMessage {
  return { id, role: "assistant", parts };
}

function transcriptData(messages: SessionMessage[]): SessionTranscriptData {
  const entries = messages.map((item, index) => ({
    message: item,
    sequence: index + 1,
    start_sequence: index + 1,
  }));
  const page: SessionTranscriptPage = {
    cursor: entries.length,
    entries,
    epoch: 1,
    generation: 1,
    has_older: false,
    limit: 200,
    max_sequence: entries.length,
  };
  return { pages: [page], pageParams: [undefined] };
}

describe("session transcript presentation", () => {
  it("Should preserve origin across repeated deltas and restore without merging identical assistant turns", () => {
    const sameAnswer = (id: string) => message(id, [{ type: "text", text: "Acknowledged." }]);
    const restored = transcriptData([
      ...swarmAndOperatorTranscript,
      sameAnswer("turn-a"),
      sameAnswer("turn-b"),
    ]);
    const page = restored.pages[0]!;
    const delta = { ...page, session_id: "sess-lead", has_more: false, cursor: page.max_sequence };
    const first = applyTranscriptDelta(transcriptData([]), delta, page.max_sequence);
    const repeated = applyTranscriptDelta(first, delta, page.max_sequence);
    for (const data of [restored, repeated]) {
      const messages = toReadonlyThreadMessages(flattenTranscriptMessages(data));
      expect(messages.map(item => item.id)).toEqual(page.entries.map(entry => entry.message.id));
      const inputs = messages.filter(item => item.role === "user");
      expect(inputs.map(item => extensionMessageSource(item.metadata))).toEqual(["Swarm", null]);
      expect(inputs.map(item => isOperatorPrompt(item.metadata))).toEqual([false, true]);
    }
  });

  // Invariant: immutable replacements, reordered history, and another session's
  // projection cannot change a view already held by a transcript consumer.
  // Owning layer: thread projection; canonical suite: transcript presentation.
  it("Should isolate held thread views when messages are replaced, removed, or reordered", () => {
    const first = message("first", [{ type: "text", text: "First answer" }]);
    const second = message("second", [{ type: "text", text: "Streaming answer" }]);
    const initial = toReadonlyThreadMessages([first, second]);
    expect(threadMessagesForTranscript(transcriptData([first, second]))).toBe(initial);
    const replacement = message("second", [{ type: "text", text: "Completed answer" }]);
    const completed = toReadonlyThreadMessages([first, replacement]);
    const removed = toReadonlyThreadMessages([first]);
    const reordered = toReadonlyThreadMessages([replacement, first]);
    toReadonlyThreadMessages([message("other-session", [{ type: "text", text: "Unrelated" }])]);

    const view = (messages: ReturnType<typeof toReadonlyThreadMessages>) =>
      messages.map(({ id, content }) => ({ id, content }));
    const text = (id: string, value: string) => ({
      id,
      content: [expect.objectContaining({ type: "text", text: value })],
    });
    expect(view(initial)).toEqual([
      text("first", "First answer"),
      text("second", "Streaming answer"),
    ]);
    expect(view(completed)).toEqual([
      text("first", "First answer"),
      text("second", "Completed answer"),
    ]);
    expect(view(removed)).toEqual([text("first", "First answer")]);
    expect(view(reordered)).toEqual([
      text("second", "Completed answer"),
      text("first", "First answer"),
    ]);
    expect(view(toReadonlyThreadMessages([first, second]))).toEqual(view(initial));
    expect(toReadonlyThreadMessages([first, second])).toBe(initial);
    expect(toReadonlyThreadMessages([first])).toBe(removed);
    expect(toReadonlyThreadMessages([replacement, first])).toBe(reordered);
    const other = message("first", [{ type: "text", text: "Another session" }]);
    const otherView = threadMessagesForTranscript(transcriptData([other, second]));
    expect(otherView[0]).not.toBe(initial[0]);
    expect(otherView[1]).toBe(initial[1]);
    expect(threadMessagesForTranscript(transcriptData([first, second]))).toBe(initial);
    expect(toReadonlyThreadMessages([other, second])).toBe(otherView);
  });

  // Invariant: provider failure precedence is recomputed across the current
  // page set, including mixed prose, replaced parts, and removed diagnostics.
  // Owning layer: transcript projection; canonical suite: this file.
  it("Should reproject mixed failure content after immutable replacement and history removal", () => {
    const raw = {
      type: "data-compozy-event" as const,
      turnId: "turn-a",
      data: { type: "error", turn_id: "ignored", error: "disconnected" },
    };
    const text = { type: "text" as const, text: "Keep the useful answer" };
    const mixed = message("mixed", [text, raw]);
    const marker = message("marker", [
      {
        type: "data-compozy-event",
        data: {
          type: "transcript_marker.created",
          turn_id: "turn-a",
          marker: { kind: "transcript_marker.provider_failure" },
        },
      },
    ]);
    const data = transcriptData([mixed, marker]);
    const held = threadMessagesForTranscript(data);
    expect(threadMessagesForTranscript(data)).toBe(held);
    expect(flattenTranscriptMessages(data)).toEqual([{ ...mixed, parts: [text] }, marker]);
    const removed = transcriptData([mixed]);
    expect(flattenTranscriptMessages(removed)).toEqual([mixed]);
    expect(threadMessagesForTranscript(removed)[0]!.content).toHaveLength(2);
    const replacement = message("mixed", [{ ...text, text: "Revised answer" }]);
    const revised = transcriptData([replacement, marker]);
    expect(flattenTranscriptMessages(revised)).toEqual([replacement, marker]);
    const updated = threadMessagesForTranscript(revised);
    expect(updated[0]!.content).toEqual([expect.objectContaining({ text: "Revised answer" })]);
    expect(updated[1]).toBe(held[1]);
    expect(threadMessagesForTranscript(data)).toBe(held);
    expect(held.map(item => item.id)).toEqual(["mixed", "marker"]);
    expect(held[0]!.content).toEqual([expect.objectContaining(text)]);
    expect(flattenTranscriptMessages(transcriptData([]))).toEqual([]);
  });

  it("Should show one durable provider failure across separate transcript messages", () => {
    const rawError = message("error", [
      {
        type: "data-compozy-event",
        data: {
          type: "error",
          turn_id: "turn-failed",
          error: "peer disconnected before response",
        },
      },
    ]);
    const marker = message("marker", [
      {
        type: "data-compozy-event",
        data: {
          type: "transcript_marker.created",
          turn_id: "turn-failed",
          title: "transcript_marker.provider_failure",
          text: "peer disconnected before response",
        },
      },
    ]);

    expect(flattenTranscriptMessages(transcriptData([rawError, marker]))).toEqual([marker]);
    expect(flattenTranscriptMessages(transcriptData([rawError]))).toEqual([rawError]);
  });

  it("Should keep the actionable provider error over the redundant provider_failure marker", () => {
    const providerError = message("error", [
      {
        type: "data-compozy-event",
        data: {
          type: "error",
          turn_id: "turn-auth",
          error: "provider authentication required",
          failure: { kind: "prompt_failure", summary: "provider authentication required" },
          provider_error: {
            code: "provider_auth_required",
            provider: "claude-code",
            next_action: "login",
            guidance: "run provider auth login for this provider",
            occurrence_count: 1,
            first_seen_at: "2026-09-05T14:02:00Z",
            last_seen_at: "2026-09-05T14:02:00Z",
          },
        },
      },
    ]);
    const marker = message("marker", [
      {
        type: "data-compozy-event",
        data: {
          type: "transcript_marker.created",
          turn_id: "turn-auth",
          title: "transcript_marker.provider_failure",
          text: "provider authentication required",
        },
      },
    ]);
    const otherTurnMarker = message("marker-other", [
      {
        type: "data-compozy-event",
        data: {
          type: "transcript_marker.created",
          turn_id: "turn-other",
          title: "transcript_marker.provider_failure",
          text: "peer disconnected before response",
        },
      },
    ]);

    expect(
      flattenTranscriptMessages(transcriptData([providerError, marker, otherTurnMarker]))
    ).toEqual([providerError, otherTurnMarker]);
    expect(flattenTranscriptMessages(transcriptData([providerError]))).toEqual([providerError]);
  });
});
