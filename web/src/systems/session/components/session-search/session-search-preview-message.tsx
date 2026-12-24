import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { useLocale } from "@compozy/i18n/react";
import { cn } from "@compozy/ui";

import { USER_MESSAGE_BUBBLE_CLASS } from "@/components/assistant-ui/user-message-bubble-class";

import type { SessionSearchPreviewMessage as PreviewMessage } from "../../types";
import { MessageMarkdown } from "../message-markdown";

/** Who sent a message that neither the operator nor the agent of the session wrote. */
function senderOf({ author, sender_title: title }: PreviewMessage, locale: Locale): string | null {
  if (author === "automation") return m.session_list_search_author_automation({}, { locale });
  if (author !== "session") return null;
  return title?.trim()
    ? m.session_list_search_author_from({ title: title.trim() }, { locale })
    : m.session_list_search_author_other_session({}, { locale });
}

/**
 * One message as the conversation draws it, without its actions. A long one stays complete: a
 * folded message could hide the words that the reader looks for.
 */
export function SessionSearchPreviewMessage({ message }: { message: PreviewMessage }) {
  const locale = useLocale();
  const sender = senderOf(message, locale);
  const text = message.segments.map(segment => segment.text).join("");
  if (message.author === "agent") {
    return (
      <div className="min-w-0 text-transcript-message text-fg [overflow-wrap:anywhere]">
        <MessageMarkdown compact="relaxed" content={text} />
      </div>
    );
  }
  return (
    <div className="ms-auto flex w-fit max-w-[80%] min-w-0 flex-col items-end gap-2">
      {sender === null ? null : (
        <span className="text-small-body text-subtle" data-find-skip>
          {sender}
        </span>
      )}
      <div className={cn(USER_MESSAGE_BUBBLE_CLASS, "text-fg")}>
        <MessageMarkdown authored content={text} />
      </div>
    </div>
  );
}
