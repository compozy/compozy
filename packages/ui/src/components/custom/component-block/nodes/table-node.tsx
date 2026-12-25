import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * `table` node (AffectUI `data-table-clean.tsx` port): typed columns, a `highlight` row wash,
 * an optional totals row, an in-place "N more" disclosure, and the host "Copy as spreadsheet"
 * (TSV) footer action. Nothing animates.
 */
import { useState } from "react";

import { Check, ChevronDown, Copy } from "../../../../icons";
import { cn } from "../../../../lib/utils";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../../../table";
import { formatNumber, isFiniteNumber } from "../../chart/chart-format";
import { moreLabel, notShownLabel } from "../block-utils";
import { useCopyFeedback } from "../hooks/use-copy-feedback";
import type {
  TableCell as TableCellValue,
  TableColumn,
  TableNode,
  TableRow as TableRowData,
} from "../types";
import { TableCellContent, type TableAlignment } from "./table-cells";

const VISIBLE_ROWS = 8;
const NUMERIC_KINDS = new Set(["number", "delta", "bar", "sparkline"]);
const ALIGNMENT_CLASS: Record<TableAlignment, string> = {
  left: "text-left",
  center: "text-center",
  right: "text-right tabular-nums",
};

/**
 * The first column stays in place while the others scroll under it, so each fill is opaque: the
 * tint of its row mixed with the card, not a second translucent layer on top of the row.
 */
const STICKY_CELL = "sticky left-0 z-10";
const STICKY_FILL = {
  rest: "bg-card",
  highlighted: "bg-[color-mix(in_srgb,var(--color-surface-2)_55%,var(--color-card))]",
  totals: "bg-[color-mix(in_srgb,var(--color-surface-2)_35%,var(--color-card))]",
  active:
    "group-focus-within/trow:bg-sunken group-hover/trow:bg-[color-mix(in_srgb,var(--color-surface-2)_60%,var(--color-card))]",
};

function columnAlignment(column: TableColumn): TableAlignment {
  if (column.align === "end" || column.align === "right") return "right";
  if (column.align === "start" || column.align === "left") return "left";
  if (column.align === "center") return "center";
  return NUMERIC_KINDS.has(column.kind ?? "text") ? "right" : "left";
}

function cellAt(row: TableRowData, key: string): TableCellValue | undefined {
  return Object.hasOwn(row.cells, key) ? row.cells[key] : undefined;
}

function cellText(cell: TableCellValue | undefined, column: TableColumn): string {
  if (cell === undefined) return "";
  if (Array.isArray(cell)) return cell.join(",");
  if (typeof cell === "number") {
    return column.kind === "date"
      ? formatNumber(cell, "date")
      : formatNumber(cell, column.format ?? "number");
  }
  if (typeof cell === "string") return cell;
  return cell.text;
}

/** Tab-separated values: a header line, one line per row, then the totals line. */
function toTsv(
  columns: readonly TableColumn[],
  rows: readonly TableRowData[],
  totals?: TableRowData
): string {
  const line = (row: TableRowData) =>
    columns
      .map(column => cellText(cellAt(row, column.key), column).replace(/[\t\n\r]/gu, " "))
      .join("\t");
  const lines = [columns.map(column => column.label).join("\t")];
  for (const row of rows) lines.push(line(row));
  if (totals) lines.push(line(totals));
  return lines.join("\n");
}

/** Stable keys from row content; repeated rows get an occurrence suffix. */
function keyRows(columns: readonly TableColumn[], rows: readonly TableRowData[]) {
  const seen = new Map<string, number>();
  return rows.map((row, index) => {
    const signature = columns.map(column => cellText(cellAt(row, column.key), column)).join("␟");
    const count = seen.get(signature) ?? 0;
    seen.set(signature, count + 1);
    return { key: `${signature}#${count}`, row, index };
  });
}

function columnMaxima(
  columns: readonly TableColumn[],
  rows: readonly TableRowData[]
): Map<string, number> {
  const maxima = new Map<string, number>();
  for (const column of columns) {
    if (column.kind !== "bar") continue;
    let max = 0;
    for (const row of rows) {
      const value = cellAt(row, column.key);
      if (isFiniteNumber(value)) max = Math.max(max, value);
    }
    maxima.set(column.key, max);
  }
  return maxima;
}

