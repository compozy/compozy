// Suite: This computer rename mutation
// Invariant: Renaming this computer PATCHes /api/remote with { name } only, closes the dialog,
//            rereads remote status and account status, and toasts the Cloud-returned name; a
//            refusal keeps the dialog open with the server message; closing the dialog or account
//            scope eviction clears the inline error.
// Boundary IN: useLocalComputerRename over the remote-host-api adapter.
// Boundary OUT: Cloud name rules and persistence, covered by the Go remotehost suites.

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { toast } from "@compozy/ui";

import { evictAccountScopedState } from "@/lib/computer-scope";
import { accountKeys } from "@/systems/account";

import * as remoteHostApi from "../../adapters/remote-host-api";
import { computerRegistryKeys } from "../../lib/query-keys";
import { DEFAULT_REMOTE_STATUS } from "../../mocks/handlers";
import { useLocalComputerRename } from "../use-local-computer-rename";

function setup() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
  const hook = renderHook(() => useLocalComputerRename(), { wrapper });
  return { queryClient, invalidateSpy, ...hook };
}

describe("useLocalComputerRename", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("patches only the name, closes the dialog, rereads status, and toasts the Cloud name", async () => {
    const patchSpy = vi
      .spyOn(remoteHostApi, "patchRemoteStatus")
      .mockResolvedValue({ ...DEFAULT_REMOTE_STATUS, name: "Studio Mac" });
    const toastSpy = vi.spyOn(toast, "success").mockImplementation(() => "toast");
    const { result, invalidateSpy } = setup();

    act(() => result.current.setOpen(true));
    expect(result.current.open).toBe(true);

    act(() => result.current.rename("Studio Mac"));

    await waitFor(() => expect(result.current.open).toBe(false));
    expect(patchSpy).toHaveBeenCalledWith({ name: "Studio Mac" });
    expect(result.current.error).toBeNull();
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: computerRegistryKeys.remoteStatus() });
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: accountKeys.status() });
    expect(toastSpy).toHaveBeenCalledWith("Renamed this computer to Studio Mac.");
  });

  it("keeps the dialog open with the server message when Cloud refuses the name", async () => {
    vi.spyOn(remoteHostApi, "patchRemoteStatus").mockRejectedValue(
      new Error("Enter a name of at most 128 bytes.")
    );
    const { result } = setup();

    act(() => result.current.setOpen(true));
    act(() => result.current.rename("x".repeat(129)));

    await waitFor(() => expect(result.current.error).toBe("Enter a name of at most 128 bytes."));
    expect(result.current.open).toBe(true);

    act(() => result.current.setOpen(false));
    expect(result.current.error).toBeNull();
  });

  it("closes the dialog and clears the error when the account scope is evicted", async () => {
    vi.spyOn(remoteHostApi, "patchRemoteStatus").mockRejectedValue(new Error("not_linked"));
    const { result, queryClient } = setup();

    act(() => result.current.setOpen(true));
    act(() => result.current.rename("Studio Mac"));
    await waitFor(() => expect(result.current.error).toBe("not_linked"));

    act(() => evictAccountScopedState(queryClient));

    expect(result.current.open).toBe(false);
    expect(result.current.error).toBeNull();
  });
});
