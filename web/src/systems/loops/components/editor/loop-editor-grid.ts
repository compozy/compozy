import type { LoopEditorPaletteMode } from "../../lib/loop-editor-types";

const EDITOR_GRID_CLASS = {
  "rail:inspector":
    "grid-cols-[190px_minmax(0,1fr)] @3xl/editor:grid-cols-[190px_minmax(0,1fr)_320px] @[80rem]/editor:grid-cols-[210px_minmax(0,1fr)_344px]",
  "rail:canvas": "grid-cols-[190px_minmax(0,1fr)] @[80rem]/editor:grid-cols-[210px_minmax(0,1fr)]",
  "none:inspector":
    "grid-cols-1 @3xl/editor:grid-cols-[minmax(0,1fr)_320px] @[80rem]/editor:grid-cols-[minmax(0,1fr)_344px]",
  "none:canvas": "grid-cols-[minmax(0,1fr)]",
} as const;

/** The editor's column split, shared by the ready editor and its skeleton. */
export function editorGridClass(
  paletteMode: LoopEditorPaletteMode,
  inspectorOpen: boolean
): string {
  const rail = paletteMode === "expanded" ? "rail" : "none";
  const columns = EDITOR_GRID_CLASS[`${rail}:${inspectorOpen ? "inspector" : "canvas"}`];
  // In a tiled window the inspector sits below the canvas. Keep both panes scrollable.
  return `${columns} @max-3xl/editor:auto-rows-[minmax(16rem,1fr)] @max-3xl/editor:overflow-y-auto @max-md/editor:grid-cols-1`;
}
