import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { createFileRoute } from "@tanstack/react-router";

import type { TopbarRouteContext } from "@/types/topbar";
import { validateMarketplaceSearch } from "@/systems/marketplace";
import { createOsRouteSync } from "@/systems/os";

function installedContext(): { topbar: TopbarRouteContext } {
  return {
    topbar: {
      crumb: {
        get label() {
          return m.web_routes_installed({}, { locale: getLocale() });
        },
      },
    },
  };
}

export const Route = createFileRoute("/_app/marketplace/installed")({
  beforeLoad: installedContext,
  validateSearch: validateMarketplaceSearch,
  component: createOsRouteSync("marketplace"),
});
