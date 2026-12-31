import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { ListX } from "@compozy/ui/icons";

/** Under a message that waited for quota and that the operator stopped before it ran. */
export function SessionUserNotSentMeta() {
  const locale = useLocale();

  return (
    <span
      className="flex items-center gap-1.5 px-1 text-transcript-meta text-subtle"
      data-testid="user-message-not-sent"
    >
      <ListX aria-hidden="true" className="size-3 shrink-0 text-faint" />
      {m.transcript_not_sent({}, { locale })}
    </span>
  );
}
