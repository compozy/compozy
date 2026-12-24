import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { createFileRoute } from "@tanstack/react-router";

import type { TopbarRouteContext } from "@/types/topbar";
import { validateCaseDetailSearch } from "@/systems/cases";
import { createOsRouteSync } from "@/systems/os";

/** One case. Its address carries the selected attempt, so Back and a shared link restore it. */
export const Route = createFileRoute("/_app/cases/$id")({
  validateSearch: validateCaseDetailSearch,
  beforeLoad: (): { topbar: TopbarRouteContext } => ({
    topbar: {
      crumb: {
        get label() {
          return m.web_routes_activity({}, { locale: getLocale() });
        },
        to: "/cases",
      },
    },
  }),
  component: createOsRouteSync("dashboard"),
});
