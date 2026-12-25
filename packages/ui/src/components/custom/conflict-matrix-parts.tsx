"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import { Check } from "../../icons";
import { cn } from "../../lib/utils";
import {
  editSpanText,
  fileName,
  recordedConflictNote,
  type ConflictMatrixColumn,
  type ConflictRow,
} from "./conflict-matrix-model";
import { StateGlyph } from "./state-glyph";

const FILE_COLUMN_MIN_PX = 124;
const EDIT_COLUMN_PX = 56;

function editBarClass(row: ConflictRow, columnId: string): string {
  const inOverlap = row.overlap?.columnIds.includes(columnId) ?? false;
  if (row.keptColumnId === columnId) return "bg-fg-strong";
  if (row.state === "open" && (inOverlap || row.recordedOnly)) return "bg-attn";
  if (row.state === "settled" && inOverlap) return "bg-line";
  return "bg-line-strong";
}

function RowStateGlyph({ state }: { state: ConflictRow["state"] }) {
  const locale = useLocale();
  if (state === "open") {
    return (
      <StateGlyph
        label={m.ui_controls_open_overlap({}, { locale })}
        size="sm"
        state="attention"
        still
      />
    );
  }
  if (state === "settled") {
    return (
      <Check
        aria-label={m.ui_controls_settled_overlap({}, { locale })}
        className="size-3 shrink-0 text-subtle"
        role="img"
      />
    );
  }
  return null;
}

function FileCell({
  row,
  glyphSlot,
  selected,
  onSelect,
}: {
  row: ConflictRow;
  /** Keeps the glyph column on this row, so every file name starts on one line. */
  glyphSlot: boolean;
  selected: boolean;
  onSelect: (path: string) => void;
}) {
  const locale = useLocale();
  const content = (
    <>
      {glyphSlot ? (
        <span className="grid size-3 shrink-0 place-items-center">
          <RowStateGlyph state={row.state} />
        </span>
      ) : null}
      <span className="min-w-0 truncate font-mono font-medium text-fg" title={row.file.path}>
        {fileName(row.file.path)}
      </span>
    </>
  );

  if (row.recordedOnly) {
    return (
      <span className="flex min-w-0 flex-col gap-0.5">
        <span className="flex min-w-0 items-center gap-1.5">{content}</span>
        <span
          className="truncate pl-4.5 text-micro text-subtle"
          data-slot="conflict-matrix-recorded"
          title={recordedConflictNote(locale)}
        >
          {recordedConflictNote(locale)}
        </span>
      </span>
    );
  }
  if (!row.overlap) {
    return <span className="flex min-w-0 items-center gap-1.5">{content}</span>;
  }
  // The button fills the padding of the cell, so the row highlights only where a click selects.
  return (
    <button
      aria-pressed={selected}
      className="-mx-2.5 -my-2 flex min-h-8 w-[calc(100%+--spacing(5))] min-w-0 items-center gap-1.5 rounded-xs px-2.5 py-2 text-left outline-none focus-visible:shadow-focus-inset"
      data-slot="conflict-matrix-file"
      onClick={() => onSelect(row.file.path)}
      type="button"
    >
      {content}
    </button>
  );
}

