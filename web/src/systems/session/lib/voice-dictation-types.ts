export type VoiceDictationPhase =
  | "idle"
  | "requesting"
  | "recording"
  | "paused"
  | "transcribing"
  /** Recording ended but some parts could not be transcribed; their audio is kept. */
  | "failed";

/**
 * What a microphone switch ended with: the device now recording ("" for the system default), null
 * when it failed and the previous microphone keeps recording, undefined when a newer switch or the
 * end of the dictation made it moot.
 */
export type MicrophoneSwitchResult = string | null | undefined;

export interface VoiceDictationOptions {
  /** Turns one recorded part into text: the configured endpoint or the on-device model. */
  transcribe: (recording: Blob, signal: AbortSignal) => Promise<string>;
  maxBytes: number;
  /** `parts` is each part's final text in recording order ("" for a part without text). */
  onText: (text: string, parts: readonly string[]) => void;
  /** Final text of the parts transcribed so far, reported while recording continues. */
  onProgress?: (text: string, parts: readonly string[]) => void;
  /** The dictation ended without text. */
  onError: (message: string) => void;
  /** Something failed but the dictation keeps going, such as a microphone that could not be switched to. */
  onWarning?: (message: string) => void;
  /** Non-error state changes worth telling the operator about. */
  onNotice?: (message: string) => void;
  /** Some parts failed; their audio is kept and the dictation waits in the `failed` phase. */
  onUntranscribed?: (message: string) => void;
}

export interface VoiceDictation {
  phase: VoiceDictationPhase;
  /** The phase right now, which may be ahead of the last render. */
  currentPhase: () => VoiceDictationPhase;
  /** Milliseconds recorded before the current segment; pauses do not count. */
  recordedMs: number;
  /**
   * `performance.now()` when the current recording segment began; null unless recording. Monotonic,
   * so a system clock change neither shortens nor stretches the recording.
   */
  segmentStartedAt: number | null;
  /**
   * True once the recording reached `MAX_RECORDING_MS`. Everything recorded is transcribed and the
   * dictation waits, paused, to be finished or discarded; it is never finished on its own.
   */
  atLimit: boolean;
  /** Parts still untranscribed in the `failed` phase. */
  failedParts: number;
  /** The live microphone stream while recording, for the level meter; null otherwise. */
  stream: MediaStream | null;
  start: () => void;
  stop: () => void;
  pause: () => void;
  resume: () => void;
  /**
   * Discards the recording; it stays recoverable through `undoCancel` for `DISCARD_UNDO_MS`.
   * Returns the discard's id when it can be undone, null otherwise; `onUndoEnd` runs once that
   * discard can no longer be undone.
   */
  cancel: (onUndoEnd?: () => void) => number | null;
  /** True while the discard with this id can still be undone. */
  canUndoCancel: (id: number) => boolean;
  /** Brings back the discard with this id; false once it is gone or a newer one replaced it. */
  undoCancel: (id: number) => boolean;
  /** In the `failed` phase, sends the untranscribed parts again. */
  retry: () => void;
  /** In the `failed` phase, keeps the text transcribed so far and drops the failed parts. */
  keepTranscribed: () => void;
  /** Remembers the microphone and, mid-recording, moves to it after cutting the part so far. */
  switchMicrophone: (id: string) => Promise<MicrophoneSwitchResult>;
}

/** One standalone recording inside the dictation; see `voice-dictation-parts`. */
export interface Part {
  recorder: MediaRecorder;
  chunks: Blob[];
  bytes: number;
  /** Recorded time when the part began. */
  startedAtMs: number;
  /** Position of this part's text in the dictation. */
  index: number;
  /** Queue generation the part belongs to; a part from a reset dictation is ignored. */
  token: number;
  /** The level rose above silence during this part, or could not be measured reliably. */
  voiced: boolean;
  /** The level probe returned anything but flat silence; a dead probe must not drop parts. */
  heard: boolean;
  /** Set when the part is close to the upload ceiling; the next level check cuts it. */
  cutNow: boolean;
  /** Recorded time of the last failed cut; the next attempt waits a full part length from it. */
  cutTriedAtMs: number;
  /** The part began at a measured pause, so a very short last one holds no whole word. */
  startedInPause: boolean;
  /** The recorder reported an error, so capture may have ended before the operator stopped. */
  captureFailed: boolean;
  /** True once a newer part took over while the operator kept recording. */
  replaced: boolean;
  /** Recorded time when a newer part took over. */
  endedAtMs: number;
  /** Frees what only this part still records from, such as a microphone switched away from. */
  release?: () => void;
}

export interface PendingDiscard {
  /** Tells this discard apart from later ones, so an old Undo cannot restore a newer discard. */
  id: number;
  /** The recorder kept paused for Undo; null when the discard came after recording ended. */
  recorder: MediaRecorder | null;
  timer: number;
  /** Returns the recording to the operator; false when there is nothing left to restore. */
  restore: () => boolean;
  /** Drops the recording for good. */
  finalize: () => void;
  /** Runs once the discard can no longer be undone, however that happened. */
  onEnd?: () => void;
}
