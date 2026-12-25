import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { describe, expect, it } from "vitest";

import type { SettingsMCPServerEntry, SettingsSource } from "../../types";
import { deriveMCPManagementFilter } from "../mcp-management-target";
import {
  authTone,
  authorizeLabel,
  composeMCPRowStatus,
  deriveMCPAuthFilter,
  formatStatusLabel,
  isOAuthCapable,
  isOAuthRepairable,
  probeTone,
  probeToolLabel,
  runtimeTone,
  summarizeMCPStatus,
} from "../mcp-status-view-model";

type AuthStatus = NonNullable<SettingsMCPServerEntry["auth_status"]>;
type RuntimeStatus = NonNullable<SettingsMCPServerEntry["runtime_status"]>;
type AuthConfig = NonNullable<SettingsMCPServerEntry["auth"]>;

interface EntryOverrides {
  transport?: string;
  headersConfigured?: boolean;
  auth?: AuthConfig | null;
  authStatus?: Partial<AuthStatus> | null;
  runtimeStatus?: Partial<RuntimeStatus> | null;
  effectiveSource?: SettingsSource;
  scope?: "global" | "user" | "profile" | "workspace";
  profile?: string;
  workspaceId?: string;
}

// Minimal fixture at the type boundary: the view-model only reads
// transport/auth/auth_status/runtime_status, so unrelated required fields are
// filled once here and cast.
function makeEntry(overrides: EntryOverrides = {}): SettingsMCPServerEntry {
  const authStatus =
    overrides.authStatus === undefined
      ? null
      : overrides.authStatus === null
        ? null
        : ({
            server_name: "srv",
            owner: "manual",
            scope: "workspace",
            status: "unconfigured",
            refreshable: false,
            token_present: false,
            ...overrides.authStatus,
          } as AuthStatus);
  const runtimeStatus =
    overrides.runtimeStatus === undefined
      ? null
      : overrides.runtimeStatus === null
        ? null
        : ({
            configured: true,
            initialized: false,
            state: "ready",
            probe: "skipped",
            tool_count: 0,
            ...overrides.runtimeStatus,
          } as RuntimeStatus);
  return {
    name: "srv",
    transport: overrides.transport ?? "stdio",
    headers_configured: overrides.headersConfigured ?? false,
    scope: overrides.scope ?? "workspace",
    auth: overrides.auth ?? null,
    auth_status: authStatus,
    runtime_status: runtimeStatus,
    source_metadata: {
      effective_source: overrides.effectiveSource,
    },
    profile: overrides.profile,
    workspace_id: overrides.workspaceId,
  } as SettingsMCPServerEntry;
}

function oauthConfig(): AuthConfig {
  return { registration: "auto" } as AuthConfig;
}

describe("mcp status tone mapping", () => {
  it("maps every auth status to the documented tone", () => {
    expect(authTone("authenticated", true)).toBe("success");
    expect(authTone("authenticated", false)).toBe("neutral"); // authenticated without a token is not green
    expect(authTone("invalid", true)).toBe("destructive");
    expect(authTone("needs_login", false)).toBe("warning");
    expect(authTone("expired", true)).toBe("warning");
    expect(authTone("unconfigured", false)).toBe("neutral");
  });

  it("renders an unknown auth status neutral instead of inventing a dialect", () => {
    expect(authTone("some_future_state", false)).toBe("neutral");
  });

  it("maps every runtime state to the documented tone", () => {
    expect(runtimeTone("ready")).toBe("success");
    expect(runtimeTone("auth_required")).toBe("warning");
    expect(runtimeTone("auth_expired")).toBe("warning");
    for (const state of [
      "config_error",
      "auth_invalid",
      "auth_refresh_failed",
      "permission_denied",
      "runtime_unavailable",
      "dead",
    ]) {
      expect(runtimeTone(state)).toBe("destructive");
    }
  });

  it("renders non-daemon runtime states neutral instead of carrying compatibility aliases", () => {
    expect(runtimeTone("refresh_failed")).toBe("neutral");
    expect(runtimeTone("some_future_state")).toBe("neutral");
  });

  it("maps probe states and never renders skipped as a failure", () => {
    expect(probeTone("succeeded")).toBe("success");
    expect(probeTone("failed")).toBe("destructive");
    expect(probeTone("skipped")).toBe("neutral");
    expect(probeTone("skipped")).not.toBe("destructive");
  });
});

