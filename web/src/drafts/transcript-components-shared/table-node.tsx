/**
 * `table` node renderer for `ComponentBlockView` (map v2 §2, AffectUI `data-table-clean.tsx` port).
 *
 * Composes `@compozy/ui` `Table` primitives with typed columns (delegated to `./table-cell-render`),
 * optional `totals` footer row, `highlight` row wash, in-place `{n} more` expansion, and
 * `"Copy as spreadsheet"` (TSV) export.
 */
import { Check, ChevronDown, Copy } from "@compozy/ui/icons";
import { useEffect, useRef, useState } from "react";

import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow, cn } from "@compozy/ui";

import { cellKeySignature, cellPlainText, renderTableCellContent } from "./table-cell-render";
import type { TableCellValue, TableColumn, TableNode, TableRowData } from "./types";

const DEFAULT_VISIBLE_ROWS = 8;

function LiveCellContent({
  cell,
  column,
}: {
  cell: TableCellValue | undefined;
  column: TableColumn;
}) {
  const sig = cellKeySignature(cell, column);
  const prevSigRef = useRef(sig);
  const [swapCount, setSwapCount] = useState(0);

  useEffect(() => {
    if (prevSigRef.current === sig) return;
    prevSigRef.current = sig;
    setSwapCount(count => count + 1);
  }, [sig]);

  const content = renderTableCellContent(cell, column);
  if (swapCount === 0) return content;
  return (
    <span className="tcb-live-swap inline-flex items-center" key={swapCount}>
      {content}
    </span>
  );
}

const RIGHT_ALIGN_CLASS = "text-right tabular-nums";

function alignClass(column: TableColumn): string {
  if (column.align === "right") return RIGHT_ALIGN_CLASS;
  if (column.align === "center") return "text-center";
  if (
    !column.align &&
    (column.kind === "number" ||
      column.kind === "delta" ||
      column.kind === "bar" ||
      column.kind === "sparkline")
  ) {
    return RIGHT_ALIGN_CLASS;
  }
  return "text-left";
}

interface KeyedRow {
  key: string;
  row: TableRowData;
}

/** Rows without an id keep a key from their position in the source list. */
function keyRows(rows: readonly TableRowData[], prefix: string): KeyedRow[] {
  return rows.map((row, position) => ({ key: row.id ?? `${prefix}-${position}`, row }));
}

function tsvLine(
  columns: readonly TableColumn[],
  cells: Readonly<Record<string, TableCellValue>>
): string {
  return columns.map(col => cellPlainText(cells[col.key], col).replace(/[\t\n]/gu, " ")).join("\t");
}

function tableTsv(
  columns: readonly TableColumn[],
  rows: readonly TableRowData[],
  totals?: Readonly<Record<string, TableCellValue>>
): string {
  const header = columns.map(c => c.label).join("\t");
  const body = rows.map(row => tsvLine(columns, row.cells));
  if (totals) body.push(tsvLine(columns, totals));
  return [header, ...body].join("\n");
}

function writeClipboard(text: string) {
  if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
    navigator.clipboard.writeText(text).catch(() => {});
  }
}

function PrimaryTableRow({
  row,
  columns,
  highlighted,
}: {
  row: TableRowData;
  columns: readonly TableColumn[];
  highlighted: boolean;
}) {
  return (
    <TableRow
      className={cn(
        "group/trow border-line-soft hover:bg-surface-2/60",
        highlighted && "bg-surface-2/55"
      )}
    >
      {columns.map((column, colIndex) => (
        <TableCell
          className={cn(
            "h-9 px-2.5 py-2 text-small-body first:pl-4 last:pr-4",
            colIndex === 0
              ? cn(
                  "sticky left-0 z-10 font-medium text-fg transition-colors group-hover/trow:bg-surface-2/60",
                  highlighted ? "bg-surface-2/55" : "bg-card"
                )
              : "text-fg-2",
            alignClass(column)
          )}
          key={column.key}
        >
          <LiveCellContent cell={row.cells[column.key]} column={column} />
        </TableCell>
      ))}
    </TableRow>
  );
}

function ExtraTableRow({
  row,
  columns,
  expanded,
}: {
  row: TableRowData;
  columns: readonly TableColumn[];
  expanded: boolean;
}) {
  return (
    <TableRow
      aria-hidden={!expanded || undefined}
      className={cn(
        "group/trow transition-colors",
        expanded
          ? "border-b border-line-soft hover:bg-surface-2/60"
          : "pointer-events-none border-b-0 hover:bg-transparent"
      )}
      inert={!expanded || undefined}
    >
      {columns.map((column, colIndex) => (
        <TableCell
          className={cn(
            "px-2.5 text-small-body first:pl-4 last:pr-4",
            expanded ? "h-auto py-0" : "h-0 py-0",
            colIndex === 0
              ? "sticky left-0 z-10 bg-card font-medium text-fg transition-colors group-hover/trow:bg-surface-2/60"
              : "text-fg-2",
            alignClass(column)
          )}
          key={column.key}
        >
          <div className="tcb-expand-grid" data-open={expanded ? "true" : "false"}>
            <div className="min-h-0 overflow-hidden">
              <div className="flex min-h-9 items-center py-1.5">
                <span
                  className={cn(
                    "w-full",
                    alignClass(column) === RIGHT_ALIGN_CLASS && "text-right",
                    column.align === "center" && "text-center"
                  )}
                >
                  <LiveCellContent cell={row.cells[column.key]} column={column} />
                </span>
              </div>
            </div>
          </div>
        </TableCell>
      ))}
    </TableRow>
  );
}

