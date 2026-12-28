import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { useMCPOverrideEditor } from "../use-mcp-override-editor";
import type { SettingsMCPServerEntry } from "../../types";
import { toast } from "@compozy/ui";
import { onlineManager, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { DAEMON_NETWORK_POLICY } from "@/integrations/tanstack-query/daemon-network-policy";

vi.mock("../../adapters/settings-api", () => ({
  deleteSettingsHook: vi.fn(),
  deleteSettingsMCPServer: vi.fn(),
  deleteSettingsProvider: vi.fn(),
  putSettingsHook: vi.fn(),
  putSettingsMCPServer: vi.fn(),
  putSettingsProvider: vi.fn(),
  reloadSettings: vi.fn(),
  setSettingsProviderEnabled: vi.fn(),
  updateSettingsAutomation: vi.fn(),
  updateSettingsAttention: vi.fn(),
  updateSettingsGeneral: vi.fn(),
  updateSettingsHooksExtensions: vi.fn(),
  updateSettingsObservability: vi.fn(),
  updateSettingsPersona: vi.fn(),
  updateSettingsRoles: vi.fn(),
  updateSettingsSkills: vi.fn(),
}));

vi.mock("../../adapters/settings-mcp-auth-api", () => ({
  beginSettingsMCPAuth: vi.fn(),
  exchangeSettingsMCPAuth: vi.fn(),
  logoutSettingsMCPAuth: vi.fn(),
}));

import {
  deleteSettingsMCPServer,
  deleteSettingsProvider,
  putSettingsMCPServer,
  reloadSettings,
  setSettingsProviderEnabled,
  updateSettingsAttention,
  updateSettingsAutomation,
  updateSettingsGeneral,
  updateSettingsHooksExtensions,
  updateSettingsObservability,
  updateSettingsPersona,
  updateSettingsRoles,
  updateSettingsSkills,
} from "../../adapters/settings-api";
import {
  exchangeSettingsMCPAuth,
  logoutSettingsMCPAuth,
} from "../../adapters/settings-mcp-auth-api";
import { extensionKeys } from "@/systems/extensions";
import { marketplaceKeys } from "@/systems/marketplace";
import { modelCatalogKeys } from "@/systems/model-catalog";
import { providerKeys } from "@/systems/providers";
import { providerUsageKeys } from "@/systems/provider-usage";
import { workspaceKeys } from "@/systems/workspace";
import { settingsProviderFixtures } from "../../mocks/fixtures";
import { settingsKeys } from "../../lib/query-keys";
import {
  settingsAttentionSectionFixture,
  settingsAutomationSectionFixture,
  settingsGeneralSectionFixture,
  settingsHooksExtensionsSectionFixture,
  settingsObservabilitySectionFixture,
  settingsSkillsSectionFixture,
} from "../../mocks/fixtures";
import { settingsPersonaSectionFixture } from "../../mocks/layered-fixtures";
import { settingsRolesSectionFixture } from "../../mocks/roles-fixtures";
import { settingsRestartStore } from "../../stores/settings-restart-store";
import { resetSettingsRestartStore } from "../../stores/use-settings-restart-store";
import {
  useDeleteSettingsMCPServer,
  useDeleteSettingsProvider,
  usePutSettingsMCPServer,
  useReloadSettings,
  useSetProviderEnabled,
  useUpdateSettingsAttention,
  useUpdateSettingsAutomation,
  useUpdateSettingsGeneral,
  useUpdateSettingsHooksExtensions,
  useUpdateSettingsObservability,
  useUpdateSettingsPersona,
  useUpdateSettingsRoles,
  useUpdateSettingsSkills,
} from "../use-settings-mutations";
import { useExchangeMCPAuth, useLogoutMCPAuth } from "../use-mcp-auth-mutations";

function createWrapper() {
  const queryClient = new QueryClient({
    defaultOptions: {
      mutations: { ...DAEMON_NETWORK_POLICY.mutations, retry: false },
      queries: { ...DAEMON_NETWORK_POLICY.queries, retry: false },
    },
  });

  const wrapper = ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client: queryClient }, children);

  return { queryClient, wrapper };
}

