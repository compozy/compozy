/**
 * Typed table cell renderer & TSV serializer extracted from `table-node.tsx` so every file
 * stays comfortably under 500 lines.
 */
import { ArrowUpRight, Check, CircleAlert, TriangleAlert } from "@compozy/ui/icons";

import { Avatar, AvatarFallback, Pill, cn } from "@compozy/ui";

import type { TableCellValue, TableColumn } from "./types";
import {
  computeDeltaFromPrevious,
  formatMetricValue,
  isFiniteNumber,
  safeFormat,
  toneColorVar,
} from "./viz/format";
import { TrendChart } from "./viz/trend-chart";

const PILL_TONE_MAP = {
  neutral: "neutral",
  info: "info",
  success: "success",
  warning: "warning",
  danger: "destructive",
} as const;

function initialsOf(name: string): string {
  const parts = name.trim().split(/\s+/u).filter(Boolean);
  if (parts.length === 0) return "?";
  if (parts.length === 1) return parts[0]!.slice(0, 2).toUpperCase();
  return `${parts[0]![0] ?? ""}${parts[parts.length - 1]![0] ?? ""}`.toUpperCase();
}

export function cellPlainText(cell: TableCellValue | undefined, col: TableColumn): string {
  if (cell === undefined) return "";
  if (typeof cell === "string") return cell;
  if (typeof cell === "number") {
    return safeFormat(v => formatMetricValue(v, col.format ?? "number"), cell);
  }
  if ("text" in cell) return cell.text;
  if ("value" in cell) {
    return safeFormat(v => formatMetricValue(v, cell.format ?? col.format ?? "number"), cell.value);
  }
  if ("name" in cell) return cell.name;
  if ("label" in cell) return cell.label;
  if ("values" in cell) return cell.values.join(", ");
  return "";
}

export function cellKeySignature(cell: TableCellValue | undefined, col: TableColumn): string {
  if (cell === undefined) return "";
  if (typeof cell === "string" || typeof cell === "number") return String(cell);
  if ("text" in cell) return `${cell.tone ?? "neutral"}:${cell.text}`;
  return cellPlainText(cell, col);
}

