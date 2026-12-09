/**
 * `metric_grid` block renderer (`_dx.md` §Block catalog (v1)).
 * Flat two-column grid directly on the canvas with no box around each metric:
 * label, tabular value (using `NumberTicker`), and hint, with one continuous hairline
 * between rows.
 */
import { AlertCircle, RotateCcw } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Skeleton, Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import { NumberTicker } from "../number-ticker";
import type { CatalogMetric } from "./catalog-types";

export interface MetricGridBlockProps {
  metrics: readonly CatalogMetric[];
  columns?: 1 | 2 | 3 | 4;
  loading?: boolean;
  error?: string;
}

function valueToneClass(tone: CatalogMetric["tone"]): string {
  if (tone === "warning") return "text-attn";
  if (tone === "destructive") return "text-destructive";
  if (tone === "brand") return "text-brand-strong";
  return "text-fg-strong";
}

function chunkRows<T>(items: readonly T[], cols: number): T[][] {
  const rows: T[][] = [];
  for (let i = 0; i < items.length; i += cols) {
    rows.push(items.slice(i, i + cols));
  }
  return rows;
}

export function MetricGridBlock({
  metrics,
  columns = 2,
  loading = false,
  error,
}: MetricGridBlockProps) {
  const [recovered, setRecovered] = useState(false);
  const cols = columns === 1 ? 1 : 2;

  if (loading) {
    const skelRows = chunkRows(
      Array.from({ length: Math.max(2, metrics.length || 4) }, (_, idx) => `metric-skel-${idx + 1}`),
      cols
    );
    return (
      <div aria-busy="true" className="flex flex-col" data-slot="catalog-metric-grid-block">
        {skelRows.map((row, rowIdx) => (
          <div
            className={cn(
              "grid gap-x-6 py-2.5",
              cols === 1 ? "grid-cols-1" : "grid-cols-2",
              rowIdx > 0 && "border-t border-line-soft"
            )}
            key={row[0]}
          >
            {row.map(key => (
              <div className="flex flex-col gap-1.5" key={key}>
                <Skeleton className="h-3 w-20" />
                <Skeleton className="h-5 w-16" />
              </div>
            ))}
          </div>
        ))}
      </div>
    );
  }

  if (error && !recovered) {
    return (
      <div
        className="flex items-center justify-between gap-2 border-b border-line py-2.5 text-meta text-destructive"
        data-slot="catalog-metric-grid-block"
        role="alert"
      >
        <span className="flex min-w-0 items-center gap-2">
          <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
          <span className="min-w-0 flex-1">{error}</span>
        </span>
        <Button onClick={() => setRecovered(true)} size="xs" type="button" variant="secondary">
          <RotateCcw aria-hidden="true" className="size-3" />
          Retry
        </Button>
      </div>
    );
  }

  const rows = chunkRows(metrics, cols);

  return (
    <dl className="m-0 flex flex-col" data-slot="catalog-metric-grid-block">
      {rows.map((row, rowIdx) => (
        <div
          className={cn(
            "grid gap-x-6 py-2.5 first:pt-0",
            cols === 1 ? "grid-cols-1" : "grid-cols-2",
            rowIdx > 0 && "border-t border-line-soft"
          )}
          key={row[0]?.id ?? `row-${rowIdx}`}
        >
          {row.map(item => {
            const cellBody = (
              <div className="flex min-w-0 flex-col gap-0.5">
                <dt className="truncate text-micro text-muted-foreground">{item.label}</dt>
                <dd
                  className={cn(
                    "m-0 truncate text-heading font-semibold tabular-nums",
                    valueToneClass(item.tone)
                  )}
                >
                  {item.numericValue !== undefined ? (
                    <>
                      <NumberTicker value={item.numericValue} />
                      {item.suffix ? (
                        <span className="font-normal text-subtle">{item.suffix}</span>
                      ) : null}
                    </>
                  ) : (
                    item.value
                  )}
                </dd>
                {item.hint ? (
                  <p className="m-0 text-micro leading-snug text-subtle">{item.hint}</p>
                ) : null}
              </div>
            );

            if (!item.hint) return <div key={item.id}>{cellBody}</div>;
            return (
              <Tooltip key={item.id}>
                <TooltipTrigger render={<div className="min-w-0" tabIndex={0} />}>
                  {cellBody}
                </TooltipTrigger>
                <TooltipContent>{item.hint}</TooltipContent>
              </Tooltip>
            );
          })}
        </div>
      ))}
    </dl>
  );
}
