// Suite: transcript pages (US-013.AC-2, US-013.AC-3, US-013.EC-1)
// Invariant: live frames merge into the loaded pages by entry position, with no duplicate and no
// gap; a frame of another history never merges; a resume names the last applied sequence and its
// history; the synthetic entry of a stop leaves when the session continues.
// Boundary IN: the pure page, frame, and resume-cursor model.
// Boundary OUT: the SSE transport, the HTTP read, and the query cache.

import { describe, expect, it } from "vitest";

import { sessionStreamQuery } from "../stream-cursor";
import { withoutSupersededEntries, type TranscriptEntry } from "../transcript-entries";
import {
  appendSyntheticTranscriptMessage,
  applyTranscriptDelta,
  applyTranscriptSnapshot,
  flattenTranscriptEntries,
  reconcileAdmittedPrompt,
  reconcileRefetchedTranscriptHead,
  transcriptFrameCanApply,
  transcriptPageFromResponse,
  transcriptStreamCursor,
  type TranscriptPage,
  type TranscriptPages,
} from "../transcript-pages";

interface TestMessage {
  id: string;
  role: string;
  parts: { type: "text"; text: string }[];
}

function message(id: string, parts: TestMessage["parts"]): TestMessage {
  return { id, role: "assistant", parts };
}

function entry(start: number, sequence: number, text: string): TranscriptEntry<TestMessage> {
  return {
    message: message(`m${start}`, [{ type: "text", text }]),
    sequence,
    start_sequence: start,
  };
}

