// Invariant: long dictation is cut into parts at pauses, before Whisper's 30 s window, and the
// parts are transcribed one at a time in recording order while recording continues. The result
// joins the final transcripts in order, and the draft only ever shows final text. A part that fails keeps its audio: it is tried again when
// the endpoint answers another part, at finish and on retry, and only a reset drops it. A reset
// also ignores whatever was still in flight.
// Owning layer: the pure part rules and queue behind the composer dictation hook.
import { describe, expect, it, vi } from "vitest";

import {
  PART_MAX_MS,
  PART_TARGET_MS,
  PAUSE_CUT_MS,
  finalText,
  isSound,
  newPart,
  partWorthSending,
  shouldCutPart,
  unshownText,
} from "../voice-dictation-parts";
import { VoicePartQueue, type VoicePartQueueResult } from "../voice-part-queue";

function deferred() {
  let resolve: (text: string) => void = () => undefined;
  let reject: (error: unknown) => void = () => undefined;
  const promise = new Promise<string>((ok, fail) => {
    resolve = ok;
    reject = fail;
  });
  return { promise, resolve, reject };
}

function queueWith(transcribe: (recording: Blob) => Promise<string>) {
  const progress: string[] = [];
  const done = vi.fn<(result: VoicePartQueueResult) => void>();
  const queue = new VoicePartQueue({
    transcribe: recording => transcribe(recording),
    onProgress: shown => progress.push(shown),
    onDone: done,
  });
  return { queue, progress, done };
}

const flush = () => new Promise(resolve => setTimeout(resolve, 0));

describe("voice dictation parts", () => {
  it("Should cut a part at the first pause after the target length", () => {
    expect(shouldCutPart(PART_TARGET_MS - 1, PAUSE_CUT_MS)).toBe(false);
    expect(shouldCutPart(PART_TARGET_MS, PAUSE_CUT_MS - 1)).toBe(false);
    expect(shouldCutPart(PART_TARGET_MS, PAUSE_CUT_MS)).toBe(true);
  });

  it("Should cut a part without a pause before Whisper's 30 second window", () => {
    expect(PART_MAX_MS).toBeLessThan(30_000);
    expect(shouldCutPart(PART_MAX_MS, 0)).toBe(true);
  });

  it("Should join only the final transcripts that arrived, in recording order", () => {
    const parts = [{ final: "primeira parte." }, { final: "" }, { final: null }, { final: "fim" }];
    expect(finalText(parts)).toBe("primeira parte. fim");
  });

  it("Should add a recovered earlier part without repeating a later one already in the draft", () => {
    // Part one failed, part two reached the draft, then part one recovered at finish.
    expect(unshownText(["primeira", "segunda"], ["", "segunda"])).toBe("primeira");
    expect(unshownText(["primeira", "segunda", "terceira"], ["primeira"])).toBe("segunda terceira");
    expect(unshownText(["primeira"], ["primeira"])).toBe("");
  });
});

describe("voice dictation part filter", () => {
  const recorder = {} as MediaRecorder;
  const partAt = (index: number, heard: boolean, voiced: boolean) => ({
    ...newPart(recorder, 10_000, index, 0),
    heard,
    voiced,
  });

  it("Should send a short last part when it holds speech", () => {
    expect(partWorthSending(partAt(1, true, true), 10, 10_500)).toBe(true);
    expect(partWorthSending(partAt(1, true, false), 10, 10_500)).toBe(false);
  });

  it("Should drop a tail begun at a pause too short for a word even when it made a sound", () => {
    // A 0.2 s tail with a click came back from Whisper as "Thank you." in an operator walk.
    const afterPause = { ...partAt(1, true, true), startedInPause: true };
    expect(partWorthSending(afterPause, 10, 10_200)).toBe(false);
    expect(partWorthSending({ ...afterPause, index: 0 }, 10, 10_200)).toBe(true);
  });

  it("Should send a short tail with speech after a forced cut", () => {
    // A cut at the length ceiling does not wait for a pause; the tail can end a word.
    expect(partWorthSending(partAt(1, true, true), 10, 10_300)).toBe(true);
    expect(partWorthSending(partAt(1, false, false), 10, 10_300)).toBe(false);
  });

  it("Should skip only parts that never rose above silence", () => {
    expect(partWorthSending(partAt(0, true, false), 10, 20_000)).toBe(false);
    expect(partWorthSending(partAt(0, false, false), 10, 20_000)).toBe(true);
    expect(partWorthSending(partAt(0, true, true), 0, 20_000)).toBe(false);
  });

  it("Should send a short last part whose level could not be measured", () => {
    // Without a working probe neither flag is ever set; 0.75 s can still hold a word.
    expect(partWorthSending(partAt(1, false, false), 10, 10_750)).toBe(true);
  });

  it("Should send a short part cut while recording went on", () => {
    // A microphone switch right after a pause cut leaves a short but voiced part behind.
    const switched = { ...partAt(1, true, true), replaced: true };
    expect(partWorthSending(switched, 10, 10_200)).toBe(true);
  });

  it("Should count quiet speech as sound", () => {
    expect(isSound(0.03)).toBe(true);
    expect(isSound(0.01)).toBe(false);
  });
});

