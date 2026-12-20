import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { Pill, type PillTone } from "@compozy/ui";

import type { SettingsSource, SettingsSourceKind } from "../types";
import { useAgentIdentityResolverView } from "@/systems/agent/hooks/use-agent-identity-view";

interface SettingsSourceBadgeProps {
  source: SettingsSource;
  shadowed?: SettingsSource[];
  "data-testid"?: string;
}

const KIND_LABELS = (locale: Locale): Record<SettingsSourceKind, string> => ({
  get extension() {
    return m.settings_forms_from_extension({}, { locale });
  },
  get "builtin-provider"() {
    return m.settings_forms_built_in({}, { locale });
  },
  get "global-config"() {
    return m.settings_forms_from_settings({}, { locale });
  },
  get "profile-config"() {
    return m.settings_forms_from_profile({}, { locale });
  },
  get "workspace-config"() {
    return m.settings_forms_from_project({}, { locale });
  },
  get "workspace-profile-config"() {
    return m.settings_forms_from_project_profile({}, { locale });
  },
  get "global-mcp-sidecar"() {
    return m.settings_forms_from_mcp_json({}, { locale });
  },
  get "profile-mcp-sidecar"() {
    return m.settings_forms_from_profile({}, { locale });
  },
  get "workspace-mcp-sidecar"() {
    return m.settings_forms_from_project({}, { locale });
  },
  get "workspace-profile-mcp-sidecar"() {
    return m.settings_forms_from_project_profile({}, { locale });
  },
  get "global-agent-file"() {
    return m.settings_forms_from_agent_file({}, { locale });
  },
  get "workspace-agent-file"() {
    return m.settings_forms_from_project_agent_file({}, { locale });
  },
});

/** The file behind a source, shown on hover so the label itself stays plain. */
const KIND_FILES = (locale: Locale): Partial<Record<SettingsSourceKind, string>> => ({
  "global-config": "config.toml",
  get "profile-config"() {
    return m.settings_forms_profile_config_toml({}, { locale });
  },
  get "workspace-config"() {
    return m.settings_forms_project_config_toml({}, { locale });
  },
  get "workspace-profile-config"() {
    return m.settings_forms_project_profile_config_toml({}, { locale });
  },
  "global-mcp-sidecar": "mcp.json",
  get "profile-mcp-sidecar"() {
    return m.settings_forms_profile_mcp_json({}, { locale });
  },
  get "workspace-mcp-sidecar"() {
    return m.settings_forms_project_mcp_json({}, { locale });
  },
  get "workspace-profile-mcp-sidecar"() {
    return m.settings_forms_project_profile_mcp_json({}, { locale });
  },
  get "global-agent-file"() {
    return m.settings_forms_agent_file({}, { locale });
  },
  get "workspace-agent-file"() {
    return m.settings_forms_project_agent_file({}, { locale });
  },
});

function badgeTone(kind: SettingsSourceKind): PillTone {
  switch (kind) {
    case "builtin-provider":
      return "neutral";
    case "global-config":
    case "global-mcp-sidecar":
    case "global-agent-file":
    case "profile-config":
    case "profile-mcp-sidecar":
      return "info";
    case "workspace-config":
    case "workspace-profile-config":
    case "workspace-mcp-sidecar":
    case "workspace-profile-mcp-sidecar":
    case "workspace-agent-file":
      return "warning";
    default:
      return "neutral";
  }
}

function sourceLabel(
  source: SettingsSource,
  agentLabel: (name: string) => string,
  locale: Locale = getLocale()
): string {
  const parts = [KIND_LABELS(locale)[source.kind]];
  if (source.agent_name) {
    parts.push(agentLabel(source.agent_name));
  }
  if (source.workspace_id) {
    parts.push(source.workspace_id);
  }
  if (source.profile) {
    parts.push(source.profile);
  }
  return parts.join(" · ");
}

function SettingsSourceBadge({
  source,
  shadowed,
  "data-testid": testId,
}: SettingsSourceBadgeProps) {
  const locale = useLocale();

  const identityOf = useAgentIdentityResolverView();
  const agentLabel = (name: string) => identityOf(name).label;
  return (
    <div className="flex flex-wrap items-center gap-1.5" data-testid={testId}>
      <Pill
        tone={badgeTone(source.kind)}
        title={KIND_FILES(locale)[source.kind]}
        data-testid={testId ? `${testId}-effective` : undefined}
      >
        {sourceLabel(source, agentLabel, locale)}
      </Pill>
      {shadowed && shadowed.length > 0 ? (
        <span
          className="flex flex-wrap items-center gap-1 text-badge font-medium text-muted-foreground"
          data-testid={testId ? `${testId}-shadowed` : undefined}
        >
          <span>{m.settings_forms_replaces({}, { locale })}</span>
          {shadowed.map(entry => (
            <Pill
              tone="neutral"
              title={KIND_FILES(locale)[entry.kind]}
              key={`${entry.kind}-${entry.scope}-${entry.agent_name ?? ""}-${entry.profile ?? ""}-${entry.workspace_id ?? ""}`}
            >
              {sourceLabel(entry, agentLabel, locale)}
            </Pill>
          ))}
        </span>
      ) : null}
    </div>
  );
}

export { SettingsSourceBadge };
export type { SettingsSource };
