import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * `chart` node: caps the block payload to the `_dx.md` limits (60 labels, 3 series, 7 heatmap
 * rows) and draws it with the shared plain-SVG `Chart`, plus an optional muted caption.
 */
import { Chart } from "../../chart/chart";
import type { ChartSeries } from "../../chart/chart-types";
import type { ChartNode } from "../types";

const MAX_LABELS = 60;

export function ChartNodeView({
  kind,
  labels,
  series,
  format,
  limit,
  caption,
  height,
}: ChartNode["props"]) {
  const locale = useLocale();
  const shownLabels = labels.slice(0, MAX_LABELS);
  const count = shownLabels.length;
  const shownSeries: ChartSeries[] = series.slice(0, kind === "heatmap" ? 7 : 3).map(entry => ({
    label: entry.label,
    values: entry.values.slice(0, count),
    previous: entry.previous?.slice(0, count),
    tone: entry.tone,
  }));
  const names = shownSeries.map(entry => entry.label).join(", ");

  return (
    <div className="flex min-w-0 flex-col gap-2" data-slot="component-block-chart">
      <Chart
        ariaLabel={
          names ? m.ui_content_chart({ names }, { locale }) : m.ui_content_chart_2({}, { locale })
        }
        format={format}
        height={height ?? (kind === "sparkline" ? undefined : "md")}
        kind={kind}
        labels={shownLabels}
        limit={limit}
        series={shownSeries}
      />
      {caption ? (
        <p className="m-0 text-meta leading-4 text-subtle [overflow-wrap:anywhere]">{caption}</p>
      ) : null}
    </div>
  );
}