function transcriptData(messages: TestMessage[]): TranscriptPages<TestMessage> {
  const entries = messages.map((item, index) => ({
    message: item,
    sequence: index + 1,
    start_sequence: index + 1,
  }));
  const page: TranscriptPage<TestMessage> = {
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

describe("transcript pages", () => {
  // Invariant: admission reconciliation preserves pagination/cursor continuity
  // and cannot cross a history reset. Owner: transcript pages; canonical suite: this file.
  it("keeps the cursor and older entries while rejecting stale admission reads", () => {
    const old = message("old", [{ type: "text", text: "Earlier answer" }]);
    const data = transcriptData([old]);
    data.pages[0]!.limit = 1;
    const input: TestMessage = {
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
    expect(flattenTranscriptEntries(admitted).map(item => item.message)).toEqual([old, input]);
    expect(admitted?.pages[0]?.cursor).toBe(1);
    expect(admitted?.pages[0]?.entries).toHaveLength(1);
    expect(admitted?.pages).toHaveLength(2);
    expect(reconcileAdmittedPrompt(data, { ...response, epoch: 2 }, "input")).toBe(data);
    expect(reconcileAdmittedPrompt(data, { ...response, generation: 2 }, "input")).toBe(data);
    expect(reconcileAdmittedPrompt(data, response, "other-input")).toBe(data);
  });

  // Invariant: live deltas merge by start sequence (highest sequence wins, a
  // tie takes the delta, stale entries never apply) into one ascending list,
  // and a no-op delta keeps the held entries array. Owner: transcript pages;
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
    const positions = (value: TranscriptPages<TestMessage>) =>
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
    const overlapping: TranscriptPages<TestMessage> = {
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

  // Invariant: a batch without its superseded copies gives the same pages as the complete batch,
  // also when another history stops it. Owner: transcript pages; canonical suite: this file.
  it("Should leave out only the entry copies that the batch itself replaces", () => {
    const frame = (
      generation: number,
      cursor: number,
      entries: TranscriptEntry<TestMessage>[]
    ) => ({
      cursor,
      entries,
      epoch: 1,
      generation,
      has_more: false,
      max_sequence: cursor,
      session_id: "chat",
    });
    const frames = [
      frame(1, 2, [entry(1, 1, "question"), entry(2, 2, "draft")]),
      frame(1, 3, [entry(2, 3, "longer draft")]),
      frame(2, 9, [entry(2, 9, "another history")]),
      frame(1, 10, [entry(2, 10, "after the stop")]),
    ];
    const kept = withoutSupersededEntries(frames);
    expect(kept.map(entries => entries.map(item => item.sequence))).toEqual([[1], [3], [9], [10]]);

    const applyBatch = (entriesByFrame: TranscriptEntry<TestMessage>[][]) => {
      let pages = transcriptData([]);
      for (const [index, item] of frames.entries()) {
        if (!transcriptFrameCanApply(pages, item)) break;
        pages = applyTranscriptDelta(
          pages,
          { ...item, entries: entriesByFrame[index]! },
          item.cursor
        );
      }
      return pages;
    };
    const applied = applyBatch(kept);
    expect(applied).toEqual(applyBatch(frames.map(item => item.entries)));
    expect(flattenTranscriptEntries(applied)).toEqual([
      entry(1, 1, "question"),
      entry(2, 3, "longer draft"),
    ]);

    // An older revision replaces nothing, and an entry without a position has no copies.
    const unpositioned = { ...entry(4, 5, "legacy"), start_sequence: NaN };
    const mixed = [
      frame(1, 5, [entry(3, 5, "newer"), entry(5, 5, "first"), unpositioned]),
      frame(1, 5, [entry(3, 4, "stale"), entry(5, 5, "same revision"), unpositioned]),
    ];
    expect(withoutSupersededEntries(mixed)).toEqual([
      [entry(3, 5, "newer"), unpositioned],
      mixed[1]!.entries,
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
    const revise = (data: TranscriptPages<TestMessage>) => applyTranscriptDelta(data, delta, 4);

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
      }) as TranscriptEntry<TestMessage>;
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

  it("Should resume from the applied sequence and its history after a reconnect", () => {
    const data = transcriptData([entry(1, 1, "a").message, entry(2, 2, "b").message]);
    const caughtUp = applyTranscriptDelta(
      data,
      {
        cursor: 4,
        entries: [entry(2, 3, "b2"), entry(4, 4, "d")],
        epoch: 1,
        generation: 1,
        has_more: false,
        max_sequence: 4,
        session_id: "chat",
      },
      4
    );

    expect(flattenTranscriptEntries(caughtUp).map(item => item.start_sequence)).toEqual([1, 2, 4]);
    expect(sessionStreamQuery(transcriptStreamCursor(caughtUp))).toEqual({
      frames: "transcript",
      after_sequence: "4",
      epoch: "1",
      generation: "1",
    });
    expect(sessionStreamQuery(transcriptStreamCursor(undefined))).toEqual({ frames: "transcript" });
  });

  it("Should move the resume cursor back when a reset replaces the history", () => {
    const data = transcriptData([1, 2, 3].map(start => entry(start, start, "old").message));
    const reset = {
      entries: [entry(1, 1, "kept")],
      epoch: 1,
      generation: 2,
      has_older: false,
      max_sequence: 1,
      reset: true,
      session_id: "chat",
    };

    expect(transcriptFrameCanApply(data, { epoch: 1, generation: 2 })).toBe(false);
    expect(transcriptFrameCanApply(data, reset)).toBe(true);

    const replaced = applyTranscriptSnapshot(data, reset, 1);

    expect(flattenTranscriptEntries(replaced)).toEqual([entry(1, 1, "kept")]);
    expect(transcriptStreamCursor(replaced)).toEqual({
      afterSequence: 1,
      epoch: 1,
      generation: 2,
    });
  });

  // Invariant: the synthetic entry of a stop is last only while it states the end of the loaded
  // history. A later daemon entry removes it on each path that writes the head. Owner: transcript
  // pages; canonical suite: this file.
  describe("synthetic entry of a stop", () => {
    const ids = (entries: readonly TranscriptEntry<TestMessage>[]) =>
      entries.map(item => item.message.id);
    const history = () =>
      transcriptData([entry(1, 1, "first").message, entry(2, 2, "failed turn").message]);
    // The daemon sends no sequence with the stop.
    const stop = (data: TranscriptPages<TestMessage>) => {
      const stopped = appendSyntheticTranscriptMessage(data, message("stop", []), 0);
      if (!stopped) throw new Error("expected a loaded transcript");
      return stopped;
    };
    const prompt = entry(3, 3, "continue");
    const page = (entries: TranscriptEntry<TestMessage>[]) => ({
      ...history().pages[0]!,
      cursor: 3,
      entries,
      max_sequence: 3,
    });
    const delta = (entries: TranscriptEntry<TestMessage>[]) => ({
      cursor: 3,
      entries,
      epoch: 1,
      generation: 1,
      has_more: false,
      max_sequence: 3,
      session_id: "chat",
    });

    it("Should keep it last while the daemon writes nothing later", () => {
      const stopped = stop(history());
      expect(ids(flattenTranscriptEntries(stopped))).toEqual(["m1", "m2", "stop"]);

      const repeated = applyTranscriptDelta(stopped, delta([entry(2, 2, "failed turn")]), 3);
      expect(ids(flattenTranscriptEntries(repeated))).toEqual(["m1", "m2", "stop"]);

      const input = { ...prompt, message: { ...prompt.message, role: "user" } };
      const admitted = reconcileAdmittedPrompt(history(), page([input]), "m3");
      expect(ids(flattenTranscriptEntries(stop(admitted!)))).toEqual(["m1", "m2", "m3", "stop"]);
    });

    it("Should remove it when the session continues", () => {
      const continued = ["m1", "m2", "m3"];
      const streamed = applyTranscriptDelta(stop(history()), delta([prompt]), 3);
      expect(ids(flattenTranscriptEntries(streamed))).toEqual(continued);

      const input = { ...prompt, message: { ...prompt.message, role: "user" } };
      const admitted = reconcileAdmittedPrompt(stop(history()), page([input]), "m3");
      expect(ids(flattenTranscriptEntries(admitted))).toEqual(continued);

      const reread = reconcileRefetchedTranscriptHead(stop(history()), page([prompt]));
      expect(ids(reread.entries)).toEqual(continued);
    });
  });
});
