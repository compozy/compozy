import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/extensions";

/** The resource kinds the daemon puts in an extension's kit inventory. */
const kitKindLabelForLocale = (locale = getLocale()): Record<string, string> => ({
  agent: m.extensions_kit_kind_agents({}, { locale }),
  "agent.heartbeat": m.extensions_kit_kind_agent_heartbeats({}, { locale }),
  "agent.soul": m.extensions_kit_kind_agent_instructions({}, { locale }),
  "automation.job": m.extensions_kit_kind_automation_jobs({}, { locale }),
  "automation.trigger": m.extensions_kit_kind_automation_triggers({}, { locale }),
  "hook.binding": m.extensions_kit_kind_hooks({}, { locale }),
  loop: m.extensions_kit_kind_loops({}, { locale }),
  mcp_server: m.extensions_kit_kind_mcp_servers({}, { locale }),
  skill: m.extensions_kit_kind_skills({}, { locale }),
  tool: m.extensions_kit_kind_tools({}, { locale }),
  window_layout: m.extensions_kit_kind_layouts({}, { locale }),
});

/** Group name for a kit kind. A kind this version does not know keeps the daemon's own word. */
export function extensionKitKindLabel(kind: string, locale = getLocale()): string {
  return kitKindLabelForLocale(locale)[kind] ?? kind;
}
