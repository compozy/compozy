import { finalText, type PartText, partWorthSending, shownText } from "./voice-dictation-parts";
import type { Part } from "./voice-dictation-types";

interface PartJob {
  index: number;
  recording: Blob;
  attempts: number;
}

export interface VoicePartQueueResult {
  /** Final text of the parts transcribed so far, in recording order. */
  text: string;
  /** The last failure of a part that is still untranscribed; null when every part was. */
  error: unknown;
  /** Parts whose audio is kept because transcription failed; `retry` sends them again. */
  failed: number;
}

export interface VoicePartQueueHooks {
  transcribe: (recording: Blob, signal: AbortSignal) => Promise<string>;
  /** A part's text changed; `shown` is what the draft should display now. */
  onProgress: (shown: string) => void;
  onDone: (result: VoicePartQueueResult) => void;
}

/**
 * Text and transcription of a dictation's parts. Finished parts are transcribed one at a time,
 * in recording order, while the operator keeps talking; `finish` reports once all are in.
 * A part that fails keeps its audio until the dictation is reset, so a busy or unreachable
 * endpoint never loses what the operator said: `finish` tries it again and `retry` after that.
 */
export class VoicePartQueue {
  private texts: PartText[] = [];
  private jobs: PartJob[] = [];
  private failed: PartJob[] = [];
  // Parts opened but not yet added or skipped; finishing waits for them, since a part that was
  // just cut can still be on its way while the operator finishes.
  private unsettled = new Set<number>();
  private running = false;
  private finishing = false;
  private lastError: unknown = null;
  private abort: AbortController | null = null;
  // Bumped by `reset`, so late responses from a dropped dictation are ignored.
  private generation = 0;

  constructor(private readonly hooks: VoicePartQueueHooks) {}

  /** True while a part's request is in flight; interim requests wait for it. */
  get busy(): boolean {
    return this.running;
  }

  /** Opens a slot for a new part and returns its index. */
  open(): number {
    const index = this.texts.push({ final: null, interim: "" }) - 1;
    this.unsettled.add(index);
    return index;
  }

  /** A token that `setInterim` checks, so interim text from a dropped dictation is ignored. */
  token(): number {
    return this.generation;
  }

  setInterim(index: number, text: string, token: number): void {
    const part = this.texts[index];
    if (token !== this.generation || part === undefined || part.final !== null) return;
    part.interim = text;
    this.hooks.onProgress(shownText(this.texts));
  }

  /** The part is not worth a request (silent or too short); it adds no text. */
  skip(index: number): void {
    const part = this.texts[index];
    if (part !== undefined) part.final = "";
    this.settle(index);
  }

  /** Queues a finished part, or skips it when it is empty, silent or a sliver after a cut. */
  addPart(part: Part, recording: Blob, endedAtMs: number): void {
    // A part from a dictation that was reset must not land in the next one.
    if (part.token !== this.generation) return;
    if (partWorthSending(part, recording.size, endedAtMs)) this.add(part.index, recording);
    else this.skip(part.index);
  }

  add(index: number, recording: Blob): void {
    this.unsettled.delete(index);
    this.jobs.push({ index, recording, attempts: 0 });
    void this.drain();
  }

  /** Final text of the parts transcribed so far, even while others failed. */
  text(): string {
    return finalText(this.texts);
  }

  /** Reports through `onDone` once every part was tried; failed parts get one more attempt. */
  finish(): void {
    this.finishing = true;
    this.requeueFailed();
    if (this.jobs.length > 0) void this.drain();
    else this.completeIfSettled();
  }

  /** Sends the failed parts again and reports through `onDone` when they are done. */
  retry(): void {
    this.finish();
  }

  /** Forgets the dictation and aborts the request in flight. */
  reset(): void {
    this.generation += 1;
    this.abort?.abort();
    this.abort = null;
    this.texts = [];
    this.jobs = [];
    this.failed = [];
    this.unsettled = new Set();
    this.running = false;
    this.finishing = false;
    this.lastError = null;
  }

  private requeueFailed(): void {
    for (const job of this.failed) this.jobs.push({ ...job, attempts: 1 });
    this.failed = [];
  }

  private settle(index: number): void {
    this.unsettled.delete(index);
    this.completeIfSettled();
  }

  private completeIfSettled(): void {
    if (this.finishing && !this.running && this.jobs.length === 0 && this.unsettled.size === 0) {
      this.complete();
    }
  }

  private complete(): void {
    const failed = this.failed.length;
    const result = {
      text: finalText(this.texts),
      error: failed > 0 ? this.lastError : null,
      failed,
    };
    this.finishing = false;
    // Failed parts stay until the operator retries, keeps the text or discards the dictation.
    if (failed === 0) this.reset();
    this.hooks.onDone(result);
  }

  private async drain(): Promise<void> {
    if (this.running) return;
    this.running = true;
    const generation = this.generation;
    for (let job = this.jobs.shift(); job !== undefined; job = this.jobs.shift()) {
      const abort = new AbortController();
      this.abort = abort;
      try {
        const text = await this.hooks.transcribe(job.recording, abort.signal);
        if (generation !== this.generation) return;
        const part = this.texts[job.index];
        if (part !== undefined) part.final = text.trim();
        // The endpoint answers again: parts that failed earlier get another try now.
        this.requeueFailed();
      } catch (error) {
        if (generation !== this.generation) return;
        // One retry at the end of the queue; after that the audio waits for `finish` or `retry`.
        if (job.attempts === 0) this.jobs.push({ ...job, attempts: 1 });
        else this.failed.push(job);
        this.lastError = error;
      } finally {
        if (this.abort === abort) this.abort = null;
      }
      this.hooks.onProgress(shownText(this.texts));
    }
    this.running = false;
    this.completeIfSettled();
  }
}
