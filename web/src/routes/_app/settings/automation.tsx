import * as m from "@compozy/i18n/messages/web_routes";
import { createFileRoute } from "@tanstack/react-router";

import type { TopbarRouteContext } from "@/types/topbar";
import { createOsRouteSync } from "@/systems/os";

export const Route = createFileRoute("/_app/settings/automation")({
  beforeLoad: (): { topbar: TopbarRouteContext } => ({
    topbar: {
      crumb: {
        get label() {
          return m.web_routes_automation();
        },
      },
    },
  }),
  component: createOsRouteSync("settings"),
});
