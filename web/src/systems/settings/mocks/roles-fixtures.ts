import type { RolesStatusResponse, SettingsRolesSection } from "../types";

/** Editable `[roles]` section — defaults preserving current runtime behavior. */
export const settingsRolesConfigFixture: SettingsRolesSection["config"] = {
  action_review: { enabled: true, provider: "", model: "", reasoning_effort: "" },
  background: { enabled: true, provider: "", model: "", reasoning_effort: "" },
  auto_title: {
    acp_options: [],
    agent: "",
    enabled: true,
    fallback_chain: [],
    model: "",
    provider: "",
    reasoning_effort: "",
  },
};

export const settingsRolesSectionFixture: SettingsRolesSection = {
  available_scopes: ["user"],
  config: settingsRolesConfigFixture,
  scope: "user",
  section: "roles",
};

/**
 * Effective projection returned by `GET /api/roles`. `auto_title` resolves at
 * invocation when no explicit agent or runtime override is pinned.
 */
export const rolesStatusFixture: RolesStatusResponse = {
  roles: [
    {
      role: "auto_title",
      enabled: true,
      resolution_mode: "inherit",
      agent: null,
      provider: null,
      model: null,
      reasoning_effort: null,
      speed: null,
      acp_options: [],
      fallback_chain: [],
      provenance: { enabled: "default", fallback_chain: "default" },
      diagnostics: [],
    },
    ...["action_review", "background"].map(role => ({
      role,
      enabled: true,
      resolution_mode: "inherit" as const,
      agent: null,
      provider: "openai",
      model: "gpt-5",
      reasoning_effort: null,
      speed: null,
      acp_options: [],
      fallback_chain: [],
      provenance: { enabled: "default" },
      diagnostics: [],
    })),
  ],
};

/** Auto title routed to a missing catalog agent — surfaces `role_agent_not_found`. */
export const rolesStatusWithDiagnosticFixture: RolesStatusResponse = {
  roles: rolesStatusFixture.roles.map(role =>
    role.role === "auto_title"
      ? {
          ...role,
          resolution_mode: "catalog",
          agent: "ghost",
          provenance: { ...role.provenance, agent: "workspace" },
          diagnostics: [
            {
              code: "role_agent_not_found",
              message: 'Agent "ghost" is not available',
              agent: "ghost",
            },
          ],
        }
      : role
  ),
};

/** Section variant with a populated auto_title fallback chain (fold-open evidence). */
export const settingsRolesConfigWithFallbackFixture: SettingsRolesSection["config"] = {
  ...settingsRolesConfigFixture,
  auto_title: {
    ...settingsRolesConfigFixture.auto_title,
    fallback_chain: [
      {
        provider: "anthropic",
        model: "claude-sonnet-5",
        reasoning_effort: "",
        acp_options: [],
        command: "",
      },
      {
        provider: "openai",
        model: "gpt-5",
        reasoning_effort: "high",
        acp_options: [],
        command: "",
      },
    ],
  },
};

export const settingsRolesSectionWithFallbackFixture: SettingsRolesSection = {
  ...settingsRolesSectionFixture,
  config: settingsRolesConfigWithFallbackFixture,
};