const generalMutation = {
  active_config_hash: "sha256:active-live",
  active_generation: 42,
  section: "general" as const,
  scope: "user" as const,
  applied: true,
  apply_record_id: "cfg_apply_001",
  lifecycle: "restart-required" as const,
  next_action: "restart-daemon" as const,
  restart_required: true,
  restart_scope: "daemon",
  warnings: ["restart the daemon"],
  write_target: "global-config" as const,
};

beforeEach(() => {
  vi.clearAllMocks();
  resetSettingsRestartStore();
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("explicit Settings form saves while offline", () => {
  it.each([
    {
      name: "General",
      adapter: updateSettingsGeneral,
      useSave: () => {
        const mutation = useUpdateSettingsGeneral();
        return {
          mutation,
          save: () => mutation.mutate({ config: settingsGeneralSectionFixture.config }),
        };
      },
    },
    {
      name: "Automation",
      adapter: updateSettingsAutomation,
      useSave: () => {
        const mutation = useUpdateSettingsAutomation();
        return {
          mutation,
          save: () => mutation.mutate({ config: settingsAutomationSectionFixture.config }),
        };
      },
    },
    {
      name: "Diagnostics",
      adapter: updateSettingsObservability,
      useSave: () => {
        const mutation = useUpdateSettingsObservability();
        return {
          mutation,
          save: () => mutation.mutate({ config: settingsObservabilitySectionFixture.config }),
        };
      },
    },
    {
      name: "Extensions",
      adapter: updateSettingsHooksExtensions,
      useSave: () => {
        const mutation = useUpdateSettingsHooksExtensions();
        return {
          mutation,
          save: () => mutation.mutate({ config: settingsHooksExtensionsSectionFixture.config }),
        };
      },
    },
    {
      name: "Roles",
      adapter: updateSettingsRoles,
      useSave: () => {
        const mutation = useUpdateSettingsRoles();
        return {
          mutation,
          save: () => mutation.mutate({ config: settingsRolesSectionFixture.config }),
        };
      },
    },
    {
      name: "Persona",
      adapter: updateSettingsPersona,
      useSave: () => {
        const mutation = useUpdateSettingsPersona();
        return {
          mutation,
          save: () =>
            mutation.mutate({
              body: { config: settingsPersonaSectionFixture.config },
              filter: { scope: "user" },
            }),
        };
      },
    },
    {
      name: "Skills",
      adapter: updateSettingsSkills,
      useSave: () => {
        const mutation = useUpdateSettingsSkills();
        return {
          mutation,
          save: () =>
            mutation.mutate({
              body: { config: settingsSkillsSectionFixture.config },
              filter: { scope: "user" },
            }),
        };
      },
    },
    {
      name: "Notifications",
      adapter: updateSettingsAttention,
      useSave: () => {
        const mutation = useUpdateSettingsAttention();
        return {
          mutation,
          save: () =>
            mutation.mutate({
              body: { config: settingsAttentionSectionFixture.config },
              filter: { scope: "user" },
            }),
        };
      },
    },
  ])(
    "$name settles failure and waits for an explicit retry after reconnect",
    async ({ adapter, useSave }) => {
      const { queryClient, wrapper } = createWrapper();
      const networkError = new TypeError("Failed to fetch");
      const request = Promise.reject(networkError);
      // Attention starts its request in the gesture, before the mutation consumes it.
      void request.catch(() => {});
      vi.mocked(adapter).mockReturnValue(request);
      onlineManager.setOnline(false);
      const { result, unmount } = renderHook(() => useSave(), { wrapper });

      try {
        act(() => result.current.save());
        await waitFor(() => expect(result.current.mutation.error).toBe(networkError));
        expect(result.current.mutation.isPending).toBe(false);
        expect(result.current.mutation.isPaused).toBe(false);
        expect(adapter).toHaveBeenCalledTimes(1);

        await act(async () => {
          onlineManager.setOnline(true);
          await queryClient.resumePausedMutations();
        });
        expect(adapter).toHaveBeenCalledTimes(1);
        expect(result.current.mutation.error).toBe(networkError);

        vi.mocked(adapter).mockResolvedValue(generalMutation);
        act(() => result.current.save());
        await waitFor(() => expect(result.current.mutation.isSuccess).toBe(true));
        expect(adapter).toHaveBeenCalledTimes(2);
        expect(result.current.mutation.error).toBeNull();
      } finally {
        unmount();
        queryClient.clear();
        onlineManager.setOnline(true);
      }
    }
  );
});

describe("useUpdateSettingsGeneral", () => {
  it("records mutation state and invalidates the general section plus apply records", async () => {
    const { queryClient, wrapper } = createWrapper();
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
    vi.mocked(updateSettingsGeneral).mockResolvedValue(generalMutation);

    const { result } = renderHook(() => useUpdateSettingsGeneral(), { wrapper });

    await act(async () => {
      await result.current.mutateAsync({
        config: {
          daemon: {
            memory_report_interval: "5m",
            reload_timeouts: { mcp: "10s", providers: "5s" },
            socket: "/tmp/a.sock",
          },
          http: { host: "127.0.0.1", port: 2123 },
          limits: { max_concurrent_agents: 4 },
          permissions: { mode: "approve-reads" as const },
          redact: { enabled: true },
          session_timeout: "30m",
          terminal: {
            default_shell: "",
            shell_integration: true,
            scrollback_bytes: 1_048_576,
            detached_ttl: "24h",
            exit_retention: "15m",
            recording: false,
            recording_retention_days: 30,
            max_per_workspace: 8,
            max_per_daemon: 32,
            max_subscribers: 16,
          },
        },
      });
    });

    await waitFor(() => {
      expect(invalidateSpy).toHaveBeenCalledWith({
        queryKey: settingsKeys.section("general"),
      });
      expect(invalidateSpy).toHaveBeenCalledWith({
        queryKey: settingsKeys.applyRoot(),
      });
    });

    expect(settingsRestartStore.getSnapshot().context.lastMutation?.restartRequired).toBe(true);
    expect(settingsRestartStore.getSnapshot().context.lastMutation?.warnings).toEqual([
      "restart the daemon",
    ]);
    expect(settingsRestartStore.getSnapshot().context.lastMutation?.nextAction).toBe(
      "restart-daemon"
    );
    expect(settingsRestartStore.getSnapshot().context.lastMutation?.applyRecordId).toBe(
      "cfg_apply_001"
    );
  });
});

describe("useUpdateSettingsAttention", () => {
  it("Should start the live write before returning from the user gesture", () => {
    const { wrapper } = createWrapper();
    vi.mocked(updateSettingsAttention).mockResolvedValue({
      ...generalMutation,
      section: "attention" as const,
      lifecycle: "live" as const,
      next_action: "none" as const,
      restart_required: false,
    });
    const { result } = renderHook(() => useUpdateSettingsAttention(), { wrapper });
    const variables = {
      body: {
        config: {
          toasts: true,
          sound: false,
          system: false,
          muted_workspaces: [],
        },
      },
      filter: { scope: "user" as const },
    };

    act(() => {
      result.current.mutate(variables);
      expect(updateSettingsAttention).toHaveBeenCalledWith(variables.body, variables.filter);
    });
  });
});

describe("useUpdateSettingsRoles", () => {
  it("Should translate approval and publication warnings and preserve unknown messages", async () => {
    const previous = getLocalePreference();
    const { queryClient, wrapper } = createWrapper();
    vi.mocked(updateSettingsRoles).mockResolvedValue({
      ...generalMutation,
      section: "roles",
      warnings: ["Uncoded", "Saved but waiting", "Publication unconfirmed", "Other"],
      warning_codes: [
        "",
        "project_declaration_approval_failed",
        "project_hook_publication_failed",
        "future_code",
      ],
    });
    const { result, unmount } = renderHook(() => useUpdateSettingsRoles(), { wrapper });
    try {
      setLocalePreference("pt-BR");
      await act(async () => {
        await result.current.mutateAsync({ config: settingsRolesSectionFixture.config });
      });
      expect(settingsRestartStore.getSnapshot().context.lastMutation?.warnings).toEqual([
        "Uncoded",
        "O CompozyOS salvou a alteração, mas não conseguiu aprová-la. Revise a alteração em Aprovações do projeto.",
        "O CompozyOS salvou a aprovação, mas não conseguiu confirmar que o hook está ativo.",
        "Other",
      ]);
    } finally {
      unmount();
      queryClient.clear();
      setLocalePreference(previous);
    }
  });

  it("Should reconcile the section cache and invalidate role consumers", async () => {
    const { queryClient, wrapper } = createWrapper();
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
    const updatedConfig = structuredClone(settingsRolesSectionFixture.config);
    updatedConfig.auto_title.model = "updated-auto-title-model";
    queryClient.setQueryData(settingsKeys.section("roles"), settingsRolesSectionFixture);
    vi.mocked(updateSettingsRoles).mockResolvedValue({
      ...generalMutation,
      section: "roles" as const,
      lifecycle: "live" as const,
      next_action: "none" as const,
      restart_required: false,
    });

    const { result } = renderHook(() => useUpdateSettingsRoles(), { wrapper });
    await act(async () => {
      await result.current.mutateAsync({ config: updatedConfig });
    });

    expect(queryClient.getQueryData(settingsKeys.section("roles"))).toMatchObject({
      config: { auto_title: { model: "updated-auto-title-model" } },
    });
    await waitFor(() => {
      expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: settingsKeys.section("roles") });
      expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: settingsKeys.rolesStatus() });
      expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: settingsKeys.applyRoot() });
    });
  });
});

