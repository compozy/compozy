import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { createFileRoute } from "@tanstack/react-router";

import type { TopbarRouteContext } from "@/types/topbar";
import { createOsRouteSync } from "@/systems/os";
import { validateProfilesSettingsSearch } from "@/systems/profiles";

export const Route = createFileRoute("/_app/settings/profiles")({
  beforeLoad: (): { topbar: TopbarRouteContext } => ({
    topbar: {
      crumb: {
        get label() {
          return m.web_routes_profiles({}, { locale: getLocale() });
        },
      },
    },
  }),
  validateSearch: validateProfilesSettingsSearch,
  component: createOsRouteSync("settings"),
});
