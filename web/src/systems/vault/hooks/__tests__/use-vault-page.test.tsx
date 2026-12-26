// Suite: Vault route state
// Invariant: Vault list controls serialize their durable state through the route search contract.
// Boundary IN: useVaultPage setters and current TanStack Router search.
// Boundary OUT: Route validation and Vault API transport.
import { act, renderHook, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  navigate: vi.fn(),
  putMutateAsync: vi.fn(),
  putReset: vi.fn(),
  putState: {
    data: undefined as unknown,
    error: null as Error | null,
  },
  deleteMutateAsync: vi.fn(),
  deleteReset: vi.fn(),
  deleteState: {
    error: null as Error | null,
  },
  secrets: [] as unknown[],
  allSecretsState: {
    error: null as Error | null,
    isFetching: false,
    isError: false,
    isLoading: false,
    isStale: false,
    isSuccess: true,
  },
  vaultFilter: vi.fn(),
  allSecretsRefetch: vi.fn(),
  toast: { message: vi.fn(), success: vi.fn() },
  credentialSupport: false,
}));

vi.mock("@/systems/credentials", () => ({
  useCredentialSupport: () => mocks.credentialSupport,
}));

vi.mock("@compozy/ui", async importOriginal => ({
  ...(await importOriginal<typeof import("@compozy/ui")>()),
  toast: mocks.toast,
}));

vi.mock("@tanstack/react-router", () => ({
  useNavigate: () => mocks.navigate,
}));

vi.mock("@/systems/vault/adapters/vault-api", () => ({
  VaultApiError: class VaultApiError extends Error {},
}));

vi.mock("@/systems/vault/hooks/use-vault-actions", () => ({
  useDeleteVaultSecret: () => ({
    ...mocks.deleteState,
    mutateAsync: mocks.deleteMutateAsync,
    reset: mocks.deleteReset,
  }),
  usePutVaultSecret: () => ({
    ...mocks.putState,
    mutateAsync: mocks.putMutateAsync,
    reset: mocks.putReset,
  }),
}));

vi.mock("@/systems/vault/hooks/use-vault", () => ({
  useVaultSecrets: (filter: unknown, options?: { enabled?: boolean }) => {
    mocks.vaultFilter(filter, options);
    const isUnfiltered =
      typeof filter === "object" && filter !== null && Object.keys(filter).length === 0;
    return {
      data: mocks.secrets,
      error: isUnfiltered ? mocks.allSecretsState.error : null,
      isFetching: isUnfiltered ? mocks.allSecretsState.isFetching : false,
      isError: isUnfiltered ? mocks.allSecretsState.isError : false,
      isLoading: isUnfiltered ? mocks.allSecretsState.isLoading : false,
      isStale: isUnfiltered ? mocks.allSecretsState.isStale : false,
      isSuccess: isUnfiltered ? mocks.allSecretsState.isSuccess : true,
      refetch: isUnfiltered ? mocks.allSecretsRefetch : vi.fn(),
    };
  },
}));

import { useVaultPage } from "@/systems/vault/hooks/use-vault-page";
import { normalizeVaultPrefixForNamespace } from "@/systems/vault/lib/vault-route-search";
import type { VaultSecret } from "@/systems/vault";

const providerSecret = {
  created_at: "2026-07-18T12:00:00Z",
  kind: "api-key",
  namespace: "providers",
  ref: "vault:providers/openai",
  updated_at: "2026-07-18T12:00:00Z",
} as VaultSecret;

const sessionSecret = {
  ...providerSecret,
  namespace: "sessions",
  ref: "vault:sessions/session-1/token",
} as VaultSecret;

