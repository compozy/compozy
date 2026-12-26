import { useEffect, useEffectEvent, useRef, useState } from "react";
import type { DependencyList } from "react";

import { runViewSync } from "../reconciler.js";
import { areDependenciesEqual } from "./dependency-list.js";
import { useViewRuntime } from "./use-view-runtime.js";

export interface PromiseMutationOptions<T> {
  optimisticUpdate?: (current: T | undefined) => T;
  rollbackOnError?: boolean;
}

export interface PromiseHookOptions {
  keepPreviousData?: boolean;
}

export interface PromiseResult<T> {
  data: T | undefined;
  isLoading: boolean;
  error: unknown;
  mutate: (options?: PromiseMutationOptions<T>) => Promise<T | undefined>;
}

export function usePromise<T>(
  operation: (signal: AbortSignal) => Promise<T> | T,
  dependencies: DependencyList,
  options: PromiseHookOptions = {},
  cached?: T
): PromiseResult<T> {
  const runtime = useViewRuntime();
  const [previousDependencies, setPreviousDependencies] = useState<DependencyList>(dependencies);
  const [generation, setGeneration] = useState(0);
  const active = useRef<AbortController | undefined>(undefined);
  const [state, setState] = useState<{
    data: T | undefined;
    isLoading: boolean;
    error: unknown;
  }>(() => ({ data: cached, isLoading: true, error: undefined }));

  if (!areDependenciesEqual(previousDependencies, dependencies)) {
    setPreviousDependencies(dependencies);
    setGeneration(current => current + 1);
    setState(current => ({
      data: cached !== undefined || options.keepPreviousData === false ? cached : current.data,
      isLoading: true,
      error: undefined,
    }));
  }

  const run = async (mutation?: PromiseMutationOptions<T>): Promise<T | undefined> => {
    if (runtime.signal.aborted) return undefined;
    active.current?.abort();
    const controller = new AbortController();
    active.current = controller;
    const abort = () => controller.abort(runtime.signal.reason);
    runtime.signal.addEventListener("abort", abort, { once: true });
    const previous = state.data;
    try {
      if (mutation?.optimisticUpdate) {
        runViewSync(() => {
          setState(current => ({
            data: mutation.optimisticUpdate?.(current.data),
            isLoading: true,
            error: undefined,
          }));
        });
      }
      const data = await operation(controller.signal);
      if (controller.signal.aborted) return undefined;
      runViewSync(() => setState({ data, isLoading: false, error: undefined }));
      return data;
    } catch (error) {
      if (!controller.signal.aborted) {
        runViewSync(() => {
          setState(current => ({
            data: mutation?.rollbackOnError ? previous : current.data,
            isLoading: false,
            error,
          }));
        });
      }
      return undefined;
    } finally {
      runtime.signal.removeEventListener("abort", abort);
    }
  };

  const refresh = useEffectEvent(() => run());
  useEffect(() => {
    let mounted = true;
    void Promise.resolve().then(() => (mounted && !active.current ? refresh() : undefined));
    return () => {
      mounted = false;
      active.current?.abort();
      active.current = undefined;
    };
  }, [generation, runtime.signal]);

  return { ...state, mutate: run };
}
