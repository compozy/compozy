import type { ReactNode } from "react";

import { SessionComposerDropRoot } from "./session-attachment-drop-overlay";
import type { SessionMessageEdit } from "./session-message-edit-context";
import { useSessionComposerMentions } from "./hooks/use-session-composer-mentions";

/**
 * Takes drops on the complete session, transcript and composer: a file that lands beside the
 * composer still reaches it. It takes them under the same conditions as the composer.
 */
export function SessionThreadDropPane({
  canPrompt,
  children,
  edit,
  readOnly,
  sessionId,
}: {
  canPrompt: boolean;
  children: ReactNode;
  edit: SessionMessageEdit;
  readOnly: boolean;
  sessionId: string;
}) {
  const accepts = !readOnly && !edit.pending && (canPrompt || edit.active);
  const fileReferences = useSessionComposerMentions(sessionId, accepts);
  return (
    <SessionComposerDropRoot disabled={!accepts} fileReferences={fileReferences} variant="pane">
      {children}
    </SessionComposerDropRoot>
  );
}
