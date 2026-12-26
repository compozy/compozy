import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import { Button, toast } from "@compozy/ui";
import { Volume2, VolumeOff } from "@compozy/ui/icons";
import { useSelector } from "@xstate/store-react";
import { use, useMemo, type ReactNode } from "react";

import { useSessionSpeechScope, useSpeechHistoryGuard } from "../hooks/use-session-speech-scope";
import { sessionSpeech } from "../lib/session-speech-coordinator";
import { SpeechContext, SessionSpeechSourceContext } from "../lib/session-speech-context";
import { nativeSpeechEngine, selectLocalSpeechVoice } from "../lib/session-speech-native";
import { extractSpeechText, segmentSpeechText } from "../lib/session-speech-text";
import { sameSpeechKey, sameSpeechScope, type SpeechKey } from "../lib/session-speech-types";
import { SessionSpeechControlsView } from "./session-speech-controls-view";

/** Owner lifetime is the pane, not the virtualized message row. */
export function SessionSpeechScope({
  sessionId,
  workspaceId,
  children,
}: {
  sessionId: string;
  workspaceId: string;
  children: ReactNode;
}) {
  const value = useSessionSpeechScope(sessionId, workspaceId);
  return (
    <SpeechContext value={value}>
      <SpeechHistoryGuard />
      {children}
    </SpeechContext>
  );
}

function SpeechHistoryGuard() {
  useSpeechHistoryGuard();
  return null;
}

export function SessionSpeechAction({
  messageId,
  content,
}: {
  messageId: string;
  content: unknown;
}) {
  const locale = useLocale();
  const context = use(SpeechContext);
  const sourceSessionId = use(SessionSpeechSourceContext);
  const hasScope = context !== null;
  const text = useMemo(() => (hasScope ? extractSpeechText(content) : ""), [content, hasScope]);
  const own = useSelector(sessionSpeech.store, snapshot =>
    context !== null &&
    sameSpeechKey(snapshot.context.key, { ...context.scope, messageId, sourceSessionId })
      ? snapshot.context.phase
      : "idle"
  );
  if (!context || !text) return null;
  const { scope, device } = context;
  const key: SpeechKey = { ...scope, messageId, sourceSessionId };
  const available = selectLocalSpeechVoice(device.voices, device.preferences, locale) !== null;
  const label =
    own === "playing" || own === "loading"
      ? m.web_chat_speech_pause({}, { locale })
      : own === "paused"
        ? m.web_chat_speech_resume({}, { locale })
        : available
          ? m.web_chat_speech_read_aloud({}, { locale })
          : m.web_chat_speech_unavailable({}, { locale });
  const start = () => {
    const engine = nativeSpeechEngine(locale);
    if (!engine) return;
    try {
      const segments = segmentSpeechText(text, device.preferences.language || locale);
      sessionSpeech.start({ key, segments, preferences: device.preferences }, engine);
    } catch {
      toast.error(m.web_chat_speech_too_long({}, { locale }));
    }
  };
  return (
    <Button
      aria-label={label}
      title={label}
      variant="quiet"
      size="icon-xs"
      type="button"
      data-testid="assistant-message-read-aloud"
      disabled={!available && own !== "playing" && own !== "loading" && own !== "paused"}
      aria-pressed={own === "loading" || own === "playing" || own === "paused"}
      onClick={
        own === "playing" || own === "loading"
          ? () => sessionSpeech.pause(key)
          : own === "paused"
            ? () => sessionSpeech.resume(key)
            : start
      }
    >
      {available ? <Volume2 aria-hidden="true" /> : <VolumeOff aria-hidden="true" />}
    </Button>
  );
}

export function SessionSpeechControls() {
  const locale = useLocale();
  const context = use(SpeechContext);
  const state = useSelector(sessionSpeech.store, snapshot => snapshot.context);
  const key = state.key;
  if (!context || !key || !sameSpeechScope(key, context.scope)) return null;
  const replay = () => {
    const engine = nativeSpeechEngine(locale);
    if (engine) sessionSpeech.replay(key, context.device.preferences, engine);
    else toast.error(m.web_chat_speech_unavailable({}, { locale }));
  };
  return (
    <SessionSpeechControlsView
      phase={state.phase}
      failure={state.failure}
      onPause={() => sessionSpeech.pause(key)}
      onResume={() => sessionSpeech.resume(key)}
      onStop={() => sessionSpeech.stop(key)}
      onReplay={replay}
    />
  );
}
