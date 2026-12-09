import { useProfileReadScope } from "@/systems/profiles";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState } from "react";

import { readLoopExecutionResult } from "../adapters/loop-executions-api";
import {
  loopExecutionDetailOptions,
  loopExecutionResultOptions,
  loopExecutionsOptions,
} from "../lib/execution-query-options";
import {
  decodeUtf8ResultPages,
  loadedResultBytes,
  saveExecutionResultToFile,
  type SaveExecutionResultOutcome,
  type SaveExecutionResultProgress,
} from "../lib/loop-execution-result";
import type { LoopExecution, LoopExecutionDetail } from "../types";

export interface LoopExecutionsRead {
  executions: LoopExecution[];
  total: number;
  hasMore: boolean;
  isLoading: boolean;
  isError: boolean;
  isLoadingMore: boolean;
  loadMore: () => void;
  retry: () => void;
}

/** Reads the cursor-paged attempt list for one Loop run node. */
export function useLoopExecutions(
  workspaceId: string,
  runId: string,
  nodeId: string | null,
  enabled = true
): LoopExecutionsRead {
  const { params } = useProfileReadScope();
  const query = useInfiniteQuery(
    loopExecutionsOptions(
      workspaceId,
      runId,
      nodeId ? { node_id: nodeId } : {},
      enabled && Boolean(nodeId),
      params
    )
  );
  const pages = query.data?.pages;
  const executions = useMemo(() => (pages ?? []).flatMap(page => page.executions), [pages]);
  const total = pages?.[0]?.page.total ?? executions.length;

  return {
    executions,
    total,
    hasMore: query.hasNextPage,
    isLoading: query.isPending,
    isError: query.isError,
    isLoadingMore: query.isFetchingNextPage,
    loadMore: () => {
      if (query.hasNextPage && !query.isFetchingNextPage) void query.fetchNextPage();
    },
    retry: () => {
      void query.refetch();
    },
  };
}

export interface LoopExecutionDetailRead {
  detail: LoopExecutionDetail | null;
  isLoading: boolean;
  isError: boolean;
  retry: () => void;
}

/** Reads one execution's full detail record. */
export function useLoopExecutionDetail(
  workspaceId: string,
  runId: string,
  executionId: string | null,
  enabled = true
): LoopExecutionDetailRead {
  const { params } = useProfileReadScope();
  const query = useQuery(
    loopExecutionDetailOptions(
      workspaceId,
      runId,
      executionId ?? "",
      enabled && Boolean(executionId),
      params
    )
  );
  return {
    detail: query.data ?? null,
    isLoading: query.isPending,
    isError: query.isError,
    retry: () => {
      void query.refetch();
    },
  };
}

export type LoopExecutionResultSaveState =
  | { status: "idle" }
  | { status: "saving"; bytesWritten: number; totalBytes: number | null }
  | { status: "saved"; fileName: string; bytesWritten: number; via: "picker" | "download" }
  | {
      status: "incomplete";
      fileName: string;
      bytesWritten: number;
      totalBytes: number | null;
      partialSaved: boolean;
      error: string;
    };

export interface LoopExecutionResultRead {
  text: string;
  shownBytes: number;
  totalBytes: number;
  eof: boolean;
  isLoading: boolean;
  isLoadingNextPage: boolean;
  isError: boolean;
  loadNextPage: () => void;
  retry: () => void;
  saveState: LoopExecutionResultSaveState;
  saveToFile: (fileName: string) => Promise<SaveExecutionResultOutcome>;
  cancelSave: () => void;
}

/**
 * Reads an execution result one 64 KiB byte page at a time with UTF-8 boundary decoding,
 * and exposes streaming Save-to-file across every page to EOF.
 */
export function useLoopExecutionResult(
  workspaceId: string,
  runId: string,
  executionId: string | null,
  hasResult: boolean,
  enabled = true
): LoopExecutionResultRead {
  const { params } = useProfileReadScope();
  const activeId = executionId ?? "";
  const query = useInfiniteQuery(
    loopExecutionResultOptions(
      workspaceId,
      runId,
      activeId,
      enabled && hasResult && activeId !== "",
      params
    )
  );
  const pages = query.data?.pages;
  const text = useMemo(() => decodeUtf8ResultPages(pages ?? []), [pages]);
  const shownBytes = loadedResultBytes(pages ?? []);
  const lastPage = pages?.[pages.length - 1];
  const totalBytes = lastPage?.total_bytes ?? 0;
  const eof = lastPage?.eof ?? true;

  const targetKey = `${workspaceId}\u0000${runId}\u0000${activeId}`;
  const [saveEntry, setSaveEntry] = useState<{
    key: string;
    state: LoopExecutionResultSaveState;
  }>({ key: targetKey, state: { status: "idle" } });
  const saveState: LoopExecutionResultSaveState =
    saveEntry.key === targetKey ? saveEntry.state : { status: "idle" };
  const abortRef = useRef<AbortController | null>(null);

  const setSaveForTarget = (state: LoopExecutionResultSaveState) => {
    setSaveEntry({ key: targetKey, state });
  };

  // Abort any in-flight save when switching executions or unmounting.
  useEffect(() => {
    return () => {
      abortRef.current?.abort();
      abortRef.current = null;
    };
  }, [targetKey]);

  const cancelSave = () => {
    abortRef.current?.abort();
    abortRef.current = null;
    setSaveForTarget({ status: "idle" });
  };

  const saveToFile = async (fileName: string): Promise<SaveExecutionResultOutcome> => {
    if (!activeId) return { status: "canceled" };
    abortRef.current?.abort();
    const controller = new AbortController();
    abortRef.current = controller;
    setSaveForTarget({ status: "saving", bytesWritten: 0, totalBytes: totalBytes || null });

    const outcome = await saveExecutionResultToFile({
      fileName,
      signal: controller.signal,
      onProgress: (progress: SaveExecutionResultProgress) => {
        if (!controller.signal.aborted) {
          setSaveForTarget({
            status: "saving",
            bytesWritten: progress.bytesWritten,
            totalBytes: progress.totalBytes,
          });
        }
      },
      readPage: (offset, limit, signal) =>
        readLoopExecutionResult(
          { workspaceId, runId, executionId: activeId },
          { offset, limit },
          signal,
          params
        ),
    });

    if (abortRef.current === controller) {
      abortRef.current = null;
      if (outcome.status === "saved") {
        setSaveForTarget({
          status: "saved",
          fileName: outcome.fileName,
          bytesWritten: outcome.bytesWritten,
          via: outcome.via,
        });
      } else if (outcome.status === "incomplete") {
        setSaveForTarget({
          status: "incomplete",
          fileName: outcome.fileName,
          bytesWritten: outcome.bytesWritten,
          totalBytes: outcome.totalBytes,
          partialSaved: outcome.partialSaved,
          error: outcome.error,
        });
      } else {
        setSaveForTarget({ status: "idle" });
      }
    }
    return outcome;
  };

  return {
    text,
    shownBytes,
    totalBytes,
    eof,
    isLoading: hasResult && activeId !== "" && query.isPending,
    isLoadingNextPage: query.isFetchingNextPage,
    isError: query.isError,
    loadNextPage: () => {
      if (query.hasNextPage && !query.isFetchingNextPage) void query.fetchNextPage();
    },
    retry: () => {
      void query.refetch();
    },
    saveState,
    saveToFile,
    cancelSave,
  };
}
