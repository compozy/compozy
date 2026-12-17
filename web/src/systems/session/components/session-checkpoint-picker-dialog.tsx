import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useEffectEvent, useState } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useDebouncedValue } from "@/hooks/use-debounced-input";

import { SessionApiError } from "../adapters/session-api-errors";
import type { SessionCheckpointPayload } from "../adapters/session-rewind-api";
import type { SessionRewindTarget } from "../contexts/session-rewind-context-value";
import { useSessionCheckpoints } from "../hooks/use-session-checkpoints";
import { sessionKeys } from "../lib/query-keys";
import { DEFAULT_CHECKPOINTS_PAGE_LIMIT } from "../lib/session-checkpoints-options";
import { formatCheckpointRelativeTime } from "../lib/session-rewind-copy";
import type { SessionCheckpointItem } from "../lib/session-rewind-types";
import { SessionCheckpointPickerDialogView } from "./session-checkpoint-picker-dialog-view";

export interface SessionCheckpointPickerDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  workspaceId: string;
  sessionId: string;
  profileName?: string;
  /** Optional initial search query supplied from `/rewind <query>`. */
  initialQuery?: string;
  onSelect: (target: SessionRewindTarget) => void;
}

function toCheckpointItem(row: SessionCheckpointPayload): SessionCheckpointItem {
  return {
    messageId: row.message_id,
    turnId: row.turn_id,
    checkpointIndex: row.checkpoint_index,
    createdAtLabel: formatCheckpointRelativeTime(row.created_at),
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

/**
 * Stateful container for `SessionCheckpointPickerDialogView` (`_uiux.md` S3).
 * Runs full-prompt search server-side (`q`), resets cursor cleanly when `q` changes,
 * and auto-recovers from `409 checkpoint_cursor_stale` by reloading from page 1.
 */
export function SessionCheckpointPickerDialog({
  open,
  onOpenChange,
  workspaceId,
  sessionId,
  profileName,
  initialQuery = "",
  onSelect,
}: SessionCheckpointPickerDialogProps) {
  const computerId = useCurrentComputerId();
  const queryClient = useQueryClient();
  const [query, setQuery] = useState(initialQuery);
  const [staleRefreshing, setStaleRefreshing] = useState(false);
  const debouncedQuery = useDebouncedValue(query, 180);

  const checkpointsQuery = useSessionCheckpoints(workspaceId, sessionId, {
    query: debouncedQuery,
    limit: DEFAULT_CHECKPOINTS_PAGE_LIMIT,
    profile: profileName,
    enabled: open,
  });

  const normalizedQuery = query.trim();
  const normalizedDebounced = debouncedQuery.trim();
  const searchPending =
    normalizedQuery !== normalizedDebounced ||
    (checkpointsQuery.isFetching && !checkpointsQuery.isFetchingNextPage);

  const isStaleCursorError =
    checkpointsQuery.isError &&
    checkpointsQuery.error instanceof SessionApiError &&
    checkpointsQuery.error.code === "checkpoint_cursor_stale";

  const resetStaleQuery = useEffectEvent(() => {
    const key = sessionKeys
      .forComputer(computerId)
      .checkpoints(workspaceId, sessionId, debouncedQuery, DEFAULT_CHECKPOINTS_PAGE_LIMIT);
    void queryClient.resetQueries({ queryKey: key, exact: true });
  });

  useEffect(() => {
    if (open && isStaleCursorError) {
      resetStaleQuery();
    }
  }, [isStaleCursorError, open]);

  const handleLoadMore = async () => {
    if (checkpointsQuery.isFetchingNextPage || !checkpointsQuery.hasNextPage) return;
    const result = await checkpointsQuery.fetchNextPage();
    if (
      result.isError &&
      result.error instanceof SessionApiError &&
      result.error.code === "checkpoint_cursor_stale"
    ) {
      setStaleRefreshing(true);
      const key = sessionKeys
        .forComputer(computerId)
        .checkpoints(workspaceId, sessionId, debouncedQuery, DEFAULT_CHECKPOINTS_PAGE_LIMIT);
      try {
        await queryClient.resetQueries({ queryKey: key, exact: true });
      } finally {
        setStaleRefreshing(false);
      }
    }
  };

  const seenIds = new Set<string>();
  const checkpoints: SessionCheckpointItem[] = [];
  for (const page of checkpointsQuery.data?.pages ?? []) {
    for (const row of page.checkpoints) {
      if (seenIds.has(row.message_id)) continue;
      seenIds.add(row.message_id);
      checkpoints.push(toCheckpointItem(row));
    }
  }

  const firstPage = checkpointsQuery.data?.pages[0];
  const totalCount =
    debouncedQuery.trim() === "" && firstPage && firstPage.checkpoints.length > 0
      ? Math.max(checkpoints.length, firstPage.checkpoints[0]!.checkpoint_index)
      : checkpoints.length;
  const remainingCount =
    checkpointsQuery.hasNextPage && totalCount > checkpoints.length
      ? totalCount - checkpoints.length
      : undefined;

  const errorMessage =
    checkpointsQuery.isError && !isStaleCursorError
      ? checkpointsQuery.error instanceof Error
        ? checkpointsQuery.error.message
        : "Couldn't load checkpoints for this session."
      : null;

  return (
    <SessionCheckpointPickerDialogView
      checkpoints={checkpoints}
      errorMessage={errorMessage}
      hasMore={checkpointsQuery.hasNextPage === true}
      loading={checkpointsQuery.isPending && checkpoints.length === 0}
      loadingMore={checkpointsQuery.isFetchingNextPage}
      onLoadMore={() => void handleLoadMore()}
      onOpenChange={onOpenChange}
      onQueryChange={setQuery}
      onRetry={() => void checkpointsQuery.refetch()}
      onSelect={checkpoint => {
        if (searchPending) return;
        onSelect({
          messageId: checkpoint.messageId,
          checkpointIndex: checkpoint.checkpointIndex,
          createdAtLabel: checkpoint.createdAtLabel,
          promptPreview: checkpoint.promptPreview,
          attachmentCount: checkpoint.attachmentCount,
          ...(checkpoint.checkoutRoot ? { checkoutRoot: checkpoint.checkoutRoot } : {}),
        });
      }}
      open={open}
      query={query}
      remainingCount={remainingCount}
      searching={searchPending}
      staleCursorRefreshing={staleRefreshing || isStaleCursorError}
      totalCount={totalCount}
    />
  );
}
