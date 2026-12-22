import { useAui } from "@assistant-ui/react";
import { useSelector } from "@xstate/store-react";
import { useEffect, useEffectEvent } from "react";

import {
  sessionComposerArrivalsStore,
  sessionStore,
  takeSessionComposerArrivals,
} from "@/systems/session";
import { appendToComposerDraft } from "@/systems/session/lib/session-side";

/** Takes the files and text that another window sent to this composer, after the operator's own draft. */
export function useSessionComposerArrivals({
  sessionId,
  draftText,
  ready,
  isRestoring,
  focus,
}: {
  sessionId: string;
  draftText: string;
  ready: boolean;
  isRestoring: () => boolean;
  focus: () => void;
}) {
  const aui = useAui();
  const waiting = useSelector(
    sessionComposerArrivalsStore,
    state => state.context.arrivals[sessionId]
  );
  const take = useEffectEvent(() => {
    if (isRestoring()) return;
    const arrivals = takeSessionComposerArrivals(sessionId);
    if (arrivals.length === 0) return;
    let text = draftText;
    for (const arrival of arrivals) {
      // The attachment tile shows an upload that fails or passes a limit.
      if (arrival.file) void aui.composer.addAttachment(arrival.file);
      if (!text.includes(arrival.text)) text = appendToComposerDraft(text, arrival.text);
    }
    if (text !== draftText) {
      sessionStore.trigger.composerDraftChanged({ sessionId, text });
      aui.composer.setText(text);
    }
    focus();
  });
  useEffect(() => {
    if (waiting && ready) take();
  }, [waiting, ready]);
}
