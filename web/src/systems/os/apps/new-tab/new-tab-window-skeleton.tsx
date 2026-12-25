import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { Skeleton, SkeletonRegion, SkeletonText } from "@compozy/ui";

/**
 * The New tab window before its code has loaded: the same centered column the loaded window is
 * (the empty-tab line, the destination button and the palette chord line), as blocks under one
 * busy status. Static, with no store, so a restored desktop of tabs loads cheaply.
 */
export function NewTabWindowSkeleton() {
  const locale = useLocale();
  return (
    <SkeletonRegion
      className="flex min-w-0 flex-1 flex-col items-center justify-center-safe gap-3 px-4 py-2 text-center"
      data-testid="new-tab-loading"
      label={m.shell_apps_loading_new_tab({}, { locale })}
    >
      <SkeletonText className="w-28 text-small-body leading-relaxed" />
      <Skeleton className="h-button-sm w-40 max-w-full shrink-0 rounded-pill" />
      <SkeletonText className="w-36 text-small-body" />
    </SkeletonRegion>
  );
}
