/**
 * Compact inline usage meter for Row 3 of `SwarmHeader` (ported from AffectUI
 * `usage-meter-clean.tsx`). Shows value text ("572k of 1.0M") beside a 72 px meter
 * with a limit line, an amber dot from 80%, "Limit reached" at 100%, and truthful
 * "partial" text with no bar when any member lacks usage data.
 */
import { Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import { formatTokens } from "./fixtures/time";
import type { SwarmUsage } from "./model";

export interface UsageMeterProps {
  usage: SwarmUsage;
  spendLimitTokens: number | null;
}

export function UsageMeter({ usage, spendLimitTokens }: UsageMeterProps) {
  if (!usage.complete) {
    const missing = usage.missingMembers.join(", ");
    return (
      <div
        className="flex shrink-0 items-center gap-1.5 text-micro text-muted-foreground tabular-nums"
        data-slot="swarm-usage-meter"
      >
        <span className="font-medium text-fg">{formatTokens(usage.totalTokens)}</span>
        <Tooltip>
          <TooltipTrigger
            render={
              <button
                className="cursor-default rounded-xs px-0.5 text-micro text-subtle underline decoration-line-strong decoration-dotted underline-offset-3 focus-visible:shadow-focus-ring focus-visible:outline-none"
                type="button"
              />
            }
          >
            partial
          </TooltipTrigger>
          <TooltipContent>
            {missing
              ? `Usage not reported by ${missing}. Limit applies to known usage only.`
              : "Usage not reported by all providers."}
          </TooltipContent>
        </Tooltip>
      </div>
    );
  }

  if (spendLimitTokens === null || spendLimitTokens <= 0) {
    return (
      <div
        className="flex shrink-0 items-center gap-1 text-micro text-muted-foreground tabular-nums"
        data-slot="swarm-usage-meter"
      >
        <span className="font-medium text-fg">{formatTokens(usage.totalTokens)}</span>
        <span className="text-subtle">tokens</span>
      </div>
    );
  }

  const ratio = usage.totalTokens / spendLimitTokens;
  const pct = Math.min(100, Math.round(ratio * 100));
  const atLimit = ratio >= 1;
  const nearLimit = !atLimit && ratio >= 0.8;

  // The meter stays a sibling of the trigger: a button would flatten its `meter` role.
  return (
    <div
      className="flex shrink-0 items-center gap-2 text-micro tabular-nums"
      data-slot="swarm-usage-meter"
    >
      <Tooltip>
        <TooltipTrigger
          render={
            <button
              className="flex cursor-default items-center focus-visible:shadow-focus-ring focus-visible:outline-none"
              type="button"
            />
          }
        >
          {atLimit ? (
            <span className="font-medium text-destructive">Limit reached</span>
          ) : (
            <span className="inline-flex items-center gap-1 text-muted-foreground">
              {nearLimit ? (
                <span
                  aria-hidden="true"
                  className="size-1.5 shrink-0 rounded-pill bg-attn"
                  data-testid="usage-near-limit-dot"
                />
              ) : null}
              <span className="font-medium text-fg">{formatTokens(usage.totalTokens)}</span>
              <span>of {formatTokens(spendLimitTokens)}</span>
            </span>
          )}
        </TooltipTrigger>
        <TooltipContent>
          {`${formatTokens(usage.totalTokens)} of ${formatTokens(spendLimitTokens)} tokens (${pct}%)`}
        </TooltipContent>
      </Tooltip>
      <meter
        aria-label={`Token usage: ${formatTokens(usage.totalTokens)} of ${formatTokens(spendLimitTokens)}`}
        className="sr-only"
        max={spendLimitTokens}
        min={0}
        value={Math.min(usage.totalTokens, spendLimitTokens)}
      />
      <div
        aria-hidden="true"
        className="relative h-1.5 w-18 shrink-0 overflow-hidden rounded-pill bg-surface-2"
      >
        <div
          className={cn(
            "h-full origin-left rounded-pill transition-transform duration-base ease-out motion-reduce:transition-none",
            atLimit ? "bg-destructive" : "bg-viz-bar"
          )}
          style={{ transform: `scaleX(${Math.max(0.03, Math.min(1, ratio))})` }}
        />
        <span
          aria-hidden="true"
          className="pointer-events-none absolute inset-y-0 right-0 w-0.5 bg-line-strong"
        />
      </div>
    </div>
  );
}
