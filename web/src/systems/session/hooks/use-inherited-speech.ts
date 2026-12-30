import { use, useLayoutEffect } from "react";
import { useSelector } from "@xstate/store-react";
import { useQueryClient } from "@tanstack/react-query";
import { SpeechContext } from "../lib/session-speech-context";
import { sessionSpeech } from "../lib/session-speech-coordinator";
import { sameSpeechScope } from "../lib/session-speech-types";
import { createSpeechAccessGuard } from "../lib/session-speech-access";
import { speechMessageHasFailedTurn } from "../lib/session-speech-failure";

interface InheritedSpeechMessage {
  id: string;
  metadata?: unknown;
}

export function useStopInheritedSpeech() {
  const context = use(SpeechContext);
  return () => {
    const key = sessionSpeech.store.getSnapshot().context.key;
    if (context && key?.sourceSessionId && sameSpeechScope(key, context.scope))
      sessionSpeech.stop(key);
  };
}

/** A source becoming unavailable is not the same as its virtualized row unmounting. */
export function useGuardInheritedSpeech(
  sourceSessionId: string,
  available: boolean,
  messages?: readonly InheritedSpeechMessage[],
  rangeExhausted = false
) {
  const context = use(SpeechContext);
  const key = useSelector(sessionSpeech.store, snapshot => snapshot.context.key);
  useLayoutEffect(() => {
    if (
      !context ||
      !key ||
      key.sourceSessionId !== sourceSessionId ||
      !sameSpeechScope(key, context.scope)
    )
      return;
    const message = messages?.find(item => item.id === key.messageId);
    // On remount after cache eviction only the newest page may be loaded.
    // A known failure revokes speech immediately; absence requires the whole range.
    if (
      !available ||
      (message && speechMessageHasFailedTurn(message)) ||
      (rangeExhausted && messages && !message)
    )
      sessionSpeech.stop(key);
  }, [available, context, key, messages, rangeExhausted, sourceSessionId]);
  return available ? context : null;
}

/** Owner and origin authorization outlive virtualized rows and their local guards. */
export function useSpeechAccessGuard() {
  const scope = use(SpeechContext)?.scope;
  const client = useQueryClient();
  useLayoutEffect(() => {
    if (!scope) return;
    const accessLost = createSpeechAccessGuard(client, scope);
    const check = () => {
      const key = sessionSpeech.store.getSnapshot().context.key;
      if (key && sameSpeechScope(key, scope) && accessLost(key)) {
        sessionSpeech.stop(key);
      }
    };
    const unsubscribe = client.getQueryCache().subscribe(event => {
      if (
        event.type === "updated" &&
        (event.action.type === "success" ||
          event.action.type === "error" ||
          event.action.type === "failed")
      ) {
        check();
      }
    });
    const speechSubscription = sessionSpeech.store.subscribe(check);
    check();
    return () => {
      unsubscribe();
      speechSubscription.unsubscribe();
    };
  }, [client, scope]);
}
