import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useTopbarSlot } from "@compozy/ui";

import { OsDestinationPrompt } from "../../components/os-destination-prompt";

/**
 * The empty tab created by ⌘T / the deck's `+` (US-005). It owns a real route
 * so the URL stays truthful, and its only job is inviting a destination: the
 * shell palette opens scoped to this window and navigating replaces the tab.
 */
export function NewTabWindow({ windowId }: { windowId: string }) {
  const locale = useLocale();
  useTopbarSlot({
    crumb: <span className="text-muted-foreground">{m.shell_apps_new_tab({}, { locale })}</span>,
  });

  return (
    <OsDestinationPrompt
      label={m.shell_apps_this_tab_is_empty({}, { locale })}
      windowId={windowId}
      testId="new-tab-empty"
    />
  );
}
