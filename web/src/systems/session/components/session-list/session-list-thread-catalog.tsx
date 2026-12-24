import type { ReactNode } from "react";

import {
  AnnotatedGroupSummaryContext,
  useAnnotatedGroupSummaries,
} from "../../hooks/use-annotated-group-summary";
import {
  ChildBranchesContext,
  useSessionListChildBranches,
  type ThreadCatalogInput,
} from "../../hooks/use-session-list-child-branches";
import { usePublishSessionListShownRows } from "../../hooks/use-session-list-shown-rows";
import type { SessionPayload } from "../../types";
import { SessionCatalogMetadataProvider } from "../session-catalog-metadata-provider";

/** Panel polling updates only group heads, independently of the runtime catalog. */
function SessionListGroupSummaries({
  sessions,
  children,
}: {
  sessions: readonly SessionPayload[];
  children: ReactNode;
}) {
  const summaries = useAnnotatedGroupSummaries(sessions);
  return <AnnotatedGroupSummaryContext value={summaries}>{children}</AnnotatedGroupSummaryContext>;
}

export function SessionListThreadCatalog({
  children,
  ...input
}: ThreadCatalogInput & { children: ReactNode }) {
  const { sessions, branches } = useSessionListChildBranches(input);
  usePublishSessionListShownRows(input.threads);
  return (
    <ChildBranchesContext value={branches}>
      <SessionCatalogMetadataProvider sessions={sessions}>
        <SessionListGroupSummaries sessions={sessions}>{children}</SessionListGroupSummaries>
      </SessionCatalogMetadataProvider>
    </ChildBranchesContext>
  );
}
