"use client";

import { useRef, useState, type KeyboardEvent, type ReactNode } from "react";

import { cn } from "../../lib/utils";
import { Disclosure } from "./disclosure";
import { PillGroup } from "./pill-group";
import {
  FindingActorRow,
  FindingItemRow,
  type FindingDisposition,
  type FindingRecord,
  type FindingsActor,
  type FindingSeverity,
} from "./findings-panel-parts";

export type {
  FindingDisposition,
  FindingRecord,
  FindingsActor,
  FindingSeverity,
} from "./findings-panel-parts";

export interface FindingsPanelProps {
  /** Optional sentence-case heading above the panel. */
  title?: string;
  /** Optional accessory beside the title (for example a `HelpTip`). */
  headerAccessory?: ReactNode;
  actors: readonly FindingsActor[];
  findings: readonly FindingRecord[];
  defaultActorId?: string | null;
  defaultExpandedId?: string | null;
  defaultAgreedOnly?: boolean;
  /** Max findings shown before collapsing the rest behind a `Disclosure` (default 5). */
  maxVisible?: number;
  emptyMessage?: string;
  className?: string;
}

type SeverityFilter = "all" | FindingSeverity;

const SEVERITY_ITEMS: readonly { value: SeverityFilter; label: string }[] = [
  { value: "all", label: "All" },
  { value: "blocker", label: "Must fix" },
  { value: "nit", label: "Suggestions" },
  { value: "deferred", label: "Later" },
];

/**
 * Multi-reviewer consensus strip and expandable findings feed ported from AffectUI
 * `agent-consensus-clean.tsx` and `agent-findings-clean.tsx`. Keeps rows calm and plain,
 * flags independent agreement inline, and folds long lists behind a `Disclosure`.
 */
