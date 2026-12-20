import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useQueryClient } from "@tanstack/react-query";
import { useSelector, useStore } from "@xstate/store-react";
import { useEffect, useEffectEvent } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useDebouncedValue } from "@/hooks/use-debounced-input";

import { SessionApiError } from "../adapters/session-api-errors";
import type {
  SessionCheckpointPayload,
  SessionCheckpointsResponse,
} from "../adapters/session-rewind-api";
import { sessionKeys } from "../lib/query-keys";
import { DEFAULT_CHECKPOINTS_PAGE_LIMIT } from "../lib/session-checkpoints-options";
import { formatCheckpointRelativeTime } from "../lib/session-rewind-copy";
import type { SessionCheckpointItem } from "../lib/session-rewind-types";
import { sessionCheckpointPickerStoreLogic } from "../stores/session-rewind-store";
import { useSessionCheckpoints } from "./use-session-checkpoints";

function isStaleCursorApiError(error: unknown): boolean {
  return error instanceof SessionApiError && error.code === "checkpoint_cursor_stale";
}

function toCheckpointItem(
  row: SessionCheckpointPayload,
  locale: Locale = getLocale()
): SessionCheckpointItem {
  return {
    messageId: row.message_id,
    turnId: row.turn_id,
    checkpointIndex: row.checkpoint_index,
    createdAtLabel: formatCheckpointRelativeTime(row.created_at, undefined, locale),
    promptPreview: row.prompt_preview,
    attachmentCount: row.attachment_count,
    fileState: row.file_state,
    ...(row.unavailable_reason ? { unavailableReason: row.unavailable_reason } : {}),
    filesChanged: row.files_changed,
    insertions: row.insertions,
    deletions: row.deletions,
    ...(row.checkout_root ? { checkoutRoot: row.checkout_root } : {}),
  };
}

function flattenCheckpointPages(
  pages: readonly SessionCheckpointsResponse[] | undefined,
  locale: Locale = getLocale()
): SessionCheckpointItem[] {
  const seenIds = new Set<string>();
  const checkpoints: SessionCheckpointItem[] = [];
  for (const page of pages ?? []) {
    for (const row of page.checkpoints) {
      if (seenIds.has(row.message_id)) continue;
      seenIds.add(row.message_id);
      checkpoints.push(toCheckpointItem(row, locale));
    }
  }
  return checkpoints;
}

function derivePickerMeta(
  {
    pages,
    checkpointsCount,
    debouncedQuery,
    hasNextPage,
    isError,
    error,
    isStaleCursorError,
  }: {
    pages: readonly SessionCheckpointsResponse[] | undefined;
    checkpointsCount: number;
    debouncedQuery: string;
    hasNextPage: boolean;
    isError: boolean;
    error: unknown;
    isStaleCursorError: boolean;
  },
  locale: Locale = getLocale()
) {
  const firstPage = pages?.[0];
  const totalCount =
    debouncedQuery.trim() === "" && firstPage && firstPage.checkpoints.length > 0
      ? Math.max(checkpointsCount, firstPage.checkpoints[0]!.checkpoint_index)
      : checkpointsCount;
  const remainingCount =
    hasNextPage && totalCount > checkpointsCount ? totalCount - checkpointsCount : undefined;
  const errorMessage =
    isError && !isStaleCursorError
      ? error instanceof Error
        ? error.message
        : m.session_actions_couldnt_load_checkpoints_for_this_session({}, { locale })
      : null;
  return { totalCount, remainingCount, errorMessage };
}

async function loadNextCheckpointPage({
  isFetchingNextPage,
  hasNextPage,
  fetchNextPage,
  resetCurrentPage,
  setStaleRefreshing,
}: {
  isFetchingNextPage: boolean;
  hasNextPage: boolean;
  fetchNextPage: () => Promise<{ isError: boolean; error: unknown }>;
  resetCurrentPage: () => Promise<void>;
  setStaleRefreshing: (value: boolean) => void;
}): Promise<void> {
  if (isFetchingNextPage || !hasNextPage) return;
  const result = await fetchNextPage();
  if (!result.isError || !isStaleCursorApiError(result.error)) return;
  setStaleRefreshing(true);
  try {
    await resetCurrentPage();
  } finally {
    setStaleRefreshing(false);
  }
}

