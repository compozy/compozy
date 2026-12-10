"use client";

import { useState, type CSSProperties, type ReactNode } from "react";

import { Check, ChevronRight } from "../../icons";
import { cn } from "../../lib/utils";
import { StateGlyph } from "./state-glyph";

export interface ConflictMatrixColumn {
  id: string;
  label: string;
  subtitle?: string;
  avatar?: ReactNode;
  status?: "running" | "done";
}

export interface ConflictMatrixEdit {
  columnId: string;
  lines: readonly [number, number];
  summary?: string;
}

export interface ConflictMatrixFile {
  path: string;
  edits: readonly ConflictMatrixEdit[];
}

export interface ConflictMatrixProps {
  title?: string;
  headerAccessory?: ReactNode;
  columns: readonly ConflictMatrixColumn[];
  files: readonly ConflictMatrixFile[];
  /** Map of `filePath -> keptColumnId` for overlaps already settled by the conductor. */
  resolved?: Record<string, string>;
  /** Hide the inline overlap detail card when a dedicated status card sits beside the matrix. */
  hideFocusCard?: boolean;
  emptyMessage?: string;
  className?: string;
}

interface DetectedConflict {
  columnIds: string[];
  from: number;
  to: number;
}

function detectOverlap(file: ConflictMatrixFile): DetectedConflict | null {
  const ids = new Set<string>();
  let from = Infinity;
  let to = -Infinity;
  file.edits.forEach((a, idx) => {
    file.edits.slice(idx + 1).forEach(b => {
      if (a.columnId === b.columnId) return;
      const [a0, a1] = [Math.min(a.lines[0], a.lines[1]), Math.max(a.lines[0], a.lines[1])];
      const [b0, b1] = [Math.min(b.lines[0], b.lines[1]), Math.max(b.lines[0], b.lines[1])];
      if (a0 > b1 || b0 > a1) return;
      ids.add(a.columnId).add(b.columnId);
      from = Math.min(from, a0, b0);
      to = Math.max(to, a1, b1);
    });
  });
  return ids.size > 0 ? { columnIds: [...ids], from, to } : null;
}

function splitPath(path: string): [string, string] {
  const idx = path.lastIndexOf("/") + 1;
  return [path.slice(0, idx), path.slice(idx)];
}

/**
 * Read-only file-by-part overlap matrix ported from AffectUI `conflict-radar-clean.tsx`.
 * Automatically detects overlapping line spans across parallel parts, highlights active
 * conductor merges vs settled overlaps, and lets the operator inspect each file's details.
 */
