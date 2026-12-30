import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_marketplace_catalog";
import type { BundledExtension } from "./marketplace-bundled";
import type { ExtensionEntry } from "./marketplace-catalog";

function description(entry: ExtensionEntry, locale: Locale) {
  switch (entry.entry_id) {
    case "context7":
      return m.site_marketplace_catalog_context7({}, { locale });
    case "github":
      return m.site_marketplace_catalog_github({}, { locale });
    case "linear":
      return m.site_marketplace_catalog_linear({}, { locale });
    case "notion":
      return m.site_marketplace_catalog_notion({}, { locale });
    case "sentry":
      return m.site_marketplace_catalog_sentry({}, { locale });
    case "postgres":
      return m.site_marketplace_catalog_postgres({}, { locale });
    case "supabase":
      return m.site_marketplace_catalog_supabase({}, { locale });
    case "brave-search":
      return m.site_marketplace_catalog_brave_search({}, { locale });
    case "playwright":
      return m.site_marketplace_catalog_playwright({}, { locale });
    case "stripe":
      return m.site_marketplace_catalog_stripe({}, { locale });
    case "posthog":
      return m.site_marketplace_catalog_posthog({}, { locale });
    case "airtable":
      return m.site_marketplace_catalog_airtable({}, { locale });
    case "gitlab":
      return m.site_marketplace_catalog_gitlab({}, { locale });
    case "atlassian":
      return m.site_marketplace_catalog_atlassian({}, { locale });
    case "grafana":
      return m.site_marketplace_catalog_grafana({}, { locale });
    case "calcom":
      return m.site_marketplace_catalog_calcom({}, { locale });
    case "cloudflare":
      return m.site_marketplace_catalog_cloudflare({}, { locale });
    case "herdr-bridge":
      return m.site_marketplace_catalog_herdr_bridge({}, { locale });
    case "compozy-upgrader":
      return m.site_marketplace_catalog_compozy_upgrader({}, { locale });
    default:
      return entry.description;
  }
}

function prompt(input: NonNullable<ExtensionEntry["inputs"]>[number], locale: Locale) {
  switch (input.id) {
    case "context7_api_key":
      return m.site_marketplace_catalog_input_context7_api_key({}, { locale });
    case "docker_host":
      return m.site_marketplace_catalog_input_docker_host({}, { locale });
    case "github_personal_access_token":
      return m.site_marketplace_catalog_input_github_personal_access_token({}, { locale });
    case "database_url":
      return m.site_marketplace_catalog_input_database_url({}, { locale });
    case "project_ref":
      return m.site_marketplace_catalog_input_project_ref({}, { locale });
    case "brave_api_key":
      return m.site_marketplace_catalog_input_brave_api_key({}, { locale });
    case "grafana_url":
      return m.site_marketplace_catalog_input_grafana_url({}, { locale });
    case "grafana_service_account_token":
      return m.site_marketplace_catalog_input_grafana_service_account_token({}, { locale });
    default:
      return input.prompt;
  }
}

// The feed owns package names, identifiers and install syntax. Translate curated catalog prose.
export function localizedEntry(entry: ExtensionEntry, locale: Locale): ExtensionEntry {
  if (locale === "en") return entry;
  return {
    ...entry,
    description: description(entry, locale),
    inputs: entry.inputs?.map(input => ({ ...input, prompt: prompt(input, locale) })),
  };
}

type Message = typeof m.site_marketplace_catalog_render_overview;

/** Two extensions can declare a tool with the same name, so the extension comes first. */
const toolMessages: Record<string, Record<string, Message>> = {
  "open-design": { lint_artifact: m.site_marketplace_catalog_lint_artifact },
  "spec-cycle": {
    render_overview: m.site_marketplace_catalog_render_overview,
  },
  swarm: {
    add: m.site_marketplace_catalog_swarm_add,
    done: m.site_marketplace_catalog_swarm_done,
    finish: m.site_marketplace_catalog_swarm_finish,
    limits: m.site_marketplace_catalog_swarm_limits,
    list: m.site_marketplace_catalog_swarm_list,
    dismiss_need: m.site_marketplace_catalog_swarm_dismiss_need,
    mark_handled: m.site_marketplace_catalog_swarm_mark_handled,
    panel_read: m.site_marketplace_catalog_swarm_panel_read,
    pause: m.site_marketplace_catalog_swarm_pause,
    plan: m.site_marketplace_catalog_swarm_plan,
    post: m.site_marketplace_catalog_swarm_post,
    read: m.site_marketplace_catalog_swarm_read,
    restart: m.site_marketplace_catalog_swarm_restart,
    resume: m.site_marketplace_catalog_swarm_resume,
    retire: m.site_marketplace_catalog_swarm_retire,
    set_runtime: m.site_marketplace_catalog_swarm_set_runtime,
    settings: m.site_marketplace_catalog_swarm_settings,
    start: m.site_marketplace_catalog_swarm_start,
    status: m.site_marketplace_catalog_swarm_status,
    stop: m.site_marketplace_catalog_swarm_stop,
    stop_member: m.site_marketplace_catalog_swarm_stop_member,
  },
};

export function localizedBundle(extension: BundledExtension, locale: Locale): BundledExtension {
  if (locale === "en") return extension;
  const names: Record<string, string> = {
    "spec-cycle": m.site_marketplace_catalog_spec_cycle({}, { locale }),
    "open-design": m.site_marketplace_catalog_open_design({}, { locale }),
    "forge-github": m.site_marketplace_catalog_forge_github({}, { locale }),
    swarm: m.site_marketplace_catalog_swarm({}, { locale }),
  };
  return {
    ...extension,
    description: names[extension.name] ?? extension.description,
    tools: extension.tools.map(tool => ({
      ...tool,
      description: toolMessages[extension.name]?.[tool.name]?.({}, { locale }) ?? tool.description,
    })),
    loops: extension.loops.map(loop =>
      loop.name === "open-design-review"
        ? {
            ...loop,
            description: m.site_marketplace_catalog_open_design_review({}, { locale }),
            useWhen: m.site_marketplace_catalog_open_design_use({}, { locale }),
          }
        : loop
    ),
  };
}