describe("useUpdateSettingsHooksExtensions", () => {
  it("Should invalidate marketplace discovery after policy changes", async () => {
    const { queryClient, wrapper } = createWrapper();
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
    vi.mocked(updateSettingsHooksExtensions).mockResolvedValue({
      ...generalMutation,
      section: "hooks-extensions" as const,
    });
    const { result } = renderHook(() => useUpdateSettingsHooksExtensions(), { wrapper });

    await act(async () => {
      await result.current.mutateAsync({ config: settingsHooksExtensionsSectionFixture.config });
    });

    await waitFor(() => {
      expect(invalidateSpy).toHaveBeenCalledWith({
        queryKey: settingsKeys.section("hooks-extensions"),
      });
      expect(invalidateSpy).toHaveBeenCalledWith({
        queryKey: ["computer", "local", "marketplace"],
      });
    });
  });
});

describe("useReloadSettings", () => {
  it("records reload state and invalidates all settings queries", async () => {
    const { queryClient, wrapper } = createWrapper();
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
    vi.mocked(reloadSettings).mockResolvedValue(generalMutation);

    const { result } = renderHook(() => useReloadSettings(), { wrapper });

    await act(async () => {
      await result.current.mutateAsync();
    });

    await waitFor(() => {
      expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: settingsKeys.all });
    });

    expect(settingsRestartStore.getSnapshot().context.lastMutation?.activeGeneration).toBe(42);
  });
});