describe("probeToolLabel", () => {
  it("keeps skipped probes distinct from a successful count in Portuguese", () => {
    const previous = getLocalePreference();
    try {
      setLocalePreference("pt-BR");
      expect(probeToolLabel("succeeded", 1)).toBe("1 ferramenta");
      expect(probeToolLabel("succeeded", 12)).toBe("12 ferramentas");
      expect(probeToolLabel("skipped", 12)).toBe("nenhuma verificação realizada");
    } finally {
      setLocalePreference(previous);
    }
  });

  it("renders the tool count only on a succeeded probe", () => {
    expect(probeToolLabel("succeeded", 12)).toBe("12 tools");
    expect(probeToolLabel("succeeded", 1)).toBe("1 tool");
  });

  it("never fabricates a count for skipped or failed probes", () => {
    expect(probeToolLabel("skipped", 5)).toBe("no probe attempted");
    expect(probeToolLabel("failed", 5)).toBe("probe attempted");
    expect(probeToolLabel(undefined, 5)).toBeUndefined();
  });
});

describe("formatStatusLabel", () => {
  it("localizes known status labels and preserves the fallback for a new provider state", () => {
    const previous = getLocalePreference();
    try {
      setLocalePreference("pt-BR");
      expect(formatStatusLabel("auth_refresh_failed")).toBe("Falha ao renovar a autenticação");
      expect(formatStatusLabel("provider_throttled")).toBe("Provider throttled");
      expect(runtimeTone("auth_refresh_failed")).toBe("destructive");
    } finally {
      setLocalePreference(previous);
    }
  });

  it("converts snake_case daemon values to sentence case", () => {
    expect(formatStatusLabel("auth_refresh_failed")).toBe("Auth refresh failed");
    expect(formatStatusLabel("ready")).toBe("Ready");
  });
});

