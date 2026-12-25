import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useTopbarSlot } from "@compozy/ui";

import {
  SessionListHeadStart,
  useSessionSidebarState,
  useSessionWindowViewState,
} from "@/systems/session";
import { useOsAppLauncher } from "../../../hooks/use-os-app-launcher";
import { useSessionWindowSidebar } from "../use-session-window-sidebar";
import { useSessionWindowSize } from "./use-session-window-size";

export function useEmptySessionPane(windowId: string) {
  const locale = useLocale();
  const launcher = useOsAppLauncher();
  const sidebar = useSessionWindowSidebar({ windowId });
  const view = useSessionWindowViewState();
  const { width: savedRailWidth, setOpen } = useSessionSidebarState();
  const { setBody, width: bodyWidth, phone } = useSessionWindowSize();
  const manageComputers = () => launcher.openSettingsSection("computers");
  // The rail never takes more than half the window, so neither does the head's divider.
  const railWidth = bodyWidth === null ? savedRailWidth : Math.min(savedRailWidth, bodyWidth / 2);

  useTopbarSlot({
    crumb: <span className="text-muted-foreground">{m.shell_apps_sessions({}, { locale })}</span>,
    start: (
      <SessionListHeadStart
        onManageComputers={manageComputers}
        onViewChange={view.setView}
        phone={phone}
        rail={{ open: sidebar.open, toggle: sidebar.toggle, width: railWidth }}
        view={view.view}
        windowId={windowId}
      />
    ),
  });

  return { setBody, sidebar, manageComputers, phone, showSessions: () => setOpen(true) };
}
