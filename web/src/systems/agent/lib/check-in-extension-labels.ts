import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/extension_native";

import type { AgentToolChoice } from "../adapters/agent-heartbeat-api";
import type { AgentHeartbeatSourceCatalog } from "../types";
import type { SourceParamField } from "./agent-check-in-source-draft";

type SourceKind = AgentHeartbeatSourceCatalog["kinds"][number];

export function checkInToolTitle(tool: AgentToolChoice, locale: Locale): string {
  switch (tool.tool_id) {
    case "ext__open_design__lint_artifact":
      return m.extension_native_open_design_lint_artifact({}, { locale });
    case "ext__spec_cycle__attach":
      return m.extension_native_spec_cycle_attach({}, { locale });
    case "ext__spec_cycle__panel_read":
      return m.extension_native_spec_cycle_panel_read({}, { locale });
    default:
      return tool.title;
  }
}

function isGitHubIssues(source: SourceKind | undefined) {
  return source?.extension === "forge-github" && source.kind === "forge-github/issues";
}

/** Only the observer sees these labels. The query cache retains the original catalog. */
export function checkInSourceCatalogView(catalog: AgentHeartbeatSourceCatalog, locale: Locale) {
  return {
    ...catalog,
    kinds: catalog.kinds.map(source =>
      isGitHubIssues(source)
        ? {
            ...source,
            title: m.extension_native_forge_github_issues({}, { locale }),
            description:
              source.description &&
              m.extension_native_forge_github_issues_description({}, { locale }),
          }
        : source
    ),
  };
}

export function checkInSourceField(
  source: SourceKind | undefined,
  field: SourceParamField,
  locale: Locale
): SourceParamField {
  if (!isGitHubIssues(source)) return field;
  switch (field.key) {
    case "repo":
      return { ...field, label: m.extension_native_forge_github_issues_repo({}, { locale }) };
    case "labels":
      return { ...field, label: m.extension_native_forge_github_issues_labels({}, { locale }) };
    case "exclude_labels":
      return {
        ...field,
        label: m.extension_native_forge_github_issues_exclude_labels({}, { locale }),
      };
    case "assignee":
      return {
        ...field,
        label: m.extension_native_forge_github_issues_assignee({}, { locale }),
        description:
          field.description &&
          m.extension_native_forge_github_issues_assignee_description({}, { locale }),
      };
    case "exclude_assignee":
      return {
        ...field,
        label: m.extension_native_forge_github_issues_exclude_assignee({}, { locale }),
        description:
          field.description &&
          m.extension_native_forge_github_issues_exclude_assignee_description({}, { locale }),
      };
    case "backfill":
      return { ...field, label: m.extension_native_forge_github_issues_backfill({}, { locale }) };
    default:
      return field;
  }
}
