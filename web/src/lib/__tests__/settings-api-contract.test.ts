import { describe, expectTypeOf, it } from "vitest";

import type {
  OperationPath,
  OperationQuery,
  OperationRequestBody,
  OperationResponse,
} from "@/lib/api-contract";

type UpdateSettingsGeneralBody = OperationRequestBody<"updateSettingsGeneral">;
type GetSettingsGeneralResponse = OperationResponse<"getSettingsGeneral", 200>;
type PutSettingsMCPServerQuery = OperationQuery<"putSettingsMCPServer">;
type PutSettingsMCPServerBody = OperationRequestBody<"putSettingsMCPServer">;
type ListSettingsMCPServersResponse = OperationResponse<"listSettingsMCPServers", 200>;
type PutSettingsProviderBody = OperationRequestBody<"putSettingsProvider">;
type ListSettingsProvidersResponse = OperationResponse<"listSettingsProviders", 200>;
type GetSettingsObservabilityResponse = OperationResponse<"getSettingsObservability", 200>;
type TriggerSettingsRestartResponse = OperationResponse<"triggerSettingsRestart", 202>;
type GetSettingsRestartStatusPath = OperationPath<"getSettingsRestartStatus">;
type GetSettingsRestartStatusResponse = OperationResponse<"getSettingsRestartStatus", 200>;
type GetSettingsRolesResponse = OperationResponse<"getSettingsRoles", 200>;
type UpdateSettingsRolesBody = OperationRequestBody<"updateSettingsRoles">;

