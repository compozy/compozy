/**
 * Generic S3 block-level and skeleton surfaces:
 * - `HostPanelOpeningSkeleton`: delayed-reveal skeleton matching the loaded `SwarmHeader`
 *   vertical geometry, `PanelFrame` tab bar height, and Overview body shape (one attention
 *   card, one activity chart row, two group progress rows).
 * - `HostUnsupportedBlock`: quiet placeholder for an unknown block without fallback.
 * - `HostInvalidBlock`: matching quiet dashed placeholder with destructive tone on the
 *   leading glyph only, validation details disclosure, and Retry.
 */
import {
  Blocks,
  ChevronRight,
  RotateCcw,
  TriangleAlert,
  type LucideIcon,
} from "@compozy/ui/icons";

import { Button, MonoId, Skeleton, SkeletonRegion, SkeletonText } from "@compozy/ui";

import { PanelFrame } from "../panel-frame";

const SKELETON_AVATARS = ["a1", "a2", "a3", "a4", "a5", "a6", "a7"] as const;
const SKELETON_TABS = [
  { id: "t1", width: "w-14" },
  { id: "t2", width: "w-16" },
  { id: "t3", width: "w-16" },
  { id: "t4", width: "w-12" },
  { id: "t5", width: "w-14" },
] as const;
const SKELETON_GROUPS = [
  { id: "g1", titleWidth: "w-16", fillWidth: "w-2/5" },
  { id: "g2", titleWidth: "w-14", fillWidth: "w-1/2" },
] as const;

export function HostPanelOpeningSkeleton({
  panelTitle,
  panelIcon: PanelIcon,
  onClose,
}: {
  panelTitle: string;
  panelIcon: LucideIcon;
  onClose?: () => void;
}) {
  return (
    <PanelFrame
      icon={<PanelIcon aria-hidden="true" className="size-4" />}
      onClose={onClose}
      scrollBody={false}
      title={panelTitle}
    >
      <SkeletonRegion
        className="flex min-h-0 flex-1 flex-col overflow-hidden"
        label={`Opening ${panelTitle} panel`}
      >
        {/* Matches `SwarmHeader` full density: `gap-1.5 px-4 py-2.5` with h-7, h-4.5, h-6, min-h-6. */}
        <div className="flex shrink-0 flex-col gap-1.5 border-b border-line px-4 py-2.5">
          <div className="flex h-7 items-center justify-between gap-2">
            <div className="flex min-w-0 flex-1 items-center gap-2">
              <SkeletonText className="w-36 text-item-title" />
              <SkeletonText className="w-20 text-micro" />
            </div>
            <div className="flex shrink-0 items-center gap-1">
              <Skeleton className="size-6 rounded-sm" />
              <Skeleton className="size-6 rounded-sm" />
              <Skeleton className="size-6 rounded-sm" />
            </div>
          </div>
          <div className="flex h-4.5 items-center">
            <SkeletonText className="w-4/5 text-small-body" />
          </div>
          <div className="flex h-6 items-center justify-between gap-3">
            <div className="flex items-center gap-1.5">
              {SKELETON_AVATARS.map(id => (
                <Skeleton className="size-5 rounded-full" key={id} />
              ))}
            </div>
            <div className="flex items-center gap-2">
              <SkeletonText className="w-16 text-micro" />
              <Skeleton className="h-1.5 w-18 rounded-pill" />
            </div>
          </div>
          <div className="flex min-h-6 items-center gap-3">
            <SkeletonText className="w-18 text-micro" />
            <SkeletonText className="w-16 text-micro" />
            <SkeletonText className="w-16 text-micro" />
            <SkeletonText className="w-20 text-micro" />
          </div>
        </div>

        {/* Matches `PanelFrame` `LaneTabs` row height (`h-tabs-list`) and padding (`px-2.5`). */}
        <div className="flex h-tabs-list shrink-0 items-center gap-3 border-b border-line px-4">
          {SKELETON_TABS.map((item, idx) => (
            <div className="relative flex h-full items-center" key={item.id}>
              <SkeletonText className={`${item.width} text-body`} />
              {idx === 0 ? (
                <span className="absolute inset-x-0 bottom-0 h-tab-underline bg-line-strong" />
              ) : null}
            </div>
          ))}
        </div>

        {/* Matches Overview body shape: 1 attention card, 1 activity line chart, 2 group rows. */}
        <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-hidden px-4 py-4">
          <div className="flex flex-col gap-2">
            <SkeletonText className="w-22 text-eyebrow" />
            <div className="flex items-start gap-2.5 rounded-lg border border-line bg-canvas-soft p-3.5">
              <Skeleton className="mt-1 size-2 shrink-0 rounded-full" />
              <Skeleton className="mt-0.5 size-5 shrink-0 rounded-full" />
              <div className="flex min-w-0 flex-1 flex-col gap-1.5">
                <SkeletonText className="w-5/6 text-small-body" />
                <SkeletonText className="w-2/5 text-micro" />
              </div>
            </div>
          </div>

          <div className="flex flex-col gap-2">
            <div className="flex items-center justify-between gap-2">
              <SkeletonText className="w-18 text-eyebrow" />
              <SkeletonText className="w-14 text-micro" />
            </div>
            <div className="flex h-12 items-center gap-2 px-1">
              <Skeleton className="h-px flex-1" />
              <Skeleton className="size-2 rounded-full" />
              <Skeleton className="h-px flex-1" />
              <Skeleton className="size-2 rounded-full" />
              <Skeleton className="h-px flex-1" />
              <Skeleton className="size-2 rounded-full" />
              <Skeleton className="h-px w-8" />
            </div>
          </div>

          <div className="flex flex-col gap-3">
            <div className="flex items-center justify-between gap-2">
              <SkeletonText className="w-22 text-eyebrow" />
              <SkeletonText className="w-20 text-micro" />
            </div>
            {SKELETON_GROUPS.map(group => (
              <div className="flex flex-col gap-1.5" key={group.id}>
                <div className="flex items-center justify-between gap-2">
                  <SkeletonText className={`${group.titleWidth} text-small-body`} />
                  <SkeletonText className="w-18 text-micro" />
                </div>
                <div className="h-1.5 w-full overflow-hidden rounded-pill bg-surface-2">
                  <Skeleton className={`h-full ${group.fillWidth} rounded-pill`} />
                </div>
              </div>
            ))}
          </div>
        </div>
      </SkeletonRegion>
    </PanelFrame>
  );
}

