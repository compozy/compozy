import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { useMCPDefinitionAuthorization } from "../use-mcp-definition-authorization";
import { getSettingsMCPServer } from "../../adapters/settings-api";
vi.mock("../../adapters/settings-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/settings-api")>()),
  getSettingsMCPServer: vi.fn(),
}));
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/systems/settings/adapters/settings-mcp-auth-api", () => ({
  beginSettingsMCPAuth: vi.fn(),
  exchangeSettingsMCPAuth: vi.fn(),
  logoutSettingsMCPAuth: vi.fn(),
}));

import {
  beginSettingsMCPAuth,
  exchangeSettingsMCPAuth,
} from "@/systems/settings/adapters/settings-mcp-auth-api";
import { useMCPAuthorize } from "@/systems/settings/hooks/use-mcp-authorize";
import type { SettingsMCPServerEntry } from "@/systems/settings/types";

const filter = { scope: "workspace" as const, workspace_id: "ws-alpha" };
// The control a sign-in press starts from; the panel opens beside it.
const trigger = document.createElement("button");
const prior = { status: "needs_login", tokenPresent: false };
const serverEntry = {
  name: "linear",
  transport: "http",
  approval: { required: false, state: "not_required", definition_digest: "sha256:manual-linear" },
  callable_in_sessions: true,
  scope: "workspace",
  workspace_id: "ws-alpha",
  auth: { client_secret_configured: false, registration: "auto", scopes: ["read"] },
  auth_status: {
    refreshable: true,
    scope: "workspace",
    server_name: "linear",
    owner: "manual",
    scopes: ["read"],
    status: "needs_login",
    token_present: false,
  },
  source_metadata: {
    available_targets: ["workspace-config"],
    effective_source: {
      kind: "workspace-config",
      scope: "workspace",
      workspace_id: "ws-alpha",
    },
    shadowed_sources: [],
  },
} as SettingsMCPServerEntry;

const beginResponse = {
  authorization_url: "https://auth.linear.app/oauth/authorize?state=x",
  callback_url: "http://127.0.0.1:2123/api/mcp/oauth/callback",
  expires_at: "2026-07-15T00:05:00Z",
  manual_supported: true,
  state: "compozy_mcp_x",
};

function authenticatedStatus() {
  return {
    server_name: "linear",
    owner: "manual",
    scope: "workspace",
    status: "authenticated",
    token_present: true,
    refreshable: true,
  };
}

function createWrapper() {
  const queryClient = new QueryClient({
    defaultOptions: { mutations: { retry: false }, queries: { retry: false } },
  });
  const wrapper = ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client: queryClient }, children);
  return { wrapper };
}

