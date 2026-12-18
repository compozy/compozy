import {
  GitMergeIcon,
  GitPullRequestClosedIcon,
  GitPullRequestDraftIcon,
  GitPullRequestIcon,
  type LucideIcon,
} from "@compozy/ui/icons";

import type { PullRequestShape } from "../lib/pull-request-signal";

export const PULL_REQUEST_SHAPE_ICON: Record<PullRequestShape, LucideIcon> = {
  open: GitPullRequestIcon,
  draft: GitPullRequestDraftIcon,
  merged: GitMergeIcon,
  closed: GitPullRequestClosedIcon,
};

/** The head's work trigger (`work-menu.tsx` in the session header draft): a quiet 26 px button. */
export const SESSION_CHIP_CLASS =
  "h-6.5 shrink-0 gap-1.5 whitespace-nowrap rounded-md px-2 text-eyebrow text-fg-2 data-popup-open:bg-surface-2";

/** The tooltip that carries `SessionPullRequestDetails`. */
export const SESSION_PULL_REQUEST_DETAILS_CLASS =
  "w-72 max-w-72 flex-col items-stretch gap-2.5 p-3 text-left font-normal whitespace-normal";
