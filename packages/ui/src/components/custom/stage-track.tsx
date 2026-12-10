"use client";

import { useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode } from "react";

import { cn } from "../../lib/utils";
import {
  buildStageArcLayout,
  type StageTrackLoop,
  type StageTrackStage,
} from "./stage-track-geometry";
import { StageArcStrip, StageTrackDetail } from "./stage-track-arcs";
import { StageNodeButton, StageProgressRail } from "./stage-track-parts";

export type { StageTrackLoop, StageTrackStage, StageTrackStatus } from "./stage-track-geometry";

export interface StageTrackProps {
  /** Optional sentence-case heading above the rail. */
  title?: string;
  /** Optional accessory beside the title (for example a `HelpTip`). */
  headerAccessory?: ReactNode;
  /** Optional quiet summary text on the top right. */
  summary?: string;
  /** Ordered stages left to right. */
  stages: readonly StageTrackStage[];
  /** Return arcs drawn underneath the rail with counts and reasons. */
  loops?: readonly StageTrackLoop[];
  /** Show compact `stage.meta` counters under nodes (default false for calm hierarchy). */
  showStageMeta?: boolean;
  /** Initial selected stage ID for uncontrolled inspection. */
  defaultSelectedStageId?: string | null;
  /** Initial selected loop ID for uncontrolled inspection. */
  defaultSelectedLoopId?: string | null;
  /** Fired when a stage or loop opens or closes. */
  onSelect?: (
    selection: { kind: "stage"; id: string } | { kind: "loop"; id: string } | null
  ) => void;
  ariaLabel?: string;
  className?: string;
}

const NO_LOOPS: readonly StageTrackLoop[] = [];

type Selection = { kind: "stage"; id: string } | { kind: "loop"; id: string } | null;

/**
 * Calm continuous horizontal stage rail with round health badges, progress bar, neutral
 * return arcs, and click-to-open detail card. Ported from AffectUI `agent-roadmap-clean.tsx`.
 */
export function StageTrack({
  title,
  headerAccessory,
  summary,
  stages,
  loops = NO_LOOPS,
  showStageMeta = false,
  defaultSelectedStageId = null,
  defaultSelectedLoopId = null,
  onSelect,
  ariaLabel = "Stage progress",
  className,
}: StageTrackProps) {
  const [selection, setSelection] = useState<Selection>(() =>
    defaultSelectedLoopId
      ? { kind: "loop", id: defaultSelectedLoopId }
      : defaultSelectedStageId
        ? { kind: "stage", id: defaultSelectedStageId }
        : null
  );
  const [hovered, setHovered] = useState<Selection>(null);
  const [rovingIndex, setRovingIndex] = useState(() => {
    const activeIdx = stages.findIndex(
      stage =>
        stage.status === "failed" || stage.status === "attention" || stage.status === "running"
    );
    return activeIdx >= 0 ? activeIdx : 0;
  });
  const nodeRefs = useRef<(HTMLButtonElement | null)[]>([]);

  const arcLayout = buildStageArcLayout(stages, loops);
  const primaryArc = arcLayout.arcs[0] ?? null;
  const stageLabelById = new Map(stages.map(stage => [stage.id, stage.label]));

  const resolvedLoopSelectionId =
    selection?.kind === "loop" && primaryArc
      ? primaryArc.foldedLoops.some(item => item.id === selection.id)
        ? primaryArc.loop.id
        : null
      : null;

  const activeStageId =
    hovered?.kind === "stage" ? hovered.id : selection?.kind === "stage" ? selection.id : null;
  const activeLoopId = hovered?.kind === "loop" ? hovered.id : resolvedLoopSelectionId;
  const activeArc = activeLoopId && primaryArc?.loop.id === activeLoopId ? primaryArc : null;

  const selectedStage =
    selection?.kind === "stage" ? (stages.find(stage => stage.id === selection.id) ?? null) : null;
  const selectedLoops = resolvedLoopSelectionId && primaryArc ? primaryArc.foldedLoops : null;

  const updateSelection = (next: Selection) => {
    setSelection(next);
    onSelect?.(next);
  };

  const handleStageKeyDown = (event: KeyboardEvent<HTMLButtonElement>, index: number) => {
    if (event.key === "Escape" && selection) {
      event.preventDefault();
      updateSelection(null);
      return;
    }
    const move: Record<string, number> = {
      ArrowRight: index + 1,
      ArrowDown: index + 1,
      ArrowLeft: index - 1,
      ArrowUp: index - 1,
      Home: 0,
      End: stages.length - 1,
    };
    const target = move[event.key];
    if (target === undefined || stages.length === 0) return;
    event.preventDefault();
    const clamped = Math.max(0, Math.min(stages.length - 1, target));
    setRovingIndex(clamped);
    nodeRefs.current[clamped]?.focus();
  };

  return (
    <section
      aria-label={ariaLabel}
      className={cn("@container/stage-track flex min-w-0 flex-col gap-3", className)}
      data-slot="stage-track"
    >
      {title || headerAccessory || summary ? (
        <div className="flex items-center justify-between gap-2">
          <div className="flex min-w-0 items-center gap-1">
            {title ? (
              <h3 className="m-0 text-meta font-medium text-muted-foreground">{title}</h3>
            ) : null}
            {headerAccessory}
          </div>
          {summary ? (
            <span className="ml-auto truncate text-xs text-subtle tabular-nums">{summary}</span>
          ) : null}
        </div>
      ) : null}

      <div className="flex min-w-0 flex-col">
        <div className="relative w-full" data-slot="stage-track-rail">
          <StageProgressRail stages={stages} />
          <div
            className="grid w-full"
            style={
              {
                gridTemplateColumns: `repeat(${Math.max(1, stages.length)}, minmax(0, 1fr))`,
              } as CSSProperties
            }
          >
            {stages.map((stage, index) => {
              const isSelected = selection?.kind === "stage" && selection.id === stage.id;
              const isHighlighted =
                activeArc !== null &&
                activeArc.foldedLoops.some(item => item.from === stage.id || item.to === stage.id);
              const isDimmed = activeArc !== null && !isHighlighted;
              return (
                <StageNodeButton
                  buttonRef={el => {
                    nodeRefs.current[index] = el;
                  }}
                  dimmed={isDimmed}
                  highlighted={isHighlighted}
                  key={stage.id}
                  onHoverChange={on => setHovered(on ? { kind: "stage", id: stage.id } : null)}
                  onKeyDown={event => handleStageKeyDown(event, index)}
                  onSelect={() => {
                    setRovingIndex(index);
                    updateSelection(isSelected ? null : { kind: "stage", id: stage.id });
                  }}
                  selected={isSelected}
                  showMeta={showStageMeta}
                  stage={stage}
                  tabIndex={
                    index === Math.min(rovingIndex, Math.max(0, stages.length - 1)) ? 0 : -1
                  }
                />
              );
            })}
          </div>
        </div>

        <StageArcStrip
          activeLoopId={activeLoopId}
          activeStageId={activeStageId}
          arcs={arcLayout.arcs}
          heightPx={arcLayout.heightPx}
          onHoverLoop={id => setHovered(id ? { kind: "loop", id } : null)}
          onSelectLoop={id =>
            updateSelection(resolvedLoopSelectionId === id ? null : { kind: "loop", id })
          }
          selectedLoopId={resolvedLoopSelectionId}
          stageLabelById={stageLabelById}
        />
      </div>

      <StageTrackDetail
        loops={selectedLoops}
        onClose={() => updateSelection(null)}
        stage={selectedStage}
        stageLabelById={stageLabelById}
      />
    </section>
  );
}
