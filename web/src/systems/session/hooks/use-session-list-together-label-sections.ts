import { useLocale } from "@compozy/i18n/react";
import { QueryClientContext, useQueries } from "@tanstack/react-query";
import { useContext } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import { labeledHeadRecoveryQueryOptions } from "../lib/session-labeled-head-denial";
import { findFacetByGroupRef } from "../lib/session-labels-model";
import {
  buildTogetherLabelHeadSpecs,
  collectOfflineBucketCounts,
  evaluateTogetherLabelHeadQueries,
  finalizeTogetherLabelSectionsModel,
  type TogetherLabelHeadFailure,
} from "../lib/session-list-together-label-sections-helpers";
import type { SessionListFilters } from "../types";
import type { ComputerSessionsSource } from "./use-computer-sessions-sources";
import type { SessionListViewModel } from "./session-list-view-types";
import { useLabeledCatalogGateStore } from "./use-labeled-catalog-gate";
import { useAcceptValidatedLabeledHeads } from "./use-labeled-head-acceptance";

export type { TogetherLabelHeadFailure };

/**
 * Plans and reads per-(computer, profile) head bucket queries (`limit: 1`, `skip_total: false`)
 * for Together List label grouping (`#78`, `_spec.md` §Combined reads, `_uiux.md` §E/H).
 */
export function useSessionListTogetherLabelSections({
  sources,
  scope,
  view,
}: {
  sources: readonly ComputerSessionsSource[];
  scope: DataScope | null;
  view: SessionListViewModel;
}) {
  const locale = useLocale();

  const queryClient = useContext(QueryClientContext);
  const { labelView, labelSources } = view;
  const groupRef = labelView?.groupBy ?? null;
  const gateStore = useLabeledCatalogGateStore(queryClient, Boolean(groupRef));
  const isHeadDenied = (computerId: ComputerId, profileId: string, filters: SessionListFilters) =>
    Boolean(gateStore?.isHeadQueryDenied(filters, computerId, profileId));

  const invalidation =
    groupRef && labelSources
      ? labelSources.confirmedGroupInvalidation(groupRef)
      : { invalid: false as const };
  const facet =
    groupRef && labelSources ? findFacetByGroupRef(labelSources.facets, groupRef) : undefined;
  const answeredSources = sources.filter(
    source => source.read === "ok" || source.read === "offline"
  );

  const headSpecs = buildTogetherLabelHeadSpecs({
    answeredSources,
    scope,
    view,
    labelSources,
    invalid: invalidation.invalid,
  });

  const headQueries = useQueries({
    queries: headSpecs.map(spec => ({
      ...sessionCatalogPageQueryOptions(spec.filters, undefined, spec.source.key),
      ...labeledHeadRecoveryQueryOptions(
        isHeadDenied(spec.source.key, spec.catalog.profileId, spec.filters)
      ),
      enabled: spec.enabled,
    })),
  });

  const evaluated = evaluateTogetherLabelHeadQueries(
    {
      sources,
      headSpecs,
      headQueries,
      gateStore,
      isHeadDenied,
    },
    locale
  );

  useAcceptValidatedLabeledHeads(gateStore, evaluated.acceptedHeads);

  const offlineBucketCounts = collectOfflineBucketCounts({
    specs: headSpecs,
    facet,
    queryClient,
    scope,
    isHeadDenied,
  });

  return finalizeTogetherLabelSectionsModel(
    {
      groupRef,
      facet,
      labelSources,
      invalidation,
      answeredSources,
      sourcesCount: sources.length,
      evaluated,
      offlineBucketCounts,
      headQueries,
    },
    locale
  );
}
