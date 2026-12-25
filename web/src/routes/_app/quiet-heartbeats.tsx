import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { createFileRoute } from "@tanstack/react-router";

import type { TopbarRouteContext } from "@/types/topbar";
import { validateQuietSearch } from "@/systems/cases";
import { createOsRouteSync } from "@/systems/os";

/** The quiet heartbeats view of Activity, owned by the dashboard window like `/cases`. */
export const Route = createFileRoute("/_app/quiet-heartbeats")({
  validateSearch: validateQuietSearch,
  beforeLoad: (): { topbar: TopbarRouteContext } => ({
    topbar: {
      crumb: {
        get label() {
          return m.web_routes_activity({}, { locale: getLocale() });
        },
        to: "/quiet-heartbeats",
      },
    },
  }),
  component: createOsRouteSync("dashboard"),
});
