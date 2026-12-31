import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { Skeleton, SkeletonRegion, SkeletonText, cn } from "@compozy/ui";

// How many sign-ins there are is unknown until the envelope arrives; four rows are what a profile
// with its usual set of providers shows.
const ROWS = [
  { id: "first", name: "w-40" },
  { id: "second", name: "w-32" },
  { id: "third", name: "w-44" },
  { id: "fourth", name: "w-36" },
] as const;
const TAB_WIDTHS = ["w-10", "w-18", "w-24", "w-16"] as const;

/**
 * The tabs and rows before the envelope arrives, in the live row's own size. Hidden from assistive
 * technology inside the one status region of the area, so the popover and the Usage window hold the
 * place the rows will take.
 */
export function ProviderUsageRowsSkeleton({
  wide = false,
  className,
}: {
  /** The Usage window: the rows take one of the two columns when it has the room. */
  wide?: boolean;
  className?: string;
}) {
  const locale = useLocale();
  return (
    <SkeletonRegion
      className={cn("min-h-0 flex-1 pt-3", wide && "@4xl/usage:max-w-1/2", className)}
      data-testid="provider-usage-loading"
      label={m.web_core_loading_provider_usage({}, { locale })}
    >
      <div aria-hidden="true" className="flex gap-4 border-b border-line px-4 pb-3">
        {TAB_WIDTHS.map(width => (
          <Skeleton className={cn("h-4", width)} key={width} />
        ))}
      </div>
      <ul aria-hidden="true">
        {ROWS.map(({ id, name }) => (
          <li className="flex items-center gap-3 px-4 py-3" key={id}>
            <Skeleton className="size-5.5 shrink-0 rounded-pill" />
            <span className="flex min-w-0 flex-1 flex-col gap-0.5">
              <SkeletonText className={cn("max-w-full text-body", name)} />
              <SkeletonText className="w-20 text-meta" />
            </span>
            <Skeleton className="h-3.5 w-34 shrink-0 @max-[26rem]/usage:w-24" />
          </li>
        ))}
      </ul>
    </SkeletonRegion>
  );
}

/**
 * The Usage panel before its first read or before its code: title, head actions, rows and foot,
 * each in the live panel's own size. Nothing in it is a control, and it reads no store or query,
 * so the menu bar popover and the Usage window can show it before the panel has loaded.
 */
export function ProviderUsagePanelSkeleton({
  title,
  wide = false,
  className,
}: {
  /** The real title, for a surface that takes its name from it. */
  title?: React.ReactNode;
  /** The Usage window: the rows take one of the two columns when it has the room. */
  wide?: boolean;
  className?: string;
}) {
  return (
    <div
      className={cn("@container/usage flex min-h-0 min-w-0 flex-col", className)}
      data-slot="provider-usage-panel-skeleton"
    >
      <div className="flex min-h-12 shrink-0 items-center gap-1 px-4 pt-2 pb-1">
        <span className="min-w-0 flex-1">
          {title ?? <SkeletonText aria-hidden="true" className="w-12 text-item-title" />}
        </span>
        <Skeleton aria-hidden="true" className="size-button-icon-sm shrink-0 rounded-pill" />
        <Skeleton aria-hidden="true" className="size-button-icon-sm shrink-0 rounded-pill" />
      </div>
      <ProviderUsageRowsSkeleton wide={wide} />
      <div
        aria-hidden="true"
        className="flex min-h-11 shrink-0 items-center border-t border-line ps-4 pe-2"
      >
        <SkeletonText className="w-28 text-meta" />
      </div>
    </div>
  );
}
