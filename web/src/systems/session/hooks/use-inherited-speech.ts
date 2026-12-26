import { use, useLayoutEffect } from "react";
import { useSelector } from "@xstate/store-react";
import { useQueryClient } from "@tanstack/react-query";
import { SpeechContext } from "../lib/session-speech-context";
import { sessionSpeech } from "../lib/session-speech-coordinator";
import { sameSpeechScope } from "../lib/session-speech-types";
import { createInheritedSpeechAccessTracker } from "../lib/session-speech-access";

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
  messageIds?: readonly string[]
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
    if (!available || (messageIds && !messageIds.includes(key.messageId))) sessionSpeech.stop(key);
  }, [available, context, key, messageIds, sourceSessionId]);
  return available ? context : null;
}

/** Query authorization outlives virtualized inherited rows and their local guards. */
export function useInheritedSpeechAccessGuard() {
  const scope = use(SpeechContext)?.scope;
  const client = useQueryClient();
  useLayoutEffect(() => {
    if (!scope) return;
    const access = createInheritedSpeechAccessTracker(client, scope);
    const check = () => {
      const key = sessionSpeech.store.getSnapshot().context.key;
      if (key?.inheritedPath && sameSpeechScope(key, scope) && access.accessLost(key)) {
        sessionSpeech.stop(key);
      }
    };
    const unsubscribe = client.getQueryCache().subscribe(event => {
      access.observe(event);
      if (
        event.type === "updated" &&
        (event.action.type === "success" || event.action.type === "error")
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
