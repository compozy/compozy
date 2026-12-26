import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import {
  Skeleton,
  SkeletonRegion,
  SkeletonText,
  TreeBranch,
  TreeBranchNode,
  cn,
} from "@compozy/ui";

import { SESSION_LIST_TOOLBAR_CLASS } from "../../lib/session-list-bar-class";
import { SESSION_SIDEBAR_MIN_WIDTH } from "../../lib/session-sidebar-width";
import {
  SESSION_BRANCH_FRAME,
  SESSION_BRANCH_NODE_FRAME,
  SESSION_ROW_END_SLOT_FRAME,
  SESSION_ROW_FRAME,
  SESSION_ROW_DETAILS_FRAME,
  SESSION_ROW_LOCATION_FRAME,
  SESSION_ROW_TARGET_FRAME,
  SESSION_ROW_TRAILING_FRAME,
  SESSION_ROW_WHO_FRAME,
  SUBAGENT_ROW_FRAME,
} from "./session-list-row-frame";

// Content-shaped placeholders for the sessions rail. A row repeats the live row's frame
// (`session-list-row-frame`) with `SkeletonText` where the title, the time and the agent go, so
// it is exactly as tall as a real row. Every shape is presentational: whoever renders a list
// of them wraps the area in the one `SkeletonRegion` that carries the loading semantics.

/** The scrolling body of the rail, without its scroll: placeholders end where the rail does. */
const SESSION_LIST_BODY_FRAME = "flex min-h-0 flex-1 flex-col gap-1 overflow-hidden px-2";

const TITLE_WIDTHS = ["w-40", "w-28", "w-36", "w-48", "w-32"] as const;
const AGENT_WIDTHS = ["w-16", "w-20", "w-12", "w-24"] as const;
/** Placeholders have no identity, so a row's position is its key and what its widths vary by. */
const ROW_POSITIONS = [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11] as const;

function pick<T>(widths: readonly T[], position: number): T {
  return widths[position % widths.length];
}

/** A placeholder for a title, location and runtime. A branch shares the location or runtime line. */
function SessionRowSkeleton({
  position,
  branch = false,
  showLocation = false,
}: {
  position: number;
  branch?: boolean;
  showLocation?: boolean;
}) {
  const count = branch ? (
    <span
      className={cn(SESSION_ROW_TRAILING_FRAME, !showLocation && "@max-[224px]/row:order-first")}
    >
      <Skeleton className="h-5 w-10 rounded-pill" />
    </span>
  ) : null;
  return (
    <div aria-hidden="true" data-slot="session-list-row-skeleton" className={SESSION_ROW_FRAME}>
      <span className={SESSION_ROW_TARGET_FRAME}>
        <span className="grid size-4 shrink-0 place-items-center">
          <Skeleton className="size-2.5 rounded-full" />
        </span>
        <SkeletonText className={pick(TITLE_WIDTHS, position)} />
      </span>
      <span className={SESSION_ROW_END_SLOT_FRAME}>
        <span className="text-eyebrow">
          <SkeletonText className="w-6" />
        </span>
      </span>
      <span className={cn(SESSION_ROW_DETAILS_FRAME, "flex flex-col")}>
        {showLocation ? (
          <span className="flex items-center gap-2">
            <span className={SESSION_ROW_LOCATION_FRAME}>
              <Skeleton className="size-4 shrink-0 rounded-xs" />
              <SkeletonText className={pick(AGENT_WIDTHS, position + 1)} />
            </span>
            {count}
          </span>
        ) : null}
        <span
          className={cn(
            "flex min-w-0",
            branch && !showLocation && "@max-[224px]/row:flex-col @max-[224px]/row:gap-1"
          )}
        >
          <span className={SESSION_ROW_WHO_FRAME}>
            <Skeleton className="size-4 shrink-0 rounded-xs" />
            <SkeletonText className={pick(AGENT_WIDTHS, position)} />
          </span>
          {!showLocation ? count : null}
        </span>
      </span>
    </div>
  );
}

/** `count` placeholder rows. Siblings, so put them where the live rows go. */
function SessionRowsSkeleton({
  count = 3,
  offset = 0,
  showLocation,
}: {
  count?: number;
  offset?: number;
  showLocation?: boolean;
}) {
  return ROW_POSITIONS.slice(offset, offset + count).map(position => (
    <SessionRowSkeleton key={position} position={position} showLocation={showLocation} />
  ));
}

/**
 * The flat list while its first page loads: a root, a root with two child sessions hanging off
 * its rail by the live tree elbows, then more roots, enough to fill the rail.
 */
function SessionThreadsSkeleton({ showLocation }: { showLocation?: boolean }) {
  return (
    <>
      <SessionRowsSkeleton count={2} showLocation={showLocation} />
      <SessionRowSkeleton position={2} branch showLocation={showLocation} />
      {/* The live elbows are borders, not blocks: the rail rides one reveal so they do not appear alone. */}
      <TreeBranch
        aria-hidden="true"
        className={cn(SESSION_BRANCH_FRAME, "animate-skeleton-reveal")}
      >
        <TreeBranchNode className={SESSION_BRANCH_NODE_FRAME}>
          <SessionRowSkeleton position={3} />
        </TreeBranchNode>
        <TreeBranchNode className={SESSION_BRANCH_NODE_FRAME}>
          <SessionRowSkeleton position={4} />
        </TreeBranchNode>
      </TreeBranch>
      <SessionRowsSkeleton count={6} offset={5} showLocation={showLocation} />
    </>
  );
}

