import { use, useLayoutEffect } from "react";
import { useSelector } from "@xstate/store-react";
import { SpeechContext } from "../lib/session-speech-context";
import { sessionSpeech } from "../lib/session-speech-coordinator";
import { sameSpeechScope } from "../lib/session-speech-types";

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
  const scope = context?.scope;
  // A whole inherited range can disappear on predecessor-detail denial. Its
  // lifetime owns source access; ordinary virtualized message rows do not.
  useLayoutEffect(
    () => () => {
      const active = sessionSpeech.store.getSnapshot().context.key;
      if (scope && active?.sourceSessionId === sourceSessionId && sameSpeechScope(active, scope)) {
        sessionSpeech.stop(active);
      }
    },
    [scope, sourceSessionId]
  );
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
