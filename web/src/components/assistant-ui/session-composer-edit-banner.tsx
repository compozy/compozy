import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";

import type { SessionMessageEdit } from "./session-message-edit-context";

/** Says that the composer edits a sent message, and what became of the files of that message. */
export function SessionComposerEditBanner({ edit }: { edit: SessionMessageEdit }) {
  const locale = useLocale();

  const { loadingFiles, missingFiles } = edit;
  return (
    <div
      className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-form-hint leading-snug text-muted-foreground"
      role="status"
    >
      <span className="min-w-0 flex-1 wrap-anywhere">
        <span className="font-medium text-fg">{m.web_chat_editing_message({}, { locale })}</span>
        {m.web_chat_sending_replaces_this_message_and_later_replies_files({}, { locale })}
      </span>
      <Button variant="quiet" size="xs" disabled={edit.pending} onClick={edit.cancel} type="button">
        {m.web_chat_cancel_edit({}, { locale })}
      </Button>
      {loadingFiles ? (
        <span className="basis-full">
          {m.web_chat_attaching_the_files_of_this_message({}, { locale })}
        </span>
      ) : null}
      {missingFiles.length > 0 ? (
        <span
          className="basis-full wrap-anywhere text-warning"
          data-testid="composer-edit-missing-files"
        >
          {missingFiles.length === 1
            ? m.web_chat_couldnt_attach_name_again({ name: missingFiles[0]! }, { locale })
            : m.web_chat_couldnt_attach_these_files_again(
                { names: missingFiles.join(", ") },
                { locale }
              )}
        </span>
      ) : null}
    </div>
  );
}
