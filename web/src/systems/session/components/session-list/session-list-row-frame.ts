/** The row and skeleton share one status column, title and action slot. */
export const SESSION_ROW_FRAME =
  "@container/row relative grid grid-cols-[1rem_minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1 rounded-md px-2 py-2";

export const SESSION_ROW_TARGET_FRAME =
  "col-span-2 col-start-1 row-start-1 grid min-w-0 grid-cols-[1rem_minmax(0,1fr)] items-center gap-x-2 text-left text-item-title leading-5 font-medium text-fg";

export const SESSION_ROW_END_SLOT_FRAME =
  "col-start-3 row-start-1 grid min-w-6 items-center justify-items-end *:col-start-1 *:row-start-1";

/** Location and runtime each have their own space for controls. Omit absent lines. */
export const SESSION_ROW_META_FRAME =
  "col-span-2 col-start-2 flex min-w-0 flex-col gap-1 text-eyebrow whitespace-nowrap text-subtle";

export const SESSION_ROW_LOCATION_FRAME =
  "me-auto flex min-w-3.5 shrink-[1000] items-center gap-1.5 overflow-hidden";

export const SESSION_ROW_LATER_FRAME = "col-span-2 col-start-2";

export const SESSION_ROW_WHO_FRAME =
  "@container/identity flex min-w-0 flex-1 items-center gap-1.5 overflow-hidden @[313px]/row:gap-2";

/** A subagent row on its parent's rail: status mark, title and trail, the same grid as a session row's first line. */
export const SUBAGENT_ROW_FRAME =
  "grid w-full grid-cols-[1rem_minmax(0,1fr)_auto] items-center gap-x-2 rounded-md px-2 py-2 text-left text-item-title text-fg outline-none";

/** The who-line's trailing cluster (the branch toggle), lifted above the row target. */
export const SESSION_ROW_TRAILING_FRAME =
  "relative z-10 -my-0.5 -me-1 ms-auto flex min-w-0 max-w-full items-center";

/** A row's marks name themselves only when the pointer rests on them, not while it passes, in ms. */
export const SESSION_ROW_MARK_TOOLTIP_DELAY = 700;
