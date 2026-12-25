import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { createFileRoute } from "@tanstack/react-router";

import type { TopbarRouteContext } from "@/types/topbar";
import { validateCaseListSearch } from "@/systems/cases";
import { createOsRouteSync } from "@/systems/os";

/** The cases view of Activity. The dashboard window owns it, beside the actions view. */
export const Route = createFileRoute("/_app/cases/")({
  validateSearch: validateCaseListSearch,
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
