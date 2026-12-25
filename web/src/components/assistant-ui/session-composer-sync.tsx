import { useEffect, useEffectEvent } from "react";
import { useAuiState } from "@assistant-ui/react";

import { useSessionFirstPrompt } from "@/systems/session";
import type { SessionComposerState } from "./hooks/use-session-composer-state";
import { useSessionComposerSync } from "./hooks/use-session-composer-sync";

export interface SessionComposerSyncProps {
  sessionId: string;
  composer: SessionComposerState;
  /** The session can take a prompt, so a waiting first prompt may leave. */
  canPrompt: boolean;
  /** The composer became empty: it has no text and no files. */
  onEmptied: () => void;
}

/**
 * Everything of a thread that follows the composer text without showing it. It renders nothing, so
 * a keystroke costs this leaf and not the thread. Mount it after the composer: the draft, its files
 * and a first prompt need the editor in place.
 */
export function SessionComposerSync({
  sessionId,
  composer,
  canPrompt,
  onEmptied,
}: SessionComposerSyncProps) {
  useSessionComposerSync(sessionId, composer);
  useSessionFirstPrompt({ canPrompt, sessionId });
  const empty = useAuiState(
    state => state.composer.text.length === 0 && state.composer.attachments.length === 0
  );
  const emptied = useEffectEvent(onEmptied);
  useEffect(() => {
    if (empty) emptied();
  }, [empty]);
  return null;
}
