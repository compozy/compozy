import { InputGroupButton, Spinner, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { Check, Mic, Pause, RotateCw, TextCursorInput, TriangleAlert, X } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { cn } from "@/lib/utils";
import { useSessionVoiceButton } from "@/systems/session/hooks/use-session-voice-button";
import {
  MAX_RECORDING_MS,
  type VoiceDictationPhase,
} from "@/systems/session/hooks/use-voice-dictation";

import { MicrophoneMenu, type MicrophoneMenuProps } from "./session-voice-microphone-menu";
import { VoiceModelDialog } from "./session-voice-model-dialog";

/** The timer turns into a countdown this close to the recording limit. */
const LIMIT_WARNING_MS = 30_000;

function formatElapsed(ms: number): string {
  const seconds = Math.max(0, Math.floor(ms / 1000));
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
}

/** Live loudness bars, newest on the right, like a scrolling waveform. */
function RecordingLevelMeter({ levels, frozen }: { levels: readonly number[]; frozen: boolean }) {
  return (
    <span
      aria-hidden="true"
      className={cn("flex h-4 items-center gap-px", frozen ? "text-subtle" : "text-fg-2")}
      data-frozen={frozen ? "true" : undefined}
      data-testid="composer-voice-level"
    >
      {levels.map((level, index) => (
        <span
          // The bars are positional: index is the stable identity of each slot.
          // oxlint-disable-next-line react/no-array-index-key
          key={index}
          className="w-0.5 rounded-full bg-current transition-[height] duration-75"
          style={{ height: `${frozen ? 2 : Math.max(2, Math.round(level * 16))}px` }}
        />
      ))}
    </span>
  );
}

export interface SessionVoiceButtonViewProps {
  phase: VoiceDictationPhase;
  elapsedMs: number;
  levels?: readonly number[];
  /** The recording hit its length limit: it can be finished or discarded, not resumed. */
  atLimit?: boolean;
  disabled?: boolean;
  onStart: () => void;
  onStop: () => void;
  onPause?: () => void;
  onResume?: () => void;
  onCancel: () => void;
  /** Parts left untranscribed in the `failed` phase. */
  failedParts?: number;
  onRetry?: () => void;
  onKeepTranscribed?: () => void;
  /** Names the microphone in use and lets the operator switch it while recording. */
  microphone?: MicrophoneMenuProps;
}

const PHASE_ANNOUNCEMENT: Partial<Record<VoiceDictationPhase, string>> = {
  recording: "Recording",
  paused: "Paused",
  transcribing: "Transcribing",
  failed: "Part of the dictation wasn't transcribed",
};

/** Outlined container that holds every dictation control while one is in progress. */
function DictationPill({ children, testId }: { children: ReactNode; testId: string }) {
  return (
    <span
      role="group"
      aria-label="Voice dictation"
      className="flex h-(--size-button-icon-default) items-center gap-1 rounded-full border border-line bg-canvas pr-0.5 pl-0.5"
      data-testid={testId}
    >
      {children}
    </span>
  );
}

function RecordingClock({ elapsedMs }: { elapsedMs: number }) {
  const remaining = MAX_RECORDING_MS - elapsedMs;
  const warning = remaining <= LIMIT_WARNING_MS;
  return (
    <span
      className={cn(
        "font-mono tracking-mono text-small-body",
        warning ? "text-warning" : "text-fg-2"
      )}
      data-testid="composer-voice-elapsed"
    >
      {warning ? `${formatElapsed(Math.max(0, remaining))} left` : formatElapsed(elapsedMs)}
    </span>
  );
}

/** The pill while recording or paused: discard, status and level, pause or resume, finish. */
function RecordingPill({
  paused,
  announcement,
  elapsedMs,
  levels,
  atLimit,
  onStop,
  onPause,
  onResume,
  onCancel,
  microphone,
}: {
  paused: boolean;
  announcement: ReactNode;
  elapsedMs: number;
  levels: readonly number[];
  atLimit: boolean;
  onStop?: () => void;
  onPause?: () => void;
  onResume?: () => void;
  onCancel?: () => void;
  microphone?: MicrophoneMenuProps;
}) {
  const status = paused ? (
    <Pause aria-hidden="true" className="size-3 text-subtle" />
  ) : (
    <span
      aria-hidden="true"
      className="size-2 rounded-full bg-destructive motion-safe:animate-pulse"
      data-testid="composer-voice-recording-dot"
    />
  );
  return (
    <DictationPill testId="composer-voice-recording">
      {announcement}
      <InputGroupButton
        size="tool-icon"
        className="rounded-full"
        aria-label="Discard recording"
        title="Discard (Esc)"
        data-testid="composer-voice-cancel"
        onClick={onCancel}
      >
        <X aria-hidden="true" />
      </InputGroupButton>
      {microphone ? <MicrophoneMenu status={status} microphone={microphone} /> : status}
      {levels.length > 0 ? <RecordingLevelMeter levels={levels} frozen={paused} /> : null}
      <RecordingClock elapsedMs={elapsedMs} />
      {paused ? (
        <InputGroupButton
          size="tool-icon"
          className="rounded-full"
          aria-label="Resume recording"
          title={
            atLimit
              ? `The recording reached its ${MAX_RECORDING_MS / 60_000} minute limit`
              : "Resume (P)"
          }
          data-testid="composer-voice-resume"
          disabled={atLimit}
          onClick={onResume}
        >
          <Mic aria-hidden="true" />
        </InputGroupButton>
      ) : (
        <InputGroupButton
          size="tool-icon"
          className="rounded-full"
          aria-label="Pause recording"
          title="Pause (P)"
          data-testid="composer-voice-pause"
          onClick={onPause}
        >
          <Pause aria-hidden="true" />
        </InputGroupButton>
      )}
      <InputGroupButton
        size="tool-icon"
        className="rounded-full text-brand-strong hover:text-brand-strong"
        aria-label="Finish and transcribe"
        title="Done (Enter)"
        data-testid="composer-voice-done"
        onClick={onStop}
      >
        <Check aria-hidden="true" />
      </InputGroupButton>
    </DictationPill>
  );
}

/** The pill after parts failed: discard, how many failed, keep what was transcribed, retry. */
function FailedPill({
  failedParts,
  announcement,
  onCancel,
  onRetry,
  onKeepTranscribed,
}: {
  failedParts: number;
  announcement: ReactNode;
  onCancel?: () => void;
  onRetry?: () => void;
  onKeepTranscribed?: () => void;
}) {
  const parts = failedParts === 1 ? "1 part" : `${failedParts} parts`;
  return (
    <DictationPill testId="composer-voice-failed">
      {announcement}
      <InputGroupButton
        size="tool-icon"
        className="rounded-full"
        aria-label="Discard dictation"
        title="Discard (Esc)"
        data-testid="composer-voice-cancel"
        onClick={onCancel}
      >
        <X aria-hidden="true" />
      </InputGroupButton>
      <TriangleAlert aria-hidden="true" className="size-3 text-warning" />
      <span className="text-small-body text-fg-2" data-testid="composer-voice-failed-parts">
        {parts} not transcribed
      </span>
      <InputGroupButton
        size="tool-icon"
        className="rounded-full"
        aria-label="Keep the text transcribed so far"
        title="Keep the text transcribed so far and drop the rest"
        data-testid="composer-voice-keep"
        onClick={onKeepTranscribed}
      >
        <TextCursorInput aria-hidden="true" />
      </InputGroupButton>
      <InputGroupButton
        size="tool-icon"
        className="rounded-full text-brand-strong hover:text-brand-strong"
        aria-label="Retry transcription"
        title="Retry (Enter)"
        data-testid="composer-voice-retry"
        onClick={onRetry}
      >
        <RotateCw aria-hidden="true" />
      </InputGroupButton>
    </DictationPill>
  );
}

/**
 * The dictation control. Idle it is a mic; once started it becomes one outlined pill: discard on
 * the far left, the recording status and level in the middle, pause or resume, and the primary
 * finish button on the far right, so the two ends never sit next to each other.
 */
export function SessionVoiceButtonView({
  phase,
  elapsedMs,
  levels = [],
  atLimit = false,
  disabled = false,
  onStart,
  onStop,
  onPause,
  onResume,
  onCancel,
  failedParts = 0,
  onRetry,
  onKeepTranscribed,
  microphone,
}: SessionVoiceButtonViewProps) {
  const announcement = (
    <span aria-live="polite" className="sr-only">
      {PHASE_ANNOUNCEMENT[phase] ?? ""}
    </span>
  );
  if (phase === "recording" || phase === "paused") {
    return (
      <RecordingPill
        paused={phase === "paused"}
        announcement={announcement}
        elapsedMs={elapsedMs}
        levels={levels}
        atLimit={atLimit}
        onStop={onStop}
        onPause={onPause}
        onResume={onResume}
        onCancel={onCancel}
        microphone={microphone}
      />
    );
  }
  if (phase === "failed") {
    return (
      <FailedPill
        failedParts={failedParts}
        announcement={announcement}
        onCancel={onCancel}
        onRetry={onRetry}
        onKeepTranscribed={onKeepTranscribed}
      />
    );
  }
  if (phase === "transcribing") {
    return (
      <DictationPill testId="composer-voice-busy">
        {announcement}
        <span
          role="status"
          aria-label="Transcribing dictation"
          aria-busy="true"
          className="flex size-button-icon-default items-center justify-center text-fg-2"
        >
          <Spinner aria-hidden="true" className="size-3" />
        </span>
        <InputGroupButton
          size="tool-icon"
          className="rounded-full"
          aria-label="Cancel transcription"
          title="Cancel (Esc)"
          data-testid="composer-voice-cancel"
          onClick={onCancel}
        >
          <X aria-hidden="true" />
        </InputGroupButton>
      </DictationPill>
    );
  }
  if (phase === "requesting") {
    return (
      <InputGroupButton
        size="tool-icon"
        aria-busy="true"
        aria-label="Starting the microphone"
        title="Esc to cancel"
        data-testid="composer-voice-busy"
        onClick={onCancel}
      >
        <Spinner aria-hidden="true" className="size-3" />
      </InputGroupButton>
    );
  }
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <InputGroupButton
            size="tool-icon"
            aria-label="Dictate"
            data-testid="composer-voice-button"
            disabled={disabled}
            onClick={onStart}
          />
        }
      >
        <Mic aria-hidden="true" />
      </TooltipTrigger>
      <TooltipContent>Dictate</TooltipContent>
    </Tooltip>
  );
}

