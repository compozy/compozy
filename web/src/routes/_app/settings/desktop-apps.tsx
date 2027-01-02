import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_nav";
import { createFileRoute } from "@tanstack/react-router";

import type { TopbarRouteContext } from "@/types/topbar";
import { createOsRouteSync } from "@/systems/os";

export const Route = createFileRoute("/_app/settings/desktop-apps")({
  beforeLoad: (): { topbar: TopbarRouteContext } => ({
    topbar: {
      crumb: {
        get label() {
          return m.settings_nav_desktop_apps({}, { locale: getLocale() });
        },
      },
    },
  }),
  loader: async ({ context }) =>
    (await import("../-settings-preload")).preloadSettingsDesktopAppsRoute(context.queryClient),
  component: createOsRouteSync("settings"),
});
