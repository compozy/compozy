import type { ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import { useMultiProfileLabelCatalog } from "../../hooks/use-session-list-multi-profile-labels";
import type { SessionLabelRef } from "../../lib/session-labels-types";
import type { LabelBucketSpec } from "../../lib/session-list-label-buckets";
import { sessionListLabelFold } from "../../lib/session-list-label-sections-helpers";
import type { SessionListSingleBodyProps } from "./session-list-body";
import { SessionListLabelSectionFrame } from "./session-list-label-section-frame";

/** One label section across the computer's profiles; reads and pages its own bucket. */
export function MultiProfileLabelSection({
  bucket,
  sectionIndex,
  occurrenceKey,
  groupRef,
  dataScope,
  computerId,
  labelSources,
  props,
}: {
  bucket: LabelBucketSpec;
  sectionIndex: number;
  occurrenceKey: string | null;
  groupRef: SessionLabelRef;
  dataScope: DataScope | null;
  computerId: ComputerId;
  labelSources: SessionLabelSourcesModel;
  props: SessionListSingleBodyProps;
}) {
  const { view } = props;
  const { foldKey, collapsed } = sessionListLabelFold(view, groupRef, bucket.foldBucketId);

  const catalog = useMultiProfileLabelCatalog({
    scope: dataScope,
    computerId,
    matchedWorkspaceIds: view.matchedWorkspaceIds,
    baseFilters: view.groupFilters,
    sort: view.sort,
    shelf: view.shelf,
    labelView: view.labelView,
    labelSources,
    enabled: !collapsed,
    bucketIdBySource: bucket.bucketIdBySource,
    skipTotal: false,
  });

  return (
    <SessionListLabelSectionFrame
      bucket={bucket}
      sectionIndex={sectionIndex}
      occurrenceKey={occurrenceKey}
      foldKey={foldKey}
      collapsed={collapsed}
      catalog={catalog}
      healthyTotal={catalog.healthyTotal}
      partialTotal={catalog.partialTotal}
      failedProfiles={catalog.failedProfiles}
      deniedProfiles={catalog.deniedProfiles}
      unavailableSpecKeys={catalog.unavailableSpecKeys}
      props={props}
    />
  );
}
