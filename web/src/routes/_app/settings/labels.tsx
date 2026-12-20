import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { createFileRoute } from "@tanstack/react-router";

import type { TopbarRouteContext } from "@/types/topbar";
import { createOsRouteSync } from "@/systems/os";

export interface LabelsSettingsSearch {
  computer?: string;
  profile?: string;
}

function validateLabelsSettingsSearch(search: Record<string, unknown>): LabelsSettingsSearch {
  const result: LabelsSettingsSearch = {};
  if (typeof search.computer === "string" && search.computer.trim() !== "") {
    result.computer = search.computer.trim();
  }
  if (typeof search.profile === "string" && search.profile.trim() !== "") {
    result.profile = search.profile.trim();
  }
  return result;
}

export const Route = createFileRoute("/_app/settings/labels")({
  beforeLoad: (): { topbar: TopbarRouteContext } => ({
    topbar: {
      crumb: {
        get label() {
          return m.web_routes_labels({}, { locale: getLocale() });
        },
      },
    },
  }),
  validateSearch: validateLabelsSettingsSearch,
  component: createOsRouteSync("settings"),
});
