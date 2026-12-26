import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import type { Locale } from "@compozy/i18n";
import { Button, toast } from "@compozy/ui";
import { Volume2, VolumeOff } from "@compozy/ui/icons";
import { useSelector } from "@xstate/store-react";
import { useQueryClient } from "@tanstack/react-query";
import { use, type ReactNode } from "react";

import { useSessionSpeechScope, useSpeechHistoryGuard } from "../hooks/use-session-speech-scope";
import { useSpeechAccessGuard } from "../hooks/use-inherited-speech";
import { sessionSpeech } from "../lib/session-speech-coordinator";
import { createSpeechAccessGuard } from "../lib/session-speech-access";
import { SpeechContext, SessionSpeechSourceContext } from "../lib/session-speech-context";
import { SessionRuntimeRenderContext } from "../lib/session-runtime-render-context-value";
import { nativeSpeechEngine, selectLocalSpeechVoice } from "../lib/session-speech-native";
import { segmentSpeechText, type SpeechPreparation } from "../lib/session-speech-text";
import {
  sameSpeechKey,
  sameSpeechScope,
  type SpeechKey,
  type SpeechPhase,
  type SpeechPreferences,
} from "../lib/session-speech-types";
import { SessionSpeechControlsView } from "./session-speech-controls-view";

/** Owner lifetime is the pane, not the virtualized message row. */
export function SessionSpeechScope({
  sessionId,
  workspaceId,
  readOnly = false,
  children,
}: {
  sessionId: string;
  workspaceId: string;
  readOnly?: boolean;
  children: ReactNode;
}) {
  const runtime = use(SessionRuntimeRenderContext);
  const ownerWorkspaceId = runtime?.sessionId === sessionId ? runtime.workspaceId : workspaceId;
  const ownerProfileName =
    runtime?.sessionId === sessionId ? runtime.sessionProfileName : undefined;
  const value = useSessionSpeechScope(sessionId, ownerWorkspaceId, readOnly, ownerProfileName);
  return (
    <SpeechContext value={value}>
      <SpeechHistoryGuard />
      {children}
    </SpeechContext>
  );
}

function SpeechHistoryGuard() {
  useSpeechHistoryGuard();
  useSpeechAccessGuard();
  return null;
}

function speechActionLabel(phase: SpeechPhase, available: boolean, locale: Locale) {
  switch (phase) {
    case "playing":
    case "loading":
      return m.web_chat_speech_pause({}, { locale });
    case "paused":
      return m.web_chat_speech_resume({}, { locale });
    default:
      return available
        ? m.web_chat_speech_read_aloud({}, { locale })
        : m.web_chat_speech_unavailable({}, { locale });
  }
}

function startSpeech(
  key: SpeechKey,
  prepared: SpeechPreparation,
  preferences: SpeechPreferences,
  locale: Locale
) {
  if (prepared.kind === "empty") return;
  if (prepared.kind === "too-long") {
    toast.error(m.web_chat_speech_too_long({}, { locale }));
    return;
  }
  if (prepared.kind === "failed") {
    toast.error(m.web_chat_speech_failed({}, { locale }));
    return;
  }
  const engine = nativeSpeechEngine(locale, preferences);
  if (!engine) {
    toast.error(m.web_chat_speech_unavailable({}, { locale }));
    return;
  }
  try {
    const segments = segmentSpeechText(prepared.text, preferences.language || locale);
    sessionSpeech.start({ key, segments, preferences }, engine);
  } catch {
    toast.error(m.web_chat_speech_too_long({}, { locale }));
  }
}

export function SessionSpeechAction({
  messageId,
  prepared,
}: {
  messageId: string;
  prepared: SpeechPreparation;
}) {
  const locale = useLocale();
  const client = useQueryClient();
  const context = use(SpeechContext);
  const source = use(SessionSpeechSourceContext) ?? { sourceSessionId: null };
  const own = useSelector(sessionSpeech.store, snapshot =>
    context !== null &&
    sameSpeechKey(snapshot.context.key, { ...context.scope, messageId, ...source })
      ? snapshot.context.phase
      : "idle"
  );
  if (!context || prepared.kind === "empty") return null;
  const { scope, device } = context;
  const key: SpeechKey = { ...scope, messageId, ...source };
  const available = selectLocalSpeechVoice(device.voices, device.preferences, locale) !== null;
  const playing = own === "playing" || own === "loading";
  const active = playing || own === "paused";
  const label = speechActionLabel(own, available, locale);
  const start = () => {
    // Reject a denied candidate before the shared coordinator disposes the current owner.
    if (createSpeechAccessGuard(client, scope)(key)) {
      toast.error(m.web_chat_speech_failed({}, { locale }));
      return;
    }
    startSpeech(key, prepared, device.preferences, locale);
  };
  return (
    <Button
      aria-label={label}
      title={label}
      variant="quiet"
      size="icon-xs"
      type="button"
      data-testid="assistant-message-read-aloud"
      disabled={!available && !active}
      aria-pressed={active}
      onClick={
        playing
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
    const engine = nativeSpeechEngine(locale, context.device.preferences);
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
