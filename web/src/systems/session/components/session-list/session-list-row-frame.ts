/** The row and skeleton share one status column, title and action slot. */
export const SESSION_ROW_FRAME =
  "@container/row relative grid grid-cols-[1rem_minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1 rounded-md px-2 py-2";

/** Always-on rows keep exact row padding and rhythm with a 24px leading AgentMark column. */
export const SESSION_ROW_ALWAYS_ON_FRAME =
  "@container/row relative grid grid-cols-[1.5rem_minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1 rounded-md px-2 py-2";

export const SESSION_ROW_TARGET_FRAME =
  "col-span-2 col-start-1 row-start-1 grid min-w-0 grid-cols-[1rem_minmax(0,1fr)] items-center gap-x-2 text-left text-item-title leading-5 font-medium text-fg";

export const SESSION_ROW_END_SLOT_FRAME =
  "col-start-3 row-start-1 grid min-w-6 items-center justify-items-end *:col-start-1 *:row-start-1";

const META = "col-span-2 col-start-2 min-w-0 text-eyebrow whitespace-nowrap text-subtle";

/** Single-line summaries and detailed sessions share the title inset. */
export const SESSION_ROW_META_FRAME = META + " flex items-center gap-2";
export const SESSION_ROW_DETAILS_FRAME = META + " gap-y-1";

/** The rail continues a 16 px mark centered 18 px below the row top. */
export const SESSION_BRANCH_FRAME = "pl-5.5";
export const SESSION_BRANCH_NODE_FRAME = "[--branch-arm:1.125rem]";

export const SESSION_ROW_LOCATION_FRAME =
  "me-auto flex min-w-4 shrink-[1000] items-center gap-1.5 overflow-hidden @max-[224px]/row:gap-1";

export const SESSION_ROW_LATER_FRAME = "col-span-2 col-start-2";

/** Inline pills extend above and below the model's line box. Only clip horizontal overflow. */
export const SESSION_ROW_WHO_FRAME =
  "@container/identity flex min-w-0 flex-1 items-center gap-1.5 overflow-x-clip @max-[224px]/row:gap-1";

/** A subagent row on its parent's rail: status mark, title and trail, the same grid as a session row's first line. */
export const SUBAGENT_ROW_FRAME =
  "grid w-full grid-cols-[1rem_minmax(0,1fr)_auto] items-center gap-x-2 rounded-md px-2 py-2 text-left text-item-title text-fg outline-none";

/** The who-line's trailing cluster (the branch toggle), lifted above the row target. */
export const SESSION_ROW_TRAILING_FRAME =
  "relative z-10 -my-0.5 -me-1 ms-auto flex min-w-0 max-w-full items-center";

/** A row's marks name themselves only when the pointer rests on them, not while it passes, in ms. */
export const SESSION_ROW_MARK_TOOLTIP_DELAY = 700;
