import { useAui, useAuiState } from "@assistant-ui/react";
import { use } from "react";

import { SessionMessageEditContext } from "@/components/assistant-ui/session-message-edit-context";
import { sessionMessageFiles } from "../lib/session-attachment-items";
import { useSessionMessageActionGate } from "./use-session-message-action-gate";

export function useSessionRewindMessageAction() {
  const aui = useAui();
  const gate = useSessionMessageActionGate();
  const edit = use(SessionMessageEditContext);
  const text = useAuiState(state =>
    state.message.content.flatMap(part => (part.type === "text" ? [part.text] : [])).join("\n")
  );

  // Selecting text is local. Only submission asks the daemon to validate and rewind.
  // Attachment-only messages (empty text) omit Edit message while keeping Fork and Rewind to here.
  return {
    available: gate.durable && edit !== null && text.trim().length > 0,
    busy: edit?.pending ?? false,
    trigger: () =>
      edit?.start(gate.messageId, text, sessionMessageFiles(aui.message.getState().content)),
  };
}
