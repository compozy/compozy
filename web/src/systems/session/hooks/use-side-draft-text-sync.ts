import { useAui, useAuiState } from "@assistant-ui/react";
import { useEffect, useEffectEvent } from "react";

/**
 * Keeps a draft's text and its assistant-ui composer in step (dictation writes through the
 * composer). The draft text seeds the composer first; a composer change only reaches the draft
 * once the composer really holds it, so mounting never wipes the draft.
 */
export function useSideDraftTextSync(text: string, onTextChange: (text: string) => void) {
  const aui = useAui();
  const composerText = useAuiState(state => state.composer.text);
  const toComposer = useEffectEvent((next: string) => {
    if (aui.composer.getState().text !== next) aui.composer.setText(next);
  });
  const toDraft = useEffectEvent((next: string) => {
    if (aui.composer.getState().text === next && next !== text) onTextChange(next);
  });
  useEffect(() => toComposer(text), [text]);
  useEffect(() => toDraft(composerText), [composerText]);
  return (next: string) => {
    aui.composer.setText(next);
    onTextChange(next);
  };
}