/** The list body while the catalog loads: the one status region, in the body's own frame. */
export function SessionListSkeleton({
  className,
  showLocation,
}: {
  className?: string;
  showLocation?: boolean;
}) {
  const locale = useLocale();

  return (
    <SkeletonRegion
      label={m.session_sidebar_loading_sessions({}, { locale })}
      data-testid="session-list-skeleton"
      className={cn(SESSION_LIST_BODY_FRAME, className)}
    >
      <SessionThreadsSkeleton showLocation={showLocation} />
    </SkeletonRegion>
  );
}

/** A group header at rest: chevron, name and count, with the group's own create control. */
function SessionGroupHeaderSkeleton({ position }: { position: number }) {
  return (
    <div aria-hidden="true" className="flex min-h-7 min-w-0 items-center gap-1">
      <div className="flex min-h-7 min-w-0 flex-1 items-center gap-2 rounded-sm px-2 py-1">
        <Skeleton className="size-3 shrink-0 rounded-xs" />
        <span className="flex min-w-0 flex-1 items-center text-small-body">
          <SkeletonText className={pick(TITLE_WIDTHS, position + 1)} />
        </span>
        <span className="text-eyebrow">
          <SkeletonText className="w-4" />
        </span>
      </div>
      <Skeleton className="size-button-icon-xs shrink-0 rounded-sm" />
    </div>
  );
}

/** A group's rows while its page loads, under the group's own header, which is already real. */
export function SessionGroupRowsSkeleton() {
  const locale = useLocale();

  return (
    <SkeletonRegion
      label={m.session_sidebar_loading_sessions({}, { locale })}
      data-testid="session-list-group-skeleton"
      className="flex flex-col gap-1 pl-2.5"
    >
      <SessionRowsSkeleton count={3} />
    </SkeletonRegion>
  );
}

/** The groups themselves while their facets load: headers, each with its first rows. */
export function SessionGroupsSkeleton() {
  const locale = useLocale();

  return (
    <SkeletonRegion
      label={m.session_sidebar_loading_sessions({}, { locale })}
      data-testid="session-list-groups-skeleton"
      className="flex flex-col gap-1"
    >
      <SessionGroupHeaderSkeleton position={0} />
      <div className="flex flex-col gap-1 pl-2.5">
        <SessionRowsSkeleton count={3} />
      </div>
      <SessionGroupHeaderSkeleton position={2} />
      <div className="flex flex-col gap-1 pl-2.5">
        <SessionRowsSkeleton count={2} offset={3} />
      </div>
    </SkeletonRegion>
  );
}

/** A subagent row on its parent's rail at rest: the live row's frame with a status mark, title and trail. */
function SessionSubagentRowSkeleton({ position }: { position: number }) {
  return (
    <TreeBranchNode aria-hidden="true" className={SESSION_BRANCH_NODE_FRAME}>
      <div className={SUBAGENT_ROW_FRAME}>
        <span className="flex h-5 items-center justify-center self-start">
          <Skeleton className="size-2 rounded-full" />
        </span>
        <span className="flex min-w-0 flex-col gap-1">
          <SkeletonText className={cn("leading-5", pick(TITLE_WIDTHS, position))} />
          <span className="flex min-w-0 items-center gap-1.5 text-eyebrow">
            <Skeleton className="size-4 shrink-0 rounded-xs" />
            <SkeletonText className={pick(AGENT_WIDTHS, position)} />
          </span>
        </span>
        <span className="self-start text-eyebrow leading-5">
          <SkeletonText className="w-6" />
        </span>
      </div>
    </TreeBranchNode>
  );
}

/** `count` subagent rows on their parent's rail while its list loads, under one status region. */
export function SessionSubagentRowsSkeleton({ count }: { count: number }) {
  const locale = useLocale();

  return (
    <SkeletonRegion label={m.session_sidebar_loading_subagents({}, { locale })}>
      {ROW_POSITIONS.slice(0, count).map(position => (
        <SessionSubagentRowSkeleton key={position} position={position} />
      ))}
    </SkeletonRegion>
  );
}

/**
 * The sessions rail of a window whose session has not loaded: the rail's own shell, toolbar
 * strip and filter at their real heights, over placeholder rows. Static on purpose (no queries),
 * so a restored desktop of hidden session windows stays cheap while each one loads. Rendered
 * inside the window's one status region.
 */
export function SessionSidebarSkeleton() {
  return (
    <aside
      aria-hidden="true"
      data-testid="session-sidebar-skeleton"
      className="flex h-full w-full flex-col overflow-hidden bg-sunken"
    >
      <div
        className="@container/sessions flex h-full w-full flex-col pt-1.5"
        style={{ minWidth: SESSION_SIDEBAR_MIN_WIDTH }}
      >
        <div className="flex min-h-0 flex-1 flex-col">
          <div className={SESSION_LIST_TOOLBAR_CLASS}>
            {ROW_POSITIONS.slice(0, 8).map(index => (
              <Skeleton
                key={index}
                className={cn(
                  "size-button-icon-sm shrink-0 rounded-md @max-[225px]/sessions:size-6",
                  index === 4 && "ms-auto"
                )}
              />
            ))}
          </div>
          <div className="px-3 pb-1.5">
            <Skeleton className="h-search w-full rounded-md" />
          </div>
          <div className={SESSION_LIST_BODY_FRAME}>
            <SessionThreadsSkeleton />
          </div>
        </div>
      </div>
    </aside>
  );
}
