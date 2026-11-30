// Suite: Added computer rename mutation
// Invariant: Renaming an added computer PATCHes /api/computers/{id} with { name }, closes the
//            dialog, rereads the computer registry, and toasts the new name; a Cloud refusal
//            stays in the dialog as the inline error and clears when the name is retried or the
//            owner clears it; account scope eviction drops the target and any late result.
// Boundary IN: useComputerRename over the computers-api adapter.
// Boundary OUT: Cloud-first rename ordering and name rules, covered by the Go registry suites.

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { toast } from "@compozy/ui";

import { evictAccountScopedState } from "@/lib/computer-scope";

import * as computersApi from "../../adapters/computers-api";
import { computerRegistryKeys } from "../../lib/query-keys";
import { COMPUTERS_PRO } from "../../mocks/remote-computers-fixtures";
import { useComputerRename } from "../use-computer-rename";

const TARGET = COMPUTERS_PRO[0]!;

function setup() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
  const hook = renderHook(() => useComputerRename(), { wrapper });
  return { queryClient, invalidateSpy, ...hook };
}

describe("useComputerRename", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("patches the name, closes the dialog, rereads the registry, and toasts", async () => {
    const patchSpy = vi
      .spyOn(computersApi, "patchComputer")
      .mockResolvedValue({} as Awaited<ReturnType<typeof computersApi.patchComputer>>);
    const toastSpy = vi.spyOn(toast, "success").mockImplementation(() => "toast");
    const { result, invalidateSpy } = setup();

    act(() => result.current.setTarget(TARGET));
    act(() => result.current.confirm(TARGET, "Build box"));

    await waitFor(() => expect(result.current.target).toBeNull());
    expect(patchSpy).toHaveBeenCalledWith(TARGET.id, { name: "Build box" });
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: computerRegistryKeys.all });
    expect(toastSpy).toHaveBeenCalledWith("Renamed computer to Build box.");
  });

  it("keeps a Cloud refusal inline and clears it on retry and on demand", async () => {
    const patchSpy = vi
      .spyOn(computersApi, "patchComputer")
      .mockRejectedValueOnce(new Error("Cloud rejected this computer name."))
      .mockImplementationOnce(() => new Promise(() => {}));
    const { result } = setup();

    act(() => result.current.setTarget(TARGET));
    act(() => result.current.confirm(TARGET, "Bad name"));
    await waitFor(() => expect(result.current.error).toBe("Cloud rejected this computer name."));
    expect(result.current.target).toBe(TARGET);

    act(() => result.current.confirm(TARGET, "Better name"));
    expect(result.current.error).toBeNull();
    await waitFor(() => expect(patchSpy).toHaveBeenCalledTimes(2));

    act(() => result.current.clearError());
    expect(result.current.error).toBeNull();
  });

  it("drops a late refusal that belongs to an evicted account", async () => {
    let reject: (reason: Error) => void = () => {};
    vi.spyOn(computersApi, "patchComputer").mockImplementation(
      () =>
        new Promise((_resolve, fail) => {
          reject = fail;
        })
    );
    const { result, queryClient } = setup();

    act(() => result.current.setTarget(TARGET));
    act(() => result.current.confirm(TARGET, "Build box"));
    await waitFor(() => expect(result.current.isPending).toBe(true));
    act(() => evictAccountScopedState(queryClient));
    act(() => result.current.setTarget(COMPUTERS_PRO[1] ?? TARGET));
    await act(async () => reject(new Error("Old account refusal.")));

    await waitFor(() => expect(result.current.isPending).toBe(false));
    expect(result.current.error).toBeNull();
  });

  it("drops the target when the account scope is evicted", () => {
    const { result, queryClient } = setup();

    act(() => result.current.setTarget(TARGET));
    act(() => evictAccountScopedState(queryClient));

    expect(result.current.target).toBeNull();
    expect(result.current.error).toBeNull();
  });
});
