import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import { QueryClientContext } from "@tanstack/react-query";
import { use } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { normalizeComputerId } from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";
import type { FileReference } from "@/systems/files";
import { sessionFileReferenceText } from "@/systems/session/lib/session-file-reference";

/** The session whose folder a composer's mentions resolve against. */
export interface ComposerFileReferenceTarget {
  sessionId: string;
  workspaceId: string;
  /** Takes the text of a dropped file or folder. */
  onText: (text: string) => void;
}

/**
 * Turns a row dropped from the Files tree into its mention. Undefined for a composer without a
 * session: a mention has no folder to resolve against there.
 */
export function useComposerFileReferences(
  target: ComposerFileReferenceTarget | undefined
): ((reference: FileReference) => void) | undefined {
  const locale = useLocale();
  const queryClient = use(QueryClientContext);
  const computerId = useCurrentComputerId();
  if (!target || !queryClient) return undefined;
  const { sessionId, workspaceId, onText } = target;
  return reference => {
    if (normalizeComputerId(reference.root.computerId) !== computerId) {
      notifyUser({
        message: m.web_chat_this_file_is_on_another_computer({}, { locale }),
        tone: "error",
      });
      return;
    }
    void sessionFileReferenceText(
      queryClient,
      { sessionId, workspaceId, computerId },
      reference
    ).then(onText, () =>
      notifyUser({
        message: m.web_chat_couldnt_add_the_file_to_the_chat({}, { locale }),
        tone: "error",
      })
    );
  };
}