describe("authorize gating", () => {
  it("offers sign-in for a challenged header template only when the daemon supports it", () => {
    const challenged = makeEntry({
      transport: "http",
      headersConfigured: true,
      authStatus: { status: "needs_login", auth_type: "oauth" },
      runtimeStatus: { state: "auth_required" },
    });
    expect(composeMCPRowStatus(challenged)).toMatchObject({
      summary: { label: "Needs sign-in" },
      authorizeLabel: "Sign in",
    });
    expect(composeMCPRowStatus({ ...challenged, auth_status: null })).toMatchObject({
      summary: { label: "Access denied" },
      authorizeLabel: null,
    });
  });

  it("translates the sign-in action without changing whether the server needs credentials", () => {
    const previous = getLocalePreference();
    const remote = makeEntry({
      transport: "http",
      auth: null,
      runtimeStatus: { state: "auth_required", probe: "failed" },
    });
    try {
      setLocalePreference("pt-BR");
      expect(authorizeLabel(remote)).toBe("Entrar");
      expect(isOAuthRepairable(remote)).toBe(true);
      setLocalePreference("en");
      expect(authorizeLabel(remote)).toBe("Sign in");
      expect(isOAuthRepairable(remote)).toBe(true);
    } finally {
      setLocalePreference(previous);
    }
  });

  it("offers Sign in to a bare challenged remote but leaves an open remote alone", () => {
    const challenged = makeEntry({
      transport: "http",
      auth: null,
      runtimeStatus: { state: "auth_required", probe: "failed" },
    });
    expect(isOAuthRepairable(challenged)).toBe(true);
    expect(authorizeLabel(challenged)).toBe("Sign in");
    const open = makeEntry({ transport: "http", auth: null, runtimeStatus: { state: "ready" } });
    expect(isOAuthCapable(open)).toBe(false);
    expect(authorizeLabel(open)).toBeNull();
    expect(authorizeLabel({ ...challenged, headers_configured: true, auth: oauthConfig() })).toBe(
      "Sign in"
    );
  });

  it("offers authorize only to oauth-capable remotes that are not authenticated", () => {
    const remote = makeEntry({
      transport: "http",
      auth: oauthConfig(),
      authStatus: { status: "needs_login", token_present: false },
      runtimeStatus: { state: "auth_required", probe: "skipped" },
    });
    expect(isOAuthCapable(remote)).toBe(true);
    expect(isOAuthRepairable(remote)).toBe(true);
    expect(authorizeLabel(remote)).toBe("Sign in");
  });

  it("labels a re-auth Reauthorize when the server was previously authenticated", () => {
    const refreshFailed = makeEntry({
      transport: "http",
      auth: oauthConfig(),
      authStatus: { status: "authenticated", token_present: true },
      runtimeStatus: { state: "auth_refresh_failed", probe: "skipped" },
    });
    expect(isOAuthRepairable(refreshFailed)).toBe(true);
    expect(authorizeLabel(refreshFailed)).toBe("Reauthorize");
  });

  it.each([
    { state: "ready", repair: null },
    { state: "auth_refresh_failed", repair: "Reauthorize" },
  ])(
    "uses the $state runtime outcome to offer repair for an expired renewable token",
    ({ state, repair }) => {
      const row = {
        transport: "http",
        auth: oauthConfig(),
        runtimeStatus: { state },
      };
      const authStatus = { status: "expired", token_present: true };
      const refreshable = makeEntry({
        ...row,
        authStatus: { ...authStatus, refreshable: true },
      });

      expect(authorizeLabel(refreshable)).toBe(repair);
      expect(authorizeLabel(makeEntry({ ...row, authStatus }))).toBe("Reauthorize");
      if (state === "ready") expect(summarizeMCPStatus(refreshable).label).toBe("Ready");
    }
  );

  it("does not offer authorize to a healthy authenticated remote", () => {
    const healthy = makeEntry({
      transport: "http",
      auth: oauthConfig(),
      authStatus: { status: "authenticated", token_present: true },
      runtimeStatus: { state: "ready", probe: "succeeded", tool_count: 8 },
    });
    expect(isOAuthRepairable(healthy)).toBe(false);
    expect(authorizeLabel(healthy)).toBeNull();
  });

  it("offers reauthorization when configured scopes exceed the granted token scopes", () => {
    const scopeEscalation = makeEntry({
      transport: "http",
      auth: { ...oauthConfig(), scopes: ["read", "write"] },
      authStatus: {
        scopes: ["read"],
        status: "authenticated",
        token_present: true,
      },
      runtimeStatus: { state: "permission_denied", probe: "failed" },
    });

    expect(isOAuthRepairable(scopeEscalation)).toBe(true);
    expect(authorizeLabel(scopeEscalation)).toBe("Reauthorize");
  });

  it("never offers browser oauth to stdio or header-auth remotes", () => {
    const stdio = makeEntry({
      transport: "stdio",
      authStatus: null,
      runtimeStatus: { state: "config_error", probe: "skipped" },
    });
    const headerAuth = makeEntry({
      transport: "http",
      headersConfigured: true,
      auth: null,
      authStatus: { status: "needs_login", token_present: false },
      runtimeStatus: { state: "auth_required", probe: "skipped" },
    });
    expect(isOAuthCapable(stdio)).toBe(false);
    expect(isOAuthRepairable(stdio)).toBe(false);
    expect(authorizeLabel(stdio)).toBeNull();
    expect(isOAuthCapable(headerAuth)).toBe(false);
    expect(authorizeLabel(headerAuth)).toBeNull();
  });

  it("still offers repair for permission_denied only when it is an auth-refresh case", () => {
    // permission_denied on an authenticated server is a runtime problem, not an
    // authorization one, so no browser authorize is offered.
    const permissionDenied = makeEntry({
      transport: "http",
      auth: oauthConfig(),
      authStatus: { status: "authenticated", token_present: true },
      runtimeStatus: { state: "permission_denied", probe: "failed" },
    });
    expect(isOAuthRepairable(permissionDenied)).toBe(false);
  });
});

