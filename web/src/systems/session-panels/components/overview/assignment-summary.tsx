import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn } from "@compozy/ui";
import { ArrowUpRight } from "@compozy/ui/icons";
import { use, useState } from "react";

import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import type { AssignmentTotals } from "./assignment-counts";
import { WorkViewsContext } from "./work-views";

export function AssignmentLinks() {
  const views = use(WorkViewsContext);
  const { onTabLink } = usePanelBlockHost();
  return (
    <div className="flex flex-wrap justify-end gap-x-2">
      {views?.map(({ value, label }) => {
        if (value !== "members" && value !== "activity") return null;
        const open = onTabLink?.(value);
        return open ? (
          <Button
            className="max-w-full px-1"
            key={value}
            onClick={open}
            size="sm"
            type="button"
            variant="link"
          >
            <span className="truncate">{label}</span>
            <ArrowUpRight aria-hidden="true" className="size-3" />
          </Button>
        ) : null;
      })}
    </div>
  );
}

function share(value: number, total: number) {
  const percent = Math.round((value / total) * 100);
  if (percent === 100 && value < total) return ">99%";
  if (percent === 0 && value > 0) return "<1%";
  return `${percent}%`;
}

/** Focus previews a share. A click keeps that share in the center after the pointer leaves. */
export function AssignmentSummary({ counts }: { counts: AssignmentTotals }) {
  const locale = useLocale();

  const [preview, setPreview] = useState<string>();
  const [pinned, setPinned] = useState<string>();
  const { total, finished, failed, open } = counts;
  const parts = [
    {
      key: "finished",
      label: m.panels_finished({}, { locale }),
      value: finished,
      offset: 0,
      tone: "text-success",
    },
    {
      key: "open",
      label: m.panels_open({}, { locale }),
      value: open,
      offset: finished,
      tone: "text-info",
    },
    {
      key: "failed",
      label: m.panels_failed_2({}, { locale }),
      value: failed,
      offset: finished + open,
      tone: "text-destructive",
    },
  ] as const;
  const pinnedPart = parts.find(part => part.key === pinned);
  const selected = preview ?? pinned;
  const current = parts.find(part => part.key === selected) ?? parts[0];
  if (!current) return null;

  return (
    <>
      <div className="flex items-center gap-4 py-1 @min-[26rem]/work-panel:gap-8">
        <div
          role="img"
          aria-label={m.panels_label_value_of_total(
            { label: current.label, value: current.value, total },
            { locale }
          )}
          className="relative grid size-28 shrink-0 place-items-center @min-[26rem]/work-panel:size-32"
        >
          <svg
            aria-hidden="true"
            className="absolute inset-0 size-full -rotate-90"
            fill="none"
            viewBox="0 0 120 120"
          >
            <circle
              cx="60"
              cy="60"
              r="57"
              stroke="currentColor"
              pathLength="100"
              strokeDasharray="0.32 1.68"
              strokeWidth="4"
              className="text-line-strong"
            />
            {parts.map(part => {
              if (part.value === 0) return null;
              const length = (100 * part.value) / total;
              const gap = part.value === total ? 0 : Math.min(0.85, length / 5);
              return (
                <circle
                  key={part.key}
                  cx="60"
                  cy="60"
                  r="47"
                  strokeWidth="9"
                  stroke="currentColor"
                  pathLength="100"
                  strokeDasharray={`${length - gap} 100`}
                  strokeDashoffset={(-100 * part.offset) / total - gap / 2}
                  className={cn(
                    part.tone,
                    "transition-opacity duration-fast motion-reduce:transition-none",
                    selected && selected !== part.key && "opacity-20"
                  )}
                />
              );
            })}
          </svg>
          <div aria-hidden="true" className="flex flex-col items-center">
            <span className="text-display-2xl font-semibold tracking-tight text-fg-strong tabular-nums">
              {share(current.value, total)}
            </span>
            <span className="text-micro text-muted-foreground">{current.label}</span>
          </div>
        </div>
        <div
          role="group"
          aria-label={m.panels_highlight_assignments_by_status({}, { locale })}
          className="flex min-w-0 flex-1 flex-col gap-1"
        >
          {parts.map(part => (
            <Button
              key={part.key}
              variant="ghost"
              size="sm"
              type="button"
              aria-pressed={pinned === part.key}
              className="h-8 justify-start gap-2 rounded-md px-2 text-meta font-normal tabular-nums"
              onPointerEnter={() => setPreview(part.key)}
              onPointerLeave={() => setPreview(undefined)}
              onFocus={() => setPreview(part.key)}
              onBlur={() => setPreview(undefined)}
              onClick={() => {
                setPreview(undefined);
                setPinned(previous => (previous === part.key ? undefined : part.key));
              }}
            >
              <span
                aria-hidden="true"
                className={cn(
                  "size-2 rounded-full bg-current",
                  part.value ? part.tone : "text-subtle"
                )}
              />
              <span className="truncate text-fg-2">{part.label}</span>
              <span className="ms-auto font-semibold text-fg-strong">
                {part.value.toLocaleString(locale)}
              </span>
              <span className="min-w-10 text-end text-muted-foreground">
                {share(part.value, total)}
              </span>
            </Button>
          ))}
        </div>
      </div>
      {pinnedPart && pinnedPart.value > 0 && counts.groups.length > 0 ? (
        <ul
          aria-label={m.panels_label_by_group({ label: pinnedPart.label }, { locale })}
          className="m-0 flex list-none flex-wrap gap-x-4 gap-y-1 p-0 text-meta text-muted-foreground"
        >
          {counts.groups.map(group =>
            group[pinnedPart.key] > 0 ? (
              <li key={group.id} className="flex min-w-0 items-baseline gap-1.5">
                <span className="font-medium tabular-nums text-fg-strong">
                  {group[pinnedPart.key].toLocaleString(locale)}
                </span>
                <span className="[overflow-wrap:anywhere]">{group.title}</span>
              </li>
            ) : null
          )}
        </ul>
      ) : null}
    </>
  );
}