export function FindingsPanel({
  title = "Reviewers & findings",
  headerAccessory,
  actors,
  findings,
  defaultActorId = null,
  defaultExpandedId = null,
  defaultAgreedOnly = false,
  maxVisible = 5,
  emptyMessage = "No review findings logged yet.",
  className,
}: FindingsPanelProps) {
  const [selectedActorId, setSelectedActorId] = useState<string | null>(defaultActorId);
  const [severity, setSeverity] = useState<SeverityFilter>("all");
  const [agreedOnly, setAgreedOnly] = useState(defaultAgreedOnly);
  const [expandedId, setExpandedId] = useState<string | null>(defaultExpandedId);
  const [rovingIdx, setRovingIdx] = useState(0);
  const rowRefs = useRef<(HTMLButtonElement | null)[]>([]);

  const actorNameById = new Map(actors.map(a => [a.id, a.name]));

  // Count independent reviewers who flagged each overlap key (file:line agreement, Q2-a).
  const overlapActors = new Map<string, Set<string>>();
  for (const item of findings) {
    const key = item.overlapKey ?? item.location;
    if (!key) continue;
    const set = overlapActors.get(key) ?? new Set<string>();
    set.add(item.actorId);
    overlapActors.set(key, set);
  }
  const sharedKeys = new Set(
    [...overlapActors.entries()].filter(([, set]) => set.size > 1).map(([key]) => key)
  );

  const visibleFindings = findings.filter(item => {
    if (selectedActorId && item.actorId !== selectedActorId) return false;
    if (severity !== "all" && item.severity !== severity) return false;
    if (agreedOnly) {
      const key = item.overlapKey ?? item.location;
      if (!key || !sharedKeys.has(key)) return false;
    }
    return true;
  });

  const primaryFindings = visibleFindings.slice(0, maxVisible);
  const overflowFindings = visibleFindings.slice(maxVisible);
  const firstOpenBlockerId =
    visibleFindings.find(f => f.severity === "blocker" && f.disposition === "open")?.id ?? null;

  const handleRowKeyDown = (event: KeyboardEvent<HTMLButtonElement>, idx: number) => {
    if (event.key === "Escape" && expandedId) {
      event.preventDefault();
      setExpandedId(null);
      return;
    }
    const move: Record<string, number> = {
      ArrowDown: idx + 1,
      ArrowUp: idx - 1,
      Home: 0,
      End: primaryFindings.length - 1,
    };
    const next = move[event.key];
    if (next === undefined || primaryFindings.length === 0) return;
    event.preventDefault();
    const clamped = Math.max(0, Math.min(primaryFindings.length - 1, next));
    setRovingIdx(clamped);
    rowRefs.current[clamped]?.focus();
  };

  const renderFindingRow = (finding: FindingRecord, idx: number) => {
    const key = finding.overlapKey ?? finding.location;
    const agreedCount = key ? (overlapActors.get(key)?.size ?? 1) : 1;
    const isExpanded = expandedId === finding.id;
    return (
      <FindingItemRow
        actorName={actorNameById.get(finding.actorId) ?? finding.actorId}
        agreedCount={agreedCount}
        buttonRef={el => {
          rowRefs.current[idx] = el;
        }}
        expanded={isExpanded}
        finding={finding}
        key={finding.id}
        onKeyDown={event => handleRowKeyDown(event, idx)}
        onToggle={() => {
          setRovingIdx(idx);
          setExpandedId(isExpanded ? null : finding.id);
        }}
        showRedGlyph={finding.id === firstOpenBlockerId}
        tabIndex={idx === Math.min(rovingIdx, Math.max(0, primaryFindings.length - 1)) ? 0 : -1}
      />
    );
  };

  return (
    <section
      aria-label={title}
      className={cn("@container/findings flex min-w-0 flex-col gap-4", className)}
      data-slot="findings-panel"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1">
          {title ? (
            <h3 className="m-0 text-meta font-medium text-muted-foreground">{title}</h3>
          ) : null}
          {headerAccessory}
        </div>
        {sharedKeys.size > 0 ? (
          <span className="text-xs text-subtle tabular-nums">
            {sharedKeys.size} {sharedKeys.size === 1 ? "shared spot" : "shared spots"}
          </span>
        ) : null}
      </div>

      {actors.length > 0 ? (
        <div className="flex flex-col gap-2" data-slot="findings-actors">
          {actors.map(actor => {
            const actorFindings = findings.filter(f => f.actorId === actor.id);
            const blockers = actorFindings.filter(
              f => f.severity === "blocker" && f.disposition === "open"
            ).length;
            const selected = selectedActorId === actor.id;
            return (
              <FindingActorRow
                actor={actor}
                blockerCount={blockers}
                dimmed={selectedActorId !== null && !selected}
                key={actor.id}
                onToggle={() => setSelectedActorId(selected ? null : actor.id)}
                selected={selected}
              />
            );
          })}
        </div>
      ) : null}

      <div className="flex flex-wrap items-center justify-between gap-2">
        <PillGroup
          aria-label="Filter findings"
          items={SEVERITY_ITEMS}
          onChange={setSeverity}
          size="sm"
          value={severity}
        />

        {sharedKeys.size > 0 ? (
          <button
            aria-pressed={agreedOnly}
            className={cn(
              "inline-flex h-7 items-center rounded-pill border px-2.5 text-xs tabular-nums outline-none",
              "transition-colors duration-fast focus-visible:shadow-focus-ring",
              agreedOnly
                ? "border-line-strong bg-selected font-medium text-fg-strong"
                : "border-line bg-canvas text-muted-foreground hover:bg-surface-2 hover:text-fg"
            )}
            onClick={() => setAgreedOnly(prev => !prev)}
            type="button"
          >
            Both agree ({sharedKeys.size})
          </button>
        ) : null}
      </div>

      {visibleFindings.length === 0 ? (
        <p className="m-0 rounded-lg border border-dashed border-line px-4 py-6 text-center text-small-body text-muted-foreground">
          {emptyMessage}
        </p>
      ) : (
        <div className="flex flex-col gap-2.5">
          <ul className="m-0 flex list-none flex-col gap-2 p-0" data-slot="findings-list">
            {primaryFindings.map((finding, idx) => renderFindingRow(finding, idx))}
          </ul>

          {overflowFindings.length > 0 ? (
            <Disclosure
              label={`Show ${overflowFindings.length} more findings`}
              size="sm"
              variant="inline"
            >
              <ul className="m-0 flex list-none flex-col gap-2 p-0">
                {overflowFindings.map((finding, idx) =>
                  renderFindingRow(finding, primaryFindings.length + idx)
                )}
              </ul>
            </Disclosure>
          ) : null}
        </div>
      )}
    </section>
  );
}
