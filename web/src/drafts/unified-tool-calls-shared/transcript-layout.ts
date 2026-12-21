import { cn } from "@compozy/ui";

// Every line starts with 4px of padding, a 20px well and an 8px gap.
export const rowAxis =
  "flex w-full min-w-0 items-start gap-2 rounded-md px-1 text-small-body leading-5";
export const iconWell = "flex size-5 shrink-0 items-center justify-center rounded-[5px]";
export const panelAxis = "my-1 ml-[13px] min-w-0 border-l border-line-soft pl-[18px]";
export const rail = "session-rail flex min-w-0 flex-col";
export const railStep = "session-rail-step min-w-0 before:left-[13px]! after:left-[13px]!";

// Keep the family visible while the disclosure chevron rotates at the right edge.
export const disclosureLine = cn(
  rowAxis,
  "relative min-h-7 py-1 pr-5 text-left hover:bg-hover",
  "[&>span:first-child]:static [&>span:first-child]:size-5",
  "[&>span:nth-child(2)]:flex-1 [&>span:nth-child(2)]:whitespace-normal",
  "[&_[data-slot=transcript-disclosure-icon]]:opacity-100!",
  "[&_[data-slot=transcript-disclosure-chevron]]:top-3.5",
  "[&_[data-slot=transcript-disclosure-chevron]]:right-1",
  "[&_[data-slot=transcript-disclosure-chevron]]:-translate-y-1/2",
  "[&_[data-slot=transcript-disclosure-chevron]]:text-subtle",
  "[&_[data-slot=transcript-disclosure-chevron]]:opacity-100"
);

export const chipClass =
  "h-[18px] max-w-full gap-1 rounded-[4px] px-1.5 text-transcript-caption leading-none font-medium tracking-normal tabular-nums";

export const codePanel = "min-w-0 overflow-hidden rounded-lg border border-line-soft bg-code-bg";
export const panelHeader =
  "flex min-w-0 items-center gap-2 border-b border-line-soft px-2.5 py-1.5";
export const codeBody =
  "min-w-0 font-mono text-transcript-meta leading-5 wrap-anywhere whitespace-pre-wrap text-fg";