/** Files (rows) by columns. Each cell shows whether the column edited the file. */
export function ConflictMatrixTable({
  caption,
  columns,
  rows,
  focusedPath,
  onSelect,
}: {
  caption: string;
  columns: readonly ConflictMatrixColumn[];
  rows: readonly ConflictRow[];
  focusedPath: string | null;
  onSelect: (path: string) => void;
}) {
  const locale = useLocale();
  const glyphSlot = rows.some(row => row.state !== "clean");
  return (
    <div className="overflow-x-auto rounded-md border border-line bg-canvas">
      <table
        className="w-full table-fixed border-collapse text-micro"
        data-slot="conflict-matrix-table"
        style={{ minWidth: FILE_COLUMN_MIN_PX + columns.length * EDIT_COLUMN_PX }}
      >
        <caption className="sr-only">{caption}</caption>
        <colgroup>
          <col />
          {columns.map(col => (
            <col key={col.id} style={{ width: EDIT_COLUMN_PX }} />
          ))}
        </colgroup>
        <thead className="border-b border-line-soft bg-sunken text-subtle">
          <tr>
            <th className="px-2.5 py-1.5 text-left font-normal" scope="col">
              {m.ui_controls_file({}, { locale })}
            </th>
            {columns.map(col => (
              <th
                className="truncate px-1 py-1.5 text-center font-medium text-fg-2"
                key={col.id}
                scope="col"
                title={col.subtitle ? `${col.label} · ${col.subtitle}` : col.label}
              >
                {col.label}
              </th>
            ))}
          </tr>
        </thead>
        <tbody className="divide-y divide-line-soft">
          {rows.map(row => {
            const selected = Boolean(row.overlap) && focusedPath === row.file.path;
            return (
              <tr
                className={cn(
                  "transition-colors duration-fast",
                  row.overlap && "has-[[data-slot=conflict-matrix-file]:hover]:bg-surface-2",
                  selected && "bg-selected/70"
                )}
                data-state={row.state}
                key={row.file.path}
              >
                <th className="px-2.5 py-2 text-left font-normal" scope="row">
                  <FileCell
                    glyphSlot={glyphSlot}
                    onSelect={onSelect}
                    row={row}
                    selected={selected}
                  />
                </th>
                {columns.map(col => {
                  const edit = row.file.edits.find(e => e.columnId === col.id);
                  const spanText = editSpanText(col.label, edit, locale);
                  return (
                    <td className="px-1 py-2" key={col.id} title={spanText}>
                      <span className="sr-only">{spanText}</span>
                      <span aria-hidden="true" className="flex h-4 items-center justify-center">
                        {edit ? (
                          <span
                            className={cn(
                              "block h-1.5 w-6 rounded-pill",
                              editBarClass(row, col.id)
                            )}
                          />
                        ) : (
                          <span className="block size-1 rounded-pill bg-line-soft" />
                        )}
                      </span>
                    </td>
                  );
                })}
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

/** Detail card for the focused overlap: line span, state and each column's edit summary. */
export function ConflictFocusCard({
  row,
  columns,
}: {
  row: ConflictRow;
  columns: readonly ConflictMatrixColumn[];
}) {
  const locale = useLocale();
  if (!row.overlap) return null;
  const columnById = new Map(columns.map(col => [col.id, col]));
  const plainName = (id: string) => {
    const col = columnById.get(id);
    return col?.subtitle ?? col?.label ?? id;
  };

  return (
    <div
      className="flex flex-col gap-3 rounded-lg border border-line bg-canvas-soft p-4 text-small-body"
      data-slot="conflict-matrix-focus"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="font-mono text-xs font-medium text-fg-strong">
          {row.file.path} {m.ui_controls_lines({}, { locale })} {row.overlap.from}{" "}
          {m.ui_controls_to({}, { locale })} {row.overlap.to}
        </span>
        <span className="text-xs text-subtle">
          {row.keptColumnId
            ? m.ui_controls_resolved_kept({ plainName: plainName(row.keptColumnId) }, { locale })
            : m.ui_controls_combining_changes({}, { locale })}
        </span>
      </div>

      <div className="flex flex-col gap-2">
        {row.overlap.columnIds.map(colId => {
          const edit = row.file.edits.find(e => e.columnId === colId);
          const isKept = row.keptColumnId === colId;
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
                <span className="truncate">{plainName(colId)}</span>
                {isKept ? (
                  <span className="shrink-0 whitespace-nowrap rounded-xs bg-surface-2 px-1.5 py-0.5 text-xs font-normal text-muted-foreground">
                    {m.ui_controls_kept({}, { locale })}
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
  );
}
