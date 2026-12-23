/** The app shell around one case. The final placement is an open decision of the spec. */
import { Route } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { PageContent } from "@compozy/ui";

import { DraftShell } from "../always-on-agents-shared/draft-shell";

export function CaseWindow({ children }: { children: ReactNode }) {
  return (
    <DraftShell
      app="dashboard"
      glyph={<Route />}
      notifications={0}
      scope="storefront"
      sessionBadge={0}
      title="Case"
    >
      <div className="min-h-0 flex-1 overflow-y-auto">
        <PageContent className="px-5 @container/case sm:px-9" density="comfortable">
          {children}
        </PageContent>
      </div>
    </DraftShell>
  );
}
