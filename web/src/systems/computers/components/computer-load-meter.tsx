import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import {
  cn,
  Progress,
  ProgressLabel,
  ProgressValue,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import type { ComputerLoadFixture } from "../mocks/remote-computers-fixtures";

const GB = 1024 * 1024 * 1024;

function formatGb(bytes: number, locale: Locale): string {
  const gb = bytes / GB;
  const digits = gb >= 100 ? 0 : 1;
  return gb.toLocaleString(locale, {
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
    useGrouping: false,
  });
}

export interface ComputerLoadMeterProps {
  load: ComputerLoadFixture | null;
  /** Optional computer name for accessible summary. */
  computerName?: string;
  className?: string;
}

/**
 * Host capacity indicator (`research-product` §3.2): compact 36px horizontal
 * fill bar + tabular `<N>% load` text so it reads unmistakably as machine load
 * (never Wi-Fi signal), expanding to a CPU + memory tooltip on hover/focus.
 * Unsampled or stale telemetry reads "Unsampled", never "0%".
 */
export function ComputerLoadMeter({ load, computerName, className }: ComputerLoadMeterProps) {
  const locale = useLocale();

  if (!load || load.stale) {
    return (
      <span
        className={cn(
          "inline-flex items-center gap-1.5 text-eyebrow text-faint tabular-nums",
          className
        )}
        data-slot="computer-load-meter"
        data-state="unsampled"
      >
        <span
          aria-hidden="true"
          className="inline-block h-1 w-9 shrink-0 rounded-full bg-surface-2"
        />
        <span>{m.computers_unsampled({}, { locale })}</span>
      </span>
    );
  }

  const cpuPct = Math.max(0, Math.min(100, Math.round(load.cpuUtil * 100)));
  const memUsedBytes = Math.max(0, load.memTotalBytes - load.memAvailableBytes);
  const memUsedRatio = load.memTotalBytes > 0 ? memUsedBytes / load.memTotalBytes : 0;
  const memPct = Math.max(0, Math.min(100, Math.round(memUsedRatio * 100)));
  const peakPct = Math.max(cpuPct, memPct);
  const subject = computerName
    ? m.computers_computer_name_load({ computer_name: computerName }, { locale })
    : m.computers_computer_load({}, { locale });

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            aria-label={m.computers_subject_peak_pct_load_cpu_cpu_pct_memory(
              { subject, peak_pct: peakPct, cpu_pct: cpuPct, mem_pct: memPct },
              { locale }
            )}
            className={cn(
              "inline-flex cursor-default items-center gap-1.5 rounded-xs text-eyebrow text-muted-foreground tabular-nums transition-colors duration-base hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none",
              className
            )}
            data-slot="computer-load-meter"
            data-state="sampled"
            type="button"
          />
        }
      >
        <span
          aria-hidden="true"
          className="relative inline-flex h-1 w-9 shrink-0 overflow-hidden rounded-full bg-surface-2"
        >
          <span
            className="h-full rounded-full bg-fg/75 app-motion-safe:transition-[width] duration-slow ease-out"
            style={{ width: `${Math.max(6, peakPct)}%` }}
          />
        </span>
        <span>
          {peakPct}
          {m.computers_load({}, { locale })}
        </span>
      </TooltipTrigger>
      <TooltipContent
        align="center"
        className="w-60 flex-col items-stretch gap-2.5 p-3 font-normal"
        side="top"
      >
        <Progress tone="brand" value={cpuPct}>
          <ProgressLabel className="text-eyebrow">CPU</ProgressLabel>
          <ProgressValue className="text-eyebrow">
            {() =>
              m.computers_cpu_pct_cpu_count_cores(
                { cpu_pct: cpuPct, cpu_count: load.cpuCount },
                { locale }
              )
            }
          </ProgressValue>
        </Progress>
        <Progress tone="brand" value={memPct}>
          <ProgressLabel className="text-eyebrow">
            {m.computers_memory({}, { locale })}
          </ProgressLabel>
          <ProgressValue className="text-eyebrow">
            {() =>
              m.computers_format_gb_format_gb_1_gb_free(
                {
                  format_gb: String(formatGb(load.memAvailableBytes, locale)),
                  format_gb_1: String(formatGb(load.memTotalBytes, locale)),
                },
                { locale }
              )
            }
          </ProgressValue>
        </Progress>
        <div className="flex flex-wrap items-center justify-between gap-1 border-t border-line-soft pt-1.5 text-badge text-subtle tabular-nums">
          <span>{m.computers_host_capacity({}, { locale })}</span>
          <span>
            {m.computers_sampled({}, { locale })}
            {load.sampledAgoLabel}
          </span>
        </div>
      </TooltipContent>
    </Tooltip>
  );
}