describe("authorization target", () => {
  // Invariant: extension rows use their source scope and owner for both mutation and OAuth targets.
  // Owner: Settings target derivation; canonical suite: mcp-status-view-model.test.ts.
  it("preserves the extension owner and exact workspace-profile source", () => {
    const server = {
      ...makeEntry({
        scope: "workspace",
        workspaceId: "unrelated",
        effectiveSource: {
          kind: "extension",
          scope: "profile",
          profile: "marketing",
          workspace_id: "ws-owner",
        },
      }),
      owner: "extension:bundle",
    };
    const expected = {
      scope: "profile",
      profile: "marketing",
      workspace_id: "ws-owner",
      owner: "extension:bundle",
    };
    expect(deriveMCPManagementFilter(server)).toEqual(expected);
    expect(deriveMCPAuthFilter(server)).toEqual(expected);
    expect(deriveMCPAuthFilter({ ...server, owner: undefined })).toBeNull();
  });

  it("uses a user effective source even when the collection row is workspace-scoped", () => {
    const server = makeEntry({
      effectiveSource: { kind: "global-config", scope: "user" },
      scope: "workspace",
      workspaceId: "ws-active",
    });

    expect(deriveMCPAuthFilter(server)).toEqual({ scope: "user" });
  });

  it("uses the effective workspace source identity", () => {
    const server = makeEntry({
      effectiveSource: {
        kind: "workspace-config",
        scope: "workspace",
        workspace_id: "ws-owner",
      },
      scope: "user",
    });

    expect(deriveMCPAuthFilter(server)).toEqual({
      scope: "workspace",
      workspace_id: "ws-owner",
    });
  });

  it("rejects a workspace effective source without its workspace identity", () => {
    const server = makeEntry({
      effectiveSource: { kind: "workspace-config", scope: "workspace" },
    });

    expect(deriveMCPAuthFilter(server)).toBeNull();
  });

  it.each([
    ["global-config", { scope: "user", target: "config" }],
    ["global-mcp-sidecar", { scope: "user", target: "sidecar" }],
  ] as const)("maps %s to its exact user management target", (kind, expected) => {
    const server = makeEntry({ effectiveSource: { kind, scope: "user" } });

    expect(deriveMCPManagementFilter(server)).toEqual(expected);
  });

  it.each([
    ["workspace-config", "config"],
    ["workspace-mcp-sidecar", "sidecar"],
  ] as const)("maps %s to its exact workspace management target", (kind, target) => {
    const server = makeEntry({
      effectiveSource: { kind, scope: "workspace", workspace_id: "ws-owner" },
      scope: "user",
    });

    expect(deriveMCPManagementFilter(server)).toEqual({
      scope: "workspace",
      target,
      workspace_id: "ws-owner",
    });
  });

  it("maps a personal profile source to its exact config and auth target", () => {
    const server = makeEntry({
      effectiveSource: {
        kind: "profile-config",
        scope: "profile",
        profile: "marketing",
        workspace_id: "ws-owner",
      },
      scope: "profile",
    });

    expect(deriveMCPManagementFilter(server)).toEqual({
      scope: "profile",
      target: "config",
      profile: "marketing",
      workspace_id: "ws-owner",
    });
    expect(deriveMCPAuthFilter(server)).toEqual({
      scope: "profile",
      profile: "marketing",
      workspace_id: "ws-owner",
    });
  });

  it("maps a profile MCP sidecar to its exact sidecar and auth target", () => {
    const server = makeEntry({
      effectiveSource: {
        kind: "profile-mcp-sidecar",
        scope: "profile",
        profile: "marketing",
      },
      scope: "profile",
      profile: "marketing",
    });

    expect(deriveMCPManagementFilter(server)).toEqual({
      scope: "profile",
      target: "sidecar",
      profile: "marketing",
    });
    expect(deriveMCPAuthFilter(server)).toEqual({ scope: "profile", profile: "marketing" });
  });
});

