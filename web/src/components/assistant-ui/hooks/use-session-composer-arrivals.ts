import { useAui } from "@assistant-ui/react";
import { useSelector } from "@xstate/store-react";
import { useEffect, useEffectEvent } from "react";

import {
  sessionComposerArrivalsStore,
  sessionStore,
  takeSessionComposerArrivals,
} from "@/systems/session";

/**
 * Whole lines only: the address of a page can start with the address of another page. A mention
 * in the draft ends with a space, which is not part of the text.
 */
function hasLines(draft: string, text: string): boolean {
  return `\n${draft.replace(/[ \t]+$/gmu, "")}\n`.includes(`\n${text}\n`);
}

/**
 * Takes the files and text that another window sent to this composer. The composer itself adds the
 * text after the operator's own draft. `ready` is false until that draft and its files are back.
 */
export function useSessionComposerArrivals(sessionId: string, ready: boolean) {
  const aui = useAui();
  const waiting = useSelector(
    sessionComposerArrivalsStore,
    state => state.context.arrivals[sessionId]
  );
  const take = useEffectEvent(() => {
    const arrivals = takeSessionComposerArrivals(sessionId);
    if (arrivals.length === 0) return;
    const { text: draft } = aui.composer.getState();
    const texts = new Set<string>();
    for (const { file, text } of arrivals) {
      // The attachment tile shows an upload that fails or passes a limit.
      if (file) void aui.composer.addAttachment(file);
      if (!hasLines(draft, text)) texts.add(text);
    }
    sessionStore.trigger.composerTextAppended({ sessionId, text: [...texts].join("\n\n") });
  });
  useEffect(() => {
    if (waiting && ready) take();
  }, [waiting, ready]);
}
