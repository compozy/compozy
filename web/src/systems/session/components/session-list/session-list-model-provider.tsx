import { use, type ReactNode } from "react";

import { useSettingsRuntimeCatalog } from "@/systems/settings/hooks/use-settings-runtime-catalog";

import { SessionListModelCatalogContext } from "../../hooks/use-session-list-filter-sources";

/** Pass the hook itself. Only a visible model chip or an open picker reads the catalog. */
export function SessionListModelProvider({ children }: { children: ReactNode }) {
  const inherited = use(SessionListModelCatalogContext);
  return (
    <SessionListModelCatalogContext value={inherited ?? useSettingsRuntimeCatalog}>
      {children}
    </SessionListModelCatalogContext>
  );
}
