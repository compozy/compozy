import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import { SessionAttachmentGallery } from "@/systems/session/components/session-attachment-gallery";
import { userMessageAttachmentItems } from "@/systems/session/lib/session-attachment-items";

import { agentMentionDirectives } from "./session-directive-registry";
import { SessionDirectiveText } from "./session-directive-text";
import { UserMessageBubble } from "./user-message-bubble";

/** A file of a sent message, by the id under which the daemon saved it. */
export interface SessionSentAttachment {
  id: string;
  name: string;
  mimeType: string;
  bytes: number;
}

/**
 * A message the operator sent that the transcript does not hold yet. It has the place and the look
 * of `UserMessage`, so nothing moves when the transcript row replaces it.
 */
export function SessionSentMessage({
  text,
  attachments,
  workspaceId,
  sessionId,
  computerId,
  notice,
}: {
  text: string;
  attachments: readonly SessionSentAttachment[];
  workspaceId: string;
  /** The session that holds the files. */
  sessionId: string;
  computerId?: ComputerId;
  /** What happened to the message, below it. */
  notice?: ReactNode;
}) {
  const locale = useLocale();

  const items = userMessageAttachmentItems(
    attachments.map(file => ({
      type: "file",
      data: `compozy://session-attachments/${file.id}`,
      mimeType: file.mimeType,
      filename: file.name,
    })),
    { attachments: attachments.map(({ id, bytes }) => ({ id, bytes })) },
    workspaceId,
    sessionId,
    computerId,
    locale
  );
  return (
    <div
      className="flex w-full min-w-0 justify-end pt-1 pb-transcript-turn-gap"
      data-testid="session-sent-message"
    >
      <div className="flex max-w-[80%] min-w-0 flex-col items-end gap-transcript-meta-gap">
        {items.length > 0 ? <SessionAttachmentGallery items={items} /> : null}
        {text.trim() !== "" ? (
          <UserMessageBubble>
            <SessionDirectiveText
              directives={[]}
              mentions={agentMentionDirectives(text)}
              text={text}
            />
          </UserMessageBubble>
        ) : null}
        {notice}
      </div>
    </div>
  );
}
