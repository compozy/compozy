"use client";

import { useRef, useState, type KeyboardEvent, type ReactNode } from "react";

import { ChevronRight } from "../../icons";
import { cn } from "../../lib/utils";
import { CommitExpandedDetail } from "./branch-graph-detail";
import { BranchRowGutter } from "./branch-graph-gutter";
import { layoutBranchCommits, type BranchGraphCommit } from "./branch-graph-rail";

export type { BranchCommitStatus, BranchGraphCommit } from "./branch-graph-rail";

export interface BranchGraphProps {
  /** Optional sentence-case heading above the graph. */
  title?: string;
  /** Optional accessory beside the title (for example a `HelpTip`). */
  headerAccessory?: ReactNode;
  /** Target integration branch name (kept in metadata/aria, hidden from calm surface by default). */
  branch: string;
  /** Current HEAD commit SHA (for example `"e12f94b"`). */
  headSha?: string;
  /** Ordered commits, newest first. */
  commits: readonly BranchGraphCommit[];
  defaultExpandedId?: string | null;
  onSelectCommit?: (id: string | null) => void;
  onCopySha?: (sha: string) => void;
  emptyMessage?: string;
  className?: string;
}

/**
 * Multi-lane fork-and-merge branch graph ported from AffectUI `agent-branches-clean.tsx`
 * and `rewind-branches-clean.tsx`. Draws the shared spine on lane 0 with side columns
 * curving out from each part's base and landing back in. Commit titles stay plain and
 * readable; hashes, branches, and trailers expand on click.
 */
export function BranchGraph({
  title = "Landed changes",
  headerAccessory,
  branch,
  headSha,
  commits,
  defaultExpandedId = null,
  onSelectCommit,
  onCopySha,
  emptyMessage = "No parts have landed yet.",
  className,
}: BranchGraphProps) {
  const [expandedId, setExpandedId] = useState<string | null>(defaultExpandedId);
  const [hoveredId, setHoveredId] = useState<string | null>(null);
  const [rovingIdx, setRovingIdx] = useState(0);
  const rowRefs = useRef<(HTMLButtonElement | null)[]>([]);

  const layout = layoutBranchCommits(commits, commits.find(c => c.sha === headSha)?.id);
  const landedCount = commits.filter(c => c.status === "landed").length;
  const highlightedId = hoveredId ?? expandedId;

  const toggleCommit = (id: string) => {
    const next = expandedId === id ? null : id;
    setExpandedId(next);
    onSelectCommit?.(next);
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLButtonElement>, index: number) => {
    if (event.key === "Escape" && expandedId) {
      event.preventDefault();
      setExpandedId(null);
      onSelectCommit?.(null);
      return;
    }
    const move: Record<string, number> = {
      ArrowDown: index + 1,
      ArrowUp: index - 1,
      Home: 0,
      End: layout.rows.length - 1,
    };
    const next = move[event.key];
    if (next === undefined || layout.rows.length === 0) return;
    event.preventDefault();
    const clamped = Math.max(0, Math.min(layout.rows.length - 1, next));
    setRovingIdx(clamped);
    rowRefs.current[clamped]?.focus();
  };

  return (
    <section
      aria-label={`${title || "Landed changes"} on ${branch}`}
      className={cn("flex min-w-0 flex-col gap-3", className)}
      data-slot="branch-graph"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1">
          {title ? (
            <h3 className="m-0 text-meta font-medium text-muted-foreground">{title}</h3>
          ) : null}
          {headerAccessory}
        </div>
        {landedCount > 0 ? (
          <span className="shrink-0 text-xs text-subtle tabular-nums">{landedCount} landed</span>
        ) : null}
      </div>

      {layout.rows.length === 0 ? (
        <p className="m-0 rounded-lg border border-dashed border-line px-4 py-6 text-center text-small-body text-muted-foreground">
          {emptyMessage}
        </p>
      ) : (
        <ol className="m-0 flex list-none flex-col p-0" data-slot="branch-graph-list">
          {layout.rows.map((item, idx) => {
            const { commit, isHead } = item;
            const isExpanded = expandedId === commit.id;
            const statusText =
              commit.status === "conflict"
                ? "Needs a choice"
                : commit.status === "failed"
                  ? "Stopped before landing"
                  : commit.status === "integrating"
                    ? "Combining now"
                    : isHead
                      ? "Latest"
                      : "Landed";

            return (
              <li className="relative flex flex-col" key={commit.id}>
                <div className="flex items-stretch">
                  <BranchRowGutter
                    gutterWidth={layout.gutterWidth}
                    highlightedId={highlightedId}
                    item={item}
                  />

                  <button
                    aria-expanded={isExpanded}
                    className={cn(
                      "flex min-h-13 min-w-0 flex-1 flex-col justify-center gap-1 rounded-md px-2.5 py-2 text-left outline-none",
                      "transition-colors duration-fast hover:bg-surface-2 focus-visible:shadow-focus-ring",
                      isExpanded && "bg-selected"
                    )}
                    data-commit-id={commit.id}
                    data-slot="branch-graph-row"
                    onClick={() => {
                      setRovingIdx(idx);
                      toggleCommit(commit.id);
                    }}
                    onKeyDown={event => handleKeyDown(event, idx)}
                    onMouseEnter={() => setHoveredId(commit.id)}
                    onMouseLeave={() => setHoveredId(null)}
                    ref={el => {
                      rowRefs.current[idx] = el;
                    }}
                    tabIndex={idx === Math.min(rovingIdx, layout.rows.length - 1) ? 0 : -1}
                    type="button"
                  >
                    <div className="flex min-w-0 items-start gap-2">
                      <span className="line-clamp-2 min-w-0 flex-1 text-small-body leading-snug font-medium text-fg-strong">
                        {commit.title}
                      </span>
                      <ChevronRight
                        aria-hidden="true"
                        className={cn(
                          "mt-0.5 size-3.5 shrink-0 text-subtle transition-transform duration-fast motion-reduce:transition-none",
                          isExpanded && "rotate-90"
                        )}
                      />
                    </div>

                    <div className="flex items-center gap-2 text-xs text-subtle tabular-nums">
                      <span
                        className={cn(
                          "shrink-0",
                          commit.status !== "landed" || isHead
                            ? "font-medium text-fg-2"
                            : "text-subtle"
                        )}
                      >
                        {statusText}
                      </span>
                      {item.isConflictPartner && commit.status === "landed" ? (
                        <span className="shrink-0 rounded-xs bg-surface-2 px-1.5 py-0.5 text-xs font-medium text-fg">
                          File overlap
                        </span>
                      ) : null}
                      {commit.timeLabel ? (
                        <span className="ml-auto shrink-0 text-subtle">{commit.timeLabel}</span>
                      ) : null}
                    </div>
                  </button>
                </div>

                {isExpanded ? (
                  <CommitExpandedDetail
                    commit={commit}
                    gutterWidth={layout.gutterWidth}
                    highlightedId={highlightedId}
                    lanesBelow={item.lanesBelow}
                    mainBelow={item.mainBelow}
                    onCopySha={onCopySha}
                  />
                ) : null}
              </li>
            );
          })}
        </ol>
      )}
    </section>
  );
}