describe("composeMCPRowStatus", () => {
  it("composes independent cells for a needs-login remote with no false green", () => {
    const status = composeMCPRowStatus(
      makeEntry({
        transport: "http",
        auth: oauthConfig(),
        authStatus: { status: "needs_login", token_present: false, diagnostic: "token absent" },
        runtimeStatus: { state: "auth_required", probe: "skipped" },
      })
    );
    expect(status.auth).toEqual({ label: "Needs login", tone: "warning", code: "token absent" });
    expect(status.runtime.tone).toBe("warning");
    expect(status.runtime.label).toBe("Auth required");
    expect(status.probe).toEqual({ label: "Skipped", tone: "neutral", code: "no probe attempted" });
    expect(status.repairable).toBe(true);
  });

  it("renders a healthy authenticated server with a real tool count", () => {
    const status = composeMCPRowStatus(
      makeEntry({
        transport: "http",
        auth: oauthConfig(),
        authStatus: { status: "authenticated", token_present: true },
        runtimeStatus: { state: "ready", probe: "succeeded", tool_count: 18 },
      })
    );
    expect(status.auth.tone).toBe("success");
    expect(status.runtime.tone).toBe("success");
    expect(status.probe).toEqual({ label: "Succeeded", tone: "success", code: "18 tools" });
    expect(status.repairable).toBe(false);
  });

  it("keeps the daemon-negotiated protocol version beside the runtime result", () => {
    const status = composeMCPRowStatus(
      makeEntry({
        transport: "http",
        auth: oauthConfig(),
        authStatus: { status: "authenticated", token_present: true },
        runtimeStatus: {
          state: "ready",
          probe: "succeeded",
          protocol_version: "2026-07-28",
          tool_count: 8,
        },
      })
    );

    expect(status.runtime.code).toBe("protocol 2026-07-28");
  });

  it("does not repeat the runtime state under its label when the daemon gives no detail", () => {
    const status = composeMCPRowStatus(
      makeEntry({
        transport: "stdio",
        authStatus: null,
        runtimeStatus: { state: "ready", probe: "succeeded", tool_count: 3 },
      })
    );

    expect(status.runtime.label).toBe("Ready");
    expect(status.runtime.code).toBeUndefined();
  });

  it("renders a dead workspace runtime as unavailable with its redacted diagnostic", () => {
    const status = composeMCPRowStatus(
      makeEntry({
        transport: "stdio",
        authStatus: null,
        runtimeStatus: {
          state: "dead",
          probe: "skipped",
          reason: "backend_dead",
          diagnostic: "process exited during initialize",
        },
      })
    );
    expect(status.runtime).toEqual({
      label: "Unavailable",
      tone: "destructive",
      code: "process exited during initialize",
    });
    expect(status.probe).toEqual({
      label: "Skipped",
      tone: "neutral",
      code: "no probe attempted",
    });

    const withoutDiagnostic = composeMCPRowStatus(
      makeEntry({
        transport: "stdio",
        authStatus: null,
        runtimeStatus: { state: "dead", probe: "skipped", reason: "backend_dead" },
      })
    );
    expect(withoutDiagnostic.runtime.code).toBe("backend_dead");
  });

  it("renders a stdio server with an unconfigured auth cell and hides tool count when absent", () => {
    const status = composeMCPRowStatus(
      makeEntry({
        transport: "stdio",
        authStatus: null,
        runtimeStatus: { state: "config_error", probe: "skipped" },
      })
    );
    expect(status.auth).toEqual({
      label: "Unconfigured",
      tone: "neutral",
      code: "no OAuth configuration",
    });
    expect(status.runtime.tone).toBe("destructive");
    expect(status.probe.code).toBe("no probe attempted");
    expect(status.probe.tone).toBe("neutral");
  });

  it("renders neutral cells when runtime status is entirely absent", () => {
    const status = composeMCPRowStatus(
      makeEntry({ transport: "stdio", authStatus: null, runtimeStatus: null })
    );
    expect(status.runtime.tone).toBe("neutral");
    expect(status.probe.tone).toBe("neutral");
    expect(status.probe.code).toBeUndefined();
  });
});

