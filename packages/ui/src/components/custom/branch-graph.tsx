"use client";
import type { Locale } from "@compozy/i18n";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import { useState, type KeyboardEvent, type ReactNode } from "react";

import { ChevronRight } from "../../icons";
import { cn } from "../../lib/utils";
import { CommitExpandedDetail } from "./branch-graph-detail";
import { BranchRowGutter } from "./branch-graph-gutter";
import {
  layoutBranchCommits,
  type BranchGraphCommit,
  type PlacedBranchCommit,
} from "./branch-graph-rail";
import { useRovingRows } from "./hooks/use-roving-rows";

export type { BranchCommitStatus, BranchGraphCommit } from "./branch-graph-rail";

export interface BranchGraphProps {
  /** Optional sentence-case heading above the graph. */
  title?: string;
  /** Optional accessory beside the title (for example a `HelpTip`). */
  headerAccessory?: ReactNode;
  /** Main branch name (kept in the accessible name, hidden from the calm surface). */
  branch: string;
  /** Current HEAD commit SHA (for example `"e12f94b"`). */
  headSha?: string;
  /** Ordered commits, newest first. */
  commits: readonly BranchGraphCommit[];
  defaultExpandedId?: string | null;
  /** Called with the expanded commit id, or `null` when the commit collapses. */
  onSelectCommit?: (id: string | null) => void;
  emptyMessage?: string;
  className?: string;
}

function commitStatusText(item: PlacedBranchCommit, locale: Locale): string {
  switch (item.commit.status) {
    case "conflict":
      return m.ui_controls_resolving_overlap({}, { locale });
    case "failed":
      return m.ui_controls_stopped_before_landing({}, { locale });
    case "integrating":
      return m.ui_controls_combining_now({}, { locale });
    default:
      return item.isHead
        ? m.ui_controls_latest({}, { locale })
        : m.ui_controls_landed({}, { locale });
  }
}

function BranchCommitRowButton({
  item,
  expanded,
  tabIndex,
  rowRef,
  onToggle,
  onKeyDown,
  onHover,
}: {
  item: PlacedBranchCommit;
  expanded: boolean;
  tabIndex: 0 | -1;
  rowRef: (element: HTMLButtonElement | null) => void;
  onToggle: () => void;
  onKeyDown: (event: KeyboardEvent<HTMLButtonElement>) => void;
  onHover: (id: string | null) => void;
}) {
  const locale = useLocale();
  const { commit, isHead } = item;
  const emphasized = commit.status !== "landed" || isHead;

  return (
    <button
      aria-expanded={expanded}
      className={cn(
        "flex min-h-13 min-w-0 flex-1 flex-col justify-center gap-1 rounded-md px-2.5 py-2 text-start outline-none",
        "transition-colors duration-fast hover:bg-surface-2 focus-visible:shadow-focus-ring",
        expanded && "bg-selected"
      )}
      data-commit-id={commit.id}
      data-slot="branch-graph-row"
      data-status={commit.status}
      onClick={onToggle}
      onKeyDown={onKeyDown}
      onMouseEnter={() => onHover(commit.id)}
      onMouseLeave={() => onHover(null)}
      ref={rowRef}
      tabIndex={tabIndex}
      type="button"
    >
      <div className="flex min-w-0 items-start gap-2">
        <span
          className={cn(
            "min-w-0 flex-1 wrap-anywhere text-small-body leading-snug font-medium text-fg-strong",
            !expanded && "line-clamp-2"
          )}
        >
          {commit.title}
        </span>
        <ChevronRight
          aria-hidden="true"
          className={cn(
            "mt-0.5 size-3.5 shrink-0 text-subtle transition-transform duration-fast motion-reduce:transition-none",
            expanded && "rotate-90"
          )}
        />
      </div>

      <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-xs text-subtle tabular-nums">
        <span className={cn("shrink-0", emphasized ? "font-medium text-fg-2" : "text-subtle")}>
          {commitStatusText(item, locale)}
        </span>
        {item.isConflictPartner && commit.status === "landed" ? (
          <span className="shrink-0 rounded-xs bg-surface-2 px-1.5 py-0.5 text-xs font-medium text-fg">
            {m.ui_controls_file_overlap({}, { locale })}
          </span>
        ) : null}
        {commit.timeLabel ? (
          <span className="ms-auto min-w-0 wrap-anywhere text-subtle">{commit.timeLabel}</span>
        ) : null}
      </div>
    </button>
  );
}

