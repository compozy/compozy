import { useEffect, useRef, useState, type RefObject } from "react";

import type { RestartReportTarget } from "../lib/restart-notice-target";

/**
 * Brings the restart of a notice into view, with the focus on it. An open page can be older than
 * the notice, so it reads the restarts again first. It happens one time for each visit, so a later
 * read of the list moves nothing.
 */
export function useRestartReportReveal(
  target: RestartReportTarget | undefined,
  isCurrent: boolean,
  refresh: () => Promise<unknown>
): RefObject<HTMLDivElement | null> {
  const ref = useRef<HTMLDivElement>(null);
  const shownVisit = useRef<string | null>(null);
  const [readVisit, setReadVisit] = useState<string | null>(null);
  const visit = target?.visit;
  const restartId = target?.restartId;

  useEffect(() => {
    if (visit === undefined) return undefined;
    let isLatest = true;
    void refresh().then(() => {
      if (isLatest) setReadVisit(visit);
    });
    return () => {
      isLatest = false;
    };
  }, [visit, refresh]);

  useEffect(() => {
    const root = ref.current;
    if (visit === undefined || readVisit !== visit || shownVisit.current === visit) return;
    if (!isCurrent || !root) return;
    shownVisit.current = visit;
    const restarts = [...root.querySelectorAll<HTMLElement>("[data-restart-id]")];
    // The newest restart is first. A restart that the daemon no longer keeps opens it too.
    const element =
      restarts.find(({ dataset }) => dataset.restartId === restartId) ?? restarts[0] ?? root;
    element.scrollIntoView?.({ block: "start" });
    element.focus({ preventScroll: true });
  }, [visit, restartId, readVisit, isCurrent]);

  return ref;
}
