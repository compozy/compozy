import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Eraser } from "@compozy/ui/icons";

import { Button, Spinner } from "@compozy/ui";

/**
 * The Archived list's entry point (#1717): a quiet footer verb under the list, never a loud
 * call to action, and only on the Archived view. It names how much the archive holds so the
 * reason to clean up is visible without opening anything.
 */
export function ArchivedCleanupFooter({
  archivedCount,
  progress,
  onCleanUp,
  testIdPrefix = "archived-cleanup",
}: {
  /** Archived sessions in the list's scope; `undefined` until counted. */
  archivedCount?: number;
  /** A cleanup running in the daemon: the verb becomes its progress and reopens the dialog. */
  progress?: { done: number; total: number } | null;
  onCleanUp: () => void;
  testIdPrefix?: string;
}) {
  const locale = useLocale();

  return (
    <footer
      aria-label={m.session_sidebar_archive({}, { locale })}
      className="flex shrink-0 items-center gap-2 border-t border-line px-2.5 py-1.5"
      data-testid={`${testIdPrefix}-footer`}
    >
      <Button
        data-testid={`${testIdPrefix}-open`}
        disabled={archivedCount === 0 && !progress}
        onClick={onCleanUp}
        size="sm"
        variant="quiet"
      >
        {progress ? (
          <>
            <Spinner className="size-3" />
            <span className="tabular-nums">
              {m.session_sidebar_deleting({}, { locale })}{" "}
              {progress.done.toLocaleString(getLocale())} {m.session_sidebar_of({}, { locale })}{" "}
              {progress.total.toLocaleString(getLocale())}
            </span>
          </>
        ) : (
          <>
            <Eraser />
            {m.session_sidebar_clean_up_history_2({}, { locale })}
          </>
        )}
      </Button>
      {archivedCount !== undefined ? (
        <span className="ml-auto pr-1.5 text-micro text-subtle">
          <span className="text-muted-foreground tabular-nums">
            {archivedCount.toLocaleString(getLocale())}
          </span>{" "}
          {m.session_sidebar_archived_2({}, { locale })}
        </span>
      ) : null}
    </footer>
  );
}
