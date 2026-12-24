import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { QueryClientContext } from "@tanstack/react-query";
import { Ban } from "@compozy/ui/icons";
import { useContext } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import type { useLabeledCatalogGateStore } from "../../hooks/use-labeled-catalog-gate";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import type { SharedLabelFacet } from "../../lib/session-labels-model";
import type { SessionLabelRef, SessionLabelSourceCatalog } from "../../lib/session-labels-types";
import { buildOfflineGroupedLabelBuckets } from "../../lib/session-list-label-buckets";
import { resolveConsumedOfflineHeadHash } from "../../lib/session-list-label-sections-helpers";
import { readCachedOfflineLabelMatchesForComputer } from "../../lib/session-offline-catalog";
import type { SessionListFilters } from "../../types";
import type { SessionListSingleBodyProps } from "./session-list-body";
import { SessionListComputerNote } from "./session-list-computer-note";
import { OfflineLabelSectionList } from "./session-list-label-section-frame";

export interface SingleProfileOfflineBodyProps {
  props: SessionListSingleBodyProps;
  dataScope: DataScope | null;
  computerId: ComputerId;
  profileId: string;
  sk: string;
  sourceCatalog: SessionLabelSourceCatalog;
  headScoped: SessionListFilters;
  gateStore: ReturnType<typeof useLabeledCatalogGateStore>;
  groupRef: SessionLabelRef;
  groupTitle: string;
  labelSources: SessionLabelSourcesModel;
  facet: SharedLabelFacet | undefined;
  containerClass: string;
}

export function SingleProfileOfflineBody(input: SingleProfileOfflineBodyProps) {
  const locale = useLocale();

  const {
    props,
    dataScope,
    computerId,
    profileId,
    sk,
    sourceCatalog,
    headScoped,
    gateStore,
    groupRef,
    groupTitle,
    labelSources,
    facet,
    containerClass,
  } = input;
  const { view, pinnedSection, testIdPrefix } = props;
  const queryClient = useContext(QueryClientContext);
  // `#824`: check offline denial against the exact head query hash consumed when online
  // (7-segment infinite hash when `view.catalog` owns the head; 8-segment first-page otherwise).
  const consumedHeadHash = resolveConsumedOfflineHeadHash(view, headScoped, computerId);
  if (gateStore?.isHeadQueryDenied(headScoped, computerId, profileId, consumedHeadHash)) {
    return (
      <div className={containerClass}>
        {pinnedSection}
        <SessionListComputerNote
          icon={Ban}
          testId={`${testIdPrefix}-label-groups-denied`}
          tone="warning"
        >
          {m.session_sidebar_access_to_sessions_in({}, { locale })} {sourceCatalog.profileName}{" "}
          {m.session_sidebar_was_denied({}, { locale })}
        </SessionListComputerNote>
        {props.searchAll}
      </div>
    );
  }
  const matched = readCachedOfflineLabelMatchesForComputer({
    queryClient,
    computerId,
    scope: dataScope,
    matchedWorkspaceIds: view.matchedWorkspaceIds,
    baseFilters: view.groupFilters,
    labelView: view.labelView,
    labelSources,
    mode: "list",
  });
  const offlineBuckets = buildOfflineGroupedLabelBuckets(
    {
      computerFacet: facet,
      fallbackFacet: facet,
      groupRef,
      byProfile: matched.byProfile.filter(entry => entry.sourceKey === sk),
    },
    locale
  );
  return (
    <OfflineLabelSectionList
      offlineBuckets={offlineBuckets}
      groupRef={groupRef}
      groupTitle={groupTitle}
      containerClass={containerClass}
      facet={facet}
      props={props}
    />
  );
}
