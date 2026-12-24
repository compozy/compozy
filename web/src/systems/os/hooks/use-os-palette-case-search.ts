import { useLocale } from "@compozy/i18n/react";
import { Route } from "@compozy/ui/icons";
import { useQuery } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { caseSearchOptions, caseTitle } from "@/systems/cases";
import { useProfileReadScope } from "@/systems/profiles";

import {
  paletteDomainEnabled,
  type OsPaletteDomainContext,
} from "../lib/os-palette-domain-context";
import {
  caseRoute,
  rowSeed,
  section,
  type OsPaletteDomainSection,
} from "../lib/os-palette-domain-search";

/**
 * Cases by key, title or URL, in every project like the list that they come from. The case screens
 * read this computer only, so a palette over another one finds none.
 */
export function useOsPaletteCaseSection(context: OsPaletteDomainContext): OsPaletteDomainSection {
  const locale = useLocale();
  const { params } = useProfileReadScope();
  const query = context.query.trim();
  const remote = isRemoteComputerId(useCurrentComputerId());
  const enabled = paletteDomainEnabled(context, "Cases") && query !== "" && !remote;
  const limit = context.domainLimit ?? 100;
  const read = useQuery({ ...caseSearchOptions(query, params, limit), enabled });
  if (context.signals === null || !enabled) {
    return { title: "Cases", rows: [], total: 0, loading: false, error: null };
  }
  const found = section(
    "Cases",
    (read.data?.cases ?? []).map(item =>
      rowSeed(
        "Cases",
        {
          key: `case:${item.id}`,
          label: caseTitle(item, locale),
          detail: item.origin.accessible ? item.case_key : undefined,
          app: "dashboard",
          icon: Route,
          route: caseRoute(item.id),
        },
        // The daemon also matches on a URL or a signal that the row does not show.
        [query]
      )
    ),
    read,
    enabled,
    query,
    context.signals,
    { limit },
    locale
  );
  return { ...found, total: read.data?.total ?? 0 };
}