describe("summarizeMCPStatus", () => {
  // Invariant: the row's single status is the most severe signal, and only a ready runtime is green.
  it.each([
    [
      "a runtime failure over a healthy sign-in",
      {
        authStatus: { status: "authenticated", token_present: true },
        runtimeStatus: { state: "dead", probe: "skipped" },
      },
      { label: "Unavailable", tone: "destructive" },
    ],
    [
      "an invalid sign-in",
      { authStatus: { status: "invalid" }, runtimeStatus: { state: "ready", probe: "skipped" } },
      { label: "Sign-in failed", tone: "destructive" },
    ],
    [
      "a failed probe on a ready runtime",
      { runtimeStatus: { state: "ready", probe: "failed" } },
      { label: "Couldn't connect", tone: "destructive" },
    ],
    [
      "a server that needs sign-in",
      {
        transport: "http",
        auth: oauthConfig(),
        authStatus: { status: "needs_login" },
        runtimeStatus: { state: "auth_required", probe: "skipped" },
      },
      { label: "Needs sign-in", tone: "warning" },
    ],
    [
      "an expired sign-in",
      {
        authStatus: { status: "expired" },
        runtimeStatus: { state: "auth_expired", probe: "skipped" },
      },
      { label: "Sign-in expired", tone: "warning" },
    ],
    [
      "a ready server",
      { runtimeStatus: { state: "ready", probe: "succeeded", tool_count: 3 } },
      { label: "Ready", tone: "success" },
    ],
    [
      "a server with no runtime status",
      { runtimeStatus: null },
      { label: "Not checked yet", tone: "neutral" },
    ],
    [
      "an unknown future runtime state",
      { runtimeStatus: { state: "warming_up", probe: "skipped" } },
      { label: "Warming up", tone: "neutral" },
    ],
  ] as const)("summarizes %s", (_name, overrides, expected) => {
    const entry = makeEntry(overrides as EntryOverrides);
    expect(summarizeMCPStatus(entry)).toEqual(expected);
    expect(composeMCPRowStatus(entry).summary).toEqual(expected);
  });
});

describe("ended sign-in", () => {
  // Invariant: a grant the provider ended asks for a new sign-in with its reason, while a failed
  // renewal that is still retrying keeps its existing label.
  const failure = {
    class: "token_endpoint",
    http_status: 400,
    oauth_error: "token_inactive",
    grant_rejected: true,
    attempts: 8,
    occurred_at: "2026-12-02T19:22:30Z",
  };

  it("asks for a new sign-in and names the provider's status and code", () => {
    const entry = makeEntry({
      transport: "http",
      auth: oauthConfig(),
      authStatus: { status: "needs_login", last_refresh_failure: failure },
      runtimeStatus: { state: "auth_refresh_failed", probe: "skipped" },
    });
    expect(summarizeMCPStatus(entry)).toEqual({
      label: "Sign-in ended",
      tone: "warning",
      code: "The provider ended this sign-in (HTTP 400 token_inactive). Sign in again.",
    });
    expect(authorizeLabel(entry)).toBe("Reauthorize");
  });

  it("keeps the needs sign-in label while renewal can still recover", () => {
    const entry = makeEntry({
      transport: "http",
      auth: oauthConfig(),
      authStatus: {
        status: "needs_login",
        last_refresh_failure: { ...failure, grant_rejected: false },
      },
      runtimeStatus: { state: "auth_required", probe: "skipped" },
    });
    expect(summarizeMCPStatus(entry)).toEqual({ label: "Needs sign-in", tone: "warning" });
    expect(authorizeLabel(entry)).toBe("Sign in");
  });
});