export function ConflictMatrix({
  title = "File conflicts",
  headerAccessory,
  columns,
  files,
  resolved = {},
  hideFocusCard = false,
  emptyMessage = "No overlapping file edits across parts.",
  className,
}: ConflictMatrixProps) {
  const [focusedPath, setFocusedPath] = useState<string | null>(null);
  const [calmExpanded, setCalmExpanded] = useState(false);

  const rows = files.map(file => {
    const conflict = detectOverlap(file);
    const pick =
      conflict && resolved[file.path] && conflict.columnIds.includes(resolved[file.path]!)
        ? resolved[file.path]
        : undefined;
    const state = conflict ? (pick ? "settled" : "conflict") : "clean";
    return { file, conflict, pick, state } as const;
  });

  const openConflicts = rows.filter(r => r.state === "conflict");
  const allConflicts = rows.filter(r => r.conflict !== null);
  const focusedRow =
    rows.find(r => r.conflict !== null && r.file.path === focusedPath) ??
    openConflicts[0] ??
    allConflicts[allConflicts.length - 1] ??
    null;

  const colCount = Math.max(1, columns.length);
  const isCalm = allConflicts.length === 0;

  if (isCalm && !calmExpanded) {
    return (
      <section
        aria-label={title}
        className={cn("flex min-w-0 items-center justify-between gap-2", className)}
        data-slot="conflict-matrix"
      >
        <div className="flex min-w-0 items-center gap-2 text-meta">
          <Check aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
          <div className="flex items-center gap-1">
            <h3 className="m-0 text-meta font-medium text-muted-foreground">{title}</h3>
            {headerAccessory}
          </div>
          <span className="truncate text-xs text-subtle tabular-nums">
            0 conflicts across {rows.length} {rows.length === 1 ? "file" : "files"}
          </span>
        </div>
        {rows.length > 0 ? (
          <button
            aria-expanded={false}
            className="inline-flex shrink-0 items-center gap-0.5 rounded-sm px-2 py-1 text-xs text-muted-foreground outline-none transition-colors duration-fast hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-ring"
            onClick={() => setCalmExpanded(true)}
            type="button"
          >
            <span>Show files</span>
            <ChevronRight aria-hidden="true" className="size-3" />
          </button>
        ) : null}
      </section>
    );
  }

  return (
    <section
      aria-label={title}
      className={cn("flex min-w-0 flex-col gap-3", className)}
      data-slot="conflict-matrix"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1">
          <h3 className="m-0 text-meta font-medium text-muted-foreground">{title}</h3>
          {headerAccessory}
        </div>
        <div className="flex items-center gap-2">
          <span className="text-xs text-subtle tabular-nums">
            {openConflicts.length > 0
              ? `${openConflicts.length} ${openConflicts.length === 1 ? "conflict" : "conflicts"} open`
              : allConflicts.length > 0
                ? `${allConflicts.length} resolved`
                : "0 conflicts"}
          </span>
          {isCalm ? (
            <button
              aria-expanded
              className="rounded-sm px-2 py-1 text-xs text-muted-foreground outline-none transition-colors duration-fast hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-ring"
              onClick={() => setCalmExpanded(false)}
              type="button"
            >
              Hide
            </button>
          ) : null}
        </div>
      </div>

      {rows.length === 0 ? (
        <p className="m-0 text-meta text-muted-foreground">{emptyMessage}</p>
      ) : (
        <div
          className="overflow-x-auto rounded-md border border-line bg-canvas"
          role="table"
          aria-label="Files touched by slice branch"
        >
          <div
            className="grid items-center gap-2 border-b border-line-soft bg-sunken px-2.5 py-1.5 text-micro text-subtle"
            role="row"
            style={
              {
                gridTemplateColumns: `minmax(124px, 1fr) repeat(${colCount}, minmax(48px, 62px))`,
              } as CSSProperties
            }
          >
            <span role="columnheader">File</span>
            {columns.map(col => (
              <span
                className="truncate text-center text-micro font-medium text-fg-2"
                key={col.id}
                role="columnheader"
                title={col.subtitle ? `${col.id} · ${col.subtitle}` : col.label}
              >
                {col.label}
              </span>
            ))}
          </div>

          <div className="divide-y divide-line-soft">
            {rows.map(row => {
              const [, name] = splitPath(row.file.path);
              const isSelected = focusedRow?.file.path === row.file.path;
              return (
                <div
                  className={cn(
                    "grid items-center gap-2 px-2.5 py-2 text-micro transition-colors duration-fast",
                    row.conflict && "cursor-pointer hover:bg-surface-2",
                    isSelected && row.conflict && "bg-selected/70"
                  )}
                  key={row.file.path}
                  onClick={() => {
                    if (row.conflict) setFocusedPath(row.file.path);
                  }}
                  role="row"
                  style={
                    {
                      gridTemplateColumns: `minmax(124px, 1fr) repeat(${colCount}, minmax(48px, 62px))`,
                    } as CSSProperties
                  }
                >
                  <span className="flex min-w-0 items-center gap-1.5" role="cell">
                    {row.state === "conflict" ? (
                      <StateGlyph size="sm" state="attention" still />
                    ) : row.state === "settled" ? (
                      <Check aria-hidden="true" className="size-3 shrink-0 text-subtle" />
                    ) : null}
                    <span
                      className="min-w-0 truncate font-mono font-medium text-fg"
                      title={row.file.path}
                    >
                      {name}
                    </span>
                  </span>

                  {columns.map(col => {
                    const edit = row.file.edits.find(e => e.columnId === col.id);
                    const inConflict = row.conflict?.columnIds.includes(col.id) ?? false;
                    const kept = row.pick === col.id;
                    const lost = row.state === "settled" && inConflict && !kept;
                    return (
                      <span
                        className="flex h-4 items-center justify-center"
                        key={col.id}
                        role="cell"
                        title={
                          edit
                            ? `${col.label}: lines ${edit.lines[0]} to ${edit.lines[1]}`
                            : `${col.label}: untouched`
                        }
                      >
                        {edit ? (
                          <span
                            className={cn(
                              "block h-1.5 w-6 rounded-pill",
                              kept
                                ? "bg-fg-strong"
                                : row.state === "conflict" && inConflict
                                  ? "bg-attn"
                                  : lost
                                    ? "bg-line"
                                    : "bg-line-strong"
                            )}
                          />
                        ) : (
                          <span className="block size-1 rounded-pill bg-line-soft" />
                        )}
                      </span>
                    );
                  })}
                </div>
              );
            })}
          </div>
        </div>
      )}

      {!hideFocusCard && focusedRow?.conflict ? (
        <div
          className="flex flex-col gap-3 rounded-lg border border-line bg-canvas-soft p-4 text-small-body"
          data-slot="conflict-matrix-focus"
        >
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="font-mono text-xs font-medium text-fg-strong">
              {focusedRow.file.path} · lines {focusedRow.conflict.from} to {focusedRow.conflict.to}
            </span>
            <span className="text-xs text-subtle">
              {focusedRow.pick
                ? `Resolved · kept ${columns.find(c => c.id === focusedRow.pick)?.subtitle ?? focusedRow.pick}`
                : "Conductor combining changes"}
            </span>
          </div>

          <div className="flex flex-col gap-2">
            {focusedRow.conflict.columnIds.map(colId => {
              const col = columns.find(c => c.id === colId);
              const edit = focusedRow.file.edits.find(e => e.columnId === colId);
              const isKept = focusedRow.pick === colId;
              return (
                <div
                  className={cn(
                    "flex flex-col gap-1 rounded-md border px-3 py-2.5",
                    isKept
                      ? "border-line-strong bg-selected text-fg-strong"
                      : "border-line-soft bg-canvas text-fg"
                  )}
                  key={colId}
                >
                  <span className="flex items-center justify-between gap-2 text-small-body font-medium text-fg-strong">
                    <span className="truncate">{col?.subtitle ?? col?.label ?? colId}</span>
                    {isKept ? (
                      <span className="shrink-0 whitespace-nowrap rounded-xs bg-surface-2 px-1.5 py-0.5 text-xs font-normal text-muted-foreground">
                        Kept
                      </span>
                    ) : null}
                  </span>
                  {edit?.summary ? (
                    <span className="text-meta leading-relaxed text-muted-foreground">
                      {edit.summary}
                    </span>
                  ) : null}
                </div>
              );
            })}
          </div>
        </div>
      ) : null}
    </section>
  );
}