export function TableNodeView({ columns, rows, totals, highlight, overflow }: TableNode["props"]) {
  const locale = useLocale();
  const [expanded, setExpanded] = useState(false);
  const { copied, copy } = useCopyFeedback(1800);
  if (columns.length === 0) return null;

  const keyed = keyRows(columns, rows);
  const shown = expanded ? keyed : keyed.slice(0, VISIBLE_ROWS);
  const hidden = rows.length - VISIBLE_ROWS;
  const maxima = columnMaxima(columns, rows);
  const truncated = typeof overflow === "number" && overflow > 0 ? overflow : 0;

  return (
    <div
      className="-mx-4 border-y border-line-soft last:border-b-0"
      data-slot="component-block-table"
    >
      <Table className="text-small-body" overflowX="auto">
        <TableHeader className="[&_tr]:border-line-soft">
          <TableRow className="hover:bg-transparent">
            {columns.map((column, colIndex) => (
              <TableHead
                className={cn(
                  "h-8 px-2.5 text-eyebrow font-medium text-subtle first:pl-4 last:pr-4",
                  colIndex === 0 && cn(STICKY_CELL, STICKY_FILL.rest),
                  ALIGNMENT_CLASS[columnAlignment(column)]
                )}
                key={column.key}
              >
                {column.label}
              </TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {shown.map(({ key, row, index }) => {
            const highlighted = highlight === index;
            return (
              <TableRow
                className={cn(
                  "group/trow border-line-soft hover:bg-surface-2/60",
                  highlighted && "bg-surface-2/55"
                )}
                data-highlighted={highlighted ? "true" : undefined}
                key={key}
              >
                {columns.map((column, colIndex) => (
                  <TableCell
                    className={cn(
                      "h-9 px-2.5 py-2 text-small-body first:pl-4 last:pr-4",
                      colIndex === 0
                        ? cn(
                            STICKY_CELL,
                            "font-medium text-fg",
                            highlighted ? STICKY_FILL.highlighted : STICKY_FILL.rest,
                            STICKY_FILL.active
                          )
                        : "text-fg-2",
                      ALIGNMENT_CLASS[columnAlignment(column)]
                    )}
                    key={column.key}
                  >
                    <TableCellContent
                      alignment={columnAlignment(column)}
                      cell={cellAt(row, column.key)}
                      column={column}
                      max={maxima.get(column.key)}
                    />
                  </TableCell>
                ))}
              </TableRow>
            );
          })}
          {totals ? (
            <TableRow
              className="border-t border-line-strong bg-surface-2/35 hover:bg-surface-2/35"
              data-slot="table-totals"
            >
              {columns.map((column, colIndex) => (
                <TableCell
                  className={cn(
                    "h-9 px-2.5 py-2 text-small-body font-medium text-fg-strong first:pl-4 last:pr-4",
                    colIndex === 0 && cn(STICKY_CELL, STICKY_FILL.totals),
                    ALIGNMENT_CLASS[columnAlignment(column)]
                  )}
                  key={column.key}
                >
                  <TableCellContent
                    alignment={columnAlignment(column)}
                    cell={cellAt(totals, column.key)}
                    column={column}
                    max={maxima.get(column.key)}
                  />
                </TableCell>
              ))}
            </TableRow>
          ) : null}
        </TableBody>
      </Table>

      <div className="flex items-center justify-between gap-2 border-t border-line-soft px-4 py-1.5">
        <div className="flex min-w-0 items-center gap-3">
          {hidden > 0 ? (
            <button
              aria-expanded={expanded}
              className="-ml-1 inline-flex h-7 cursor-pointer items-center gap-1.5 bg-transparent px-1 text-meta font-medium text-muted-foreground transition-colors duration-fast hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
              data-slot="component-block-table-overflow"
              onClick={() => setExpanded(prev => !prev)}
              type="button"
            >
              <span className="tabular-nums">
                {expanded ? m.ui_content_show_less({}, { locale }) : moreLabel(hidden, locale)}
              </span>
              <ChevronDown
                aria-hidden="true"
                className={cn("size-3.5 text-faint", expanded && "rotate-180")}
              />
            </button>
          ) : (
            <span className="text-transcript-caption text-subtle tabular-nums">
              {rows.length === 1
                ? m.ui_content_1_row({}, { locale })
                : m.ui_content_rows({ count: rows.length.toLocaleString(locale) }, { locale })}
            </span>
          )}
          {truncated > 0 ? (
            <span
              className="text-transcript-caption text-subtle tabular-nums"
              data-slot="table-truncated"
            >
              {notShownLabel(truncated, locale)}
            </span>
          ) : null}
        </div>
        <button
          aria-live="polite"
          className={cn(
            "-mr-2 ml-auto inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-xs bg-transparent px-2 text-meta font-medium transition-colors duration-fast focus-visible:shadow-focus-ring focus-visible:outline-none",
            copied ? "text-success" : "text-muted-foreground hover:bg-surface-2/70 hover:text-fg"
          )}
          data-slot="component-block-table-copy-tsv"
          onClick={() => void copy("tsv", toTsv(columns, rows, totals))}
          type="button"
        >
          {copied ? (
            <Check aria-hidden="true" className="size-3.5" />
          ) : (
            <Copy aria-hidden="true" className="size-3.5 text-subtle" />
          )}
          <span>
            {copied
              ? m.ui_content_copied_as_spreadsheet({}, { locale })
              : m.ui_content_copy_as_spreadsheet({}, { locale })}
          </span>
        </button>
      </div>
    </div>
  );
}