function TotalsTableRow({
  totals,
  columns,
}: {
  totals: Readonly<Record<string, TableCellValue>>;
  columns: readonly TableColumn[];
}) {
  return (
    <TableRow
      className="border-t border-line-strong bg-surface-2/35 hover:bg-surface-2/35"
      data-slot="component-block-table-totals"
    >
      {columns.map((column, colIndex) => (
        <TableCell
          className={cn(
            "h-9 px-2.5 py-2 text-small-body font-medium text-fg-strong first:pl-4 last:pr-4",
            colIndex === 0 && "sticky left-0 z-10 bg-surface-2/35",
            alignClass(column)
          )}
          key={column.key}
        >
          {renderTableCellContent(totals[column.key], column)}
        </TableCell>
      ))}
    </TableRow>
  );
}

function OverflowToggle({
  expanded,
  remaining,
  onToggle,
}: {
  expanded: boolean;
  remaining: number;
  onToggle: () => void;
}) {
  return (
    <button
      aria-expanded={expanded}
      className="inline-flex h-7 cursor-pointer items-center gap-1.5 bg-transparent px-1 text-meta font-medium text-muted-foreground transition-colors duration-fast hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
      data-slot="component-block-table-overflow"
      onClick={onToggle}
      type="button"
    >
      <span className="tabular-nums">
        {expanded ? "Show less" : `${remaining.toLocaleString("en-US")} more`}
      </span>
      <ChevronDown
        aria-hidden="true"
        className={cn(
          "size-3.5 text-faint transition-transform duration-slow ease-out",
          expanded && "rotate-180"
        )}
      />
    </button>
  );
}

function CopyTsvButton({ copied, onCopy }: { copied: boolean; onCopy: () => void }) {
  return (
    <button
      aria-live="polite"
      className={cn(
        "ml-auto inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-xs bg-transparent px-2 text-meta font-medium transition-colors duration-fast focus-visible:shadow-focus-ring focus-visible:outline-none",
        copied ? "text-success" : "text-muted-foreground hover:bg-surface-2/70 hover:text-fg"
      )}
      data-slot="component-block-table-copy-tsv"
      onClick={onCopy}
      type="button"
    >
      {copied ? (
        <>
          <Check aria-hidden="true" className="size-3.5" />
          <span>Copied as spreadsheet</span>
        </>
      ) : (
        <>
          <Copy aria-hidden="true" className="size-3.5 text-subtle" />
          <span>Copy as spreadsheet</span>
        </>
      )}
    </button>
  );
}

export function TableNodeView({
  columns,
  rows,
  totals,
  highlight,
  copyable,
  visibleRows = DEFAULT_VISIBLE_ROWS,
}: TableNode["props"]) {
  const [expanded, setExpanded] = useState(false);
  const [copiedTsv, setCopiedTsv] = useState(false);
  if (columns.length === 0) return null;

  const limit = Math.max(1, visibleRows);
  const hasOverflow = rows.length > limit;
  const primaryRows = keyRows(rows.slice(0, limit), "row");
  const extraRows = keyRows(rows.slice(limit), "extra");
  const showCopy = Boolean(copyable ?? totals);

  const handleCopyTsv = () => {
    writeClipboard(tableTsv(columns, rows, totals));
    setCopiedTsv(true);
    window.setTimeout(() => setCopiedTsv(false), 1800);
  };

  return (
    <div className="-mx-4 border-y border-line-soft" data-slot="component-block-table">
      <Table className="text-small-body" overflowX="auto">
        <TableHeader className="[&_tr]:border-line-soft">
          <TableRow className="hover:bg-transparent">
            {columns.map((column, colIndex) => (
              <TableHead
                className={cn(
                  "h-8 px-2.5 text-eyebrow font-medium text-subtle first:pl-4 last:pr-4",
                  colIndex === 0 && "sticky left-0 z-10 bg-card",
                  alignClass(column)
                )}
                key={column.key}
              >
                {column.label}
              </TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {primaryRows.map(({ key, row }) => (
            <PrimaryTableRow
              columns={columns}
              highlighted={Boolean(highlight && row.id === highlight)}
              key={key}
              row={row}
            />
          ))}
          {extraRows.map(({ key, row }) => (
            <ExtraTableRow columns={columns} expanded={expanded} key={key} row={row} />
          ))}
          {totals ? <TotalsTableRow columns={columns} totals={totals} /> : null}
        </TableBody>
      </Table>

      {hasOverflow || showCopy ? (
        <div className="flex items-center justify-between gap-2 border-t border-line-soft px-4 py-1.5">
          {hasOverflow ? (
            <OverflowToggle
              expanded={expanded}
              onToggle={() => setExpanded(prev => !prev)}
              remaining={extraRows.length}
            />
          ) : (
            <span className="text-transcript-caption text-subtle tabular-nums">
              {rows.length.toLocaleString("en-US")} {rows.length === 1 ? "row" : "rows"}
            </span>
          )}
          {showCopy ? <CopyTsvButton copied={copiedTsv} onCopy={handleCopyTsv} /> : null}
        </div>
      ) : null}
    </div>
  );
}