describe("provider mutations", () => {
  it("invalidates provider detail and list on delete", async () => {
    const { queryClient, wrapper } = createWrapper();
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
    vi.mocked(deleteSettingsProvider).mockResolvedValue({
      ...generalMutation,
      section: "general" as const,
    });

    const { result } = renderHook(() => useDeleteSettingsProvider(), { wrapper });

    await act(async () => {
      await result.current.mutateAsync("openai");
    });

    await waitFor(() => {
      expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: settingsKeys.providersRoot() });
      expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: settingsKeys.applyRoot() });
      expect(invalidateSpy).toHaveBeenCalledWith({
        queryKey: settingsKeys.providerDetail("openai"),
      });
    });
  });
});

describe("useSetProviderEnabled", () => {
  // UT-040: every reader that lists or launches providers rereads after a toggle, and the
  // confirmed entry replaces the cached one at once.
  it("Should refresh every provider reader and replace the list entry on success (UT-040)", async () => {
    const { queryClient, wrapper } = createWrapper();
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
    const [first, ...rest] = settingsProviderFixtures;
    const target = rest[0]!;
    const disabled = { ...target, settings: { ...target.settings, enabled: false } };
    queryClient.setQueryData(settingsKeys.providersList(), { providers: [first, target] });
    vi.mocked(setSettingsProviderEnabled).mockResolvedValue({
      provider: disabled,
      apply: { ...generalMutation, section: "providers" as const },
    });

    const { result } = renderHook(() => useSetProviderEnabled(), { wrapper });
    await act(async () => {
      await result.current.mutateAsync({ name: target.name, enabled: false });
    });

    expect(setSettingsProviderEnabled).toHaveBeenCalledWith(target.name, false);
    expect(queryClient.getQueryData(settingsKeys.providersList())).toEqual({
      providers: [first, disabled],
    });
    await waitFor(() => {
      for (const queryKey of [
        settingsKeys.providersRoot(),
        workspaceKeys.details(),
        providerKeys.all,
        modelCatalogKeys.all,
        providerUsageKeys.all,
      ]) {
        expect(invalidateSpy).toHaveBeenCalledWith({ queryKey });
      }
    });
  });

  it("Should warn with a retry instead of confirming a disable whose live apply failed", async () => {
    const { wrapper } = createWrapper();
    const successSpy = vi.spyOn(toast, "success");
    const warningSpy = vi.spyOn(toast, "warning");
    const target = settingsProviderFixtures[1]!;
    vi.mocked(setSettingsProviderEnabled).mockResolvedValue({
      provider: { ...target, settings: { ...target.settings, enabled: false } },
      apply: {
        ...generalMutation,
        section: "providers" as const,
        applied: false,
        lifecycle: "live" as const,
        next_action: "retry" as const,
        restart_required: false,
      },
    });

    const { result } = renderHook(() => useSetProviderEnabled(), { wrapper });
    await act(async () => {
      await result.current.mutateAsync({ name: target.name, enabled: false });
    });

    expect(successSpy).not.toHaveBeenCalled();
    expect(warningSpy).toHaveBeenCalledTimes(1);
    const options = warningSpy.mock.calls[0]?.[1] as
      | { action?: { label: string; onClick: () => void } }
      | undefined;
    expect(options?.action?.label).toBe("Retry");
    act(() => options?.action?.onClick());
    await waitFor(() => expect(setSettingsProviderEnabled).toHaveBeenCalledTimes(2));
    expect(setSettingsProviderEnabled).toHaveBeenLastCalledWith(target.name, false);
  });
});

