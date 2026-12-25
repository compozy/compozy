import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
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

const viewItemsForLocale = (locale = getLocale()): PillGroupItem<LoopEditorView>[] => [
  {
    value: "graph",
    label: (
      <span className="flex items-center gap-1.5">
        <Share2 aria-hidden="true" className="size-3.5" />
        {m.loops_graph({}, { locale })}
      </span>
    ),
    testId: "loop-editor-view-graph",
  },
  {
    value: "dsl",
    label: (
      <span className="flex items-center gap-1.5">
        <Code2 aria-hidden="true" className="size-3.5" />
        {m.loops_code({}, { locale })}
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
  const locale = useLocale();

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
          aria-label={
            paletteExpanded
              ? m.loops_close_step_list({}, { locale })
              : m.loops_open_step_list({}, { locale })
          }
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
        aria-label={m.loops_editor_view({}, { locale })}
        items={viewItemsForLocale(locale)}
        onChange={onViewChange}
        size="sm"
        value={view}
      />

      {paletteExpanded ? null : (
        <LoopEditorPaletteMenu disabled={addNodeDisabled} onAddNode={onAddNode} />
      )}

      <div className="ms-auto flex flex-wrap items-center justify-end gap-x-2.5 gap-y-1.5">
        <div className="flex items-center gap-0.5 rounded-md bg-sunken p-0.5">
          <ToolIcon label={m.loops_auto_layout({}, { locale })} onClick={onAutoLayout}>
            <LayoutGrid aria-hidden="true" className="size-3.5" />
          </ToolIcon>
          <ToolIcon label={m.loops_zoom_out({}, { locale })} onClick={() => void flow.zoomOut()}>
            <ZoomOut aria-hidden="true" className="size-3.5" />
          </ToolIcon>
          <span className="min-w-10 px-1 text-center font-mono text-mono-id text-subtle" dir="ltr">
            {zoom < 0.01 ? "<1" : Math.round(zoom * 100)}%
          </span>
          <ToolIcon label={m.loops_zoom_in({}, { locale })} onClick={() => void flow.zoomIn()}>
            <ZoomIn aria-hidden="true" className="size-3.5" />
          </ToolIcon>
          <ToolIcon label={m.loops_fit_view({}, { locale })} onClick={() => void fitGraph()}>
            <Maximize aria-hidden="true" className="size-3.5" />
          </ToolIcon>
        </div>

        <Button
          data-testid="loop-editor-save"
          disabled={busy || !positionsDirty}
          onClick={onSaveLayout}
          size="sm"
          title={m.loops_saves_where_the_steps_sit_on_the_canvas({}, { locale })}
          type="button"
          variant="ghost"
        >
          <Save aria-hidden="true" className="size-3.5" />
          {m.loops_save_layout({}, { locale })}
        </Button>

        <Button
          aria-label={
            inspectorOpen
              ? m.loops_close_inspector({}, { locale })
              : m.loops_open_inspector({}, { locale })
          }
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
