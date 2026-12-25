import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { SkeletonRegion, SkeletonRows } from "@compozy/ui";

/** The Files window's body while its code loads: the tree's loading rows. */
export function FilesWindowFallback() {
  const locale = useLocale();
  return (
    <SkeletonRegion
      label={m.shell_apps_loading_files({}, { locale })}
      className="p-3"
      data-testid="files-window-fallback"
    >
      <SkeletonRows count={8} />
    </SkeletonRegion>
  );
}
