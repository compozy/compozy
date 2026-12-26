import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import type { Locale } from "@compozy/i18n";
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
function speechStatus(phase: SpeechPhase, failure: SpeechFailure | null, locale: Locale) {
  switch (phase) {
    case "error":
      if (failure === "unavailable") return m.web_chat_speech_unavailable({}, { locale });
      if (failure === "too-long") return m.web_chat_speech_too_long({}, { locale });
      return m.web_chat_speech_failed({}, { locale });
    case "ended":
      return m.web_chat_speech_ended({}, { locale });
    case "paused":
      return m.web_chat_speech_paused({}, { locale });
    case "loading":
      return m.web_chat_speech_loading({}, { locale });
    case "playing":
      return m.web_chat_speech_playing({}, { locale });
    case "idle":
      return "";
  }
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
  const status = speechStatus(phase, failure, locale);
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
      <span role="status">{status}</span>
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
