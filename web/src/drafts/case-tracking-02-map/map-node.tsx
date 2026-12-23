/**
 * One card per stop, run or collapsed group. `DagNodeCard` has no slot for an outcome mark that is
 * not a DAG status, a count of outcomes or an unknown session, so the draft draws its own card.
 */
import { ChevronDown } from "@compozy/ui/icons";
import { Handle, Position, type NodeProps } from "@xyflow/react";

import { cn } from "@compozy/ui";

import { attemptDuration, attemptLabel, clock, plural } from "../case-tracking-shared/labels";
import { EvidenceLine, OutcomeMark, StepFace } from "../case-tracking-shared/marks";
import type { Attempt, Step } from "../case-tracking-shared/model";
import { outcomesOf, type PathStop } from "../case-tracking-shared/selectors";
import { NODE_H, NODE_W, type MapNodeSpec } from "./map-layout";

export interface MapNodeData extends Record<string, unknown> {
  spec: MapNodeSpec;
  caption?: string;
  selected: boolean;
  open: boolean;
  /** No record says what started this run: a dotted end that reaches no other card. */
  loose: boolean;
  onSelect: () => void;
  onFold: () => void;
}

const SIDES = [
  ["top", Position.Top],
  ["right", Position.Right],
  ["bottom", Position.Bottom],
  ["left", Position.Left],
] as const;

function Handles() {
  return SIDES.flatMap(([name, position]) =>
    (["in", "out"] as const).map(way => (
      <Handle
        className="!pointer-events-none !size-px !border-0 !bg-transparent"
        id={`${name}-${way}`}
        isConnectable={false}
        key={`${name}-${way}`}
        position={position}
        type={way === "in" ? "target" : "source"}
      />
    ))
  );
}

const CARD =
  "nodrag nopan flex w-full flex-col justify-center gap-1 rounded-lg border px-3 text-left outline-none transition-colors duration-fast focus-visible:shadow-focus-ring motion-reduce:transition-none";

function CaseMapRunCard({
  step,
  attempt,
  caption,
  strong,
  selected,
  onSelect,
}: {
  step: Step;
  attempt: Attempt | null;
  caption?: string;
  strong: boolean;
  selected: boolean;
  onSelect: () => void;
}) {
  const lost = attempt?.session === null;
  const length = attempt ? attemptDuration(attempt) : null;
  return (
    <button
      aria-pressed={selected}
      className={cn(
        CARD,
        strong ? "border-line-strong bg-surface-2" : "border-line bg-canvas-soft",
        lost && "border-dotted border-line-focus bg-transparent",
        selected ? "border-line-focus bg-selected" : "hover:border-line-focus",
        !attempt && "cursor-default"
      )}
      onClick={onSelect}
      style={{ height: NODE_H }}
      type="button"
    >
      <span className="flex min-w-0 items-center gap-2">
        <StepFace size={20} step={step} />
        <span className="min-w-0 flex-1 truncate text-small-body font-medium text-fg-strong">
          {step.label}
        </span>
      </span>
      {attempt ? (
        <>
          <span className="truncate text-xs text-muted-foreground">
            {lost ? "Session deleted" : attempt.title}
          </span>
          <span className="flex items-center gap-1.5 text-xs text-fg-2 tabular-nums">
            <OutcomeMark className="size-3" status={attempt.status} />
            <span className="min-w-0 flex-1 truncate">{attemptLabel(attempt)}</span>
            <span className="text-subtle">
              {length ?? (attempt.started_at ? clock(attempt.started_at) : null)}
            </span>
          </span>
        </>
      ) : (
        <span className="line-clamp-2 text-xs wrap-anywhere text-muted-foreground">{caption}</span>
      )}
    </button>
  );
}

function GroupCard({ stop, onOpen }: { stop: PathStop; onOpen: () => void }) {
  return (
    <button
      aria-expanded={false}
      className={cn(
        CARD,
        "relative border-line bg-canvas-soft shadow-[0_4px_0_-1px_var(--color-canvas),0_4px_0_0_var(--color-line)] hover:border-line-focus"
      )}
      onClick={onOpen}
      style={{ height: NODE_H - 12 }}
      type="button"
    >
      <span className="flex items-center justify-between text-small-body font-medium text-fg">
        {plural(stop.group.length, "other attempt", "other attempts")}
        <ChevronDown aria-hidden="true" className="size-3.5 text-subtle" />
      </span>
      <span className="flex items-center gap-2.5 text-xs text-muted-foreground tabular-nums">
        {outcomesOf(stop.group).map(({ status, count }) => (
          <span className="inline-flex items-center gap-1" key={status}>
            <OutcomeMark className="size-3" status={status} />
            {count}
          </span>
        ))}
      </span>
    </button>
  );
}

export function MapNode({ data }: NodeProps) {
  const { spec, caption, selected, open, loose, onSelect, onFold } = data as MapNodeData;
  return (
    <div className="relative" style={{ width: NODE_W }}>
      <Handles />
      {loose ? (
        <span className="absolute top-1/2 right-full flex -translate-y-1/2 items-center gap-1 text-xs text-muted-foreground">
          ?
          <EvidenceLine evidence="unknown" />
        </span>
      ) : null}
      {spec.kind === "group" ? <GroupCard onOpen={onSelect} stop={spec.stop} /> : null}
      {spec.kind === "stop" ? (
        <CaseMapRunCard
          attempt={spec.stop.attempt}
          caption={caption}
          onSelect={onSelect}
          selected={selected}
          step={spec.stop.step}
          strong
        />
      ) : null}
      {spec.kind === "run" ? (
        <CaseMapRunCard
          attempt={spec.attempt}
          onSelect={onSelect}
          selected={selected}
          step={spec.step}
          strong={false}
        />
      ) : null}
      {open ? (
        <button
          aria-label="Collapse the other attempts"
          className="nodrag nopan absolute -bottom-2.5 left-1/2 grid size-5 -translate-x-1/2 place-items-center rounded-pill border border-line-strong bg-canvas text-fg-2 outline-none hover:text-fg-strong focus-visible:shadow-focus-ring"
          onClick={onFold}
          type="button"
        >
          <ChevronDown aria-hidden="true" className="size-3 rotate-180" />
        </button>
      ) : null}
    </div>
  );
}
