import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { History } from "@compozy/ui/icons";

import { Skeleton, SkeletonText } from "@compozy/ui";

import { AutomationDetailSectionSkeleton } from "./automation-detail-section";
import {
  PANEL_SHELL,
  RUN_ITEM_GRID,
  RUN_LIST_GRID,
  RUN_ROW_CHEVRON,
  RUN_ROW_GRID,
  RUN_ROW_RESULT,
} from "./automation-run-list-classes";

const RUN_SKELETON_IDS = ["run-skeleton-1", "run-skeleton-2", "run-skeleton-3"] as const;

/** Three run rows in the real row grid: status, what it did, duration, when. */
export function AutomationRunRowsSkeleton() {
  return (
    <ul className={RUN_LIST_GRID}>
      {RUN_SKELETON_IDS.map(id => (
        <li
          aria-hidden="true"
          className={`${RUN_ITEM_GRID} animate-skeleton-reveal border-t border-line-soft first:border-t-0`}
          key={id}
        >
          <div className={RUN_ROW_GRID}>
            <span className="text-small-body">
              <SkeletonText className="w-16" />
            </span>
            <span className={`${RUN_ROW_RESULT} text-small-body`}>
              <SkeletonText className="w-40 max-w-full" />
            </span>
            <span className="text-meta">
              <SkeletonText className="ms-auto w-10" />
            </span>
            <span className="text-meta">
              <SkeletonText className="ms-auto w-14" />
            </span>
            <Skeleton className={RUN_ROW_CHEVRON} />
          </div>
        </li>
      ))}
    </ul>
  );
}

/** The Runs section while the page loads: its real label over the panel of placeholder rows. */
export function AutomationRunListSkeleton() {
  const locale = useLocale();

  return (
    <AutomationDetailSectionSkeleton icon={History} label={m.automation_runs_2({}, { locale })}>
      <div aria-hidden="true" className={PANEL_SHELL}>
        <AutomationRunRowsSkeleton />
      </div>
    </AutomationDetailSectionSkeleton>
  );
}
