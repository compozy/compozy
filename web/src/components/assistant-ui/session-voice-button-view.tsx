import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import { InputGroupButton, Spinner, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { Check, Mic, Pause, RotateCw, TextCursorInput, TriangleAlert, X } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { cn } from "@/lib/utils";
import type { VoiceDictationPhase } from "@/systems/session/lib/voice-dictation-types";

import { MicrophoneMenu, type MicrophoneMenuProps } from "./session-voice-microphone-menu";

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
      className={cn(
        "flex h-4 items-center gap-px @max-[320px]/composer:hidden",
        frozen ? "text-subtle" : "text-fg-2"
      )}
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
  /**
   * The recording length limit. A prop rather than an import: the constant's module reaches the
   * daemon client, which the gallery prototype of this view must not load.
   */
  limitMs: number;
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

const PHASE_ANNOUNCEMENT = (locale: Locale): Partial<Record<VoiceDictationPhase, string>> => ({
  get recording() {
    return m.web_chat_recording({}, { locale });
  },
  get paused() {
    return m.web_chat_paused({}, { locale });
  },
  get transcribing() {
    return m.web_chat_transcribing({}, { locale });
  },
  get failed() {
    return m.web_chat_part_of_the_dictation_wasnt_transcribed({}, { locale });
  },
});

/** Outlined container that holds every dictation control while one is in progress. */
function DictationPill({ children, testId }: { children: ReactNode; testId: string }) {
  const locale = useLocale();

  return (
    <span
      role="group"
      aria-label={m.web_chat_voice_dictation({}, { locale })}
      data-slot="dictation"
      className="flex h-(--size-button-icon-default) min-w-0 max-w-full items-center gap-1 rounded-full whitespace-nowrap border border-line bg-canvas pr-0.5 pl-0.5 [&>button]:shrink-0"
      data-testid={testId}
    >
      {children}
    </span>
  );
}

function RecordingClock({ elapsedMs, limitMs }: { elapsedMs: number; limitMs: number }) {
  const locale = useLocale();

  const remaining = limitMs - elapsedMs;
  const warning = remaining <= LIMIT_WARNING_MS;
  return (
    <span
      className={cn(
        "shrink-0 font-mono tracking-mono text-small-body",
        warning ? "text-warning" : "text-fg-2"
      )}
      data-testid="composer-voice-elapsed"
    >
      {warning
        ? m.web_chat_format_elapsed_left(
            { format_elapsed: String(formatElapsed(Math.max(0, remaining))) },
            { locale }
          )
        : formatElapsed(elapsedMs)}
    </span>
  );
}

/** The pill while recording or paused: discard, status and level, pause or resume, finish. */
function RecordingPill({
  paused,
  announcement,
  elapsedMs,
  limitMs,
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
  limitMs: number;
  levels: readonly number[];
  atLimit: boolean;
  onStop?: () => void;
  onPause?: () => void;
  onResume?: () => void;
  onCancel?: () => void;
  microphone?: MicrophoneMenuProps;
}) {
  const locale = useLocale();

  const status = paused ? (
    <Pause aria-hidden="true" className="size-3 shrink-0 text-subtle" />
  ) : (
    <span
      aria-hidden="true"
      className="size-2 shrink-0 rounded-full bg-destructive motion-safe:animate-pulse"
      data-testid="composer-voice-recording-dot"
    />
  );
  return (
    <DictationPill testId="composer-voice-recording">
      {announcement}
      <InputGroupButton
        size="tool-icon"
        className="rounded-full"
        aria-label={m.web_chat_discard_recording({}, { locale })}
        title={m.web_chat_discard_esc({}, { locale })}
        data-testid="composer-voice-cancel"
        onClick={onCancel}
      >
        <X aria-hidden="true" />
      </InputGroupButton>
      {microphone ? <MicrophoneMenu status={status} microphone={microphone} /> : status}
      {levels.length > 0 ? <RecordingLevelMeter levels={levels} frozen={paused} /> : null}
      <RecordingClock elapsedMs={elapsedMs} limitMs={limitMs} />
      {paused ? (
        <InputGroupButton
          size="tool-icon"
          className="rounded-full"
          aria-label={m.web_chat_resume_recording({}, { locale })}
          title={
            atLimit
              ? m.web_chat_the_recording_reached_its_value_minute_limit(
                  { value: limitMs / 60_000 },
                  { locale }
                )
              : m.web_chat_resume_p({}, { locale })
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
          aria-label={m.web_chat_pause_recording({}, { locale })}
          title={m.web_chat_pause_p({}, { locale })}
          data-testid="composer-voice-pause"
          onClick={onPause}
        >
          <Pause aria-hidden="true" />
        </InputGroupButton>
      )}
      <InputGroupButton
        size="tool-icon"
        className="rounded-full text-brand-strong hover:text-brand-strong"
        aria-label={m.web_chat_finish_and_transcribe({}, { locale })}
        title={m.web_chat_done_enter({}, { locale })}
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
  const locale = useLocale();

  const parts =
    failedParts === 1
      ? m.web_chat_1_part({}, { locale })
      : m.web_chat_failed_parts_parts({ failed_parts: failedParts }, { locale });
  return (
    <DictationPill testId="composer-voice-failed">
      {announcement}
      <InputGroupButton
        size="tool-icon"
        className="rounded-full"
        aria-label={m.web_chat_discard_dictation({}, { locale })}
        title={m.web_chat_discard_esc({}, { locale })}
        data-testid="composer-voice-cancel"
        onClick={onCancel}
      >
        <X aria-hidden="true" />
      </InputGroupButton>
      <TriangleAlert aria-hidden="true" className="size-3 shrink-0 text-warning" />
      <span
        className="min-w-0 truncate text-small-body text-fg-2 @max-[320px]/composer:sr-only"
        data-testid="composer-voice-failed-parts"
      >
        {parts}
        {m.web_chat_not_transcribed({}, { locale })}
      </span>
      {/* A narrow composer shows a short label, so the warning never needs truncation. */}
      <span
        aria-hidden="true"
        className="hidden min-w-0 truncate text-small-body text-fg-2 @max-[320px]/composer:inline"
      >
        {m.web_chat_failed_parts_failed({ failed_parts: failedParts }, { locale })}
      </span>
      <InputGroupButton
        size="tool-icon"
        className="rounded-full"
        aria-label={m.web_chat_keep_the_text_transcribed_so_far({}, { locale })}
        title={m.web_chat_keep_the_text_transcribed_so_far_and_drop({}, { locale })}
        data-testid="composer-voice-keep"
        onClick={onKeepTranscribed}
      >
        <TextCursorInput aria-hidden="true" />
      </InputGroupButton>
      <InputGroupButton
        size="tool-icon"
        className="rounded-full text-brand-strong hover:text-brand-strong"
        aria-label={m.web_chat_retry_transcription({}, { locale })}
        title={m.web_chat_retry_enter({}, { locale })}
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
  limitMs,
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
  const locale = useLocale();

  const announcement = (
    <span aria-live="polite" className="sr-only">
      {PHASE_ANNOUNCEMENT(locale)[phase] ?? ""}
    </span>
  );
  if (phase === "recording" || phase === "paused") {
    return (
      <RecordingPill
        paused={phase === "paused"}
        announcement={announcement}
        elapsedMs={elapsedMs}
        limitMs={limitMs}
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
          aria-label={m.web_chat_transcribing_dictation({}, { locale })}
          aria-busy="true"
          className="flex size-button-icon-default items-center justify-center text-fg-2"
        >
          <Spinner aria-hidden="true" className="size-3" />
        </span>
        <InputGroupButton
          size="tool-icon"
          className="rounded-full"
          aria-label={m.web_chat_cancel_transcription({}, { locale })}
          title={m.web_chat_cancel_esc({}, { locale })}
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
        aria-label={m.web_chat_starting_the_microphone({}, { locale })}
        title={m.web_chat_esc_to_cancel({}, { locale })}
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
            aria-label={m.web_chat_dictate({}, { locale })}
            data-testid="composer-voice-button"
            disabled={disabled}
            onClick={onStart}
          />
        }
      >
        <Mic aria-hidden="true" />
      </TooltipTrigger>
      <TooltipContent>{m.web_chat_dictate({}, { locale })}</TooltipContent>
    </Tooltip>
  );
}
