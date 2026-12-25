"use client";
import { localizedLabel } from "../../lib/localized-label";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import { useState, type ReactNode } from "react";

import { Check, ChevronRight } from "../../icons";
import { cn } from "../../lib/utils";
import {
  buildConflictRows,
  conflictStatusText,
  countConflicts,
  pickFocusedRow,
  type ConflictMatrixColumn,
  type ConflictMatrixFile,
} from "./conflict-matrix-model";
import { ConflictFocusCard, ConflictMatrixTable } from "./conflict-matrix-parts";

export type {
  ConflictMatrixColumn,
  ConflictMatrixEdit,
  ConflictMatrixFile,
} from "./conflict-matrix-model";

export interface ConflictMatrixProps {
  title?: string;
  headerAccessory?: ReactNode;
  columns: readonly ConflictMatrixColumn[];
  /** Files with each column's edited line span. `resolvedBy` marks a settled overlap. */
  files: readonly ConflictMatrixFile[];
  /** Hide the inline overlap detail card when a dedicated status card sits beside the matrix. */
  hideFocusCard?: boolean;
  emptyMessage?: string;
  className?: string;
}

const QUIET_TOGGLE_CLASS =
  "rounded-sm px-2 py-1 text-xs text-muted-foreground outline-none transition-colors duration-fast hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-ring";

function ConflictMatrixHeading({ title, accessory }: { title: string; accessory?: ReactNode }) {
  return (
    <div className="flex items-center gap-1">
      {title ? <h3 className="m-0 text-meta font-medium text-muted-foreground">{title}</h3> : null}
      {accessory}
    </div>
  );
}

/**
 * Read-only file-by-column overlap matrix ported from AffectUI `conflict-radar-clean.tsx`.
 * Detects overlapping line spans across parallel columns, marks open and settled overlaps, and
 * shows one file's overlap detail. With no overlap it folds into a one-line calm summary.
 */
export function ConflictMatrix({
  title: providedTitle,
  headerAccessory,
  columns,
  files,
  hideFocusCard = false,
  emptyMessage: providedEmptyMessage,
  className,
}: ConflictMatrixProps) {
  const locale = useLocale();
  const title = localizedLabel(providedTitle, m.ui_controls_file_conflicts, locale);
  const emptyMessage = localizedLabel(
    providedEmptyMessage,
    m.ui_controls_no_overlapping_file_edits,
    locale
  );
  const [selectedPath, setSelectedPath] = useState<string | null>(null);
  const [calmExpanded, setCalmExpanded] = useState(false);

  const rows = buildConflictRows(files);
  const counts = countConflicts(rows);
  const focusedRow = pickFocusedRow(rows, selectedPath);
  const isCalm = counts.overlapping === 0;
  const label = title || m.ui_controls_file_conflicts({}, { locale });

  if (isCalm && !calmExpanded) {
    return (
      <section
        aria-label={label}
        className={cn("flex min-w-0 items-center justify-between gap-2", className)}
        data-slot="conflict-matrix"
        data-state="calm"
      >
        <div className="flex min-w-0 items-center gap-2 text-meta">
          <Check aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
          <ConflictMatrixHeading accessory={headerAccessory} title={title} />
          <span className="truncate text-xs text-subtle tabular-nums">
            {rows.length === 1
              ? m.ui_controls_0_conflicts_across_1_file({}, { locale })
              : m.ui_controls_0_conflicts_across_files(
                  { count: rows.length.toLocaleString(locale) },
                  { locale }
                )}
          </span>
        </div>
        {rows.length > 0 ? (
          <button
            aria-expanded={false}
            className={cn("inline-flex shrink-0 items-center gap-0.5", QUIET_TOGGLE_CLASS)}
            onClick={() => setCalmExpanded(true)}
            type="button"
          >
            <span>{m.ui_controls_show_files({}, { locale })}</span>
            <ChevronRight aria-hidden="true" className="size-3" />
          </button>
        ) : null}
      </section>
    );
  }

  return (
    <section
      aria-label={label}
      className={cn("flex min-w-0 flex-col gap-3", className)}
      data-slot="conflict-matrix"
      data-state={counts.open > 0 ? "open" : isCalm ? "calm" : "settled"}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <ConflictMatrixHeading accessory={headerAccessory} title={title} />
        <div className="flex items-center gap-2">
          <span className="text-xs text-subtle tabular-nums">
            {conflictStatusText(counts, locale)}
          </span>
          {isCalm ? (
            <button
              aria-expanded
              className={QUIET_TOGGLE_CLASS}
              onClick={() => setCalmExpanded(false)}
              type="button"
            >
              {m.ui_controls_hide_files({}, { locale })}
            </button>
          ) : null}
        </div>
      </div>

      {rows.length === 0 ? (
        <p className="m-0 text-meta text-muted-foreground">{emptyMessage}</p>
      ) : (
        <ConflictMatrixTable
          caption={m.ui_controls_which_columns_edited_each_file({ label }, { locale })}
          columns={columns}
          focusedPath={focusedRow?.file.path ?? null}
          onSelect={setSelectedPath}
          rows={rows}
        />
      )}

      {!hideFocusCard && focusedRow ? (
        <ConflictFocusCard columns={columns} row={focusedRow} />
      ) : null}
    </section>
  );
}
