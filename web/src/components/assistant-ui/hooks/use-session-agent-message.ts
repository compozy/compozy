import { useLocale } from "@compozy/i18n/react";
import { useAuiState } from "@assistant-ui/react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useSessionLabel } from "@/systems/session/components/session-messages/use-session-label";
import { useSessionMessageOpen } from "@/systems/session/components/session-messages/use-session-message-open";
import { useSessionRuntimeRenderContext } from "@/systems/session/hooks/use-session-runtime-render-context";
import { useSteerProvenance } from "@/systems/session/hooks/use-steer-provenance";
import { userMessageAttachmentItems } from "@/systems/session/lib/session-attachment-items";
import type { SessionMessageOrigin } from "@/systems/session/lib/session-message-payload";

export function useSessionInputContent() {
  const locale = useLocale();

  const message = useAuiState(state => state.message);
  const context = useSessionRuntimeRenderContext();
  const workspaceId = context?.workspaceId ?? "";
  const computerId = useCurrentComputerId();
  const attachments = userMessageAttachmentItems(
    message.content,
    message.metadata,
    workspaceId,
    context?.sessionId ?? "",
    computerId,
    locale
  );
  return { message, attachments };
}

export function useSessionSender(origin: SessionMessageOrigin) {
  const workspaceId = useSessionRuntimeRenderContext()?.workspaceId ?? "";
  const sender = useSessionLabel({
    sessionId: origin.sessionId,
    workspaceId: origin.workspaceId,
    currentWorkspaceId: workspaceId,
    agentName: origin.agentName,
    titleAtSend: origin.titleAtSend,
    profileId: origin.profileId,
    address: origin,
  });
  const onOpen = useSessionMessageOpen();
  return { sender, onOpen };
}

export function useSessionAgentMessage(origin: SessionMessageOrigin) {
  const { message, attachments } = useSessionInputContent();
  const { sender, onOpen } = useSessionSender(origin);
  const steer = useSteerProvenance().forMessage(message);
  return { message, sender, onOpen, steer, attachments };
}
