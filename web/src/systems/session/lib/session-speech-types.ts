export type SpeechPhase = "idle" | "loading" | "playing" | "paused" | "ended" | "error";
export type SpeechFailure = "unavailable" | "timeout" | "failed" | "too-long";
export interface SpeechScope {
  ownerId: string;
  computerId: string;
  workspaceId: string;
  sessionId: string;
  /** Exact profile lens of the authorized primary by-id read. */
  profileKey?: string;
}
export interface SpeechKey extends SpeechScope {
  messageId: string;
  sourceSessionId?: string | null;
  /** Child/ancestor query addresses through which an inherited response was authorized. */
  inheritedPath?: readonly string[];
  /** The inherited read can use a different workspace key than the pane prop. */
  inheritedWorkspaceId?: string;
}
export interface SpeechPreferences {
  version: 1;
  mode: "local";
  voiceURI: string | null;
  language: string | null;
  rate: number;
}
export interface SpeechSegment {
  index: number;
  text: string;
}
export interface SpeechJob {
  key: SpeechKey;
  segments: readonly SpeechSegment[];
  preferences: SpeechPreferences;
}
export interface SpeechCallbacks {
  onStarted(): void;
  onEnded(): void;
  onError(reason: SpeechFailure): void;
}
export interface SpeechHandle {
  pause(): void;
  resume(): void;
  stop(): void;
}
export interface SpeechEngine {
  startSegment(
    segment: SpeechSegment,
    preferences: SpeechPreferences,
    signal: AbortSignal,
    callbacks: SpeechCallbacks
  ): SpeechHandle;
}
export function sameSpeechScope(a: SpeechScope | null, b: SpeechScope): boolean {
  return (
    a !== null &&
    a.ownerId === b.ownerId &&
    a.computerId === b.computerId &&
    a.workspaceId === b.workspaceId &&
    a.sessionId === b.sessionId &&
    a.profileKey === b.profileKey
  );
}
export function sameSpeechKey(a: SpeechKey | null, b: SpeechKey): boolean {
  return (
    sameSpeechScope(a, b) &&
    a?.messageId === b.messageId &&
    (a?.sourceSessionId ?? null) === (b.sourceSessionId ?? null) &&
    a?.inheritedWorkspaceId === b.inheritedWorkspaceId &&
    sameInheritedPath(a?.inheritedPath, b.inheritedPath)
  );
}

function sameInheritedPath(a?: readonly string[], b?: readonly string[]): boolean {
  return a?.length === b?.length && (a === undefined || a.every((id, index) => id === b?.[index]));
}
