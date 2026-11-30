// Suite: Account device rename mutation
// Invariant: Confirming a rename PATCHes /api/account/devices/{id} with { name }, closes the
//            rename target, rereads account devices, account status, and this computer's remote
//            devices, and toasts the new name; a refusal keeps the target open with the server
//            message as the inline error; account scope eviction clears the target.
// Boundary IN: useAccountDeviceMutations over the account-api adapter.
// Boundary OUT: Cloud rename rules (name bytes, admin trust), covered by the Go account suites.

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { toast } from "@compozy/ui";

import { evictAccountScopedState } from "@/lib/computer-scope";
import { computerRegistryKeys } from "@/systems/computers/lib/query-keys";
import { ACCOUNT_DEVICES } from "@/systems/computers/mocks/remote-computers-fixtures";

import * as accountApi from "../../adapters/account-api";
import { accountKeys } from "../../lib/query-keys";
import { useAccountDeviceMutations } from "../use-account-device-mutations";

function createWrapper(queryClient: QueryClient) {
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
}

const TARGET = ACCOUNT_DEVICES.find(device => !device.thisDevice)!;

function setup() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
  const hook = renderHook(() => useAccountDeviceMutations(ACCOUNT_DEVICES), {
    wrapper: createWrapper(queryClient),
  });
  return { queryClient, invalidateSpy, ...hook };
}

describe("useAccountDeviceMutations rename", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("patches the name, closes the dialog, rereads device queries, and toasts", async () => {
    const patchSpy = vi.spyOn(accountApi, "patchAccountDevice").mockResolvedValue({
      id: TARGET.id,
      name: "Work phone",
      kind: TARGET.kind,
      admin: TARGET.admin,
      this_device: false,
      last_seen_at: TARGET.lastSeenAt,
    });
    const toastSpy = vi.spyOn(toast, "success").mockImplementation(() => "toast");
    const { result, invalidateSpy } = setup();

    act(() => {
      result.current.setRenameTarget(TARGET);
    });
    expect(result.current.renameTarget).toEqual(TARGET);

    act(() => {
      result.current.handleConfirmRename(TARGET, "Work phone");
    });

    await waitFor(() => {
      expect(result.current.renameTarget).toBeNull();
    });
    expect(patchSpy).toHaveBeenCalledWith(TARGET.id, { name: "Work phone" });
    expect(result.current.renameError).toBeNull();
    const invalidatedKeys = invalidateSpy.mock.calls.map(([filters]) => filters?.queryKey);
    expect(invalidatedKeys).toEqual(
      expect.arrayContaining([
        accountKeys.devices(),
        accountKeys.status(),
        computerRegistryKeys.remoteDevices(),
      ])
    );
    expect(toastSpy).toHaveBeenCalledWith("Renamed device to Work phone.");
  });

  it("keeps the target open with the server message when the rename is refused", async () => {
    vi.spyOn(accountApi, "patchAccountDevice").mockRejectedValue(
      new Error("Only a device trusted for admin can rename other devices.")
    );
    const { result } = setup();

    act(() => {
      result.current.setRenameTarget(TARGET);
    });
    act(() => {
      result.current.handleConfirmRename(TARGET, "Work phone");
    });

    await waitFor(() => {
      expect(result.current.renameError).toBe(
        "Only a device trusted for admin can rename other devices."
      );
    });
    expect(result.current.renameTarget).toEqual(TARGET);
    expect(result.current.isRenaming).toBe(false);

    act(() => {
      result.current.setRenameTarget(null);
    });
    expect(result.current.renameError).toBeNull();
  });

  it("clears the rename target when the account scope is evicted", () => {
    const { result, queryClient } = setup();

    act(() => {
      result.current.setRenameTarget(TARGET);
    });
    act(() => {
      evictAccountScopedState(queryClient);
    });

    expect(result.current.renameTarget).toBeNull();
  });
});
