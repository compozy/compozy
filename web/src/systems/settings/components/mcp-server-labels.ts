import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_mcp";
import { deriveMCPManagementFilter, mcpManagementScopeLabel } from "../lib/mcp-management-target";
import type {
  SettingsLayeredScope,
  SettingsMCPServerEntry,
  SettingsMCPServerTarget,
} from "../types";

export function mcpTargetLabel(
  target: SettingsMCPServerTarget,
  locale: Locale = getLocale()
): string {
  if (target === "auto") return m.settings_mcp_automatic_where_its_already_saved({}, { locale });
  if (target === "config") return m.settings_mcp_settings_file_config_toml({}, { locale });
  return m.settings_mcp_mcp_file_mcp_json({}, { locale });
}

const TRANSPORT_LABEL = (locale: Locale): Record<string, string> => ({
  get stdio() {
    return m.settings_mcp_local_program({}, { locale });
  },
  get http() {
    return m.settings_mcp_remote_url({}, { locale });
  },
});

/** Plain label for how a server runs; unknown transports fall back to their raw value. */
export function mcpTransportLabel(transport: string, locale: Locale = getLocale()): string {
  return TRANSPORT_LABEL(locale)[transport] ?? transport;
}

const SOURCE_KIND_LABEL = (locale: Locale): Record<string, string> => ({
  get "workspace-config"() {
    return m.settings_mcp_project_settings({}, { locale });
  },
  get "global-config"() {
    return m.settings_mcp_settings_file({}, { locale });
  },
  get "workspace-mcp-sidecar"() {
    return m.settings_mcp_project_mcp_json({}, { locale });
  },
  "global-mcp-sidecar": "mcp.json",
  get "workspace-agent-file"() {
    return m.settings_mcp_project_agent_file({}, { locale });
  },
  get "global-agent-file"() {
    return m.settings_mcp_agent_file({}, { locale });
  },
  get extension() {
    return m.settings_mcp_added_by_an_extension({}, { locale });
  },
});

/** Human-readable config source for a server row (non-catalog provenance). */
export function mcpSourceKindLabel(kind: string, locale: Locale = getLocale()): string {
  return SOURCE_KIND_LABEL(locale)[kind] ?? kind.replace(/-/g, " ");
}

/** Catalog provenance line, or null for a hand-configured server (nothing invented). */
export function mcpProvenanceLine(
  catalogEntry: string | undefined,
  catalogVersion: string | undefined,
  locale: Locale = getLocale()
): string | null {
  const entry = catalogEntry?.trim();
  if (!entry) return null;
  const version = catalogVersion?.trim();
  return m.settings_mcp_installed_from_catalog_entry_value(
    {
      entry,
      value: String(version ? `@${version}` : ""),
    },
    { locale }
  );
}

const EXTENSION_OWNER_PREFIX = "extension:";

/** The extension name behind an `extension:<name>` owner, or null for manual definitions. */
export function mcpOwnerExtensionName(owner: string | undefined): string | null {
  const value = owner?.trim();
  if (!value?.startsWith(EXTENSION_OWNER_PREFIX)) return null;
  const name = value.slice(EXTENSION_OWNER_PREFIX.length).trim();
  return name || null;
}

export function isExtensionOwnedMCPServer(server: SettingsMCPServerEntry): boolean {
  return mcpOwnerExtensionName(server.owner) !== null;
}

/**
 * The quiet source line under a row: who provides the definition and which scope the daemon
 * resolved it from. A project collection may list a user-scoped definition; the scope word
 * names where an edit or delete lands, never the scope currently selected on the page.
 */
export function mcpServerProvenanceLine(
  server: SettingsMCPServerEntry,
  locale: Locale = getLocale()
): string {
  const extension = mcpOwnerExtensionName(server.owner);
  const source = extension
    ? m.settings_mcp_added_by_extension({ extension }, { locale })
    : (mcpProvenanceLine(server.catalog_entry, server.catalog_version, locale) ??
      mcpSourceKindLabel(server.source_metadata.effective_source.kind, locale));
  const scope = mcpManagementScopeLabel(server, locale);
  return scope ? `${source} · ${scope}` : source;
}

/** The runtime name agents see, only when the daemon allocated one that differs from the logical name. */
export function mcpAllocatedRuntimeName(server: SettingsMCPServerEntry): string | null {
  const runtimeName = server.runtime_name?.trim();
  return runtimeName && runtimeName !== server.name ? runtimeName : null;
}

/** A row's test id: the logical name, suffixed by the owning extension so same-name rows stay distinct. */
export function mcpServerRowTestId(server: SettingsMCPServerEntry): string {
  const extension = mcpOwnerExtensionName(server.owner);
  return `settings-page-mcp-servers-row-${server.name}${extension ? `--${extension}` : ""}`;
}

/**
 * Where a server is used, in the editor's own words ("All projects", "Only <project>"), never
 * the raw scope value. A profile server names its profile.
 */
export function mcpScopeWords(
  scope: SettingsLayeredScope,
  names: { projectName?: string | null; profile?: string | null } = {},
  locale: Locale = getLocale()
): string {
  if (scope === "workspace")
    return m.settings_mcp_only_value(
      {
        value: String(
          names.projectName?.trim() || m.settings_mcp_this_project_fallback({}, { locale })
        ),
      },
      { locale }
    );
  if (scope === "profile") {
    const profile = names.profile?.trim();
    return profile
      ? m.settings_mcp_only_the_profile_profile({ profile }, { locale })
      : m.settings_mcp_only_this_profile({}, { locale });
  }
  return m.settings_mcp_all_projects({}, { locale });
}

/** `mcpScopeWords` for a listed definition, from the scope an edit or delete lands in. */
export function mcpEntryScopeWords(
  entry: SettingsMCPServerEntry,
  locale: Locale = getLocale()
): string {
  const target = deriveMCPManagementFilter(entry);
  const scope = target?.scope ?? (entry.scope as SettingsLayeredScope);
  return mcpScopeWords(
    scope,
    { profile: target && "profile" in target ? target.profile : null },
    locale
  );
}

/** Who added a definition, in words: the extension's name, else the person. */
export function mcpAddedByWords(owner: string | undefined, locale: Locale = getLocale()): string {
  const extension = mcpOwnerExtensionName(owner);
  return extension
    ? m.settings_mcp_the_extension_extension({ extension }, { locale })
    : m.settings_mcp_you({}, { locale });
}
