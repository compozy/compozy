import {
  Code2,
  LayoutGrid,
  Maximize,
  PanelLeft,
  PanelRight,
  Save,
  Share2,
  ZoomIn,
  ZoomOut,
} from "@compozy/ui/icons";
import { useOptionsStore, useReactFlow, useViewportStore } from "@xyflow/react";
import type { ReactNode } from "react";

import { Button, cn, PillGroup, type PillGroupItem } from "@compozy/ui";

import type { LoopEditorView } from "../../hooks/use-loop-editor-state";
import {
  EDITOR_MIN_READABLE_ZOOM,
  LOOP_EDITOR_FIT_VIEW_OPTIONS,
} from "../../lib/loop-editor-layout";
import type { PaletteItem } from "../../lib/loop-palette";
import type { LoopEditorPaletteMode } from "../../lib/loop-editor-types";
import { EDITOR_TOOLBAR_CLASS } from "./loop-editor-chrome-parts";
import { LoopEditorPaletteMenu } from "./loop-editor-palette-menu";

interface LoopEditorToolbarProps {
  busy: boolean;
  positionsDirty: boolean;
  view: LoopEditorView;
  onViewChange: (view: LoopEditorView) => void;
  onAutoLayout: () => void;
  onSaveLayout: () => void;
  onAddNode: (item: PaletteItem) => void;
  addNodeDisabled?: boolean;

  paletteMode: LoopEditorPaletteMode;
  onTogglePalette: () => void;
  inspectorOpen: boolean;
  onToggleInspector: () => void;
}

const VIEW_ITEMS: PillGroupItem<LoopEditorView>[] = [
  {
    value: "graph",
    label: (
      <span className="flex items-center gap-1.5">
        <Share2 aria-hidden="true" className="size-3.5" />
        Graph
      </span>
    ),
    testId: "loop-editor-view-graph",
  },
  {
    value: "dsl",
    label: (
      <span className="flex items-center gap-1.5">
        <Code2 aria-hidden="true" className="size-3.5" />
        Code
      </span>
    ),
    testId: "loop-editor-view-dsl",
  },
];

export function LoopEditorToolbar({
  busy,
  positionsDirty,
  view,
  onViewChange,
  onAutoLayout,
  onSaveLayout,
  onAddNode,
  addNodeDisabled = false,
  paletteMode,
  onTogglePalette,
  inspectorOpen,
  onToggleInspector,
}: LoopEditorToolbarProps) {
  const flow = useReactFlow();
  const setMinZoom = useOptionsStore(state => state.setMinZoom);
  const zoom = useViewportStore(state => state.transform[2]);
  const paletteExpanded = paletteMode === "expanded";

  async function fitGraph() {
    // Only an explicit overview may go below the initial reading scale. Keep that
    // overview reachable by wheel, pinch and buttons without snapping back on the next zoom.
    if (await flow.fitView({ ...LOOP_EDITOR_FIT_VIEW_OPTIONS, minZoom: 0 })) {
      setMinZoom(Math.min(EDITOR_MIN_READABLE_ZOOM, flow.getZoom()));
    }
  }

  return (
    <div className={EDITOR_TOOLBAR_CLASS}>
      {paletteMode === "menu" ? null : (
        <Button
          aria-label={paletteExpanded ? "Close step list" : "Open step list"}
          aria-pressed={paletteExpanded}
          className={cn(paletteExpanded ? "bg-surface-2 text-fg" : null)}
          data-state={paletteExpanded ? "open" : "closed"}
          data-testid="loop-editor-palette-toggle"
          onClick={onTogglePalette}
          size="icon-sm"
          type="button"
          variant="ghost"
        >
          <PanelLeft aria-hidden="true" className="size-4" />
        </Button>
      )}

      <PillGroup
        aria-label="Editor view"
        items={VIEW_ITEMS}
        onChange={onViewChange}
        size="sm"
        value={view}
      />

      {paletteExpanded ? null : (
        <LoopEditorPaletteMenu disabled={addNodeDisabled} onAddNode={onAddNode} />
      )}

      <div className="ms-auto flex flex-wrap items-center justify-end gap-x-2.5 gap-y-1.5">
        <div className="flex items-center gap-0.5 rounded-md bg-sunken p-0.5">
          <ToolIcon label="Auto layout" onClick={onAutoLayout}>
            <LayoutGrid aria-hidden="true" className="size-3.5" />
          </ToolIcon>
          <ToolIcon label="Zoom out" onClick={() => void flow.zoomOut()}>
            <ZoomOut aria-hidden="true" className="size-3.5" />
          </ToolIcon>
          <span className="min-w-10 px-1 text-center font-mono text-mono-id text-subtle" dir="ltr">
            {zoom < 0.01 ? "<1" : Math.round(zoom * 100)}%
          </span>
          <ToolIcon label="Zoom in" onClick={() => void flow.zoomIn()}>
            <ZoomIn aria-hidden="true" className="size-3.5" />
          </ToolIcon>
          <ToolIcon label="Fit view" onClick={() => void fitGraph()}>
            <Maximize aria-hidden="true" className="size-3.5" />
          </ToolIcon>
        </div>

        <Button
          data-testid="loop-editor-save"
          disabled={busy || !positionsDirty}
          onClick={onSaveLayout}
          size="sm"
          title="Saves where the steps sit on the canvas."
          type="button"
          variant="ghost"
        >
          <Save aria-hidden="true" className="size-3.5" />
          Save layout
        </Button>

        <Button
          aria-label={inspectorOpen ? "Close inspector" : "Open inspector"}
          aria-pressed={inspectorOpen}
          className={cn(inspectorOpen ? "bg-surface-2 text-fg" : null)}
          data-state={inspectorOpen ? "open" : "closed"}
          data-testid="loop-editor-inspector-toggle"
          onClick={onToggleInspector}
          size="icon-sm"
          type="button"
          variant="ghost"
        >
          <PanelRight aria-hidden="true" className="size-4" />
        </Button>
      </div>
    </div>
  );
}

function ToolIcon({
  label,
  onClick,
  children,
}: {
  label: string;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <Button
      onClick={onClick}
      size="icon-sm"
      title={label}
      aria-label={label}
      type="button"
      variant="quiet"
    >
      {children}
    </Button>
  );
}
