import * as m from "@compozy/i18n/messages/vault";
import { useLocale } from "@compozy/i18n/react";
import { PillGroup } from "@compozy/ui";

import type { VaultTab } from "../lib/vault-route-search";

export interface VaultTabSwitchProps {
  tab: VaultTab;
  onChange: (tab: VaultTab) => void;
}

/** Secrets that this computer keeps, or the items that agents ask for in 1Password. */
export function VaultTabSwitch({ tab, onChange }: VaultTabSwitchProps) {
  const locale = useLocale();
  return (
    <PillGroup
      aria-label={m.vault_tabs({}, { locale })}
      items={[
        { value: "secrets", label: m.vault_tab_secrets({}, { locale }) },
        // A product name, the same in each language.
        { value: "1password", label: "1Password" },
      ]}
      onChange={onChange}
      size="sm"
      value={tab}
    />
  );
}