beforeEach(() => {
  vi.clearAllMocks();
  // jsdom has no browser tabs; a sign-in press reserves one through window.open.
  vi.spyOn(window, "open").mockReturnValue(null);
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("useMCPAuthorize", () => {
  it("begins authorization and exposes the live copyable URL from auth/begin", async () => {
    vi.mocked(beginSettingsMCPAuth).mockResolvedValue(beginResponse);
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useMCPAuthorize(), { wrapper });

    act(() => {
      result.current.requestAuthorize(filter, serverEntry, trigger);
      result.current.requestAuthorize(filter, serverEntry, trigger);
    });

    await waitFor(() => expect(result.current.phase).toBe("waiting"));
    expect(result.current.begin?.authorization_url).toBe(beginResponse.authorization_url);
    expect(result.current.phase).toBe("waiting");
    expect(beginSettingsMCPAuth).toHaveBeenCalledOnce();
    expect(beginSettingsMCPAuth).toHaveBeenCalledWith("linear", filter, { mode: "automatic" });
  });

  it("reviews and normalizes additional scopes before beginning a scope escalation", async () => {
    vi.mocked(beginSettingsMCPAuth).mockResolvedValue(beginResponse);
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useMCPAuthorize(), { wrapper });

    act(() => {
      result.current.requestAuthorize(
        filter,
        {
          ...serverEntry,
          auth: { ...serverEntry.auth!, scopes: ["read", " write ", "", "write"] },
          auth_status: {
            ...serverEntry.auth_status!,
            status: "authenticated",
            token_present: true,
          },
        },
        trigger
      );
    });
    expect(result.current.phase).toBe("reviewing_scopes");
    expect(result.current.approvedScopes).toEqual(["write"]);
    expect(beginSettingsMCPAuth).not.toHaveBeenCalled();

    act(() => {
      result.current.confirmScopeEscalation();
    });
    await waitFor(() => expect(result.current.phase).toBe("waiting"));
    expect(beginSettingsMCPAuth).toHaveBeenCalledWith("linear", filter, {
      approve_scope_escalation: true,
      approved_scopes: ["write"],
      mode: "automatic",
    });
  });

  it("marks the flow failed when begin errors, preserving the prior status", async () => {
    vi.mocked(beginSettingsMCPAuth).mockRejectedValue(new Error("provider unreachable"));
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useMCPAuthorize(), { wrapper });

    act(() => result.current.requestAuthorize(filter, serverEntry, trigger));

    await waitFor(() => expect(result.current.phase).toBe("failed"));
    expect(result.current.error).toBe("provider unreachable");
    expect(result.current.prior).toEqual(prior);
  });

  it("keeps an older begin completion from overwriting a same-server retry", async () => {
    let resolveFirst: ((value: typeof beginResponse) => void) | undefined;
    let resolveSecond: ((value: typeof beginResponse) => void) | undefined;
    vi.mocked(beginSettingsMCPAuth)
      .mockReturnValueOnce(
        new Promise(resolve => {
          resolveFirst = resolve;
        })
      )
      .mockReturnValueOnce(
        new Promise(resolve => {
          resolveSecond = resolve;
        })
      );
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useMCPAuthorize(), { wrapper });

    act(() => {
      result.current.requestAuthorize(filter, serverEntry, trigger);
    });
    await waitFor(() => expect(result.current.phase).toBe("beginning"));
    act(() => result.current.cancel());
    act(() => {
      result.current.requestAuthorize(filter, serverEntry, trigger);
    });
    await waitFor(() => expect(result.current.phase).toBe("beginning"));

    await act(async () => {
      resolveFirst?.(beginResponse);
    });
    resolveSecond?.({
      ...beginResponse,
      authorization_url: "https://auth.linear.app/oauth/authorize?state=retry",
      state: "compozy_mcp_retry",
    });
    await waitFor(() => expect(result.current.phase).toBe("waiting"));
    expect(result.current.begin?.state).toBe("compozy_mcp_retry");
  });

  it("translates a redirect error without restarting the sign-in attempt", async () => {
    const previous = getLocalePreference();
    try {
      setLocalePreference("en");
      vi.mocked(beginSettingsMCPAuth).mockResolvedValue(beginResponse);
      const { wrapper } = createWrapper();
      const { result } = renderHook(() => useMCPAuthorize(), { wrapper });
      act(() => result.current.requestAuthorize(filter, serverEntry, trigger));
      await waitFor(() => expect(result.current.phase).toBe("waiting"));
      act(() => result.current.enterManual());
      await waitFor(() => expect(result.current.phase).toBe("manual"));
      act(() => result.current.submitManual("invalid"));
      expect(result.current.error).toBe("Callback URL must be a complete HTTP or HTTPS URL.");
      act(() => setLocalePreference("pt-BR"));
      expect(result.current.error).toBe(
        "A URL de retorno deve ser uma URL HTTP ou HTTPS completa."
      );
      expect(result.current.phase).toBe("failed");
      expect(beginSettingsMCPAuth).toHaveBeenCalledTimes(2);
      expect(exchangeSettingsMCPAuth).not.toHaveBeenCalled();
    } finally {
      act(() => setLocalePreference(previous));
    }
  });

  it("completes manual exchange with a full redirect URL only on a confirmed credential", async () => {
    vi.mocked(beginSettingsMCPAuth).mockResolvedValue(beginResponse);
    vi.mocked(exchangeSettingsMCPAuth).mockResolvedValue(authenticatedStatus());
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useMCPAuthorize(), { wrapper });

    act(() => result.current.requestAuthorize(filter, serverEntry, trigger));
    await waitFor(() => expect(result.current.phase).toBe("waiting"));
    act(() => result.current.enterManual());
    await waitFor(() => expect(result.current.phase).toBe("manual"));
    act(() =>
      result.current.submitManual(
        "http://127.0.0.1:2123/api/mcp/oauth/callback?code=code-123&state=x"
      )
    );

    await waitFor(() => expect(result.current.phase).toBe("confirmed"));
    expect(exchangeSettingsMCPAuth).toHaveBeenCalledWith("linear", filter, {
      redirect_url: "http://127.0.0.1:2123/api/mcp/oauth/callback?code=code-123&state=x",
    });
    expect(beginSettingsMCPAuth).toHaveBeenLastCalledWith("linear", filter, { mode: "manual" });
  });

  it("Should notify an accepted manual confirmation after the hook unmounts", async () => {
    let resolveExchange!: (status: ReturnType<typeof authenticatedStatus>) => void;
    const exchange = new Promise<ReturnType<typeof authenticatedStatus>>(resolve => {
      resolveExchange = resolve;
    });
    vi.mocked(beginSettingsMCPAuth).mockResolvedValue(beginResponse);
    vi.mocked(exchangeSettingsMCPAuth).mockReturnValue(exchange);
    const onConfirmed = vi.fn();
    const { wrapper } = createWrapper();
    const { result, unmount } = renderHook(() => useMCPAuthorize({ onConfirmed }), { wrapper });

    act(() => result.current.requestAuthorize(filter, serverEntry, trigger));
    await waitFor(() => expect(result.current.phase).toBe("waiting"));
    act(() => result.current.enterManual());
    await waitFor(() => expect(result.current.phase).toBe("manual"));
    act(() =>
      result.current.submitManual(
        "http://127.0.0.1:2123/api/mcp/oauth/callback?code=delayed&state=x"
      )
    );
    await waitFor(() => expect(result.current.phase).toBe("exchanging"));

    unmount();
    resolveExchange(authenticatedStatus());

    await waitFor(() => expect(onConfirmed).toHaveBeenCalledWith("linear", filter));
  });

  it("accepts a full redirect URL for the exchange", async () => {
    vi.mocked(beginSettingsMCPAuth).mockResolvedValue(beginResponse);
    vi.mocked(exchangeSettingsMCPAuth).mockResolvedValue(authenticatedStatus());
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useMCPAuthorize(), { wrapper });

    act(() => result.current.requestAuthorize(filter, serverEntry, trigger));
    await waitFor(() => expect(result.current.phase).toBe("waiting"));
    act(() => result.current.enterManual());
    await waitFor(() => expect(result.current.phase).toBe("manual"));
    const redirect = "http://127.0.0.1:2123/api/mcp/oauth/callback?code=abc&state=x";
    act(() => result.current.submitManual(`  ${redirect}  `));

    await waitFor(() => expect(result.current.phase).toBe("confirmed"));
    expect(exchangeSettingsMCPAuth).toHaveBeenCalledWith("linear", filter, {
      redirect_url: redirect,
    });
  });

  it("never flips to success when the exchange returns without a confirmed token", async () => {
    vi.mocked(beginSettingsMCPAuth).mockResolvedValue(beginResponse);
    vi.mocked(exchangeSettingsMCPAuth).mockResolvedValue({
      ...authenticatedStatus(),
      token_present: false,
    });
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useMCPAuthorize(), { wrapper });

    act(() => result.current.requestAuthorize(filter, serverEntry, trigger));
    await waitFor(() => expect(result.current.phase).toBe("waiting"));
    act(() => result.current.enterManual());
    await waitFor(() => expect(result.current.phase).toBe("manual"));
    act(() =>
      result.current.submitManual(
        "http://127.0.0.1:2123/api/mcp/oauth/callback?code=rejected&state=x"
      )
    );

    await waitFor(() => expect(result.current.phase).toBe("failed"));
    expect(result.current.error).toBe("The provider did not return a confirmed credential.");
  });

  it("auto-confirms from a polled status only on authenticated && token_present", async () => {
    vi.mocked(beginSettingsMCPAuth).mockResolvedValue(beginResponse);
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useMCPAuthorize(), { wrapper });

    act(() => result.current.requestAuthorize(filter, serverEntry, trigger));
    await waitFor(() => expect(result.current.phase).toBe("waiting"));

    // A tools/list-style success without a token must not flip the UI.
    act(() => result.current.acknowledgeStatus("needs_login", false));
    expect(result.current.phase).toBe("waiting");

    act(() => result.current.acknowledgeStatus("authenticated", true));
    expect(result.current.phase).toBe("confirmed");
  });

  it("auto-dismisses an accepted confirmation and notifies the latest boundary once", async () => {
    vi.mocked(beginSettingsMCPAuth).mockResolvedValue(beginResponse);
    const firstConfirmed = vi.fn();
    const latestConfirmed = vi.fn();
    const { wrapper } = createWrapper();
    const { result, rerender } = renderHook(
      ({ onConfirmed }: { onConfirmed: (server: string) => void }) =>
        useMCPAuthorize({ dismissOnConfirmation: true, onConfirmed }),
      { initialProps: { onConfirmed: firstConfirmed }, wrapper }
    );

    act(() => result.current.requestAuthorize(filter, serverEntry, trigger));
    await waitFor(() => expect(result.current.phase).toBe("waiting"));

    rerender({ onConfirmed: latestConfirmed });
    act(() => result.current.acknowledgeStatus("authenticated", true));

    expect(result.current.phase).toBe("idle");
    expect(firstConfirmed).not.toHaveBeenCalled();
    expect(latestConfirmed).toHaveBeenCalledOnce();
    expect(latestConfirmed).toHaveBeenCalledWith("linear", filter);
  });

  it("cancels back to idle", async () => {
    vi.mocked(beginSettingsMCPAuth).mockResolvedValue(beginResponse);
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useMCPAuthorize(), { wrapper });

    act(() => result.current.requestAuthorize(filter, serverEntry, trigger));
    await waitFor(() => expect(result.current.phase).toBe("waiting"));
    act(() => result.current.cancel());

    expect(result.current.phase).toBe("idle");
  });
});

