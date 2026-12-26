import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { Pause, Play, RotateCcw, Square } from "@compozy/ui/icons";

import type { SpeechFailure, SpeechPhase } from "../lib/session-speech-types";

export interface SessionSpeechControlsViewProps {
  phase: SpeechPhase;
  failure: SpeechFailure | null;
  onPause(): void;
  onResume(): void;
  onStop(): void;
  onReplay(): void;
}
export function SessionSpeechControlsView({
  phase,
  failure,
  onPause,
  onResume,
  onStop,
  onReplay,
}: SessionSpeechControlsViewProps) {
  const locale = useLocale();
  if (phase === "idle") return null;
  const pause = phase === "playing" || phase === "loading";
  const replay = phase === "ended" || phase === "error";
  const status =
    phase === "error"
      ? failure === "unavailable"
        ? m.web_chat_speech_unavailable({}, { locale })
        : failure === "too-long"
          ? m.web_chat_speech_too_long({}, { locale })
          : m.web_chat_speech_failed({}, { locale })
      : phase === "ended"
        ? m.web_chat_speech_ended({}, { locale })
        : phase === "paused"
          ? m.web_chat_speech_paused({}, { locale })
          : phase === "loading"
            ? m.web_chat_speech_loading({}, { locale })
            : m.web_chat_speech_playing({}, { locale });
  const label = pause
    ? m.web_chat_speech_pause({}, { locale })
    : replay
      ? m.web_chat_speech_replay({}, { locale })
      : m.web_chat_speech_resume({}, { locale });
  const stopLabel = m.web_chat_speech_stop({}, { locale });
  const Glyph = pause ? Pause : replay ? RotateCcw : Play;
  return (
    <div
      className="flex flex-wrap items-center gap-1.5 text-transcript-meta text-muted-foreground"
      data-testid="session-speech-controls"
    >
      <span role={phase === "error" ? "alert" : "status"}>{status}</span>
      <Button
        aria-label={label}
        title={label}
        variant="quiet"
        size="icon-xs"
        type="button"
        onClick={pause ? onPause : replay ? onReplay : onResume}
      >
        <Glyph aria-hidden="true" />
      </Button>
      <Button
        aria-label={stopLabel}
        title={stopLabel}
        variant="quiet"
        size="icon-xs"
        type="button"
        onClick={onStop}
      >
        <Square aria-hidden="true" />
      </Button>
    </div>
  );
}
