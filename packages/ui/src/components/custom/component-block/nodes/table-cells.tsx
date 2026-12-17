/**
 * Cell renderers for the `table` node, one per column `kind`
 * (`text | number | delta | badge | bar | sparkline | person | link | date`).
 * Cell shapes follow `_dx.md`: `string | number | {text, tone} | number[] | {text, image?} | {text, url}`.
 */
import { ArrowUpRight, Check, CircleAlert, TriangleAlert } from "../../../../icons";
import { cn } from "../../../../lib/utils";
import { Avatar, AvatarFallback } from "../../../avatar";
import { Chart } from "../../chart/chart";
import { formatNumber, isFiniteNumber, withRealMinus } from "../../chart/chart-format";
import { Pill } from "../../pill";
import { BlockAvatarImage } from "../block-image";
import {
  BADGE_PILL_TONE,
  BLOCK_IMAGE_REQUEST,
  blockTone,
  initials,
  isHttpsUrl,
} from "../block-utils";
import type { BlockTone, TableCell, TableColumn } from "../types";

export type TableAlignment = "left" | "center" | "right";
const BAR_ALIGNMENT: Record<TableAlignment, string> = {
  left: "[justify-content:left]",
  center: "justify-center",
  right: "[justify-content:right]",
};

function DeltaChip({ value, format }: { value: number; format?: string }) {
  const sign = value > 0 ? "+" : value < 0 ? "−" : "";
  const magnitude = withRealMinus(formatNumber(Math.abs(value), format ?? "number"));
  return (
    <span
      className={cn(
        "inline-flex items-center rounded-xxs px-1.5 py-0.5 text-badge font-medium tabular-nums",
        value > 0
          ? "bg-success-tint text-success"
          : value < 0
            ? "bg-destructive-tint text-destructive"
            : "bg-neutral-tint text-muted-foreground"
      )}
    >
      {sign}
      {magnitude}
    </span>
  );
}

function BarCell({
  alignment,
  value,
  max,
  format,
}: {
  alignment: TableAlignment;
  value: number;
  max: number;
  format?: string;
}) {
  const share = max > 0 ? Math.max(0, Math.min(1, value / max)) : 0;
  return (
    <span
      className={cn(
        "inline-flex w-full min-w-[84px] items-center gap-2 tabular-nums",
        BAR_ALIGNMENT[alignment]
      )}
    >
      <span aria-hidden="true" className="h-1.5 w-14 overflow-hidden rounded-full bg-surface-2">
        <span
          className="block h-full rounded-full bg-viz-bar"
          style={{ width: `${Math.max(4, share * 100)}%` }}
        />
      </span>
      <span className="font-medium text-fg">{formatNumber(value, format ?? "number")}</span>
    </span>
  );
}

function SparkCell({ values, label }: { values: readonly number[]; label: string }) {
  return (
    <span className="inline-block w-20 align-middle">
      <Chart
        ariaLabel={label}
        axis={false}
        height={22}
        kind="sparkline"
        labels={Array.from({ length: values.length }, (_, i) => `#${i + 1}`)}
        series={[{ label, values: [...values] }]}
        tooltip={false}
      />
    </span>
  );
}

function PersonCell({ text, image }: { text: string; image?: string }) {
  return (
    <span className="inline-flex min-w-0 items-center gap-2">
      <Avatar className="size-5 shrink-0 data-[size=sm]:size-5" size="sm">
        {isHttpsUrl(image) ? (
          <BlockAvatarImage alt="" {...BLOCK_IMAGE_REQUEST} src={image} />
        ) : null}
        <AvatarFallback className="text-count">{initials(text)}</AvatarFallback>
      </Avatar>
      <span className="truncate">{text}</span>
    </span>
  );
}

function LinkCell({ text, url }: { text: string; url: string }) {
  if (!isHttpsUrl(url)) return <span>{text}</span>;
  return (
    <a
      className="inline-flex items-center gap-1 text-fg underline decoration-line-strong underline-offset-3 transition-colors hover:text-fg-strong"
      href={url}
      rel="noopener noreferrer"
      target="_blank"
    >
      <span>{text}</span>
      <ArrowUpRight aria-hidden="true" className="size-3 text-subtle" />
    </a>
  );
}

function BadgeCell({ text, tone }: { text: string; tone: BlockTone }) {
  const pillTone = BADGE_PILL_TONE[tone];
  return (
    <Pill className="rounded-xxs px-1.5 font-medium" form="tint" size="xs" tone={pillTone}>
      {tone === "neutral" ? null : <Pill.Dot size="sm" tone={pillTone} />}
      <span>{text}</span>
    </Pill>
  );
}

/** Text with a status glyph for non-neutral tones. */
function TonedText({ text, tone }: { text: string; tone: BlockTone }) {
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
        <Check aria-hidden="true" className="size-3 shrink-0 text-success" />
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
  return <span>{text}</span>;
}

type ObjectCell = Exclude<TableCell, string | number | number[]>;

function NumberCell({
  alignment,
  value,
  column,
  max,
}: {
  alignment: TableAlignment;
  value: number;
  column: TableColumn;
  max: number;
}) {
  const kind = column.kind ?? "text";
  if (kind === "delta") return <DeltaChip format={column.format} value={value} />;
  if (kind === "bar") {
    return <BarCell alignment={alignment} format={column.format} max={max} value={value} />;
  }
  if (kind === "date") return <span className="tabular-nums">{formatNumber(value, "date")}</span>;
  return <span className="tabular-nums">{formatNumber(value, column.format ?? "number")}</span>;
}

function StringCell({ text, column }: { text: string; column: TableColumn }) {
  if (column.kind === "badge") return <BadgeCell text={text} tone="neutral" />;
  if (column.kind === "person") return <PersonCell text={text} />;
  return <span>{text}</span>;
}

function ObjectCellContent({ cell, column }: { cell: ObjectCell; column: TableColumn }) {
  if ("url" in cell) return <LinkCell text={cell.text} url={cell.url} />;
  if ("image" in cell || column.kind === "person") {
    return <PersonCell image={"image" in cell ? cell.image : undefined} text={cell.text} />;
  }
  const tone = blockTone("tone" in cell ? cell.tone : undefined);
  if (column.kind === "badge") return <BadgeCell text={cell.text} tone={tone} />;
  return <TonedText text={cell.text} tone={tone} />;
}

/**
 * One table cell. `max` is the largest number in the column; `bar` cells scale against it.
 */
export function TableCellContent({
  alignment,
  cell,
  column,
  max = 0,
}: {
  alignment: TableAlignment;
  cell: TableCell | undefined;
  column: TableColumn;
  max?: number;
}) {
  if (cell === undefined) return null;
  if (Array.isArray(cell)) {
    const values = cell.filter(isFiniteNumber);
    return values.length > 0 ? <SparkCell label={column.label} values={values} /> : null;
  }
  if (typeof cell === "number") {
    return <NumberCell alignment={alignment} column={column} max={max} value={cell} />;
  }
  if (typeof cell === "string") return <StringCell column={column} text={cell} />;
  return <ObjectCellContent cell={cell} column={column} />;
}