describe("useVaultPage route state", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.putMutateAsync.mockReset();
    mocks.putMutateAsync.mockImplementation(() => new Promise(() => undefined));
    mocks.putReset.mockReset();
    mocks.putState.data = undefined;
    mocks.putState.error = null;
    mocks.deleteMutateAsync.mockReset();
    mocks.deleteMutateAsync.mockImplementation(() => new Promise(() => undefined));
    mocks.deleteReset.mockReset();
    mocks.deleteState.error = null;
    mocks.secrets = [];
    mocks.credentialSupport = false;
    mocks.allSecretsState.error = null;
    mocks.allSecretsState.isFetching = false;
    mocks.allSecretsState.isError = false;
    mocks.allSecretsState.isLoading = false;
    mocks.allSecretsState.isStale = false;
    mocks.allSecretsState.isSuccess = true;
  });

  it("Should open 1Password from the route only on a computer that has it", () => {
    const { result, rerender } = renderHook(() => useVaultPage({ tab: "1password" }));
    expect(result.current).toMatchObject({ hasOnePassword: false, tab: "secrets" });

    mocks.credentialSupport = true;
    rerender();
    expect(result.current).toMatchObject({ hasOnePassword: true, tab: "1password" });

    act(() => result.current.setTab("secrets"));
    const { search } = mocks.navigate.mock.calls[0]![0];
    expect(search({ namespace: "browser", ref: "vault:browser/a", tab: "1password" })).toEqual({
      namespace: "browser",
      ref: undefined,
      tab: undefined,
    });
  });

  it("Should start a browser secret in the filtered namespace", () => {
    const { result } = renderHook(() => useVaultPage({ namespace: "browser" }));
    expect(result.current.filter).toEqual({ namespace: "browser" });
    act(() => result.current.openCreate());
    expect(result.current.editor).toMatchObject({ draft: { ref: "browser/" } });
    act(() => result.current.updateDraft(draft => ({ ...draft, secretValue: "synthetic" })));
    expect(result.current.editorIsValid).toBe(false);
    act(() => result.current.updateDraft(draft => ({ ...draft, ref: "browser/checkout/extra" })));
    expect(result.current.editorIsValid).toBe(false);
    act(() => result.current.updateDraft(draft => ({ ...draft, ref: "browser/checkout" })));
    expect(result.current.editorIsValid).toBe(true);
  });

  it("Should derive the API filter and write prefix, namespace, and view through route search", () => {
    const { result } = renderHook(() =>
      useVaultPage({ namespace: "providers", q: "vault:providers/", view: "cards" })
    );
    const current = {
      namespace: "providers" as const,
      q: "vault:providers/",
      view: "cards" as const,
    };

    expect(mocks.vaultFilter).toHaveBeenCalledWith(
      {
        namespace: "providers",
        prefix: "vault:providers/",
      },
      undefined
    );
    expect(mocks.vaultFilter).toHaveBeenCalledWith({}, { enabled: false });

    act(() => result.current.setPrefix("  vault:mcp/  "));
    expect(mocks.navigate.mock.lastCall?.[0].search(current)).toEqual({
      ...current,
      q: "vault:mcp/",
    });

    act(() => result.current.setNamespace("sessions"));
    expect(mocks.navigate.mock.lastCall?.[0].search(current)).toEqual({
      ...current,
      namespace: "sessions",
      q: undefined,
    });

    act(() => result.current.setView("rows"));
    expect(mocks.navigate.mock.lastCall?.[0].search(current)).toEqual({
      ...current,
      view: undefined,
    });
    expect(mocks.navigate.mock.lastCall?.[0].to).toBe("/vault");
  });

  it("Should reject a namespace-mismatched prefix during route normalization", () => {
    expect(normalizeVaultPrefixForNamespace("vault:providers/openai", "sessions")).toBeUndefined();
    expect(normalizeVaultPrefixForNamespace("vault:sessions/session-a/", "sessions")).toBe(
      "vault:sessions/session-a/"
    );
    expect(normalizeVaultPrefixForNamespace("vault:providers/openai", undefined)).toBe(
      "vault:providers/openai"
    );
  });

  it("Should open a requested secret by exact ref and clear that route selection on close", async () => {
    mocks.secrets = [providerSecret];
    const { result } = renderHook(() => useVaultPage({ ref: providerSecret.ref }));

    await waitFor(() => expect(result.current.selectedSecret?.ref).toBe(providerSecret.ref));
    expect(result.current.selectionError).toBeNull();

    act(() => result.current.closeInspect());
    const routeSearch = mocks.navigate.mock.lastCall?.[0].search;
    if (typeof routeSearch !== "function") throw new Error("Expected a route search updater.");
    expect(routeSearch({ ref: providerSecret.ref })).toEqual({ ref: undefined });
  });

  it("Should drop the route selection of a secret the operator just deleted", async () => {
    mocks.secrets = [providerSecret];
    mocks.deleteMutateAsync.mockResolvedValue(undefined);
    const { result } = renderHook(() => useVaultPage({ ref: providerSecret.ref }));
    await waitFor(() => expect(result.current.selectedSecret?.ref).toBe(providerSecret.ref));

    act(() => result.current.openDelete(providerSecret));
    await act(async () => result.current.confirmDelete());

    await waitFor(() => expect(mocks.deleteMutateAsync).toHaveBeenCalledWith(providerSecret.ref));
    const routeSearch = mocks.navigate.mock.lastCall?.[0].search;
    if (typeof routeSearch !== "function") throw new Error("Expected a route search updater.");
    expect(routeSearch({ ref: providerSecret.ref, view: "cards" })).toEqual({
      ref: undefined,
      view: "cards",
    });
    expect(routeSearch({ ref: sessionSecret.ref })).toEqual({ ref: sessionSecret.ref });
  });

  it("Should expose a clear error when a requested secret is gone", () => {
    const { result } = renderHook(() => useVaultPage({ ref: "vault:providers/missing" }));

    expect(result.current.selectionError).toBe("Vault secret not found");
    expect(result.current.selectedSecret).toBeNull();
  });

  it("Should keep a direct Vault route out of the catalog when exact resolution fails", () => {
    mocks.allSecretsState.error = new Error("Vault inventory unavailable");
    mocks.allSecretsState.isError = true;
    mocks.allSecretsState.isSuccess = false;
    const { result } = renderHook(() => useVaultPage({ ref: "vault:providers/unreachable" }));

    expect(result.current.selectionError).toBe("Vault inventory unavailable");
    expect(result.current.selectedSecret).toBeNull();
  });

  it("Should replace the selected secret with its exact ref and kind, rejecting blank values", async () => {
    mocks.secrets = [providerSecret];
    mocks.putMutateAsync.mockResolvedValue(providerSecret);
    const { result } = renderHook(() => useVaultPage());

    act(() => result.current.openInspect(providerSecret));
    act(() => result.current.setReplaceValue("   "));
    act(() => result.current.replaceSecret());
    expect(mocks.putMutateAsync).not.toHaveBeenCalled();

    act(() => result.current.setReplaceValue("rotated-secret"));
    act(() => result.current.replaceSecret());

    expect(mocks.putMutateAsync).toHaveBeenCalledWith({
      kind: "api-key",
      ref: "vault:providers/openai",
      secret_value: "rotated-secret",
    });
    await waitFor(() => {
      expect(result.current.replaceValue).toBe("");
      expect(mocks.toast.success).toHaveBeenCalledWith("Saved openai");
    });
  });

  it("Should preserve the replacement input and expose the mutation error after failure", () => {
    mocks.secrets = [providerSecret];
    const { result, rerender } = renderHook(() => useVaultPage());

    act(() => result.current.openInspect(providerSecret));
    act(() => result.current.setReplaceValue("retry-this-value"));
    act(() => result.current.replaceSecret());
    mocks.putState.error = new Error("Vault write failed");
    rerender();

    expect(result.current.replaceValue).toBe("retry-this-value");
    expect(result.current.replaceError).toBe("Vault write failed");
  });

  it("Should not open deletion while replacement of the selected secret is pending", () => {
    mocks.secrets = [providerSecret];
    const { result } = renderHook(() => useVaultPage());

    act(() => result.current.openInspect(providerSecret));
    act(() => result.current.setReplaceValue("pending-rotation"));
    act(() => result.current.replaceSecret());
    act(() => result.current.openDelete(providerSecret));

    expect(mocks.putMutateAsync).toHaveBeenCalledTimes(1);
    expect(result.current.deleteTarget).toEqual({ mode: "closed" });
    expect(mocks.deleteReset).not.toHaveBeenCalled();
  });

  it("Should stop a vanished delete target from blocking replacement of another secret", () => {
    mocks.secrets = [providerSecret, sessionSecret];
    const { result, rerender } = renderHook(() => useVaultPage());

    act(() => result.current.openInspect(providerSecret));
    act(() => result.current.setReplaceValue("rotated-secret"));
    act(() => result.current.openDelete(sessionSecret));
    expect(result.current.replaceIsValid).toBe(false);

    mocks.secrets = [providerSecret];
    rerender();

    expect(result.current.deleteTarget).toEqual({ mode: "closed" });
    expect(result.current.replaceIsValid).toBe(true);
    act(() => result.current.replaceSecret());
    expect(mocks.putMutateAsync).toHaveBeenCalledWith({
      kind: "api-key",
      ref: "vault:providers/openai",
      secret_value: "rotated-secret",
    });
  });

  it("Should block a write onto an existing ref until the overwrite is confirmed", () => {
    mocks.secrets = [providerSecret];
    const { result } = renderHook(() => useVaultPage());

    act(() => result.current.openCreate());
    act(() =>
      result.current.updateDraft(draft => ({
        ...draft,
        ref: "  vault:providers/openai  ",
        secretValue: "sk-live",
      }))
    );

    expect(result.current.editorRefExists).toBe(true);
    expect(result.current.editorIsValid).toBe(false);
    act(() => result.current.saveEditor());
    expect(mocks.putMutateAsync).not.toHaveBeenCalled();

    act(() => result.current.updateDraft(draft => ({ ...draft, overwriteConfirmed: true })));
    expect(result.current.editorIsValid).toBe(true);
    act(() => result.current.saveEditor());
    expect(mocks.putMutateAsync.mock.lastCall?.[0]).toEqual({
      ref: "vault:providers/openai",
      secret_value: "sk-live",
    });
  });

  it("Should allow a write onto an unused ref without any confirmation", () => {
    mocks.secrets = [providerSecret];
    const { result } = renderHook(() => useVaultPage());

    act(() => result.current.openCreate());
    act(() =>
      result.current.updateDraft(draft => ({
        ...draft,
        ref: "vault:providers/anthropic",
        secretValue: "sk-live",
      }))
    );

    expect(result.current.editorRefExists).toBe(false);
    expect(result.current.editorIsValid).toBe(true);
  });

  it("Should add the vault: prefix to a bare name and keep the request shape", () => {
    mocks.secrets = [providerSecret];
    const { result } = renderHook(() => useVaultPage());

    act(() => result.current.openCreate());
    act(() =>
      result.current.updateDraft(draft => ({
        ...draft,
        ref: "  providers/anthropic ",
        secretValue: "sk-live",
      }))
    );

    expect(result.current.editorIsValid).toBe(true);
    act(() => result.current.saveEditor());
    expect(mocks.putMutateAsync.mock.lastCall?.[0]).toEqual({
      ref: "vault:providers/anthropic",
      secret_value: "sk-live",
    });
  });

  it("Should treat a bare name that matches an existing secret as an overwrite", () => {
    mocks.secrets = [providerSecret];
    const { result } = renderHook(() => useVaultPage());

    act(() => result.current.openCreate());
    act(() =>
      result.current.updateDraft(draft => ({ ...draft, ref: "providers/openai", secretValue: "x" }))
    );

    expect(result.current.editorRefExists).toBe(true);
    expect(result.current.editorIsValid).toBe(false);
  });

  it("Should withhold a create write until the complete collision inventory resolves", () => {
    mocks.allSecretsState.isLoading = true;
    mocks.allSecretsState.isSuccess = false;
    const { result, rerender } = renderHook(() => useVaultPage({ namespace: "providers" }));

    act(() => result.current.openCreate());
    expect(mocks.vaultFilter).toHaveBeenLastCalledWith({}, { enabled: true });
    act(() =>
      result.current.updateDraft(draft => ({
        ...draft,
        ref: "vault:providers/anthropic",
        secretValue: "sk-live",
      }))
    );

    expect(result.current.editorRefExists).toBe(false);
    expect(result.current.editorIsValid).toBe(false);
    act(() => result.current.saveEditor());
    expect(mocks.putMutateAsync).not.toHaveBeenCalled();

    mocks.allSecretsState.isLoading = false;
    mocks.allSecretsState.isSuccess = true;
    rerender();

    expect(result.current.editorIsValid).toBe(true);
  });

  it("Should keep collision protection while a stale inventory refreshes", () => {
    mocks.allSecretsState.isFetching = true;
    mocks.allSecretsState.isStale = true;
    mocks.secrets = [providerSecret];
    const { result, rerender } = renderHook(() => useVaultPage());

    act(() => result.current.openCreate());
    act(() =>
      result.current.updateDraft(draft => ({
        ...draft,
        ref: "vault:providers/anthropic",
        secretValue: "sk-live",
      }))
    );

    expect(result.current.editorIsValid).toBe(false);
    act(() => result.current.saveEditor());
    expect(mocks.putMutateAsync).not.toHaveBeenCalled();

    mocks.allSecretsState.isFetching = false;
    mocks.allSecretsState.isStale = false;
    rerender();

    expect(result.current.editorIsValid).toBe(true);
  });

  it("Should refresh an idle stale inventory instead of leaving a valid draft unsavable", () => {
    mocks.allSecretsState.isStale = true;
    const { result, rerender } = renderHook(() => useVaultPage());

    expect(mocks.allSecretsRefetch).not.toHaveBeenCalled();
    act(() => result.current.openCreate());
    act(() =>
      result.current.updateDraft(draft => ({
        ...draft,
        ref: "vault:providers/anthropic",
        secretValue: "sk-live",
      }))
    );

    expect(mocks.allSecretsRefetch).toHaveBeenCalled();
    expect(result.current.editorIsValid).toBe(false);

    mocks.allSecretsState.isStale = false;
    rerender();

    expect(result.current.editorIsValid).toBe(true);
  });

  it("Should retract the overwrite confirmation when the ref is pointed elsewhere", () => {
    mocks.secrets = [providerSecret];
    const { result } = renderHook(() => useVaultPage());

    act(() => result.current.openCreate());
    act(() =>
      result.current.updateDraft(draft => ({
        ...draft,
        ref: "vault:providers/openai",
        secretValue: "sk-live",
        overwriteConfirmed: true,
      }))
    );
    act(() => result.current.updateDraft(draft => ({ ...draft, ref: "vault:providers/other" })));
    act(() => result.current.updateDraft(draft => ({ ...draft, ref: "vault:providers/openai" })));

    expect(result.current.editorRefExists).toBe(true);
    expect(result.current.editorIsValid).toBe(false);
  });

  it("Should keep the create draft after a failed write", () => {
    mocks.secrets = [];
    const { result, rerender } = renderHook(() => useVaultPage());

    act(() => result.current.openCreate());
    act(() =>
      result.current.updateDraft(draft => ({
        ...draft,
        ref: "vault:providers/anthropic",
        kind: "api_key",
        secretValue: "sk-live",
      }))
    );
    act(() => result.current.saveEditor());
    mocks.putState.error = new Error("Vault write failed");
    rerender();

    expect(result.current.editor).toEqual({
      mode: "create",
      draft: {
        ref: "vault:providers/anthropic",
        kind: "api_key",
        secretValue: "sk-live",
        overwriteConfirmed: false,
      },
    });
    expect(result.current.editorError).toBe("Vault write failed");
  });
});
