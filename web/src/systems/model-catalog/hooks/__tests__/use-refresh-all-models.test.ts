import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("../../adapters/model-catalog-api", async importActual => {
  const actual = await importActual<typeof import("../../adapters/model-catalog-api")>();
  return { ...actual, refreshAllModels: vi.fn() };
});

import { refreshAllModels } from "../../adapters/model-catalog-api";
import { modelCatalogKeys } from "../../lib/query-keys";
import { useRefreshAllModels } from "../use-refresh-all-models";

function setup() {
  const queryClient = new QueryClient({ defaultOptions: { mutations: { retry: false } } });
  const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries").mockResolvedValue(undefined);
  const wrapper = ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client: queryClient }, children);
  return { invalidateSpy, wrapper };
}

describe("useRefreshAllModels", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(refreshAllModels).mockResolvedValue({ sources: [] } as Awaited<
      ReturnType<typeof refreshAllModels>
    >);
  });
  afterEach(() => vi.restoreAllMocks());

  it.each([undefined, "studio"])(
    "Should refresh the aggregate for %s and invalidate shared catalog data",
    async profile => {
      const { invalidateSpy, wrapper } = setup();
      const scope = profile ? { profile } : undefined;
      const { result } = renderHook(() => useRefreshAllModels(undefined, scope), { wrapper });

      await act(async () => {
        await result.current.mutateAsync({ force: true });
      });

      expect(vi.mocked(refreshAllModels)).toHaveBeenCalledWith(
        profile ? { force: true, profile } : { force: true }
      );
      await waitFor(() =>
        expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: modelCatalogKeys.all })
      );
    }
  );

  it("Should refresh with an empty input when invoked without arguments", async () => {
    const { wrapper } = setup();
    const { result } = renderHook(() => useRefreshAllModels(), { wrapper });

    await act(async () => {
      await result.current.mutateAsync();
    });

    expect(vi.mocked(refreshAllModels)).toHaveBeenCalledWith({});
  });

  // Invariant: a mounted catalog never shows another computer's refresh result.
  it("Should clear the previous computer's refresh error and sources on a scope change", async () => {
    const computerId = "cmp_devbox";
    const localError = new Error("Local catalog unavailable");
    const remoteResult = {
      sources: [{ source_id: "provider_live:codex", provider_id: "codex" }],
    } as Awaited<ReturnType<typeof refreshAllModels>>;
    vi.mocked(refreshAllModels)
      .mockRejectedValueOnce(localError)
      .mockResolvedValueOnce(remoteResult);
    const { invalidateSpy, wrapper } = setup();
    const local: { computerId?: string } = {};
    const { result, rerender } = renderHook(({ computerId }) => useRefreshAllModels(computerId), {
      initialProps: local,
      wrapper,
    });

    act(() => result.current.mutate({ force: true }));
    await waitFor(() => expect(result.current.error).toBe(localError));

    rerender({ computerId });
    await waitFor(() => expect(result.current.isIdle).toBe(true));
    expect(result.current.error).toBeNull();
    await act(async () => {
      await result.current.mutateAsync({ force: true });
    });
    await waitFor(() => expect(result.current.data?.sources).toEqual(remoteResult.sources));
    expect(refreshAllModels).toHaveBeenLastCalledWith({ force: true }, undefined, computerId);
    expect(invalidateSpy).toHaveBeenLastCalledWith({
      queryKey: modelCatalogKeys.forComputer(computerId).all,
    });

    rerender(local);
    await waitFor(() => expect(result.current.isIdle).toBe(true));
    expect(result.current.data).toBeUndefined();
  });
});
