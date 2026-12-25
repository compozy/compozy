// The run list's panel and row grid, shared by the live list and its skeleton. In a module of their
// own so the skeleton does not bring the live list's helpers with it.
export const PANEL_SHELL = "@container/runs overflow-hidden rounded-lg bg-card shadow-card";

// In a wide pane the list owns the columns and each row is a subgrid of them. The time column then
// follows its longest value, a relative time or a full date, and the columns of all rows stay in line.
// The first and the last track include the 1rem side padding of the row, which a subgrid takes from them.
export const RUN_LIST_GRID =
  "@lg/runs:grid @lg/runs:grid-cols-[7.75rem_minmax(0,1fr)_4.5rem_minmax(5.5rem,max-content)_2rem] @lg/runs:gap-x-3";
export const RUN_ITEM_GRID = "@lg/runs:col-span-full @lg/runs:grid @lg/runs:grid-cols-subgrid";

// A narrow pane keeps the columns per row, with the timing on the status line.
export const RUN_ROW_GRID =
  "grid w-full grid-cols-[minmax(0,1fr)_auto_auto_1rem] items-center gap-x-2 gap-y-1 px-4 py-2.75 @lg/runs:col-span-full @lg/runs:grid-cols-subgrid @lg/runs:gap-x-3";

// The result gets its own line in narrow panes.
export const RUN_ROW_RESULT = "min-w-0 @max-lg/runs:col-span-3 @max-lg/runs:row-start-2";
export const RUN_ROW_CHEVRON =
  "size-3.5 @max-lg/runs:col-start-4 @max-lg/runs:row-span-2 @max-lg/runs:row-start-1";