describe("mcp server mutations", () => {
  it("invalidates the entire mcp-server root on put", async () => {
    const { queryClient, wrapper } = createWrapper();
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
    vi.mocked(putSettingsMCPServer).mockResolvedValue({
      ...generalMutation,
      section: "general" as const,
    });

    const { result } = renderHook(() => usePutSettingsMCPServer(), { wrapper });

    await act(async () => {
      await result.current.mutateAsync({
        name: "github",
        body: { server: { name: "github", command: "gh" } },
        filter: { scope: "user", target: "sidecar" },
      });
    });

    await waitFor(() => {
      expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: settingsKeys.mcpRoot() });
      expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: settingsKeys.applyRoot() });
    });

    expect(putSettingsMCPServer).toHaveBeenCalledWith(
      "github",
      { server: { name: "github", command: "gh" } },
      { scope: "user", target: "sidecar" }
    );
  });

  it("forwards scope and target filters on delete", async () => {
    const { wrapper } = createWrapper();
    vi.mocked(deleteSettingsMCPServer).mockResolvedValue({
      ...generalMutation,
      section: "general" as const,
    });

    const { result } = renderHook(() => useDeleteSettingsMCPServer(), { wrapper });

    await act(async () => {
      await result.current.mutateAsync({
        name: "github",
        filter: { scope: "workspace", workspace_id: "ws_alpha", target: "auto" },
      });
    });

    expect(deleteSettingsMCPServer).toHaveBeenCalledWith("github", {
      scope: "workspace",
      workspace_id: "ws_alpha",
      target: "auto",
    });
  });
});

