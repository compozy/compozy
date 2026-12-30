import { createStore } from "@xstate/store";

import {
  sameSpeechKey,
  sameSpeechScope,
  type SpeechEngine,
  type SpeechFailure,
  type SpeechHandle,
  type SpeechJob,
  type SpeechKey,
  type SpeechPhase,
  type SpeechPreferences,
  type SpeechScope,
} from "./session-speech-types";

interface PlaybackState {
  key: SpeechKey | null;
  phase: SpeechPhase;
  segmentIndex: number;
  failure: SpeechFailure | null;
}
const idle: PlaybackState = { key: null, phase: "idle", segmentIndex: 0, failure: null };
interface Attempt {
  handle?: SpeechHandle;
  ended: boolean;
  started: boolean;
}
interface Run {
  job: SpeechJob;
  engine: SpeechEngine;
  abort: AbortController;
  index: number;
  attempt?: Attempt;
}

/** The store contains metadata only. Text is held in the owning run, never persisted. */
export class SpeechCoordinator {
  readonly store = createStore({
    context: idle,
    on: { changed: (_context, event: { state: PlaybackState }) => event.state },
  });
  private run: Run | undefined;

  start(job: SpeechJob, engine: SpeechEngine) {
    this.dispose();
    if (!job.segments.length) return;
    const run: Run = { job, engine, abort: new AbortController(), index: 0 };
    this.run = run;
    this.next(run);
  }
  private update(run: Run, phase: SpeechPhase, failure: SpeechFailure | null = null) {
    if (this.run === run)
      this.store.trigger.changed({
        state: {
          key: run.job.key,
          phase,
          segmentIndex: run.index,
          failure,
        },
      });
  }
  private next(run: Run) {
    if (this.run !== run) return;
    const segment = run.job.segments[run.index];
    if (!segment) {
      run.attempt = undefined;
      this.update(run, "ended");
      return;
    }
    const attempt: Attempt = { ended: false, started: false };
    run.attempt = attempt;
    const current = () => this.run === run && run.attempt === attempt && !attempt.ended;
    const fail = (reason: SpeechFailure) => {
      if (!current()) return;
      attempt.ended = true;
      run.abort.abort();
      attempt.handle?.stop();
      attempt.handle = undefined;
      this.update(run, "error", reason);
    };
    this.update(run, "loading");
    if (!current()) return;
    try {
      const handle = run.engine.startSegment(segment, run.job.preferences, run.abort.signal, {
        onStarted: () => {
          if (!current()) return;
          attempt.started = true;
          if (this.store.getSnapshot().context.phase !== "paused") this.update(run, "playing");
        },
        onEnded: () => {
          if (!current()) return;
          attempt.ended = true;
          attempt.handle = undefined;
          queueMicrotask(() => {
            if (
              this.run === run &&
              run.attempt === attempt &&
              this.store.getSnapshot().context.phase !== "paused"
            ) {
              run.index++;
              this.next(run);
            }
          });
        },
        onError: fail,
      });
      if (current()) attempt.handle = handle;
    } catch {
      fail("failed");
    }
  }
  pause(key: SpeechKey) {
    const run = this.run;
    if (!run || !sameSpeechKey(run.job.key, key)) return;
    const phase = this.store.getSnapshot().context.phase;
    if (phase !== "playing" && phase !== "loading") return;
    this.update(run, "paused");
    if (!run.attempt?.ended) run.attempt?.handle?.pause();
  }
  resume(key: SpeechKey) {
    const run = this.run;
    if (
      !run ||
      !sameSpeechKey(run.job.key, key) ||
      this.store.getSnapshot().context.phase !== "paused"
    )
      return;
    if (run.attempt?.ended) {
      run.index++;
      this.next(run);
    } else {
      this.update(run, run.attempt?.started ? "playing" : "loading");
      run.attempt?.handle?.resume();
    }
  }
  replay(key: SpeechKey, preferences: SpeechPreferences, engine: SpeechEngine) {
    const run = this.run;
    if (run && sameSpeechKey(run.job.key, key)) this.start({ ...run.job, preferences }, engine);
  }
  stop(key: SpeechKey) {
    if (this.run && sameSpeechKey(this.run.job.key, key)) this.dispose();
  }
  stopScope(scope: SpeechScope) {
    if (this.run && sameSpeechScope(this.run.job.key, scope)) this.dispose();
  }
  dispose() {
    const run = this.run;
    this.run = undefined;
    run?.abort.abort();
    if (!run?.attempt?.ended) run?.attempt?.handle?.stop();
    this.store.trigger.changed({ state: idle });
  }
}

export const sessionSpeech = new SpeechCoordinator();
