import { applyTranscriptDelta } from "@compozy/client-core";
import { isOperatorPrompt } from "@compozy/client-core/transcript";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_tools";
import { swarmAndOperatorTranscript } from "../../mocks/session-message-transcripts";
import { extensionMessageSource } from "../extension-message-source";
import { describe, expect, it } from "vitest";

import { flattenTranscriptMessages, type SessionTranscriptData } from "../session-transcript-query";
import { shareTranscriptData } from "../session-transcript-sharing";
import {
  threadMessagesForTranscript,
  toReadonlyThreadMessages,
  toThreadMessageLikes,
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

  // Invariant: a stream frame replaces the live message, and a part that it did not change keeps
  // its converted form. Owning layer: thread projection; canonical suite: this file.
  it("Should keep the converted parts that a stream frame did not change", () => {
    const live = (answer: string) =>
      message("turn-a", [
        {
          type: "tool-Read",
          toolCallId: "call-1",
          state: "output-available",
          input: { file_path: "main.go" },
          output: { content: "package main" },
        },
        {
          type: "data-compozy-event",
          data: {
            type: "transcript_marker.created",
            turn_id: "turn-a",
            timestamp: "2026-07-07T12:00:00Z",
            raw: { kind: "transcript_marker.prompt_steered", summary: "Steered" },
          },
        },
        { type: "text", text: answer },
      ] as unknown as NonNullable<SessionMessage["parts"]>);
    const before = transcriptData([live("First")]);
    const frame = applyTranscriptDelta(
      before,
      {
        cursor: 2,
        entries: [{ message: live("First words"), sequence: 2, start_sequence: 1 }],
        epoch: 1,
        generation: 1,
        has_more: false,
        max_sequence: 2,
        session_id: "sess-live",
      },
      2
    );
    const after = shareTranscriptData(before, frame) as SessionTranscriptData;

    const held = toThreadMessageLikes(flattenTranscriptMessages(before))[0]!.content;
    const next = toThreadMessageLikes(flattenTranscriptMessages(after))[0]!.content;
    expect(next[0]).toBe(held[0]);
    expect(next[1]).toBe(held[1]);
    expect(next[2]).toMatchObject({ type: "text", text: "First words" });
  });

  it("Should reuse an omitted tool when the stream adds text, but isolate its entry and generation", () => {
    const tool = {
      type: "tool-Read",
      toolCallId: "call-1",
      state: "output-available",
      input: { file_path: "main.go" },
      details: {
        omitted: true,
        outcome: "content",
        bytes: 8192,
        expandable: true,
        updated_sequence: 2,
      },
    } as unknown as SessionMessage["parts"][number];
    const prompt = {
      ...message("prompt", [{ type: "text", text: "Read main.go" }]),
      role: "user" as const,
    };
    const first = transcriptData([prompt, message("turn-a", [tool])]);
    const frame = applyTranscriptDelta(
      first,
      {
        cursor: 3,
        entries: [
          {
            message: message("turn-a", [tool, { type: "text", text: "The file contains" }]),
            sequence: 3,
            start_sequence: 2,
          },
        ],
        epoch: 1,
        generation: 1,
        has_more: false,
        max_sequence: 3,
        session_id: "sess-live",
      },
      3
    );
    const initial = flattenTranscriptMessages(first);
    const next = flattenTranscriptMessages(frame);
    expect(initial[0]).toBe(prompt);
    expect(next[0]).toBe(prompt);
    const held = toThreadMessageLikes(initial)[1]!.content[0];
    expect(held).toMatchObject({
      toolRevision: { entryId: "turn-a", epoch: 1, generation: 1, sequence: 2 },
    });
    expect(toThreadMessageLikes(next)[1]!.content[0]).toBe(held);
    const changed = transcriptData([prompt, message("turn-b", [tool])]);
    const newEntry = toThreadMessageLikes(flattenTranscriptMessages(changed))[1]!.content[0];
    expect(newEntry).toMatchObject({ toolRevision: { entryId: "turn-b", generation: 1 } });
    const reset = { ...changed, pages: [{ ...changed.pages[0]!, generation: 2 }] };
    const newGeneration = toThreadMessageLikes(flattenTranscriptMessages(reset))[1]!.content[0];
    expect(newGeneration).toMatchObject({ toolRevision: { entryId: "turn-b", generation: 2 } });
    expect(held).toMatchObject({ toolRevision: { entryId: "turn-a", generation: 1 } });
  });

  it("Should give an unchanged call the turn and the time that a later frame brings", () => {
    const call = {
      type: "tool-Read",
      toolCallId: "call-1",
      state: "input-available",
      input: {},
    };
    const recorded = {
      type: "data-compozy-event",
      data: {
        type: "tool_call",
        turn_id: "turn-a",
        tool_call_id: "call-1",
        timestamp: "2026-07-07T12:00:00Z",
      },
    };
    const convert = (parts: readonly unknown[]) =>
      toThreadMessageLikes([
        message("turn-a", parts as unknown as NonNullable<SessionMessage["parts"]>),
      ])[0]!.content[0];

    expect(convert([call])).not.toHaveProperty("turnId");
    expect(convert([call, recorded])).toMatchObject({
      turnId: "turn-a",
      timestamp: "2026-07-07T12:00:00Z",
    });
  });

  it("Should state a failure without a text in the language of the reader", () => {
    const failed = message("failed", [
      { type: "tool-Read", toolCallId: "call-1", state: "output-error", input: {} },
    ] as unknown as NonNullable<SessionMessage["parts"]>);
    const data = transcriptData([failed]);
    const expectFailure = (locale: Locale) =>
      expect(threadMessagesForTranscript(data, locale)[0]!.content[0]).toMatchObject({
        result: { error: m.transcript_tools_tool_execution_failed({}, { locale }) },
      });

    expectFailure("en");
    expectFailure("pt-BR");
    expectFailure("en");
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

  it("Should keep the provider_failure marker when the error of the turn started a quota wait", () => {
    const refusal = message("refusal", [
      {
        type: "data-compozy-event",
        data: {
          type: "error",
          turn_id: "turn-quota",
          error: "HTTP 429 rate limit exceeded",
          provider_error: {
            code: "provider_rate_limited",
            provider: "codex",
            next_action: "wait",
            guidance: "wait for quota",
            occurrence_count: 1,
            first_seen_at: "2026-12-30T14:00:00Z",
            last_seen_at: "2026-12-30T14:00:00Z",
            quota_wait: true,
          },
        },
      },
    ]);
    const marker = message("marker", [
      {
        type: "data-compozy-event",
        data: {
          type: "transcript_marker.created",
          turn_id: "turn-quota",
          title: "transcript_marker.provider_failure",
          text: "HTTP 429 rate limit exceeded",
        },
      },
    ]);

    expect(flattenTranscriptMessages(transcriptData([refusal, marker]))).toEqual([marker]);
    expect(flattenTranscriptMessages(transcriptData([refusal]))).toEqual([refusal]);
  });
});