describe("settings openapi contract", () => {
  it("keeps generated settings operation types aligned with the API surface", () => {
    expectTypeOf<UpdateSettingsGeneralBody["config"]["session_timeout"]>().toEqualTypeOf<string>();
    expectTypeOf<UpdateSettingsGeneralBody["config"]["idle_release_after"]>().toEqualTypeOf<
      string | undefined
    >();
    expectTypeOf<UpdateSettingsGeneralBody["config"]["permissions"]["mode"]>().toEqualTypeOf<
      "approve-all" | "approve-reads" | "approve-edits" | "auto" | "deny-all"
    >();

    expectTypeOf<GetSettingsGeneralResponse["section"]>().toEqualTypeOf<
      | "general"
      | "always-on"
      | "persona"
      | "marketplace"
      | "roles"
      | "skills"
      | "automation"
      | "window-manager"
      | "cmd-palette"
      | "attention"
      | "shell"
      | "observability"
      | "hooks-extensions"
      | "provider-usage"
      | "provider-adapters"
    >();
    expectTypeOf<GetSettingsGeneralResponse["scope"]>().toEqualTypeOf<"user">();
    expectTypeOf<GetSettingsGeneralResponse["available_scopes"][number]>().toEqualTypeOf<"user">();
    expectTypeOf<GetSettingsGeneralResponse["config_paths"]["log_file"]>().toEqualTypeOf<string>();
    expectTypeOf<GetSettingsGeneralResponse["config"]["session_timeout"]>().toEqualTypeOf<string>();
    expectTypeOf<GetSettingsGeneralResponse["config"]["idle_release_after"]>().toEqualTypeOf<
      string | undefined
    >();
    expectTypeOf<GetSettingsGeneralResponse["runtime"]["available"]>().toEqualTypeOf<boolean>();
    expectTypeOf<GetSettingsGeneralResponse["runtime"]["started_at"]>().toEqualTypeOf<
      string | null | undefined
    >();
    expectTypeOf<
      GetSettingsGeneralResponse["actions"]["restart"]["name"]
    >().toEqualTypeOf<string>();
    expectTypeOf<
      GetSettingsGeneralResponse["actions"]["restart"]["available"]
    >().toEqualTypeOf<boolean>();
    expectTypeOf<GetSettingsGeneralResponse["actions"]["restart"]["behavior"]>().toEqualTypeOf<
      "action_trigger" | "applied_now" | "restart_required"
    >();

    expectTypeOf<GetSettingsRolesResponse["scope"]>().toEqualTypeOf<"user" | "workspace">();
    expectTypeOf<keyof NonNullable<UpdateSettingsRolesBody["config"]>>().toEqualTypeOf<
      "auto_title" | "action_review" | "background"
    >();

    expectTypeOf<PutSettingsMCPServerQuery["scope"]>().toEqualTypeOf<
      "user" | "profile" | "workspace" | undefined
    >();
    expectTypeOf<PutSettingsMCPServerQuery["workspace_id"]>().toEqualTypeOf<string | undefined>();
    expectTypeOf<PutSettingsMCPServerQuery["target"]>().toEqualTypeOf<
      "auto" | "config" | "sidecar" | undefined
    >();
    expectTypeOf<PutSettingsMCPServerBody["server"]["name"]>().toEqualTypeOf<string>();
    expectTypeOf<PutSettingsMCPServerBody["server"]["transport"]>().toEqualTypeOf<
      string | undefined
    >();
    expectTypeOf<PutSettingsMCPServerBody["server"]["command"]>().toEqualTypeOf<
      string | undefined
    >();
    expectTypeOf<PutSettingsMCPServerBody["server"]["url"]>().toEqualTypeOf<string | undefined>();
    expectTypeOf<PutSettingsMCPServerBody["server"]["auth"]>().toEqualTypeOf<
      | {
          client_id?: string;
          client_secret_ref?: string;
          issuer_url?: string;
          registration?: string;
          scopes?: string[];
        }
      | null
      | undefined
    >();
    expectTypeOf<PutSettingsMCPServerBody["server"]["args"]>().toEqualTypeOf<
      string[] | undefined
    >();
    expectTypeOf<PutSettingsMCPServerBody["server"]["env"]>().toEqualTypeOf<
      Record<string, string> | undefined
    >();

    expectTypeOf<ListSettingsMCPServersResponse["collection"]>().toEqualTypeOf<
      "providers" | "mcp-servers" | "hooks"
    >();
    expectTypeOf<ListSettingsMCPServersResponse["scope"]>().toEqualTypeOf<
      "user" | "profile" | "workspace"
    >();
    expectTypeOf<ListSettingsMCPServersResponse["workspace_id"]>().toEqualTypeOf<
      string | undefined
    >();
    expectTypeOf<
      ListSettingsMCPServersResponse["mcp_servers"][number]["name"]
    >().toEqualTypeOf<string>();
    expectTypeOf<
      ListSettingsMCPServersResponse["mcp_servers"][number]["transport"]
    >().toEqualTypeOf<string>();
    expectTypeOf<
      ListSettingsMCPServersResponse["mcp_servers"][number]["auth_status"]
    >().toEqualTypeOf<
      | {
          auth_type?: string;
          client_id?: string;
          diagnostic?: string;
          expires_at?: string | null;
          inherited?: boolean;
          issuer?: string;
          last_refresh_failure?: {
            attempts: number;
            class: string;
            grant_rejected: boolean;
            http_status?: number;
            oauth_error?: string;
            occurred_at: string;
          } | null;
          profile?: string;
          refreshable: boolean;
          remote_url?: string;
          scope: string;
          scopes?: string[];
          server_name: string;
          owner: string;
          status: string;
          token_present: boolean;
          updated_at?: string | null;
          workspace_id?: string;
        }
      | null
      | undefined
    >();
    expectTypeOf<ListSettingsMCPServersResponse["mcp_servers"][number]["scope"]>().toEqualTypeOf<
      "user" | "profile" | "workspace" | "agent"
    >();
    expectTypeOf<
      ListSettingsMCPServersResponse["mcp_servers"][number]["source_metadata"]["effective_source"]["kind"]
    >().toEqualTypeOf<
      | "extension"
      | "builtin-provider"
      | "global-config"
      | "profile-config"
      | "workspace-config"
      | "workspace-profile-config"
      | "global-mcp-sidecar"
      | "profile-mcp-sidecar"
      | "workspace-mcp-sidecar"
      | "workspace-profile-mcp-sidecar"
      | "global-agent-file"
      | "workspace-agent-file"
    >();
    expectTypeOf<
      ListSettingsMCPServersResponse["mcp_servers"][number]["source_metadata"]["available_targets"][number]
    >().toEqualTypeOf<
      | "global-config"
      | "profile-config"
      | "workspace-config"
      | "global-mcp-sidecar"
      | "profile-mcp-sidecar"
      | "workspace-mcp-sidecar"
      | "global-agent-file"
      | "workspace-agent-file"
    >();
    expectTypeOf<
      ListSettingsMCPServersResponse["mcp_servers"][number]["source_metadata"]["shadowed_sources"]
    >().toEqualTypeOf<
      | {
          agent_name?: string;
          kind:
            | "extension"
            | "builtin-provider"
            | "global-config"
            | "profile-config"
            | "workspace-config"
            | "workspace-profile-config"
            | "global-mcp-sidecar"
            | "profile-mcp-sidecar"
            | "workspace-mcp-sidecar"
            | "workspace-profile-mcp-sidecar"
            | "global-agent-file"
            | "workspace-agent-file";
          profile?: string;
          scope: "user" | "profile" | "workspace" | "agent";
          workspace_id?: string;
        }[]
      | undefined
    >();

    expectTypeOf<
      ListSettingsProvidersResponse["providers"][number]["settings"]["auth_mode"]
    >().toEqualTypeOf<string | undefined>();
    expectTypeOf<
      ListSettingsProvidersResponse["providers"][number]["settings"]["env_policy"]
    >().toEqualTypeOf<string | undefined>();
    expectTypeOf<
      ListSettingsProvidersResponse["providers"][number]["settings"]["home_policy"]
    >().toEqualTypeOf<string | undefined>();
    expectTypeOf<
      ListSettingsProvidersResponse["providers"][number]["settings"]["auth_status_command"]
    >().toEqualTypeOf<string | undefined>();
    expectTypeOf<
      ListSettingsProvidersResponse["providers"][number]["settings"]["auth_acp_method"]
    >().toEqualTypeOf<string | undefined>();
    expectTypeOf<
      keyof ListSettingsProvidersResponse["providers"][number]["settings"]
    >().not.toMatchTypeOf<"auth_login_command">();
    expectTypeOf<ListSettingsProvidersResponse["providers"][number]["auth_status"]>().toEqualTypeOf<
      | {
          code?: string;
          env_policy: string;
          home_policy: string;
          last_probe_at?: string | null;
          login: {
            configured: boolean;
            executable?: string;
            presence: "present" | "missing" | "unknown";
            recommended_action?:
              | "install_cli"
              | "login"
              | "bind_secret"
              | "retry"
              | "inspect"
              | "no_retry";
            source?: "auth_login_command" | "auth_acp_method";
          };
          message?: string;
          mode: string;
          state: string;
          status_command?: string;
        }
      | null
      | undefined
    >();
    expectTypeOf<PutSettingsProviderBody["settings"]["auth_mode"]>().toEqualTypeOf<
      string | undefined
    >();
    expectTypeOf<PutSettingsProviderBody["settings"]["env_policy"]>().toEqualTypeOf<
      string | undefined
    >();
    expectTypeOf<PutSettingsProviderBody["settings"]["home_policy"]>().toEqualTypeOf<
      string | undefined
    >();
    expectTypeOf<PutSettingsProviderBody["settings"]["auth_login_command"]>().toEqualTypeOf<
      string | null | undefined
    >();
    expectTypeOf<PutSettingsProviderBody["settings"]["auth_acp_method"]>().toEqualTypeOf<
      string | null | undefined
    >();

    expectTypeOf<
      GetSettingsObservabilityResponse["log_tail"]["available"]
    >().toEqualTypeOf<boolean>();
    expectTypeOf<GetSettingsObservabilityResponse["log_tail"]["stream_url"]>().toEqualTypeOf<
      string | undefined
    >();
    expectTypeOf<GetSettingsObservabilityResponse["log_tail"]["transport"]>().toEqualTypeOf<
      "sse" | undefined
    >();

    expectTypeOf<TriggerSettingsRestartResponse["operation_id"]>().toEqualTypeOf<string>();
    expectTypeOf<TriggerSettingsRestartResponse["status"]>().toEqualTypeOf<
      "failed" | "pending" | "ready" | "starting" | "stopping" | "waiting_release"
    >();
    expectTypeOf<TriggerSettingsRestartResponse["status_url"]>().toEqualTypeOf<string>();
    expectTypeOf<TriggerSettingsRestartResponse["active_session_count"]>().toEqualTypeOf<number>();

    expectTypeOf<GetSettingsRestartStatusPath["operation_id"]>().toEqualTypeOf<string>();
    expectTypeOf<GetSettingsRestartStatusResponse["old_pid"]>().toEqualTypeOf<number>();
    expectTypeOf<GetSettingsRestartStatusResponse["old_started_at"]>().toEqualTypeOf<string>();
    expectTypeOf<GetSettingsRestartStatusResponse["old_socket_path"]>().toEqualTypeOf<string>();
    expectTypeOf<GetSettingsRestartStatusResponse["new_pid"]>().toEqualTypeOf<number | undefined>();
    expectTypeOf<GetSettingsRestartStatusResponse["failure_reason"]>().toEqualTypeOf<
      string | undefined
    >();
    expectTypeOf<GetSettingsRestartStatusResponse["completed_at"]>().toEqualTypeOf<
      string | null | undefined
    >();
    expectTypeOf<GetSettingsRestartStatusResponse["started_at"]>().toEqualTypeOf<string>();
    expectTypeOf<GetSettingsRestartStatusResponse["updated_at"]>().toEqualTypeOf<string>();
  });
});
