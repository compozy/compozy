import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { ArrowRight, Gavel, Minus, Pencil, RotateCcw, type LucideIcon } from "@compozy/ui/icons";

import type { LoopDiffChange } from "../../lib/loop-request-vocabulary";
import { DIFF_ROW_CLASS } from "./loop-run-diff-parts";
import type { LoopDiffRowView, LoopDiffValueView } from "../../lib/loop-run-diff-model";

export interface LoopRunDiffRowProps {
  row: LoopDiffRowView;
}

interface LoopRunDiffValueProps {
  value: LoopDiffValueView;
}

type LoopDiffSide = "base" | "against";

const CHANGE_ICON: Record<LoopDiffChange, LucideIcon> = {
  changed: Pencil,
  rerun: RotateCcw,
  skipped: Minus,
  carried: ArrowRight,
  verdict: Gavel,
};

const sideLabelForLocale = (locale = getLocale()): Record<LoopDiffSide, string> => ({
  base: m.loops_base({}, { locale }),
  against: m.loops_against({}, { locale }),
});

const SIDES: readonly LoopDiffSide[] = ["base", "against"];

function valueText(value: LoopDiffValueView, locale = getLocale()): string {
  if (value.isSummarized) return value.summary;
  if (value.isAbsent) return m.loops_absent({}, { locale });
  return value.text === "" ? "—" : value.text;
}

export function LoopRunDiffValue({ value }: LoopRunDiffValueProps) {
  const locale = useLocale();

  return (
    <span className="font-mono text-mono-id tabular-nums wrap-anywhere text-subtle">
      {valueText(value, locale)}
    </span>
  );
}

function LoopRunDiffSummary({ row }: LoopRunDiffRowProps) {
  const locale = useLocale();

  return (
    <div
      className="mt-1.5 flex flex-col gap-1.5 rounded-md bg-sunken px-2.5 py-2"
      data-testid="loop-diff-value-summary"
    >
      {SIDES.map(side => (
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1" key={side}>
          <span className="font-mono text-mono-id text-subtle">
            {sideLabelForLocale(locale)[side]}
          </span>
          <LoopRunDiffValue value={row[side]} />
        </div>
      ))}
    </div>
  );
}

function LoopRunDiffInline({ row }: { row: LoopDiffRowView }) {
  const locale = useLocale();

  const base = valueText(row.base, locale);
  const against = valueText(row.against, locale);
  if (base === against) {
    return (
      <p className="mt-1 text-form-hint leading-relaxed wrap-anywhere text-muted-foreground">
        {against}
      </p>
    );
  }
  return (
    <p className="mt-1 text-form-hint leading-relaxed wrap-anywhere text-muted-foreground">
      <span className={row.base.isAbsent ? "text-subtle" : "text-destructive line-through"}>
        {base}
      </span>
      <ArrowRight aria-hidden="true" className="mx-1.5 inline size-3 align-[-1px] text-subtle" />
      <span className="text-fg">{against}</span>
    </p>
  );
}

export function LoopRunDiffRow({ row }: LoopRunDiffRowProps) {
  const locale = useLocale();

  const Glyph = CHANGE_ICON[row.change];
  const summarized = row.base.isSummarized || row.against.isSummarized;
  const micro = [
    row.itemIndex === null
      ? null
      : m.loops_item_itemindex({ itemIndex: row.itemIndex }, { locale }),
    row.cause || null,
  ]
    .filter(Boolean)
    .join(" · ");
  return (
    <li
      className={`${DIFF_ROW_CLASS} hover:bg-surface-2`}
      data-change={row.change}
      data-testid={`loop-diff-row-${row.nodeId}`}
    >
      <Glyph aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-subtle" />
      <div className="min-w-0 flex-1 wrap-anywhere">
        <p className="text-small-body font-medium text-fg-strong">{row.nodeId}</p>
        {summarized ? <LoopRunDiffSummary row={row} /> : <LoopRunDiffInline row={row} />}
        {micro ? (
          <p className="mt-1 font-mono text-mono-id tabular-nums text-subtle">{micro}</p>
        ) : null}
      </div>
    </li>
  );
}