// Invariant: authorization polling observes only the owner/scope whose login is pending.
// Owner: Settings auth integration; canonical suite: use-mcp-authorize.test.tsx.
describe("definition authorization polling", () => {
  it("Should keep the extension owner through begin and successful status observation", async () => {
    const ownedFilter = { ...filter, owner: "extension:kit" };
    const owned: SettingsMCPServerEntry = {
      ...serverEntry,
      owner: "extension:kit",
      runtime_name: "kit.linear",
    };
    vi.mocked(beginSettingsMCPAuth).mockResolvedValue(beginResponse);
    vi.mocked(getSettingsMCPServer).mockResolvedValue({
      server: {
        ...owned,
        auth_status: { ...authenticatedStatus(), owner: "extension:kit", scope: "workspace" },
      },
    });
    const { wrapper } = createWrapper();
    const { result, unmount } = renderHook(() => useMCPDefinitionAuthorization(), { wrapper });
    expect(getSettingsMCPServer).not.toHaveBeenCalled();
    act(() => result.current.authorize.requestAuthorize(ownedFilter, owned, trigger));
    await waitFor(() => expect(result.current.authorize.phase).toBe("confirmed"));
    expect(beginSettingsMCPAuth).toHaveBeenCalledWith("linear", ownedFilter, { mode: "automatic" });
    expect(getSettingsMCPServer).toHaveBeenCalledWith(
      "linear",
      ownedFilter,
      expect.any(AbortSignal)
    );
    expect(result.current.server?.owner).toBe("extension:kit");
    unmount();
  });
});

