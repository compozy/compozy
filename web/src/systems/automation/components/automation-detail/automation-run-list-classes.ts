// The run list's panel and row grid, shared by the live list and its skeleton. In a module of their
// own so the skeleton does not bring the live list's helpers with it.
export const PANEL_SHELL = "@container/runs overflow-hidden rounded-lg bg-card shadow-card";

export const RUN_ROW_GRID =
  "grid w-full grid-cols-[minmax(0,1fr)_auto_auto_1rem] items-center gap-x-2 gap-y-1 px-4 py-2.75 @lg/runs:grid-cols-[6.75rem_minmax(0,1fr)_4.5rem_5.5rem_1rem] @lg/runs:gap-x-3";

// Keep timing on the status line and give the result its own line in narrow panes.
export const RUN_ROW_RESULT = "min-w-0 @max-lg/runs:col-span-3 @max-lg/runs:row-start-2";
export const RUN_ROW_CHEVRON =
  "size-3.5 @max-lg/runs:col-start-4 @max-lg/runs:row-span-2 @max-lg/runs:row-start-1";
