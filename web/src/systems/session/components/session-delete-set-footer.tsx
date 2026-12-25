import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import { Info } from "@compozy/ui/icons";

import { DialogFooter } from "@compozy/ui";

import { cn } from "@/lib/utils";

import type { SessionProcessPolicy } from "../adapters/session-processes-api";
import type { SessionProcessChoiceCopy } from "../lib/session-process-choice";
import type { SessionChildrenChoice } from "../lib/session-tree";
import { SessionDeleteActions } from "./session-delete-actions";

interface SessionDeleteSetFooterProps {
  childrenPending: boolean;
  isDeleting: boolean;
  note: string | null;
  partial: boolean;
  processChoice: SessionProcessChoiceCopy | null;
  progressIndex: number;
  count: number;
  failed: number;
  onOpenChange: (open: boolean) => void;
  onConfirm: (processes?: SessionProcessPolicy) => void;
  onRetry?: () => void;
  childSessions?: SessionChildrenChoice;
}

/** The note about running sessions and the buttons of the plural delete dialog. */
export function SessionDeleteSetFooter({
  childrenPending,
  isDeleting,
  note,
  partial,
  processChoice,
  progressIndex,
  count,
  failed,
  onOpenChange,
  onConfirm,
  onRetry,
  childSessions,
}: SessionDeleteSetFooterProps) {
  const locale = useLocale();

  return (
    <DialogFooter className="shrink-0 flex-wrap gap-2">
      {note ? (
        <span
          className={cn(
            "mr-auto flex items-center gap-1.5 text-micro text-muted-foreground",
            // The process choice adds a third button, so the note takes its own line.
            processChoice && "sm:basis-full"
          )}
          data-testid="delete-dialog-note"
        >
          {!isDeleting ? <Info className="size-3 shrink-0" /> : null}
          {note}
        </span>
      ) : null}
      <SessionDeleteActions
        childrenPending={childrenPending}
        askOnRetry={(childSessions?.includedProcessCount ?? 0) > 0}
        isDeleting={isDeleting}
        retrying={partial}
        processChoice={processChoice}
        deleteLabel={m.session_dialogs_delete_count_sessions({ count }, { locale })}
        deletingLabel={m.session_dialogs_deleting_value_of_count(
          { value: Math.max(1, progressIndex + 1), count },
          { locale }
        )}
        retryLabel={m.session_dialogs_retry_failed({ failed }, { locale })}
        onClose={() => onOpenChange(false)}
        onConfirm={onConfirm}
        onRetry={onRetry}
      />
    </DialogFooter>
  );
}
