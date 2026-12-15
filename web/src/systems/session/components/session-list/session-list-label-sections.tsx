import { ChevronDown, ChevronRight } from "@compozy/ui/icons";
import { Button, Pill, cn } from "@compozy/ui";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { useProfileReadScope } from "@/systems/profiles";
import { useActiveWorkspace } from "@/systems/workspace";

import { useSessionCatalog } from "../../hooks/use-session-catalog";
import { useSessionListContextThreads } from "../../hooks/use-subagent-context-sessions";
import {
  findFacetByGroupRef,
  formatSharedGroupTitle,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "../../lib/session-labels-model";
import type { SessionLabelBucket, SessionLabelRef } from "../../lib/session-labels-types";
import { sessionLabelFoldKey } from "../../lib/session-labels-view-state";
import { SessionListBadgeContext } from "../../lib/session-list-row-badge";
import { SessionListCatalogNavigation } from "./session-list-controls";
import { SessionListSkeleton } from "./session-list-skeleton";
import { SessionListThreadList } from "./session-list-thread-list";
import type { SessionListSingleBodyProps } from "./session-list-body";

interface LabelBucketSpec {
  key: string;
  bucketId: string | null;
  name: string;
  color: string | null;
  archived: boolean;
  count: number;
}

function resolveLabelBuckets(
  facet: SharedLabelFacet,
  sourceKey: string,
  serverBuckets: readonly SessionLabelBucket[] | undefined
): LabelBucketSpec[] {
  const counts = new Map<string, number>();
  const archivedFromServer = new Map<string, NonNullable<SessionLabelBucket["archived_label"]>>();
  for (const bucket of serverBuckets ?? []) {
    counts.set(bucket.label_id ?? "__none__", bucket.total);
    if (bucket.label_id && bucket.archived_label) {
      archivedFromServer.set(bucket.label_id, bucket.archived_label);
    }
  }
  const hasServerCounts = serverBuckets !== undefined;
  const seen = new Set<string>();
  const result: LabelBucketSpec[] = [];

  for (const choice of facet.options) {
    const local = choice.bySource.get(sourceKey);
    if (!local) continue;
    const count = counts.get(local.label.id) ?? 0;
    // List hides empty label sections; archived buckets appear only when used (`_uiux.md` §E).
    if (hasServerCounts && count === 0) continue;
    if (!hasServerCounts && choice.archived) continue;
    seen.add(local.label.id);
    result.push({
      key: local.label.id,
      bucketId: local.label.id,
      name: choice.label.name,
      color: choice.label.color,
      archived: choice.archived,
      count,
    });
  }

  for (const [id, archivedLabel] of archivedFromServer) {
    if (seen.has(id)) continue;
    const count = counts.get(id) ?? 0;
    if (count === 0) continue;
    result.push({
      key: id,
      bucketId: id,
      name: archivedLabel.name,
      color: archivedLabel.color,
      archived: true,
      count,
    });
  }

  const missingCount = counts.get("__none__") ?? 0;
  if (!hasServerCounts || missingCount > 0) {
    result.push({
      key: "__none__",
      bucketId: null,
      name: `No ${facet.group?.name ?? "label"}`,
      color: null,
      archived: false,
      count: missingCount,
    });
  }
  return result;
}

function SessionListLabelSection({
  bucket,
  groupRef,
  sourceGroupId,
  props,
}: {
  bucket: LabelBucketSpec;
  groupRef: SessionLabelRef;
  sourceGroupId: string | null;
  props: SessionListSingleBodyProps;
}) {
  const { view, testIdPrefix, readOnly = false } = props;
  const { dataScope } = useActiveWorkspace();
  const profile = useProfileReadScope();
  const foldKey = sessionLabelFoldKey("list", groupRef, bucket.bucketId);
  const collapsed = view.labelView?.folds[foldKey] === true;
  const computerId = view.computerId ?? LOCAL_COMPUTER_ID;

  const sectionFilters = {
    ...view.groupFilters,
    ...(sourceGroupId
      ? {
          label_group_by: sourceGroupId,
          label_bucket: bucket.bucketId === null ? "none" : bucket.bucketId,
        }
      : {}),
    label_view: "threads" as const,
  };

  const catalog = useSessionCatalog(dataScope, sectionFilters, !collapsed, {
    facets: false,
    lens: profile.params,
    computerId,
    matchedWorkspaceIds: view.matchedWorkspaceIds,
  });

  const { threads } = useSessionListContextThreads(catalog.sessions, {
    search: view.search ?? "",
    shelf: view.shelf,
    filtering: view.filtering,
  });

  const ownerOf = view.aggregate ? view.ownerOf : undefined;
  const rowSelection = props.selection ?? props.bulk?.rowSelection;
  const displayCount = catalog.total ?? bucket.count;

  return (
    <section
      className="flex flex-col gap-0.5"
      data-testid={`${testIdPrefix}-label-section-${bucket.bucketId ?? "none"}`}
    >
      <button
        type="button"
        aria-expanded={!collapsed}
        onClick={() => view.toggleLabelFold?.(foldKey, false)}
        className={cn(
          "flex min-h-7 w-full items-center gap-1.5 rounded-md px-2 text-left text-eyebrow font-medium text-fg-2",
          "hover:bg-hover focus-visible:shadow-focus-ring focus-visible:outline-none"
        )}
      >
        {collapsed ? (
          <ChevronRight aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        ) : (
          <ChevronDown aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        )}
        {bucket.color ? <Pill.Dot color={bucket.color} /> : null}
        <span className="min-w-0 truncate">{bucket.name}</span>
        {bucket.archived ? <span className="text-micro text-subtle">Archived</span> : null}
        <span className="ml-auto shrink-0 tabular-nums text-subtle">{displayCount}</span>
      </button>

      {!collapsed ? (
        <div className="flex flex-col gap-0.5 pl-1">
          {catalog.loading ? (
            <SessionListSkeleton />
          ) : (
            <>
              <SessionListBadgeContext value={view.badgeOf}>
                <SessionListThreadList
                  threads={threads}
                  collapsedThreads={props.collapsedThreads}
                  subagentThreads={props.subagentThreads}
                  currentSessionId={props.currentSessionId}
                  ownerOf={ownerOf}
                  onThreadBranchChange={props.onThreadBranchChange}
                  onSelectSession={session => {
                    if (!catalog.placeholder) props.onSelectSession(session);
                  }}
                  selection={readOnly ? undefined : rowSelection}
                  readOnly={readOnly}
                  sessionActions={props.sessionActions}
                  testIdPrefix={testIdPrefix}
                  emptyMessage={null}
                />
              </SessionListBadgeContext>
              <SessionListCatalogNavigation catalog={catalog} />
            </>
          )}
        </div>
      ) : null}
    </section>
  );
}

/**
 * Label-grouped Session List body (`_uiux.md` §E): renders populated sections for one Single group
 * in catalog/shared order (hiding empty List sections, `No {group}` last), preserving Pinned above.
 */
export function SessionListLabelSectionsBody(props: SessionListSingleBodyProps) {
  const { view, pinnedSection, embedded = false, testIdPrefix } = props;
  const groupRef = view.labelView?.groupBy ?? null;
  const labelSources = view.labelSources;

  if (!groupRef || !labelSources) return null;

  const invalidation = labelSources.confirmedGroupInvalidation(groupRef, true);
  if (invalidation.invalid) {
    return (
      <div
        className={
          embedded
            ? "flex flex-col gap-2"
            : "flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto scroll-pt-10 px-2"
        }
      >
        {pinnedSection}
        <div
          role="status"
          data-testid={`${testIdPrefix}-label-group-invalid`}
          className="flex items-center justify-between gap-2 rounded-md border border-line bg-surface-2 px-3 py-2 text-eyebrow text-fg-2"
        >
          <span>
            {invalidation.reason ?? "This label group is no longer available for grouping."}
          </span>
          <Button
            size="xs"
            variant="outline"
            onClick={() => view.setLabelView?.({ ...view.labelView!, groupBy: null })}
          >
            Restore grouping
          </Button>
        </div>
      </div>
    );
  }

  const facet = findFacetByGroupRef(labelSources.facets, groupRef);
  const computerId = view.computerId ?? LOCAL_COMPUTER_ID;
  const profileId = groupRef.profileId || "default";
  const sk = sourceCatalogKey(computerId, profileId);
  const sourceGroupId = facet?.bySource.get(sk)?.group?.id ?? null;

  if (labelSources.isLoading && !facet) {
    return (
      <div
        className={
          embedded
            ? "flex flex-col gap-1"
            : "flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto scroll-pt-10 px-2"
        }
      >
        {pinnedSection}
        <SessionListSkeleton />
      </div>
    );
  }

  if (!facet || !facet.group) return null;
  const buckets = resolveLabelBuckets(facet, sk, view.catalog?.labelBuckets);
  const groupTitle = formatSharedGroupTitle(facet, labelSources.facets);

  return (
    <div
      className={
        embedded
          ? "flex flex-col gap-1"
          : "flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto scroll-pt-10 px-2"
      }
      data-session-list-scroll={embedded ? undefined : true}
      data-group-by={`label:${facet.group.name_key}`}
      aria-label={`Sessions grouped by ${groupTitle}`}
    >
      {pinnedSection}
      {buckets.length === 0 ? (
        <p className="px-3 py-8 text-center text-small-body text-muted-foreground">
          No matching sessions in {groupTitle}.
        </p>
      ) : (
        buckets.map(bucket => (
          <SessionListLabelSection
            key={bucket.key}
            bucket={bucket}
            groupRef={groupRef}
            sourceGroupId={sourceGroupId}
            props={props}
          />
        ))
      )}
    </div>
  );
}
