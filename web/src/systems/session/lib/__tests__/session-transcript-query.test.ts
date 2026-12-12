import { swarmAndOperatorTranscript } from "../../mocks/session-message-transcripts";
import { extensionMessageSource, isOperatorPrompt } from "../session-message-payload";
import { describe, expect, it } from "vitest";

import {
  applyTranscriptDelta,
  applyTranscriptSnapshot,
  flattenTranscriptEntries,
  flattenTranscriptMessages,
  reconcileAdmittedPrompt,
  transcriptPageFromResponse,
  type SessionTranscriptData,
} from "../session-transcript-query";
import {
  threadMessagesForTranscript,
  toReadonlyThreadMessages,
} from "@/systems/session/lib/session-thread-repository";
import type { SessionMessage, SessionTranscriptPage } from "../../types";

function message(id: string, parts: NonNullable<SessionMessage["parts"]>): SessionMessage {
  return { id, role: "assistant", parts };
}

function entry(start: number, sequence: number, text: string) {
  return {
    message: message(`m${start}`, [{ type: "text", text }]),
    sequence,
    start_sequence: start,
  };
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

  it("preserves history and aligns page parameters when a tail revision advances the cursor", () => {
    const older = { ...transcriptData([entry(1, 1, "older").message]).pages[0]!, limit: 1 };
    const head = {
      ...older,
      cursor: 2,
      entries: [entry(2, 2, "draft")],
      has_older: true,
      max_sequence: 2,
      next_before_sequence: 2,
    };
    const single = { pages: [head], pageParams: [undefined] };
    const loaded = {
      pages: [head, older],
      pageParams: [undefined, { beforeSequence: 2, epoch: 1, generation: 1 }],
    };
    const before = structuredClone([single, loaded]);
    const revision = entry(2, 3, "completed");
    const delta = {
      cursor: 3,
      entries: [revision],
      epoch: 1,
      generation: 1,
      has_more: false,
      max_sequence: 3,
      session_id: "chat",
    };
    const revise = (data: SessionTranscriptData) => applyTranscriptDelta(data, delta, 4);

    const current = revise(single);
    expect(current.pages).toEqual([{ ...head, cursor: 4, entries: [revision], max_sequence: 3 }]);
    expect(current.pageParams).toStrictEqual([undefined]);
    const paged = revise(loaded);
    expect(paged.pages).toEqual([current.pages[0], older]);
    expect(paged.pages[1]).toBe(older);
    expect(paged.pageParams).toStrictEqual(loaded.pageParams);

    const short = revise({ ...loaded, pageParams: single.pageParams });
    const long = revise({ ...single, pageParams: loaded.pageParams });
    expect(short.pageParams).toStrictEqual([undefined, undefined]);
    expect(long.pageParams).toStrictEqual([undefined]);
    expect([single, loaded]).toStrictEqual(before);
  });

  it("orders HTTP history before a stale single delta and replaces it on reset", () => {
    const data = transcriptData([]);
    const first = entry(1, 1, "first");
    const latest = entry(2, 7, "latest");
    const response = { ...data.pages[0]!, entries: [latest, first], max_sequence: 7 };
    const head = transcriptPageFromResponse(response);
    expect(head.entries).toEqual([first, latest]);
    expect(response.entries).toEqual([latest, first]);
    const delta = { ...head, session_id: "chat", entries: [entry(2, 6, "stale")], has_more: false };
    const streamed = applyTranscriptDelta({ ...data, pages: [head] }, delta, 9);
    expect(streamed.pages[0]!.entries).toBe(head.entries);
    expect(streamed.pages[0]!.cursor).toBe(9);
    const raw = applyTranscriptDelta({ ...data, pages: [response] }, delta, 9);
    expect(flattenTranscriptEntries(raw)).toEqual([first, latest]);

    const zero = entry(0, 0, "legacy");
    const reset = applyTranscriptSnapshot(
      streamed,
      {
        ...head,
        generation: 2,
        session_id: "chat",
        reset: true,
        entries: [first, zero],
        max_sequence: 1,
      },
      2
    );
    expect(flattenTranscriptEntries(reset)).toEqual([zero, first]);
    expect(reset.pages[0]).toMatchObject({ cursor: 2, generation: 2, max_sequence: 1 });
  });

  it.each([undefined, NaN, Infinity, -1, 1.5, "2", null])(
    "keeps distinct valid rows across malformed HTTP and stream positions (%s)",
    invalid => {
      const data = transcriptData([]);
      const valid = entry(2, 7, "valid");
      const next = entry(4, 8, "next");
      const malformed = { ...entry(3, 9, "legacy"), start_sequence: invalid } as typeof valid;
      const invalidUpdate = { ...entry(2, 10, "bad revision"), sequence: invalid } as typeof valid;
      const page = transcriptPageFromResponse({ ...data.pages[0]!, entries: [valid, next] });
      const delta = { ...page, session_id: "chat", has_more: false };
      const result = applyTranscriptDelta(
        { ...data, pages: [page] },
        {
          ...delta,
          entries: [entry(1, 1, "first"), malformed],
        },
        9
      );
      expect(flattenTranscriptEntries(result)).toEqual([
        entry(1, 1, "first"),
        valid,
        next,
        malformed,
      ]);
      const stale = applyTranscriptDelta(
        { ...data, pages: [{ ...page, entries: [valid] }] },
        { ...delta, entries: [invalidUpdate] },
        10
      );
      expect(flattenTranscriptEntries(stale)).toEqual([valid]);
      const repaired = transcriptPageFromResponse({
        ...page,
        entries: [malformed, invalidUpdate, next, valid],
      });
      expect(repaired.entries).toEqual([valid, next, malformed]);
    }
  );

  it("keeps distinct legacy messages across overlapping pages until a positioned row arrives", () => {
    const page = transcriptData([]).pages[0]!;
    const legacy = (id: string) =>
      ({
        message: message(id, [{ type: "text", text: id }]),
      }) as SessionTranscriptPage["entries"][number];
    const first = legacy("a");
    const second = legacy("b");
    const latest = entry(2, 7, "latest");
    const history = {
      pages: [
        { ...page, entries: [latest, first, second] },
        { ...page, entries: [entry(2, 6, "stale"), legacy("m2"), first] },
      ],
      pageParams: [undefined, undefined],
    };
    expect(flattenTranscriptEntries(history)).toEqual([latest, first, second]);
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
