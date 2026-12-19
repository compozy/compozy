import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { cn, Empty, PillGroup, StateGlyph } from "@compozy/ui";
import { GitBranch, RotateCcw } from "@compozy/ui/icons";

import {
  PANEL_DAG_ALL_GROUPS,
  usePanelDagBlock,
  type PanelDagView,
} from "../../hooks/use-panel-dag-block";
import { panelShortName } from "../../lib/panel-format";
import { DAG_STATUS_WORD, dagGlyphState, spanStatus } from "../../lib/panel-viz-status";
import type { PanelBlock, PanelNode } from "../../types";
import { PanelDagCanvas } from "./dag-canvas";
import { PanelDagDetail } from "./dag-detail";
import { PanelVizHelp } from "./panel-viz-parts";

/** The list alternative: one row per node with status, group and fix count. */
function PanelDagList({
  label,
  nodes,
  critical,
  selectedId,
  onSelect,
}: {
  label: string;
  nodes: readonly PanelNode[];
  critical: ReadonlySet<string>;
  selectedId: string | null;
  onSelect: (id: string) => void;
}) {
  const locale = useLocale();

  return (
    <ul
      aria-label={label}
      className="m-0 flex list-none flex-col gap-1.5 p-0"
      data-slot="panel-dag-list"
    >
      {nodes.map(node => {
        const status = spanStatus(node.status);
        const selected = selectedId === node.id;
        const returns = node.badge ?? 0;
        return (
          <li key={node.id}>
            <button
              aria-pressed={selected}
              className={cn(
                "flex min-h-11 w-full items-center gap-3 rounded-lg border px-3.5 py-2.5 text-left outline-none",
                "transition-colors duration-fast focus-visible:shadow-focus-ring",
                selected
                  ? "border-line-strong bg-selected text-fg-strong"
                  : "border-line-soft bg-canvas text-fg hover:bg-surface-2"
              )}
              data-dag-row={node.id}
              onClick={() => onSelect(node.id)}
              type="button"
            >
              <StateGlyph size="sm" state={dagGlyphState(status)} still={status !== "running"} />
              <span className="flex min-w-0 flex-1 items-center gap-1.5">
                <span
                  className="min-w-0 truncate text-small-body font-medium text-fg-strong"
                  title={node.title}
                >
                  {panelShortName(node)}
                </span>
                {critical.has(node.id) ? (
                  <span className="shrink-0 rounded-xs bg-surface-2 px-1.5 py-0.5 text-xs whitespace-nowrap text-muted-foreground">
                    {m.panels_key_path({}, { locale })}
                  </span>
                ) : null}
              </span>
              {node.group ? (
                <span className="shrink-0 text-xs text-subtle">{node.group}</span>
              ) : null}
              {returns > 0 ? (
                <span className="inline-flex shrink-0 items-center gap-1 text-xs text-muted-foreground tabular-nums">
                  <RotateCcw aria-hidden="true" className="size-3" />
                  {returns}
                </span>
              ) : (
                <span className="shrink-0 text-xs text-muted-foreground">
                  {DAG_STATUS_WORD[status]({}, { locale })}
                </span>
              )}
            </button>
          </li>
        );
      })}
    </ul>
  );
}

/**
 * `dag`: a read-only dependency map of cards on a React Flow canvas with Dagre layout, the
 * critical chain emphasized, a List alternative, group and critical-chain filters and a detail
 * card for the selected node (`_uiux.md` S3.2). Promoted from the approved Parts prototype.
 */
export function DagBlock({ block }: { block: PanelBlock }) {
  const locale = useLocale();
  const viewItems: ReadonlyArray<{ value: PanelDagView; label: string }> = [
    { value: "graph", label: m.panels_map({}, { locale }) },
    { value: "table", label: m.panels_list({}, { locale }) },
  ];

  const dag = usePanelDagBlock(block);
  const { model, visible, layout, selected } = dag;
  const title = block.title ?? "";
  const label = block.table_label || title || m.panels_dependency_map({}, { locale });
  const groupItems = [
    { value: PANEL_DAG_ALL_GROUPS, label: m.panels_all({}, { locale }) },
    ...model.groups.map(group => ({ value: group, label: group })),
  ];

  return (
    <section
      aria-label={label}
      className="flex min-w-0 flex-col gap-3.5"
      data-slot="panel-dag-block"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1">
          {title ? (
            <h3 className="m-0 text-meta font-medium text-muted-foreground">{title}</h3>
          ) : null}
          <PanelVizHelp block={block} />
        </div>
        <PillGroup
          aria-label={m.panels_label_view({ label }, { locale })}
          items={viewItems}
          onChange={dag.setView}
          size="sm"
          value={dag.view}
        />
      </div>

      {model.nodes.length > 0 ? (
        <div className="flex flex-wrap items-center justify-between gap-2">
          {model.groups.length > 1 ? (
            <PillGroup
              aria-label={m.panels_filter_by_group({}, { locale })}
              items={groupItems}
              onChange={dag.setGroup}
              size="sm"
              value={dag.group}
            />
          ) : (
            <span />
          )}
          <button
            aria-pressed={dag.criticalOnly}
            className={cn(
              "inline-flex h-7 items-center rounded-pill border px-2.5 text-xs tabular-nums outline-none",
              "transition-colors duration-fast focus-visible:shadow-focus-ring",
              dag.criticalOnly
                ? "border-line-strong bg-selected font-medium text-fg-strong"
                : "border-line bg-canvas text-muted-foreground hover:bg-surface-2 hover:text-fg"
            )}
            onClick={dag.toggleCriticalOnly}
            type="button"
          >
            {m.panels_key_path_2({}, { locale })}
            {model.critical.size})
          </button>
        </div>
      ) : null}

      {selected ? (
        <PanelDagDetail
          model={model}
          node={selected}
          onClose={() => dag.select(null)}
          onSelect={dag.select}
        />
      ) : null}

      {visible.length === 0 ? (
        <Empty
          description={
            block.summary || m.panels_nodes_appear_here_once_the_work_is_broken({}, { locale })
          }
          icon={GitBranch}
          size="compact"
          title={m.panels_nothing_to_show_yet({}, { locale })}
        />
      ) : layout ? (
        <PanelDagCanvas
          label={label}
          layout={layout}
          layoutKey={`${dag.group}-${dag.criticalOnly}-${visible.length}`}
          onHover={dag.hover}
          onSelect={dag.toggleSelect}
        />
      ) : (
        <PanelDagList
          critical={model.critical}
          label={label}
          nodes={visible}
          onSelect={dag.toggleSelect}
          selectedId={selected?.id ?? null}
        />
      )}
    </section>
  );
}
