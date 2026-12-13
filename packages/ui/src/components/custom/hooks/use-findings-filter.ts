import { useState } from "react";

import {
  filterFindings,
  summarizeFindings,
  type FindingRecord,
  type FindingsSeverityFilter,
} from "../findings-panel-model";

export interface UseFindingsFilterOptions {
  findings: readonly FindingRecord[];
  defaultActorId?: string | null;
  defaultAgreedOnly?: boolean;
}

/**
 * Filter state of `FindingsPanel`: one selected actor, one severity and the agreed-only toggle.
 * Returns the agreement summary and the findings that pass every active filter.
 */
export function useFindingsFilter({
  findings,
  defaultActorId = null,
  defaultAgreedOnly = false,
}: UseFindingsFilterOptions) {
  const [actorId, setActorId] = useState<string | null>(defaultActorId);
  const [severity, setSeverity] = useState<FindingsSeverityFilter>("all");
  const [agreedOnly, setAgreedOnly] = useState(defaultAgreedOnly);

  const summary = summarizeFindings(findings);
  const visible = filterFindings(findings, { actorId, severity, agreedOnly }, summary);

  return {
    actorId,
    severity,
    agreedOnly,
    summary,
    visible,
    toggleActor: (id: string) => setActorId(current => (current === id ? null : id)),
    setSeverity,
    toggleAgreedOnly: () => setAgreedOnly(current => !current),
  };
}
