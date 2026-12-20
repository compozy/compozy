import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_layout";
import { useLocale } from "@compozy/i18n/react";
import type { Dispatch, SetStateAction } from "react";

import { cn } from "@compozy/ui";

import { dragValueAria, useDragValue } from "../../hooks/use-drag-value";
import { WINDOW_MANAGER_RANGES } from "../../lib/window-manager-config-ranges";
import type { WindowManagerConfig } from "@/systems/os";

type GapKey = keyof WindowManagerConfig["gaps"];

const OUTER = (
  locale: Locale
): ReadonlyArray<{ key: Exclude<GapKey, "inner">; label: string; axis: "x" | "y" }> => [
  {
    key: "top",
    get label() {
      return m.settings_layout_top_gap({}, { locale });
    },
    axis: "y",
  },
  {
    key: "right",
    get label() {
      return m.settings_layout_right_gap({}, { locale });
    },
    axis: "x",
  },
  {
    key: "bottom",
    get label() {
      return m.settings_layout_bottom_gap({}, { locale });
    },
    axis: "y",
  },
  {
    key: "left",
    get label() {
      return m.settings_layout_left_gap({}, { locale });
    },
    axis: "x",
  },
];

/**
 * The box model at true scale: one pixel of travel is one pixel of gap, so the
 * value never has to be typed and never has to be converted in someone's head.
 * The inner guide moves at half speed because a seam widens from its centre.
 */
export function WindowManagerGapEditor({
  draft,
  setDraft,
}: {
  draft: WindowManagerConfig;
  setDraft: Dispatch<SetStateAction<WindowManagerConfig>>;
}) {
  const locale = useLocale();

  const gaps = draft.gaps;
  const setGap = (key: GapKey) => (value: number) =>
    setDraft(current => ({ ...current, gaps: { ...current.gaps, [key]: value } }));

  return (
    <div className="flex flex-col gap-3">
      <div
        className="relative h-54 overflow-hidden rounded-md border border-line-strong bg-sunken select-none"
        data-testid="window-manager-gap-editor"
      >
        <div
          className="absolute grid grid-cols-2 grid-rows-2"
          style={{
            top: `${gaps.top}px`,
            right: `${gaps.right}px`,
            bottom: `${gaps.bottom}px`,
            left: `${gaps.left}px`,
            gap: `${gaps.inner}px`,
          }}
        >
          {[0, 1, 2, 3].map(index => (
            <div className="rounded-xxs border border-line-strong bg-surface-2" key={index} />
          ))}
        </div>

        {OUTER(locale).map(edge => (
          <GapGuide
            axis={edge.axis}
            invert={edge.key === "right" || edge.key === "bottom"}
            key={edge.key}
            label={edge.label}
            style={
              edge.axis === "y"
                ? { [edge.key]: `${gaps[edge.key] - 5}px`, left: 0, right: 0 }
                : { [edge.key]: `${gaps[edge.key] - 5}px`, top: 0, bottom: 0 }
            }
            value={gaps[edge.key]}
            onChange={setGap(edge.key)}
          />
        ))}

        <GapGuide
          axis="x"
          label={m.settings_layout_gap_between_tiles({}, { locale })}
          scale={() => 2}
          style={{
            left: "calc(50% - 5px)",
            top: `${gaps.top + 16}px`,
            bottom: `${gaps.bottom + 16}px`,
          }}
          value={gaps.inner}
          onChange={setGap("inner")}
        />
        <GapGuide
          axis="y"
          label={m.settings_layout_gap_between_tiles({}, { locale })}
          scale={() => 2}
          style={{
            top: "calc(50% - 5px)",
            left: `${gaps.left + 16}px`,
            right: `${gaps.right + 16}px`,
          }}
          value={gaps.inner}
          onChange={setGap("inner")}
        />
      </div>

      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-form-hint text-subtle">
        <Readout label={m.settings_layout_between_tiles({}, { locale })} value={gaps.inner} />
        <Readout label={m.settings_layout_top({}, { locale })} value={gaps.top} />
        <Readout label={m.settings_layout_right({}, { locale })} value={gaps.right} />
        <Readout label={m.settings_layout_bottom({}, { locale })} value={gaps.bottom} />
        <Readout label={m.settings_layout_left({}, { locale })} value={gaps.left} />
        <span className="flex-1" />
        <span className="flex items-center gap-2 text-faint">
          {m.settings_layout_shown_at_actual_size({}, { locale })}
          <span aria-hidden="true" className="block h-px w-16 bg-line-strong" />
          <span className="font-mono text-badge">64 px</span>
        </span>
      </div>
    </div>
  );
}

function GapGuide({
  axis,
  label,
  value,
  style,
  scale,
  invert,
  onChange,
}: {
  axis: "x" | "y";
  label: string;
  value: number;
  style: React.CSSProperties;
  scale?: () => number;
  invert?: boolean;
  onChange: (next: number) => void;
}) {
  const locale = useLocale();

  const range = WINDOW_MANAGER_RANGES.gap;
  const drag = useDragValue({
    axis,
    invert,
    max: range.max,
    min: range.min,
    scale,
    value,
    onChange,
  });

  return (
    <div
      {...dragValueAria(label, value, range.min, range.max, locale)}
      className={cn(
        "group/guide absolute z-5 flex items-center justify-center",
        axis === "x" ? "w-2.5 cursor-ew-resize" : "h-2.5 cursor-ns-resize",
        "focus-visible:outline-none focus-visible:shadow-focus-ring"
      )}
      data-dragging={drag.dragging ? "true" : undefined}
      style={style}
      onKeyDown={drag.onKeyDown}
      onPointerDown={drag.onPointerDown}
    >
      <span
        aria-hidden="true"
        className={cn(
          "rounded-pill bg-line-focus transition-colors duration-base ease-out",
          "group-hover/guide:bg-brand group-focus-visible/guide:bg-brand",
          axis === "x" ? "h-[38%] w-0.5" : "h-0.5 w-[38%]",
          drag.dragging && "bg-brand"
        )}
      />
    </div>
  );
}

function Readout({ label, value }: { label: string; value: number }) {
  return (
    <span className="inline-flex items-baseline gap-1">
      {label}
      <b className="font-mono text-form-hint font-medium tabular-nums text-fg">{value}</b>px
    </span>
  );
}
