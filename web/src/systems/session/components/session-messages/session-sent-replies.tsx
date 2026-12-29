import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { ArrowUpRight } from "@compozy/ui/icons";
import { useAuiState } from "@assistant-ui/react";

import { useSessionRuntimeRenderContext } from "@/systems/session/hooks/use-session-runtime-render-context";
import { sessionMessageMetadata } from "@/systems/session/lib/session-message-payload";
import {
  replyRecipientKey,
  sentReplyRecipients,
  type ReplyRecipient,
} from "@/systems/session/lib/session-sent-replies";

import { SessionMessageChip, SessionMessagePartyLabel } from "./session-message-frame";
import { useSessionLabel } from "./use-session-label";
import { useSessionMessageOpen } from "./use-session-message-open";

function SentReplyChip({ recipient }: { recipient: ReplyRecipient }) {
  const locale = useLocale();
  const context = useSessionRuntimeRenderContext();
  const party = useSessionLabel({
    sessionId: recipient.sender_session_id,
    workspaceId: recipient.sender_workspace_id,
    currentWorkspaceId: context?.workspaceId ?? "",
    titleAtSend: recipient.sender_title,
    agentName: recipient.sender_agent_name ?? null,
    address: {
      computerId: recipient.sender_computer_id,
      computerName: recipient.sender_computer_name,
    },
  });
  const onOpen = useSessionMessageOpen();
  return (
    <SessionMessageChip
      icon={<ArrowUpRight aria-hidden="true" />}
      className="h-auto min-h-6 min-w-0 max-w-full"
    >
      <SessionMessagePartyLabel
        verb={m.transcript_messages_sent_to({}, { locale })}
        party={party}
        onOpen={onOpen}
      />
      {recipient.interim ? (
        <span className="shrink-0">{m.transcript_messages_interim_reply({}, { locale })}</span>
      ) : null}
    </SessionMessageChip>
  );
}

export function SessionSentReplies() {
  const replies = useAuiState(
    state => sessionMessageMetadata(state.message.metadata)?.sent_replies
  );
  const recipients = sentReplyRecipients(replies);
  if (!recipients.length) return null;
  return (
    <div className="flex min-w-0 flex-wrap gap-1.5" data-testid="session-sent-replies">
      {recipients.map(recipient => (
        <SentReplyChip key={replyRecipientKey(recipient)} recipient={recipient} />
      ))}
    </div>
  );
}
