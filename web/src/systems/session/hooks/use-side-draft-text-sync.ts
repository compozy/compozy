import { useAui, useAuiEvent } from "@assistant-ui/react";
import { useEffect, useEffectEvent } from "react";

/**
 * Keeps a draft's text and its assistant-ui composer in step (dictation writes through the
 * composer). The draft text seeds the composer; each composer write reaches the draft through the
 * composer's `textChange` event, so mounting an empty composer never wipes the draft.
 */
export function useSideDraftTextSync(text: string, onTextChange: (text: string) => void) {
  const aui = useAui();
  const toComposer = useEffectEvent((next: string) => {
    if (aui.composer.getState().text !== next) aui.composer.setText(next);
  });
  useEffect(() => toComposer(text), [text]);
  // The listener always sees the latest draft text: a write that seeded it is not an edit.
  useAuiEvent("composer.textChange", ({ text: next }) => {
    if (next !== text) onTextChange(next);
  });
  return (next: string) => {
    aui.composer.setText(next, { origin: "user" });
    onTextChange(next);
  };
}
