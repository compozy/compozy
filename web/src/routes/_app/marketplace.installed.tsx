import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { createFileRoute } from "@tanstack/react-router";

import type { TopbarRouteContext } from "@/types/topbar";
import { validateMarketplaceSearch } from "@/systems/marketplace";
import { createOsRouteSync } from "@/systems/os";

const MARKETPLACE_INSTALLED_TOPBAR_CONTEXT = (locale: Locale): { topbar: TopbarRouteContext } => ({
  topbar: {
    crumb: {
      get label() {
        return m.web_routes_installed({}, { locale });
      },
    },
  },
});

export const Route = createFileRoute("/_app/marketplace/installed")({
  beforeLoad: (): { topbar: TopbarRouteContext } =>
    MARKETPLACE_INSTALLED_TOPBAR_CONTEXT(getLocale()),
  validateSearch: validateMarketplaceSearch,
  component: createOsRouteSync("marketplace"),
});