export function renderTableCellContent(cell: TableCellValue | undefined, col: TableColumn) {
  if (cell === undefined) return "";

  if (typeof cell === "number") {
    if (col.kind === "delta") {
      const sign = cell > 0 ? "+" : cell < 0 ? "\u2212" : "";
      const good =
        cell === 0 ? null : (cell > 0) === ((col.goodWhen ?? "up") === "up");
      const formatted = safeFormat(
        v => formatMetricValue(Math.abs(v), col.format ?? "percent"),
        cell
      );
      return (
        <span
          className={cn(
            "inline-flex items-center rounded-xxs px-1.5 py-0.5 text-badge font-medium tabular-nums",
            good === true
              ? "bg-success-tint text-success"
              : good === false
                ? "bg-destructive-tint text-destructive"
                : "bg-neutral-tint text-muted-foreground"
          )}
        >
          {sign}
          {formatted}
        </span>
      );
    }
    return safeFormat(v => formatMetricValue(v, col.format ?? "number"), cell);
  }

  if (typeof cell === "string") {
    if (col.kind === "badge") {
      return (
        <Pill className="rounded-xxs px-1.5 font-medium" form="tint" size="xs" tone="neutral">
          {cell}
        </Pill>
      );
    }
    return cell;
  }

  if ("text" in cell) {
    const { text, tone = "neutral" } = cell;
    if (col.kind === "badge") {
      const pTone = PILL_TONE_MAP[tone];
      return (
        <Pill className="rounded-xxs px-1.5 font-medium" form="tint" size="xs" tone={pTone}>
          {tone !== "neutral" ? <Pill.Dot size="sm" tone={pTone} /> : null}
          <span>{text}</span>
        </Pill>
      );
    }
    if (tone === "danger") {
      return (
        <span className="inline-flex items-center gap-1.5 font-medium text-destructive">
          <CircleAlert aria-hidden="true" className="size-3 shrink-0 text-destructive" />
          <span>{text}</span>
        </span>
      );
    }
    if (tone === "warning") {
      return (
        <span className="inline-flex items-center gap-1.5 font-medium text-warning">
          <TriangleAlert aria-hidden="true" className="size-3 shrink-0 text-warning" />
          <span>{text}</span>
        </span>
      );
    }
    if (tone === "success") {
      return (
        <span className="inline-flex items-center gap-1.5 text-muted-foreground">
          <Check aria-hidden="true" className="size-3 shrink-0 text-subtle" />
          <span>{text}</span>
        </span>
      );
    }
    if (tone === "info") {
      return (
        <span className="inline-flex items-center gap-1.5 text-fg-2">
          <Pill.Dot size="sm" tone="info" />
          <span>{text}</span>
        </span>
      );
    }
    return <span className="text-muted-foreground">{text}</span>;
  }

  if ("value" in cell) {
    const fmt = cell.format ?? col.format ?? "number";
    const formatted = safeFormat(v => formatMetricValue(v, fmt), cell.value);

    if (col.kind === "bar") {
      const share = isFiniteNumber(cell.share) ? Math.max(0, Math.min(1, cell.share)) : 0;
      return (
        <div className="inline-flex w-full min-w-[84px] items-center justify-end gap-2 tabular-nums">
          <span className="h-1.5 w-14 overflow-hidden rounded-full bg-surface-2">
            <span
              className="block h-full rounded-full"
              style={{
                width: `${Math.max(4, share * 100)}%`,
                background: toneColorVar(cell.tone) ?? "var(--color-viz-bar)",
              }}
            />
          </span>
          <span className="font-medium text-fg">{formatted}</span>
        </div>
      );
    }

    if (col.kind === "delta" && isFiniteNumber(cell.previous)) {
      const delta = computeDeltaFromPrevious(cell.value, cell.previous, fmt, col.goodWhen ?? "up");
      return (
        <span className="inline-flex items-center justify-end gap-1.5 tabular-nums">
          <span>{formatted}</span>
          {delta ? (
            <span
              className={cn(
                "rounded-xxs px-1.5 py-px text-count font-medium",
                delta.good === true
                  ? "bg-success-tint text-success"
                  : delta.good === false
                    ? "bg-destructive-tint text-destructive"
                    : "bg-neutral-tint text-subtle"
              )}
            >
              {delta.direction === "up" ? "+" : delta.direction === "down" ? "\u2212" : ""}
              {delta.text}
            </span>
          ) : null}
        </span>
      );
    }

    return <span className="tabular-nums">{formatted}</span>;
  }

  if ("values" in cell) {
    return (
      <div className="ml-auto w-20">
        <TrendChart
          axis={false}
          height={22}
          label={col.label}
          labels={cell.labels ?? cell.values.map((_, i) => `#${i + 1}`)}
          series={[{ label: col.label, values: cell.values, tone: cell.tone }]}
          tooltip={false}
          variant="sparkline"
        />
      </div>
    );
  }

  if ("name" in cell) {
    return (
      <span className="inline-flex items-center gap-2">
        <Avatar className="size-5 shrink-0 data-[size=sm]:size-5" size="sm">
          {cell.image ? (
            <img
              alt={cell.name}
              className="aspect-square size-full rounded-full object-cover"
              decoding="sync"
              loading="eager"
              referrerPolicy="no-referrer"
              src={cell.image}
            />
          ) : (
            <AvatarFallback className="text-count">{initialsOf(cell.name)}</AvatarFallback>
          )}
        </Avatar>
        <span className="truncate">{cell.name}</span>
      </span>
    );
  }

  if ("url" in cell) {
    return (
      <a
        className="inline-flex items-center gap-1 text-fg underline decoration-line-strong underline-offset-3 transition-colors hover:text-fg-strong"
        href={cell.url}
        rel="noreferrer noopener"
        target="_blank"
      >
        <span>{cell.label}</span>
        <ArrowUpRight aria-hidden="true" className="size-3 text-subtle" />
      </a>
    );
  }

  return "";
}