describe("VoicePartQueue", () => {
  it("Should transcribe parts one at a time in recording order", async () => {
    const pending = [deferred(), deferred()];
    const transcribe = vi.fn(
      (_recording: Blob) => pending[transcribe.mock.calls.length - 1]!.promise
    );
    const { queue, progress, done } = queueWith(transcribe);
    const first = queue.open();
    const second = queue.open();
    queue.add(first, new Blob(["a"]));
    queue.add(second, new Blob(["b"]));
    expect(transcribe).toHaveBeenCalledTimes(1);

    pending[0]!.resolve(" um ");
    await flush();
    expect(transcribe).toHaveBeenCalledTimes(2);
    expect(progress.at(-1)).toBe("um");

    queue.finish();
    expect(done).not.toHaveBeenCalled();
    pending[1]!.resolve("dois");
    await flush();
    expect(done).toHaveBeenCalledWith({
      text: "um dois",
      parts: ["um", "dois"],
      error: null,
      failed: 0,
    });
  });

  it("Should finish at once when nothing is left to transcribe", () => {
    const { queue, done } = queueWith(async () => "never");
    queue.skip(queue.open());
    queue.finish();
    expect(done).toHaveBeenCalledWith({ text: "", parts: [""], error: null, failed: 0 });
  });

  it("Should keep a part that failed twice and transcribe it on retry", async () => {
    const failure = new Error("endpoint down");
    let calls = 0;
    let finish: (result: VoicePartQueueResult) => void = () => undefined;
    const finished = new Promise<VoicePartQueueResult>(resolve => {
      finish = resolve;
    });
    const queue = new VoicePartQueue({
      transcribe: async recording => {
        calls += 1;
        if ((await recording.text()) === "bad") throw failure;
        return "boa";
      },
      onProgress: () => undefined,
      onDone: result => finish(result),
    });
    queue.add(queue.open(), new Blob(["bad"]));
    queue.add(queue.open(), new Blob(["good"]));
    queue.finish();
    expect(await finished).toEqual({ text: "boa", parts: ["", "boa"], error: failure, failed: 1 });
    expect(calls).toBe(3);
    expect(queue.text()).toBe("boa");
  });

  it("Should send a kept part again on retry and finish with every part in order", async () => {
    let down = true;
    const results: VoicePartQueueResult[] = [];
    let settle: () => void = () => undefined;
    let wait = new Promise<void>(resolve => {
      settle = resolve;
    });
    const queue = new VoicePartQueue({
      transcribe: async recording => {
        const text = await recording.text();
        if (down && text === "first") throw new Error("endpoint down");
        return text;
      },
      onProgress: () => undefined,
      onDone: result => {
        results.push(result);
        settle();
      },
    });
    queue.add(queue.open(), new Blob(["first"]));
    queue.add(queue.open(), new Blob(["second"]));
    queue.finish();
    await wait;
    expect(results[0]).toMatchObject({ text: "second", failed: 1 });

    down = false;
    wait = new Promise<void>(resolve => {
      settle = resolve;
    });
    queue.retry();
    await wait;
    expect(results[1]).toEqual({
      text: "first second",
      parts: ["first", "second"],
      error: null,
      failed: 0,
    });
  });

  it("Should try a kept part again once the endpoint answers another part", async () => {
    let down = true;
    const calls: string[] = [];
    const queue = new VoicePartQueue({
      transcribe: async recording => {
        const text = await recording.text();
        calls.push(text);
        if (down) throw new Error("endpoint down");
        return text;
      },
      onProgress: () => undefined,
      onDone: () => undefined,
    });
    queue.add(queue.open(), new Blob(["first"]));
    await flush();
    await flush();
    expect(calls).toEqual(["first", "first"]);

    down = false;
    queue.add(queue.open(), new Blob(["second"]));
    await flush();
    await flush();
    await flush();
    expect(calls).toEqual(["first", "first", "second", "first"]);
    expect(queue.text()).toBe("first second");
  });

  it("Should ignore final text from a dictation that was reset", async () => {
    const pending = deferred();
    const { queue, progress, done } = queueWith(() => pending.promise);
    queue.add(queue.open(), new Blob(["a"]));
    queue.reset();

    pending.resolve("atrasado");
    await flush();
    queue.finish();
    expect(progress).toEqual([]);
    expect(done).toHaveBeenCalledWith({ text: "", parts: [], error: null, failed: 0 });
  });

  it("Should wait for a part still being cut before reporting the finished dictation", async () => {
    const { queue, done } = queueWith(async recording => recording.text());
    const first = queue.open();
    queue.add(first, new Blob(["um"]));
    const second = queue.open();
    await flush();
    queue.finish();
    expect(done).not.toHaveBeenCalled();

    queue.add(second, new Blob(["dois"]));
    await flush();
    await flush();
    expect(done).toHaveBeenCalledWith({
      text: "um dois",
      parts: ["um", "dois"],
      error: null,
      failed: 0,
    });
  });

  it("Should ignore a part that arrives from a dictation that was reset", async () => {
    const transcribe = vi.fn(async (recording: Blob) => recording.text());
    const { queue, done } = queueWith(transcribe);
    const stale = newPart({} as MediaRecorder, 0, queue.open(), queue.token());
    queue.reset();
    queue.open();
    queue.addPart(stale, new Blob(["velho"]), 20_000);
    await flush();
    expect(transcribe).not.toHaveBeenCalled();
    expect(done).not.toHaveBeenCalled();
  });
});
