import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Button, Icon } from "@compozy/ui";
import { TriangleAlert } from "@compozy/ui/icons";

import type { SessionCatalogResult } from "../../hooks/use-session-catalog";

export function GroupNote({ children }: { children: React.ReactNode }) {
  return (
    <div className="flex min-h-6 items-center gap-2 px-3 py-1 text-micro text-subtle">
      {children}
    </div>
  );
}

export function GroupLoadFailure({
  retryTestId,
  onRetry,
  message,
}: {
  retryTestId: string;
  onRetry: () => void;
  /** What failed to load; sessions by default. */
  message?: string;
}) {
  const locale = useLocale();

  return (
    <GroupNote>
      <div className="flex w-full min-w-0 flex-wrap items-center justify-between gap-2">
        <span className="flex items-center gap-2">
          <Icon as={TriangleAlert} size="sm" className="text-warning" />
          {message ?? m.session_sidebar_couldnt_load_sessions({}, { locale })}
        </span>
        <Button variant="ghost" size="sm" data-testid={retryTestId} onClick={onRetry}>
          {m.session_sidebar_retry({}, { locale })}
        </Button>
      </div>
    </GroupNote>
  );
}

/** A failed refresh/continuation over loaded rows, and the group's own Load more footer. */
export function GroupPager({
  catalog,
}: {
  catalog: Pick<
    SessionCatalogResult,
    "failed" | "sessions" | "loadMoreFailed" | "retry" | "paging" | "hasMore" | "loadMore"
  >;
}) {
  const locale = useLocale();

  const showRetry = catalog.failed && catalog.sessions.length > 0;
  return (
    <>
      {showRetry ? (
        <GroupNote>
          {catalog.loadMoreFailed
            ? m.session_sidebar_couldnt_load_more_sessions({}, { locale })
            : m.session_sidebar_couldnt_refresh_sessions({}, { locale })}{" "}
          <Button type="button" variant="ghost" size="sm" onClick={catalog.retry}>
            {m.session_sidebar_retry({}, { locale })}
          </Button>
        </GroupNote>
      ) : null}
      {catalog.paging || (catalog.hasMore && !showRetry) ? (
        <GroupNote>
          {catalog.hasMore && !showRetry ? (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="aria-disabled:cursor-not-allowed aria-disabled:opacity-50"
              aria-disabled={catalog.paging || undefined}
              onClick={() => {
                if (!catalog.paging) catalog.loadMore();
              }}
            >
              {m.session_sidebar_load_more({}, { locale })}
            </Button>
          ) : null}
          {catalog.paging ? (
            <span role="status">{m.session_sidebar_loading_sessions_2({}, { locale })}</span>
          ) : null}
        </GroupNote>
      ) : null}
    </>
  );
}

/**
 * Where a drawer or strip reports a failed instance read: its agents are unknown, and the list's
 * threads exclude them, so the list says so and offers a retry instead of dropping them silently.
 * Its callers mount it whenever a drawer or strip could show, so the status region exists, empty
 * and visually hidden, before the read settles; a failure only fills its text, which screen readers
 * announce. Retry sits beside the region, not inside it.
 */
export function AlwaysOnReadStatus({
  failure,
  testId,
}: {
  failure: { retry: () => void } | null | undefined;
  testId: string;
}) {
  const locale = useLocale();
  return (
    <div className={failure ? undefined : "sr-only"} data-testid={testId}>
      <GroupNote>
        <div className="flex w-full min-w-0 flex-wrap items-center justify-between gap-2">
          <span className="flex items-center gap-2">
            {failure ? <Icon as={TriangleAlert} size="sm" className="text-warning" /> : null}
            <span role="status" data-testid={`${testId}-status`}>
              {failure ? m.session_sidebar_always_on_read_failed({}, { locale }) : null}
            </span>
          </span>
          {failure ? (
            <Button
              variant="ghost"
              size="sm"
              data-testid={`${testId}-retry`}
              onClick={failure.retry}
            >
              {m.session_sidebar_retry({}, { locale })}
            </Button>
          ) : null}
        </div>
      </GroupNote>
    </div>
  );
}
