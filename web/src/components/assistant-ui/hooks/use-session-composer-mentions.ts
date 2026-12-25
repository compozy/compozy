import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { attachToSessionComposer } from "@/systems/session/lib/session-composer-append";

import type { ComposerFileReferenceTarget } from "./use-composer-file-references";
import { useMentionWorkspaceId } from "./use-mention-workspace-id";

/**
 * Where a row of the Files tree or a folder that is dropped on a session becomes a mention;
 * undefined when its composer takes no text.
 */
export function useSessionComposerMentions(
  sessionId: string,
  canPrompt: boolean
): ComposerFileReferenceTarget | undefined {
  const workspaceId = useMentionWorkspaceId();
  const computerId = useCurrentComputerId();
  if (!canPrompt || !workspaceId) return undefined;
  return {
    sessionId,
    workspaceId,
    // The lookup can end after the operator opens another session: the text waits here.
    onText: text => attachToSessionComposer(sessionId, computerId, { text }),
  };
}
