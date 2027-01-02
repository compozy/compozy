import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";

import type { AgentEditorPage } from "@/systems/agent";

export function useAgentPageTitle(page: AgentEditorPage) {
  const locale = useLocale();
  const titles: Record<AgentEditorPage, string> = {
    "what-it-does": m.shell_apps_instructions({}, { locale }),
    "check-ins": m.shell_apps_heartbeat({}, { locale }),
    memory: m.shell_apps_memory({}, { locale }),
    where: m.shell_apps_where_it_works({}, { locale }),
    permissions: m.shell_apps_permissions({}, { locale }),
    deliveries: m.shell_apps_deliveries({}, { locale }),
  };
  return titles[page];
}