describe("mcp auth mutations", () => {
  it("re-reads the scoped mcp list after a successful exchange without recording a restart", async () => {
    const { queryClient, wrapper } = createWrapper();
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
    vi.mocked(exchangeSettingsMCPAuth).mockResolvedValue({
      server_name: "linear",
      owner: "manual",
      scope: "workspace",
      status: "authenticated",
      token_present: true,
      refreshable: true,
    });

    const { result } = renderHook(() => useExchangeMCPAuth(), { wrapper });

    await act(async () => {
      await result.current.mutateAsync({
        name: "linear",
        filter: { scope: "workspace", workspace_id: "ws_alpha" },
        body: { redirect_url: "http://127.0.0.1:2123/api/mcp/oauth/callback?code=abc123&state=x" },
      });
    });

    await waitFor(() => {
      expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: settingsKeys.mcpRoot() });
    });
    // Auth is a runtime op, not a config edit: it must not queue a pending restart.
    expect(settingsRestartStore.getSnapshot().context.lastMutation).toBeNull();
    expect(exchangeSettingsMCPAuth).toHaveBeenCalledWith(
      "linear",
      { scope: "workspace", workspace_id: "ws_alpha" },
      { redirect_url: "http://127.0.0.1:2123/api/mcp/oauth/callback?code=abc123&state=x" }
    );
  });

  it("re-reads the scoped mcp list after logout", async () => {
    const { queryClient, wrapper } = createWrapper();
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
    vi.mocked(logoutSettingsMCPAuth).mockResolvedValue({
      server_name: "linear",
      owner: "manual",
      scope: "user",
      status: "needs_login",
      token_present: false,
      refreshable: false,
    });

    const { result } = renderHook(() => useLogoutMCPAuth(), { wrapper });

    await act(async () => {
      await result.current.mutateAsync({ name: "linear", filter: { scope: "user" } });
    });

    await waitFor(() => {
      expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: settingsKeys.mcpRoot() });
    });
  });
});

