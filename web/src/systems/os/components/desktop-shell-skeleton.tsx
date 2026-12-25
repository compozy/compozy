import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { Skeleton, SkeletonRegion } from "@compozy/ui";

const RAIL_SLOTS = [
  "sessions",
  "desktops",
  "terminal",
  "browser",
  "agents",
  "loops",
  "automations",
];

/**
 * The desktop while the app route still resolves identity and workspaces: the same grid, menubar
 * row, rail column and inset desk panel as `DesktopShell`, so the real chrome lands in place
 * instead of replacing a blank page. Static and query-free; it renders before any store exists.
 */
export function DesktopShellSkeleton() {
  const locale = useLocale();
  return (
    <SkeletonRegion
      label={m.shell_loading_compozy_os({}, { locale })}
      data-testid="os-desktop-loading"
      className="grid min-h-0 flex-1 grid-cols-[auto_minmax(0,1fr)] grid-rows-[auto_auto_minmax(0,1fr)_auto] overflow-hidden bg-rail"
    >
      <div
        aria-hidden="true"
        className="col-span-full flex h-menubar items-center gap-4 pl-3.25 pr-3.5"
      >
        <Skeleton className="size-5 rounded-md" />
        <Skeleton className="h-3 w-24" />
        <Skeleton className="hidden h-3 w-40 min-[960px]:block" />
        <Skeleton className="ms-auto h-4 w-24" />
      </div>
      <div
        aria-hidden="true"
        className="row-start-2 row-span-2 hidden min-h-0 w-rail flex-col items-center min-[960px]:flex"
      >
        <div className="flex min-h-0 flex-1 flex-col gap-1.5 overflow-hidden py-3.5">
          {RAIL_SLOTS.map(slot => (
            <DockPlaceholder key={slot} />
          ))}
        </div>
        <div className="flex shrink-0 flex-col gap-1.5 pt-2.5 pb-3.5">
          {["usage", "theme", "profile", "settings"].map(slot => (
            <DockPlaceholder key={slot} />
          ))}
        </div>
      </div>
      <div
        aria-hidden="true"
        className="col-span-full row-start-2 flex h-10 min-w-0 items-center ps-1.5 min-[960px]:col-start-2"
      >
        <Skeleton className="h-6.75 w-44 rounded-sm" />
      </div>
      <div
        aria-hidden="true"
        className="col-span-full row-start-3 min-h-0 overflow-hidden border-t border-line bg-canvas min-[960px]:col-start-2 min-[960px]:rounded-tl-lg min-[960px]:border-l"
      />
      <div
        aria-hidden="true"
        className="col-span-full row-start-4 flex justify-between gap-1.5 overflow-hidden border-t border-line p-2 pb-[calc(0.5rem+env(safe-area-inset-bottom,0px))] min-[960px]:hidden"
      >
        {RAIL_SLOTS.map(slot => (
          <DockPlaceholder key={slot} />
        ))}
      </div>
    </SkeletonRegion>
  );
}

function DockPlaceholder() {
  return (
    <div className="grid size-rail-item shrink-0 place-items-center">
      <Skeleton className="size-4.5 rounded-md" />
    </div>
  );
}