/**
 * Composer dictation. Idle, it renders nothing until the daemon reports a configured
 * `session.voice.endpoint` and the session accepts prompts; a dictation in progress always stays.
 */
export function SessionVoiceButton({ disabled = false }: { disabled?: boolean }) {
  const voice = useSessionVoiceButton();
  if (voice.phase === "idle" && (!voice.enabled || disabled)) return null;
  const { step, model, error, accept, close } = voice.engine;
  return (
    // `contents` keeps the layout; the anchor tells this composer's shortcuts from another's.
    <span ref={voice.anchorRef} className="contents">
      <SessionVoiceButtonView
        phase={voice.phase}
        elapsedMs={voice.elapsedMs}
        levels={voice.levels}
        atLimit={voice.atLimit}
        disabled={disabled}
        onStart={voice.start}
        onStop={voice.stop}
        onPause={voice.pause}
        onResume={voice.resume}
        onCancel={voice.cancel}
        failedParts={voice.failedParts}
        onRetry={voice.retry}
        onKeepTranscribed={voice.keepTranscribed}
        microphone={{
          name: voice.microphone,
          options: voice.microphones.options,
          selectedId: voice.microphones.selectedId,
          onSelect: voice.microphones.select,
        }}
      />
      <VoiceModelDialog step={step} model={model} error={error} accept={accept} close={close} />
    </span>
  );
}
