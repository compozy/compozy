import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import { Button, toast } from "@compozy/ui";
import { Volume2, VolumeOff } from "@compozy/ui/icons";
import { useSelector } from "@xstate/store-react";
import { createContext, use, useId, useLayoutEffect, useMemo, type ReactNode } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { onAccountScopeEvicted } from "@/lib/computer-scope";
import { useSessionSpeechDevice } from "../hooks/use-session-speech-device";
import { sessionSpeech } from "../lib/session-speech-coordinator";
import {
  createNativeSpeechEngine,
  nativeSpeechSynthesis,
  selectLocalSpeechVoice,
} from "../lib/session-speech-native";
import { extractSpeechText, segmentSpeechText } from "../lib/session-speech-text";
import {
  sameSpeechKey,
  sameSpeechScope,
  type SpeechKey,
  type SpeechScope,
} from "../lib/session-speech-types";
import {
  SessionTranscriptMessagesContext,
  SessionTranscriptStatusContext,
} from "../lib/session-transcript-thread-context-value";
import { SessionSpeechControlsView } from "./session-speech-controls-view";

const SpeechContext = createContext<{
  scope: SpeechScope;
  device: ReturnType<typeof useSessionSpeechDevice>;
} | null>(null);
export const SessionSpeechSourceContext = createContext<string | null>(null);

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
  const computerId = useCurrentComputerId();
  const ownerId = useId();
  const scope = useMemo(
    () => ({ ownerId, computerId, workspaceId, sessionId }),
    [ownerId, computerId, workspaceId, sessionId]
  );
  const device = useSessionSpeechDevice();
  useLayoutEffect(() => {
    const stop = () => sessionSpeech.stopScope(scope);
    const unregister = onAccountScopeEvicted(stop);
    window.addEventListener("pagehide", stop);
    return () => {
      unregister();
      window.removeEventListener("pagehide", stop);
      stop();
    };
  }, [scope]);
  return (
    <SpeechContext value={{ scope, device }}>
      <SpeechHistoryGuard />
      {children}
    </SpeechContext>
  );
}

function SpeechHistoryGuard() {
  const context = use(SpeechContext);
  const messages = use(SessionTranscriptMessagesContext);
  const status = use(SessionTranscriptStatusContext);
  const key = useSelector(sessionSpeech.store, snapshot => snapshot.context.key);
  useLayoutEffect(() => {
    if (!context || !key || !sameSpeechScope(key, context.scope) || key.sourceSessionId) return;
    if (status === "error" || (messages && !messages.some(message => message.id === key.messageId)))
      sessionSpeech.stop(key);
  }, [context, key, messages, status]);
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
  const text = useMemo(() => extractSpeechText(content), [content]);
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
    const synth = nativeSpeechSynthesis();
    if (!synth) return;
    try {
      const segments = segmentSpeechText(text, device.preferences.language || locale);
      sessionSpeech.start(
        { key, segments, preferences: device.preferences },
        createNativeSpeechEngine(synth, value => new SpeechSynthesisUtterance(value), locale)
      );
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
  const context = use(SpeechContext);
  const state = useSelector(sessionSpeech.store, snapshot => snapshot.context);
  const key = state.key;
  if (!context || !key || !sameSpeechScope(key, context.scope)) return null;
  return (
    <SessionSpeechControlsView
      phase={state.phase}
      failure={state.failure}
      onPause={() => sessionSpeech.pause(key)}
      onResume={() => sessionSpeech.resume(key)}
      onStop={() => sessionSpeech.stop(key)}
      onReplay={() => sessionSpeech.replay(key)}
    />
  );
}

export function useStopInheritedSpeech() {
  const context = use(SpeechContext);
  return () => {
    const key = sessionSpeech.store.getSnapshot().context.key;
    if (context && key?.sourceSessionId && sameSpeechScope(key, context.scope))
      sessionSpeech.stop(key);
  };
}
