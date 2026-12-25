/** The case with every attempt the screen holds: the first page, the asked pages and the selection. */
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { useProfileReadScope } from "@/systems/profiles";

import { ATTEMPTS_PAGE, withAttempt, withStepPages, type WantedPages } from "../lib/case-pages";
import { caseAttemptsOptions, caseSelectedOptions } from "../lib/query-options";
import { findRow } from "../lib/selectors";
import type { Case, Step } from "../types";

export interface AttemptPaging {
  stateOf: (stepId: string) => "idle" | "loading" | "failed";
  /** How many attempts the next load of a step brings. */
  next: (step: Step) => number;
  load: (stepId: string) => void;
}

export function useCaseAttempts(
  detail: Case,
  selectedId: string | null
): { data: Case; paging: AttemptPaging } {
  const { params } = useProfileReadScope();
  const [wanted, setWanted] = useState<WantedPages>({});
  const pages = useQuery(caseAttemptsOptions(detail.id, params, wanted, selectedId ?? undefined));
  const paged = withStepPages(detail, pages.data);
  const missing = selectedId && !findRow(paged, selectedId) ? selectedId : "";
  const extra = useQuery({
    ...caseSelectedOptions(detail.id, params, missing),
    enabled: missing !== "",
  });
  const data = missing && extra.data ? withAttempt(paged, extra.data, missing) : paged;

  const stateOf: AttemptPaging["stateOf"] = stepId => {
    const read = pages.data?.[stepId];
    if (pages.isFetching && wanted[stepId] && read?.requested !== wanted[stepId]) return "loading";
    return read?.failed ? "failed" : "idle";
  };
  return {
    data,
    paging: {
      stateOf,
      next: step => {
        const loaded = step.attempts.length;
        const room = wanted[step.id] ? ATTEMPTS_PAGE : ATTEMPTS_PAGE - loaded;
        return Math.max(1, Math.min(room, step.attempts_total - loaded));
      },
      load: stepId => {
        const state = stateOf(stepId);
        if (state === "loading") return;
        if (state === "failed") void pages.refetch();
        else setWanted(previous => ({ ...previous, [stepId]: (previous[stepId] ?? 0) + 1 }));
      },
    },
  };
}
