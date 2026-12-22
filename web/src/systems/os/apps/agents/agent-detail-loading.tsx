import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { PageContent, Skeleton, SkeletonRegion } from "@compozy/ui";

import { AGENT_PAGE_SCROLL_CLASS } from "./agent-page-frame";

/**
 * The home while the agent loads: the header's shape over the page's two columns. The shell mounts
 * it eagerly as the window's fallback, so this file never imports the live agent page.
 */
export function AgentDetailLoading() {
  const locale = useLocale();
  return (
    <div className={AGENT_PAGE_SCROLL_CLASS} data-testid="agent-detail-loading">
      <PageContent className="max-w-6xl">
        <SkeletonRegion
          className="flex flex-col gap-6"
          label={m.shell_apps_loading_agent({}, { locale })}
        >
          <div className="flex items-center gap-5">
            <Skeleton className="size-20 rounded-full" />
            <div className="flex flex-1 flex-col gap-2">
              <Skeleton className="h-6 w-48" />
              <Skeleton className="h-4 w-80" />
            </div>
          </div>
          <Skeleton className="h-64 rounded-lg" />
        </SkeletonRegion>
      </PageContent>
    </div>
  );
}