// Invariant: owner-qualified MCP mutations refresh the installed extension and catalog observations too.
// Owner: Settings mutation effects. Canonical suite: use-settings-mutations.test.tsx.
describe("extension-owned MCP reconciliation", () => {
  it.each(["put", "delete", "exchange", "logout"] as const)(
    "Should invalidate all affected views after %s",
    async operation => {
      const { queryClient, wrapper } = createWrapper();
      const filter = {
        scope: "profile" as const,
        profile: "work",
        workspace_id: "ws-a",
        owner: "extension:kit",
      };
      const keys = [
        settingsKeys.mcpDetail("shared", filter),
        extensionKeys.list("ws-a", "work"),
        [...marketplaceKeys.all, "observed-extension"],
      ];
      for (const key of keys) queryClient.setQueryData(key, { observed: "before" });
      vi.mocked(putSettingsMCPServer).mockResolvedValue(generalMutation);
      vi.mocked(deleteSettingsMCPServer).mockResolvedValue(generalMutation);
      const auth = {
        server_name: "shared",
        owner: "extension:kit",
        scope: "profile",
        profile: "work",
        workspace_id: "ws-a",
        status: "authenticated",
        token_present: true,
        refreshable: true,
      };
      vi.mocked(exchangeSettingsMCPAuth).mockResolvedValue(auth);
      vi.mocked(logoutSettingsMCPAuth).mockResolvedValue({
        ...auth,
        status: "needs_login",
        token_present: false,
      });
      const { result, unmount } = renderHook(
        () => ({
          put: usePutSettingsMCPServer(),
          delete: useDeleteSettingsMCPServer(),
          exchange: useExchangeMCPAuth(),
          logout: useLogoutMCPAuth(),
        }),
        { wrapper }
      );
      await act(async () => {
        const params = { name: "shared", filter };
        switch (operation) {
          case "put":
            await result.current.put.mutateAsync({
              ...params,
              body: { server: { name: "shared", env: { DEBUG: "true" } } },
            });
            break;
          case "delete":
            await result.current.delete.mutateAsync(params);
            break;
          case "exchange":
            await result.current.exchange.mutateAsync({
              ...params,
              body: { redirect_url: "https://callback.example.test" },
            });
            break;
          case "logout":
            await result.current.logout.mutateAsync(params);
            break;
        }
      });
      for (const key of keys) expect(queryClient.getQueryState(key)?.isInvalidated).toBe(true);
      if (operation === "exchange" || operation === "logout") {
        expect(settingsRestartStore.getSnapshot().context.lastMutation).toBeNull();
      }
      unmount();
      queryClient.clear();
    }
  );
});

// Invariant: override edit/reset target the exact extension and preserve the draft on mutation failure.
// Owner: Settings mutation integration; canonical suite: use-settings-mutations.test.tsx.
describe("extension MCP override editor", () => {
  const entry: SettingsMCPServerEntry = {
    approval: { required: false, state: "not_required", definition_digest: "sha256:test" },
    callable_in_sessions: true,
    name: "github",
    owner: "extension:kit",
    runtime_name: "kit.github",
    transport: "http",
    scope: "workspace",
    workspace_id: "ws-a",
    url: "https://manifest.example/mcp",
    source_metadata: {
      available_targets: [],
      effective_source: { kind: "extension", scope: "workspace", workspace_id: "ws-a" },
    },
    override: { headers: { "X-Team": "team-a" } },
  };
  it("Should save and reset only the selected owner and keep failed edits open", async () => {
    const { wrapper, queryClient } = createWrapper();
    const { result, unmount } = renderHook(() => useMCPOverrideEditor(), { wrapper });
    act(() => result.current.openEdit(entry));
    const draft = { env: [], headers: [{ key: "X-Team", value: "team-b" }], url: "" };
    act(() => result.current.editorProps?.onChange(draft));
    vi.mocked(putSettingsMCPServer).mockRejectedValueOnce(new Error("publication failed"));
    act(() => result.current.editorProps?.onSave());
    await waitFor(() => expect(result.current.editorProps?.saveError).toBe("publication failed"));
    expect(result.current.editorProps?.draft).toEqual(draft);
    const filter = { scope: "workspace", workspace_id: "ws-a", owner: "extension:kit" };
    expect(putSettingsMCPServer).toHaveBeenCalledWith(
      "github",
      {
        server: {
          name: "github",
          env: {},
          headers: { "X-Team": "team-b" },
          url: "",
        },
      },
      filter
    );
    vi.mocked(putSettingsMCPServer).mockResolvedValueOnce(generalMutation);
    act(() => result.current.editorProps?.onSave());
    await waitFor(() => expect(result.current.editorProps).toBeNull());
    act(() => result.current.openEdit(entry));
    vi.mocked(deleteSettingsMCPServer).mockResolvedValueOnce(generalMutation);
    act(() => result.current.editorProps?.onReset());
    await waitFor(() => expect(result.current.editorProps).toBeNull());
    expect(deleteSettingsMCPServer).toHaveBeenCalledWith("github", filter);
    act(() => result.current.openEdit({ ...entry, owner: "manual" }));
    expect(result.current.editorProps).toBeNull();
    unmount();
    queryClient.clear();
  });
});
