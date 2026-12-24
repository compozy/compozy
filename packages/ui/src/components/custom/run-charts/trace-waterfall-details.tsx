import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_trace_charts";
import type { ReactNode } from "react";

import { TriangleAlert } from "../../../icons";
import { Popover } from "../../popover";
import { Pill } from "../pill";
import { PopoverPanel, PopoverPanelContent } from "../popover-panel";
import { formatChartTick } from "./shared/format";
import { TraceMark } from "./trace-icons";
import { countCalls, type TraceNode } from "./trace-model";
import {
  nodeKindText,
  nodeLengthText,
  nodeName,
  TRACE_STATE_TEXT,
  TRACE_STATE_TONE,
} from "./trace-texts";
import type { TraceTarget } from "./trace-types";

const SECOND_MS = 1_000;

export interface TraceWaterfallDetailsProps {
  details: { node: TraceNode; anchor: HTMLElement } | null;
  now: number;
  locale: Locale;
  renderActions?: (target: TraceTarget) => ReactNode;
  onClose: () => void;
  onDismiss: (event: Event) => void;
}

function Fact({ label, value }: { label: string; value: ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="text-micro text-muted-foreground">{label}</dt>
      <dd className="m-0 text-small-body font-medium text-fg tabular-nums">{value}</dd>
    </div>
  );
}

function DetailsBody({
  node,
  now,
  locale,
}: Pick<TraceWaterfallDetailsProps, "now" | "locale"> & { node: TraceNode }) {
  const calls = countCalls(node);
  return (
    <>
      <dl className="m-0 grid grid-cols-2 gap-x-3 gap-y-2">
        <Fact
          label={m.ui_trace_charts_state({}, { locale })}
          value={
            <Pill size="xs" tone={TRACE_STATE_TONE[node.state]}>
              {TRACE_STATE_TEXT[node.state]({}, { locale })}
            </Pill>
          }
        />
        <Fact
          label={m.ui_trace_charts_duration({}, { locale })}
          value={nodeLengthText(node, now, locale)}
        />
        <Fact
          label={m.ui_trace_charts_started({}, { locale })}
          value={formatChartTick(node.start, SECOND_MS, locale)}
        />
        {calls > 0 ? (
          <Fact label={m.ui_trace_charts_stat_calls({}, { locale })} value={calls} />
        ) : null}
      </dl>
      {node.error ? (
        <p className="m-0 flex gap-2 rounded-sm bg-destructive-tint px-2.5 py-2 text-meta text-destructive">
          <TriangleAlert aria-hidden="true" className="mt-0.5 size-3 shrink-0" />
          <span className="min-w-0 wrap-anywhere" dir="auto">
            {node.error}
          </span>
        </p>
      ) : null}
    </>
  );
}

/** Facts of the selected line, next to its bar. */
export function TraceWaterfallDetails({
  details,
  now,
  locale,
  renderActions,
  onClose,
  onDismiss,
}: TraceWaterfallDetailsProps) {
  const node = details?.node;
  const kind = node ? nodeKindText(node, locale) : null;
  return (
    <Popover
      onOpenChange={(open, change) => {
        if (!open) onDismiss(change.event);
      }}
      open={details !== null}
    >
      <PopoverPanelContent align="start" anchor={details?.anchor} side="bottom" sideOffset={8}>
        {node ? (
          <PopoverPanel
            footer={renderActions?.(node.target)}
            mark={
              <span className="grid size-6.5 shrink-0 place-items-center overflow-hidden rounded-icon-well bg-card text-fg-2 shadow-card">
                <TraceMark className="size-3.5" node={node} />
              </span>
            }
            onClose={onClose}
            subtitle={node.detail ? `${kind} · ${node.detail}` : kind}
            title={nodeName(node, locale)}
          >
            <DetailsBody locale={locale} node={node} now={now} />
          </PopoverPanel>
        ) : null}
      </PopoverPanelContent>
    </Popover>
  );
}
