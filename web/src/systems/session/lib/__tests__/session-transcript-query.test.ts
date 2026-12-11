import { describe, expect, it } from "vitest";

import {
  applyTranscriptDelta,
  flattenTranscriptEntries,
  flattenTranscriptMessages,
  reconcileAdmittedPrompt,
  type SessionTranscriptData,
} from "../session-transcript-query";
import { toReadonlyThreadMessages } from "@/systems/session/lib/session-thread-repository";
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
  // Invariant: admission reconciliation preserves pagination/cursor continuity
  // and cannot cross a history reset. Owner: transcript cache; canonical suite: this file.
  it("keeps the cursor and older entries while rejecting stale admission reads", () => {
    const old = message("old", [{ type: "text", text: "Earlier answer" }]);
    const data = transcriptData([old]);
    data.pages[0]!.limit = 1;
    const input: SessionMessage = {
      id: "input",
      role: "user",
      parts: [{ type: "text", text: "@file" }],
    };
    const response = {
      ...data.pages[0]!,
      max_sequence: 3,
      entries: [
        { message: input, sequence: 2, start_sequence: 2 },
        {
          message: message("live", [{ type: "text", text: "Partial" }]),
          sequence: 3,
          start_sequence: 3,
        },
      ],
    };
    const admitted = reconcileAdmittedPrompt(data, response, "input");
    expect(flattenTranscriptMessages(admitted)).toEqual([old, input]);
    expect(admitted?.pages[0]?.cursor).toBe(1);
    expect(admitted?.pages[0]?.entries).toHaveLength(1);
    expect(admitted?.pages).toHaveLength(2);
    expect(reconcileAdmittedPrompt(data, { ...response, epoch: 2 }, "input")).toBe(data);
    expect(reconcileAdmittedPrompt(data, { ...response, generation: 2 }, "input")).toBe(data);
    expect(reconcileAdmittedPrompt(data, response, "other-input")).toBe(data);
  });

  // Invariant: live deltas merge by start sequence (highest sequence wins, a
  // tie takes the delta, stale entries never apply) into one ascending list,
  // and a no-op delta keeps the held entries array. Owner: transcript cache;
  // canonical suite: this file.
  it("Should merge streamed deltas by start sequence without reordering loaded history", () => {
    const entry = (start: number, sequence: number, text: string) => ({
      message: message(`m${start}`, [{ type: "text", text }]),
      sequence,
      start_sequence: start,
    });
    const data = transcriptData([]);
    const head = data.pages[0]!;
    head.entries = [entry(1, 1, "a"), entry(2, 2, "b"), entry(4, 4, "d")];
    head.cursor = 4;
    head.max_sequence = 4;
    const fence = {
      cursor: 7,
      epoch: 1,
      generation: 1,
      max_sequence: 7,
      has_more: false,
      session_id: "chat",
    };
    const positions = (value: SessionTranscriptData) =>
      flattenTranscriptEntries(value).map(item => [item.start_sequence, item.sequence]);

    const merged = applyTranscriptDelta(
      data,
      { ...fence, entries: [entry(2, 1, "stale"), entry(3, 5, "c"), entry(4, 6, "d2")] },
      7
    );
    expect(positions(merged)).toEqual([
      [1, 1],
      [2, 2],
      [3, 5],
      [4, 6],
    ]);
    expect(merged.pages[0]!.cursor).toBe(7);

    const stale = applyTranscriptDelta(merged, { ...fence, entries: [entry(4, 5, "old")] }, 7);
    expect(stale.pages[0]!.entries).toBe(merged.pages[0]!.entries);

    const unordered = applyTranscriptDelta(
      merged,
      { ...fence, entries: [entry(6, 8, "f"), entry(5, 7, "e")] },
      8
    );
    expect(positions(unordered).map(([start]) => start)).toEqual([1, 2, 3, 4, 5, 6]);

    // The prefix can itself be unsorted after a refetch. An append must still
    // deduplicate earlier starts, and the incoming entry wins a sequence tie.
    const repeated = entry(4, 6, "new content at the same sequence");
    const repaired = applyTranscriptDelta(
      {
        ...data,
        pages: [
          {
            ...head,
            entries: [head.entries[1]!, head.entries[0]!, ...head.entries, entry(4, 6, "previous")],
          },
        ],
      },
      { ...fence, entries: [repeated, entry(5, 7, "e")] },
      7
    );
    expect(positions(repaired)).toEqual([
      [1, 1],
      [2, 2],
      [4, 6],
      [5, 7],
    ]);
    expect(flattenTranscriptEntries(repaired)[2]).toBe(repeated);

    const paged = applyTranscriptDelta(
      { ...unordered, pages: [{ ...unordered.pages[0]!, limit: 2 }] },
      { ...fence, entries: [entry(7, 9, "g")] },
      9
    );
    expect(paged.pages.map(page => page.entries.length)).toEqual([2, 2, 2, 1]);
    expect(positions(paged).map(([start]) => start)).toEqual([1, 2, 3, 4, 5, 6, 7]);
    const overlapping: SessionTranscriptData = {
      pages: [
        paged.pages[0]!,
        { ...paged.pages[1]!, entries: [entry(3, 5, "c"), entry(6, 9, "f2")] },
      ],
      pageParams: [undefined, undefined],
    };
    expect(positions(overlapping)).toEqual([
      [3, 5],
      [6, 9],
      [7, 9],
    ]);
  });

  // Invariant: immutable replacements, reordered history, and another session's
  // projection cannot change a view already held by a transcript consumer.
  // Owning layer: thread projection; canonical suite: transcript presentation.
  it("Should isolate held thread views when messages are replaced, removed, or reordered", () => {
    const first = message("first", [{ type: "text", text: "First answer" }]);
    const second = message("second", [{ type: "text", text: "Streaming answer" }]);
    const initial = toReadonlyThreadMessages([first, second]);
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
    expect(flattenTranscriptMessages(transcriptData([mixed, marker]))).toEqual([
      { ...mixed, parts: [text] },
      marker,
    ]);
    expect(flattenTranscriptMessages(transcriptData([mixed]))).toEqual([mixed]);
    const replacement = message("mixed", [text]);
    expect(flattenTranscriptMessages(transcriptData([replacement, marker]))).toEqual([
      replacement,
      marker,
    ]);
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