// Invariant: Sign in opens the browser by itself — the press reserves a tab (popup-blocker safe)
// that the begin's answer navigates; a failed begin gives the tab back; a paste sign-in opens
// nothing; where no tab can be reserved (the desktop app) the address opens directly.
// Owner: settings sign-in hook; canonical suite: use-mcp-authorize.test.tsx.
describe("sign-in browser tab", () => {
  function fakeTab() {
    return { closed: false, opener: {}, close: vi.fn(), location: { replace: vi.fn() } };
  }

  it("Should navigate the tab reserved by the press once begin answers", async () => {
    vi.mocked(beginSettingsMCPAuth).mockResolvedValue(beginResponse);
    const tab = fakeTab();
    const open = vi.spyOn(window, "open").mockReturnValue(tab as unknown as Window);
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useMCPAuthorize(), { wrapper });

    act(() => result.current.requestAuthorize(filter, serverEntry, trigger));
    expect(open).toHaveBeenCalledExactlyOnceWith("", "_blank");

    await waitFor(() => expect(result.current.phase).toBe("waiting"));
    expect(tab.location.replace).toHaveBeenCalledWith(beginResponse.authorization_url);
    expect(tab.opener).toBeNull();
    expect(open).toHaveBeenCalledOnce();
  });

  it("Should give the reserved tab back when begin fails or the sign-in is cancelled", async () => {
    vi.mocked(beginSettingsMCPAuth).mockRejectedValueOnce(new Error("provider unreachable"));
    const failed = fakeTab();
    const cancelled = fakeTab();
    vi.spyOn(window, "open")
      .mockReturnValueOnce(failed as unknown as Window)
      .mockReturnValueOnce(cancelled as unknown as Window);
    vi.mocked(beginSettingsMCPAuth).mockReturnValueOnce(new Promise(() => {}));
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useMCPAuthorize(), { wrapper });

    act(() => result.current.requestAuthorize(filter, serverEntry, trigger));
    await waitFor(() => expect(result.current.phase).toBe("failed"));
    expect(failed.close).toHaveBeenCalledOnce();
    expect(failed.location.replace).not.toHaveBeenCalled();

    act(() => result.current.retryBegin());
    act(() => result.current.cancel());
    expect(cancelled.close).toHaveBeenCalledOnce();
    expect(result.current.phase).toBe("idle");
  });

  it("Should open nothing for a sign-in finished by pasting the address", async () => {
    vi.mocked(beginSettingsMCPAuth).mockResolvedValue(beginResponse);
    const tab = fakeTab();
    const open = vi.spyOn(window, "open").mockReturnValue(tab as unknown as Window);
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useMCPAuthorize(), { wrapper });
    act(() => result.current.requestAuthorize(filter, serverEntry, trigger));
    await waitFor(() => expect(result.current.phase).toBe("waiting"));
    open.mockClear();

    act(() => result.current.enterManual());
    await waitFor(() => expect(result.current.phase).toBe("manual"));

    expect(open).not.toHaveBeenCalled();
  });

  it("Should open the address directly where no tab can be reserved", async () => {
    vi.mocked(beginSettingsMCPAuth).mockResolvedValue(beginResponse);
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useMCPAuthorize(), { wrapper });

    act(() => result.current.requestAuthorize(filter, serverEntry, trigger));
    await waitFor(() => expect(result.current.phase).toBe("waiting"));

    expect(open).toHaveBeenLastCalledWith(
      beginResponse.authorization_url,
      "_blank",
      "noopener,noreferrer"
    );
  });

  it("Should anchor the panel to the control that started the sign-in", () => {
    vi.mocked(beginSettingsMCPAuth).mockReturnValue(new Promise(() => {}));
    vi.spyOn(window, "open").mockReturnValue(null);
    const button = document.createElement("button");
    const { wrapper } = createWrapper();
    const { result } = renderHook(() => useMCPAuthorize(), { wrapper });

    act(() => result.current.requestAuthorize(filter, serverEntry, button));

    expect(result.current.anchor?.element).toBe(button);
    act(() => result.current.cancel());
    expect(result.current.anchor).toBeNull();
  });

  it("Should give the reserved tab back when the host unmounts mid-sign-in", () => {
    vi.mocked(beginSettingsMCPAuth).mockReturnValue(new Promise(() => {}));
    const tab = fakeTab();
    vi.spyOn(window, "open").mockReturnValue(tab as unknown as Window);
    const { wrapper } = createWrapper();
    const { result, unmount } = renderHook(() => useMCPAuthorize(), { wrapper });
    act(() => result.current.requestAuthorize(filter, serverEntry, trigger));

    unmount();

    expect(tab.close).toHaveBeenCalledOnce();
  });
});
