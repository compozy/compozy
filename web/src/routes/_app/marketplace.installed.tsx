import * as m from "@compozy/i18n/messages/web_routes";
import { createFileRoute } from "@tanstack/react-router";

import type { TopbarRouteContext } from "@/types/topbar";
import { validateMarketplaceSearch } from "@/systems/marketplace";
import { createOsRouteSync } from "@/systems/os";

const MARKETPLACE_INSTALLED_TOPBAR_CONTEXT: { topbar: TopbarRouteContext } = {
  topbar: {
    crumb: {
      get label() {
        return m.web_routes_installed();
      },
    },
  },
};

export const Route = createFileRoute("/_app/marketplace/installed")({
  beforeLoad: (): { topbar: TopbarRouteContext } => MARKETPLACE_INSTALLED_TOPBAR_CONTEXT,
  validateSearch: validateMarketplaceSearch,
  component: createOsRouteSync("marketplace"),
});