/**
 * Multi-lane fork-and-merge branch graph ported from AffectUI `agent-branches-clean.tsx`
 * and `rewind-branches-clean.tsx`. Draws the shared spine on lane 0 with side columns
 * curving out from each branch's base and landing back in. Commit titles stay plain and
 * readable; hashes, branches, and trailers expand on click. Read-only apart from copying a SHA.
 */
export function BranchGraph({
  title: providedTitle,
  headerAccessory,
  branch,
  headSha,
  commits,
  defaultExpandedId = null,
  onSelectCommit,
  emptyMessage: providedEmptyMessage,
  className,
}: BranchGraphProps) {
  const locale = useLocale();
  const title =
    providedTitle === undefined ? m.ui_controls_landed_changes({}, { locale }) : providedTitle;
  const emptyMessage =
    providedEmptyMessage === undefined
      ? m.ui_controls_nothing_has_landed_yet({}, { locale })
      : providedEmptyMessage;
  const [expandedId, setExpandedId] = useState<string | null>(defaultExpandedId);
  const [hoveredId, setHoveredId] = useState<string | null>(null);

  const selectCommit = (id: string | null) => {
    setExpandedId(id);
    onSelectCommit?.(id);
  };
  const roving = useRovingRows({
    count: commits.length,
    onEscape: () => {
      if (!expandedId) return false;
      selectCommit(null);
      return true;
    },
  });

  const headId = headSha ? commits.find(c => c.sha === headSha)?.id : undefined;
  const layout = layoutBranchCommits(commits, headId);
  let landedCount = 0;
  for (const commit of commits) if (commit.status === "landed") landedCount += 1;
  const highlightedId = hoveredId ?? expandedId;
  const heading = title || m.ui_controls_landed_changes({}, { locale });

  return (
    <section
      aria-label={m.ui_controls_branch_heading({ heading, branch }, { locale })}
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
          <span className="shrink-0 text-xs text-subtle tabular-nums">
            {landedCount === 1
              ? m.ui_controls_1_landed({}, { locale })
              : m.ui_controls_landed_2(
                  { landedCount: landedCount.toLocaleString(locale) },
                  { locale }
                )}
          </span>
        ) : null}
      </div>

      {layout.rows.length === 0 ? (
        <p className="m-0 rounded-lg border border-dashed border-line px-4 py-6 text-center text-small-body text-muted-foreground">
          {emptyMessage}
        </p>
      ) : (
        <ol className="m-0 flex list-none flex-col p-0" data-slot="branch-graph-list">
          {layout.rows.map((item, idx) => {
            const expanded = expandedId === item.commit.id;
            return (
              <li className="relative flex flex-col" key={item.commit.id}>
                <div className="flex items-stretch">
                  <BranchRowGutter
                    gutterWidth={layout.gutterWidth}
                    highlightedId={highlightedId}
                    item={item}
                  />
                  <BranchCommitRowButton
                    expanded={expanded}
                    item={item}
                    onHover={setHoveredId}
                    onKeyDown={event => roving.handleKeyDown(event, idx)}
                    onToggle={() => {
                      roving.setActiveIndex(idx);
                      selectCommit(expanded ? null : item.commit.id);
                    }}
                    rowRef={roving.registerRow(idx)}
                    tabIndex={roving.tabIndexFor(idx)}
                  />
                </div>

                {expanded ? (
                  <CommitExpandedDetail
                    commit={item.commit}
                    gutterWidth={layout.gutterWidth}
                    highlightedId={highlightedId}
                    lanesBelow={item.lanesBelow}
                    mainBelow={item.mainBelow}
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
