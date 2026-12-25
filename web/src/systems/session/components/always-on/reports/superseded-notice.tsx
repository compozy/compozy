import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { History } from "@compozy/ui/icons";

import { Alert, Button } from "@compozy/ui";

/** The read-only foot of a conversation that moved on; the pointer says where to. */
export function SupersededNotice({ onOpenCurrent }: { onOpenCurrent: () => void }) {
  const locale = useLocale();

  return (
    <div className="mx-auto flex w-full max-w-3xl items-center gap-3 px-6 pt-2 pb-5">
      <Alert
        className="flex flex-1 items-center gap-3 border-0 px-3 py-2.5 shadow-hairline-inset"
        role="note"
        variant="neutral"
      >
        <span className="flex min-w-0 flex-1 items-center gap-3 text-muted-foreground">
          <History aria-hidden="true" className="size-4 shrink-0" />
          <span className="min-w-0 flex-1">
            {m.session_background_this_conversation_moved_on_you_can_read_it({}, { locale })}
          </span>
        </span>
        <Button onClick={onOpenCurrent} size="sm" type="button" variant="ghost">
          {m.session_background_open_the_current_one({}, { locale })}
        </Button>
      </Alert>
    </div>
  );
}
