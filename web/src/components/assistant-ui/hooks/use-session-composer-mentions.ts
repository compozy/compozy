import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { attachToSessionComposer } from "@/systems/session/lib/session-composer-append";

import type { ComposerFileReferenceTarget } from "./use-composer-file-references";
import { useMentionWorkspaceId } from "./use-mention-workspace-id";

export interface SessionComposerMentions {
  /** The workspace that `@` searches; empty for a host without a session runtime. */
  workspaceId: string;
  /** The target of a row dropped from the Files tree; undefined when the composer takes no text. */
  fileReferences: ComposerFileReferenceTarget | undefined;
}

/** Where the mentions of a session's composer resolve, from the `@` picker or from a drop. */
export function useSessionComposerMentions(
  sessionId: string,
  canPrompt: boolean
): SessionComposerMentions {
  const workspaceId = useMentionWorkspaceId();
  const computerId = useCurrentComputerId();
  return {
    workspaceId,
    fileReferences:
      canPrompt && workspaceId
        ? {
            sessionId,
            workspaceId,
            // The lookup can end after the operator opens another session: the text waits here.
            onText: text => attachToSessionComposer(sessionId, computerId, { text }),
          }
        : undefined,
  };
}
