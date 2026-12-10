/**
 * `list` block renderer (`_dx.md` §Block catalog (v1)).
 * Flat hairline groups with fold/unfold toggles, `NumberTicker` counts, nested children,
 * expandable row details, session-bound rows, group-level loading skeletons, and error Retry.
 */
import { AlertCircle, ChevronRight, ListChecks, RotateCcw } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Empty, Eyebrow, Skeleton, cn } from "@compozy/ui";

import { NumberTicker } from "../number-ticker";
import type { CatalogAction, CatalogListGroup } from "./catalog-types";
import { ListRow } from "./list-row";

export interface ListBlockProps {
  groups: readonly CatalogListGroup[];
  loading?: boolean;
  error?: string;
  onRunAction?: (action: CatalogAction) => void;
}

function initialOpenDetails(groups: readonly CatalogListGroup[]): Record<string, boolean> {
  const map: Record<string, boolean> = {};
  for (const group of groups) {
    for (const row of group.rows) {
      if (row.defaultDetailOpen) map[row.id] = true;
    }
  }
  return map;
}

function initialFoldedGroups(groups: readonly CatalogListGroup[]): Record<string, boolean> {
  const map: Record<string, boolean> = {};
  for (const group of groups) {
    map[group.id] = group.collapsed;
  }
  return map;
}

function GroupLoadingSkeleton() {
  return (
    <div aria-busy="true" className="flex flex-col gap-1.5 py-1.5">
      <div className="flex h-11 items-center gap-2.5 px-2">
        <Skeleton className="size-6 rounded-md" />
        <div className="flex flex-1 flex-col gap-1.5">
          <Skeleton className="h-3.5 w-40" />
          <Skeleton className="h-2.5 w-28" />
        </div>
      </div>
      <div className="flex h-11 items-center gap-2.5 px-2">
        <Skeleton className="size-6 rounded-md" />
        <div className="flex flex-1 flex-col gap-1.5">
          <Skeleton className="h-3.5 w-36" />
          <Skeleton className="h-2.5 w-24" />
        </div>
      </div>
    </div>
  );
}

export function ListBlock({
  groups,
  loading = false,
  error: initialError,
  onRunAction,
}: ListBlockProps) {
  const [folded, setFolded] = useState<Record<string, boolean>>(() => initialFoldedGroups(groups));
  const [openDetails, setOpenDetails] = useState<Record<string, boolean>>(() =>
    initialOpenDetails(groups)
  );
  const [recoveredGroups, setRecoveredGroups] = useState<Record<string, boolean>>({});
  const [blockRecovered, setBlockRecovered] = useState(false);

  const toggleGroup = (id: string) => setFolded(prev => ({ ...prev, [id]: !prev[id] }));
  const toggleDetail = (rowId: string) =>
    setOpenDetails(prev => ({ ...prev, [rowId]: !prev[rowId] }));

  if (loading) {
    return (
      <div className="flex flex-col gap-2" data-slot="catalog-list-block">
        <GroupLoadingSkeleton />
      </div>
    );
  }

  if (initialError && !blockRecovered) {
    return (
      <div
        className="flex items-center justify-between gap-2 rounded-md border border-line bg-destructive-tint px-3 py-2.5 text-meta text-destructive"
        data-slot="catalog-list-block"
        role="alert"
      >
        <span className="flex min-w-0 items-center gap-2">
          <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
          <span className="min-w-0 flex-1">{initialError}</span>
        </span>
        <Button onClick={() => setBlockRecovered(true)} size="xs" type="button" variant="secondary">
          <RotateCcw aria-hidden="true" className="size-3" />
          Retry
        </Button>
      </div>
    );
  }

  if (groups.length === 0) {
    return (
      <Empty
        description="Checks will appear here as soon as the run starts."
        framed
        icon={ListChecks}
        size="compact"
        title="No items yet"
      />
    );
  }

  return (
    <div className="flex min-w-0 flex-col gap-2" data-slot="catalog-list-block">
      {groups.map(group => {
        const isFolded = Boolean(folded[group.id]);
        const isRecovered = Boolean(recoveredGroups[group.id]);
        const hasGroupError = Boolean(group.error) && !isRecovered;
        const displayCount = isRecovered ? group.rows.length : group.count;

        return (
          <section
            className="flex min-w-0 flex-col border-t border-line-soft pt-2 first:border-t-0 first:pt-0"
            data-group-id={group.id}
            key={group.id}
          >
            {group.hideHeader ? null : (
              <button
                aria-expanded={!isFolded}
                className="group flex h-7 w-full items-center gap-1.5 rounded-sm px-1 text-left outline-none focus-visible:shadow-focus-ring"
                onClick={() => toggleGroup(group.id)}
                type="button"
              >
                <ChevronRight
                  aria-hidden="true"
                  className={cn(
                    "size-3.5 shrink-0 text-subtle transition-transform duration-fast ease-out motion-reduce:transition-none",
                    !isFolded && "rotate-90"
                  )}
                />
                <Eyebrow className="text-muted-foreground group-hover:text-fg">
                  {group.title}
                </Eyebrow>
                <span className="ml-auto text-micro text-subtle tabular-nums">
                  <NumberTicker value={displayCount} />
                </span>
              </button>
            )}

            {!isFolded ? (
              group.loading && !isRecovered ? (
                <GroupLoadingSkeleton />
              ) : hasGroupError ? (
                <div
                  className="mt-0.5 flex items-center justify-between gap-2 border-b border-line py-1.5 text-meta text-destructive"
                  role="alert"
                >
                  <span className="flex min-w-0 items-center gap-2">
                    <AlertCircle aria-hidden="true" className="size-3.5 shrink-0" />
                    <span className="min-w-0 flex-1">{group.error}</span>
                  </span>
                  <Button
                    onClick={() => setRecoveredGroups(prev => ({ ...prev, [group.id]: true }))}
                    size="xs"
                    type="button"
                    variant="secondary"
                  >
                    <RotateCcw aria-hidden="true" className="size-3" />
                    Retry
                  </Button>
                </div>
              ) : (
                <div className="mt-0.5 flex min-w-0 flex-col gap-0.5">
                  {group.rows.map(row => (
                    <ListRow
                      detailOpen={Boolean(openDetails[row.id])}
                      key={row.id}
                      onRunAction={onRunAction}
                      onToggleDetail={toggleDetail}
                      row={row}
                    />
                  ))}
                </div>
              )
            ) : null}
          </section>
        );
      })}
    </div>
  );
}