export function HostUnsupportedBlock({
  blockType,
  extensionName,
}: {
  blockType: string;
  extensionName: string;
}) {
  return (
    <div
      className="flex items-start gap-3 rounded-md border border-dashed border-line-strong bg-sunken px-3.5 py-3"
      data-slot="host-unsupported-block"
      data-testid="host-unsupported-block"
      role="status"
    >
      <span
        aria-hidden="true"
        className="mt-0.5 grid size-7 shrink-0 place-items-center rounded-md bg-surface-2 text-subtle"
      >
        <Blocks className="size-3.5" />
      </span>
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <p className="m-0 text-small-body font-medium text-fg">Block not supported</p>
        <p className="m-0 text-micro leading-relaxed text-muted-foreground">
          This host does not support <MonoId value={blockType} /> from{" "}
          <span className="font-medium text-fg-2">{extensionName}</span>, and no fallback block was
          provided.
        </p>
      </div>
    </div>
  );
}

export function HostInvalidBlock({
  blockType,
  fieldPath,
  expected,
  received,
  onRetry,
}: {
  blockType: string;
  fieldPath: string;
  expected: string;
  received: string;
  onRetry?: () => void;
}) {
  return (
    <div
      className="flex flex-col gap-2 rounded-md border border-dashed border-line-strong bg-sunken px-3.5 py-3"
      data-slot="host-invalid-block"
      data-testid="host-invalid-block"
      role="alert"
    >
      <div className="flex items-start gap-3">
        <span
          aria-hidden="true"
          className="mt-0.5 grid size-7 shrink-0 place-items-center rounded-md bg-surface-2 text-destructive"
        >
          <TriangleAlert className="size-3.5" />
        </span>
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <p className="m-0 text-small-body font-medium text-fg">Could not display block</p>
          <p className="m-0 text-micro leading-relaxed text-muted-foreground">
            The extension sent invalid data for <MonoId value={blockType} />. Expected {expected}{" "}
            at <MonoId value={fieldPath} />, received <MonoId value={received} />. Other blocks in
            this panel are unaffected.
          </p>
        </div>
        {onRetry ? (
          <Button
            className="shrink-0"
            data-testid="host-invalid-block-retry"
            onClick={onRetry}
            size="xs"
            type="button"
            variant="outline"
          >
            <RotateCcw aria-hidden="true" className="size-3" />
            Retry
          </Button>
        ) : null}
      </div>
      <details className="group pl-10 text-left">
        <summary className="inline-flex cursor-pointer list-none items-center gap-1 rounded-xs text-micro text-muted-foreground outline-none hover:text-fg focus-visible:shadow-focus-ring [&::-webkit-details-marker]:hidden">
          <ChevronRight
            aria-hidden="true"
            className="size-3 shrink-0 transition-transform duration-fast ease-out group-open:rotate-90"
          />
          Validation details
        </summary>
        <div className="mt-1.5 rounded-sm border border-line bg-code-bg px-2.5 py-1.5 font-mono text-badge leading-relaxed text-subtle">
          block: {blockType} · path: {fieldPath} · expected: {expected} · got: {received}
        </div>
      </details>
    </div>
  );
}
