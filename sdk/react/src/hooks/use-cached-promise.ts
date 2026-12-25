import { useLayoutEffect, useRef, useState } from "react";
import type { DependencyList } from "react";

import { runViewSync } from "../reconciler.js";
import { areDependenciesEqual, identityCacheKey } from "./dependency-list.js";
import { usePromise } from "./use-promise.js";
import type { PromiseHookOptions, PromiseResult } from "./use-promise.js";
import { useViewRuntime } from "./use-view-runtime.js";

const pageCache = new WeakMap<Function, Map<string, unknown>>();

export interface CachedPromiseOptions extends PromiseHookOptions {}

export interface CachedPromiseResult<T> extends PromiseResult<T> {
  loadMore: () => Promise<T | undefined>;
}

export function useCachedPromise<T>(
  operation: (signal: AbortSignal, page: number) => Promise<T> | T,
  dependencies: DependencyList,
  options: CachedPromiseOptions = {}
): CachedPromiseResult<T> {
  const keepPreviousData = options.keepPreviousData !== false;
  const runtime = useViewRuntime();
  const latestDependencies = useRef(dependencies);
  const paginationVersion = useRef(0);
  const cacheKey = identityCacheKey(dependencies);
  const [pagination, setPagination] = useState<{
    dependencies: DependencyList;
    page: number;
    extra: T | undefined;
    loadingMore: boolean;
    loadError: unknown;
  }>(() => ({
    dependencies,
    page: 0,
    extra: undefined,
    loadingMore: false,
    loadError: undefined,
  }));

  if (!areDependenciesEqual(pagination.dependencies, dependencies)) {
    setPagination({
      dependencies,
      page: 0,
      extra: undefined,
      loadingMore: false,
      loadError: undefined,
    });
  }

  useLayoutEffect(() => {
    if (!areDependenciesEqual(latestDependencies.current, dependencies))
      paginationVersion.current++;
    latestDependencies.current = dependencies;
  });

  const result = usePromise(
    async signal => {
      const data = await operation(signal, 0);
      if (!signal.aborted) writePageCache(operation, cacheKey, data);
      return data;
    },
    dependencies,
    { keepPreviousData },
    pageCache.get(operation)?.get(cacheKey) as T | undefined
  );

  const loadMore = async (): Promise<T | undefined> => {
    const requestDependencies = dependencies;
    const nextPage = pagination.page + 1;
    const baseData = pagination.extra ?? result.data;
    const version = ++paginationVersion.current;
    runViewSync(() => {
      setPagination(current =>
        areDependenciesEqual(current.dependencies, requestDependencies)
          ? { ...current, loadingMore: true, loadError: undefined }
          : current
      );
    });
    try {
      const next = await operation(runtime.signal, nextPage);
      if (version !== paginationVersion.current) return undefined;
      if (
        runtime.signal.aborted ||
        !areDependenciesEqual(latestDependencies.current, requestDependencies)
      ) {
        if (!runtime.signal.aborted) {
          runViewSync(() => {
            setPagination(current =>
              areDependenciesEqual(current.dependencies, requestDependencies)
                ? { ...current, loadingMore: false }
                : current
            );
          });
        }
        return undefined;
      }
      runViewSync(() => {
        setPagination(current =>
          areDependenciesEqual(current.dependencies, requestDependencies)
            ? {
                ...current,
                page: nextPage,
                extra: mergePage(current.extra ?? baseData, next),
                loadingMore: false,
              }
            : current
        );
      });
      return next;
    } catch (error) {
      if (!runtime.signal.aborted && version === paginationVersion.current) {
        runViewSync(() => {
          setPagination(current =>
            areDependenciesEqual(current.dependencies, requestDependencies)
              ? { ...current, loadError: error, loadingMore: false }
              : current
          );
        });
      }
      return undefined;
    }
  };

  return {
    data: pagination.extra ?? result.data,
    isLoading: result.isLoading || pagination.loadingMore,
    error: pagination.loadError ?? result.error,
    mutate: mutation => {
      paginationVersion.current++;
      runViewSync(() =>
        setPagination({
          dependencies,
          page: 0,
          extra: undefined,
          loadingMore: false,
          loadError: undefined,
        })
      );
      return result.mutate(mutation);
    },
    loadMore,
  };
}

function writePageCache(operation: Function, cacheKey: string, data: unknown): void {
  let pages = pageCache.get(operation);
  if (!pages) {
    pages = new Map();
    pageCache.set(operation, pages);
  }
  pages.delete(cacheKey);
  pages.set(cacheKey, data);
  if (pages.size > 50) {
    const oldest = pages.keys().next();
    if (!oldest.done) pages.delete(oldest.value);
  }
}

function mergePage<T>(current: T | undefined, next: T): T {
  if (Array.isArray(current) && Array.isArray(next)) {
    return [...current, ...next] as T;
  }
  return next;
}