/**
 * Controller hook for `SessionCheckpointPickerDialog` (`_uiux.md` S3).
 * Owns search query and stale-cursor state in `sessionCheckpointPickerStoreLogic` (XState Store),
 * suspends selection while search is pending, and resets pagination on `409 checkpoint_cursor_stale`.
 */
export function useCheckpointPickerController({
  open,
  workspaceId,
  sessionId,
  profileName,
  initialQuery = "",
  onQueryChange,
}: {
  open: boolean;
  workspaceId: string;
  sessionId: string;
  profileName?: string;
  initialQuery?: string;
  onQueryChange?: (query: string) => void;
}) {
  const locale = useLocale();

  const computerId = useCurrentComputerId();
  const queryClient = useQueryClient();
  const store = useStore(sessionCheckpointPickerStoreLogic, { initialQuery });
  const query = useSelector(store, state => state.context.query);
  const staleRefreshing = useSelector(store, state => state.context.staleRefreshing);
  const debouncedQuery = useDebouncedValue(query, 180);

  const checkpointsQuery = useSessionCheckpoints(workspaceId, sessionId, {
    query: debouncedQuery,
    limit: DEFAULT_CHECKPOINTS_PAGE_LIMIT,
    profile: profileName,
    enabled: open,
  });

  const searchPending =
    query.trim() !== debouncedQuery.trim() ||
    (checkpointsQuery.isFetching && !checkpointsQuery.isFetchingNextPage);
  const isStaleCursorError =
    checkpointsQuery.isError && isStaleCursorApiError(checkpointsQuery.error);

  const resetCurrentPage = () => {
    const key = sessionKeys
      .forComputer(computerId)
      .checkpoints(workspaceId, sessionId, debouncedQuery, DEFAULT_CHECKPOINTS_PAGE_LIMIT);
    return queryClient.resetQueries({ queryKey: key, exact: true });
  };

  const onStaleCursorReset = useEffectEvent(() => {
    void resetCurrentPage();
  });

  useEffect(() => {
    if (open && isStaleCursorError) {
      onStaleCursorReset();
    }
  }, [isStaleCursorError, open]);

  const onLoadMore = () => {
    void loadNextCheckpointPage({
      isFetchingNextPage: checkpointsQuery.isFetchingNextPage,
      hasNextPage: checkpointsQuery.hasNextPage === true,
      fetchNextPage: () => checkpointsQuery.fetchNextPage(),
      resetCurrentPage,
      setStaleRefreshing: refreshing => store.trigger.staleRefreshingChanged({ refreshing }),
    });
  };

  const checkpoints = flattenCheckpointPages(checkpointsQuery.data?.pages, locale);
  const { totalCount, remainingCount, errorMessage } = derivePickerMeta(
    {
      pages: checkpointsQuery.data?.pages,
      checkpointsCount: checkpoints.length,
      debouncedQuery,
      hasNextPage: checkpointsQuery.hasNextPage === true,
      isError: checkpointsQuery.isError,
      error: checkpointsQuery.error,
      isStaleCursorError,
    },
    locale
  );

  return {
    checkpoints,
    query,
    setQuery: (nextQuery: string) => {
      store.trigger.queryChanged({ query: nextQuery });
      onQueryChange?.(nextQuery);
    },
    searchPending,
    loading: checkpointsQuery.isPending && checkpoints.length === 0,
    loadingMore: checkpointsQuery.isFetchingNextPage,
    hasMore: checkpointsQuery.hasNextPage === true,
    remainingCount,
    totalCount,
    errorMessage,
    staleCursorRefreshing: staleRefreshing || isStaleCursorError,
    onLoadMore,
    onRetry: () => void checkpointsQuery.refetch(),
  };
}
