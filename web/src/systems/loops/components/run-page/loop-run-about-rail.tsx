import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps } from "react";
import { Link } from "@tanstack/react-router";
import { ChevronDown, Info } from "@compozy/ui/icons";

import {
  cn,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Eyebrow,
  MonoId,
  PropertyRow,
  Time,
} from "@compozy/ui";

import type { LoopRunInputRow } from "../../lib/loop-run-about";
import { loopRunBestLabel } from "../../lib/loop-generation-presentation";
import type { LoopRunRecord } from "../../types";
import { useWindowBindingSearch } from "@/systems/workspace";

interface LoopRunAboutRailProps extends ComponentProps<"div"> {
  run: LoopRunRecord;
  /** `v3 · pinned` (executed definition) or `v3` (loop fallback); omitted while loading. */
  versionLabel?: string;
  inputRows: LoopRunInputRow[];
  /** Humanized `started_origin_kind/ref`. */
  startedBy: string;
  /** Workspace display name, falling back to the raw id. */
  workspaceLabel: string;
  lastWakeAt?: string | null;
  onOpenGeneration?: (generation: number) => void;
}

/** Two-letter avatar seed for an agent-bound input value. */
function avatarSeed(value: string): string {
  const parts = value.split(/[^a-z0-9]+/i).filter(Boolean);
  const seed = parts.length >= 2 ? `${parts[0][0]}${parts[1][0]}` : (parts[0] ?? "ag").slice(0, 2);
  return seed.toUpperCase();
}

export function LoopRunAboutRail({
  run,
  versionLabel,
  inputRows,
  startedBy,
  workspaceLabel,
  lastWakeAt,
  onOpenGeneration,
  className,
  ...props
}: LoopRunAboutRailProps) {
  const locale = useLocale();

  const bindingSearch = useWindowBindingSearch();
  const best = loopRunBestLabel(run, locale);
  const showBest = best && run.best_generation !== null && run.best_generation !== undefined;
  const hasStatusRows = Boolean(showBest || lastWakeAt);
  return (
    <div
      className={cn("border-t border-line-soft px-4 py-4", className)}
      data-testid="loop-run-about"
      {...props}
    >
      {/* Operational status stays readable with About closed; metadata folds. */}
      {showBest ? (
        <PropertyRow label={m.loops_best_result({}, { locale })} data-testid="loop-run-about-best">
          <a
            aria-label={m.loops_best_result_best({ best }, { locale })}
            className="inline-flex min-h-6 items-center rounded-xs font-mono text-mono-id text-fg underline-offset-3 hover:underline focus-visible:outline-none focus-visible:shadow-focus-ring"
            href={`#loop-generation-${run.best_generation}`}
            onClick={event => {
              if (!onOpenGeneration) return;
              event.preventDefault();
              onOpenGeneration(run.best_generation as number);
            }}
          >
            {best}
          </a>
        </PropertyRow>
      ) : null}
      {lastWakeAt ? (
        <PropertyRow
          label={m.loops_last_woke({}, { locale })}
          data-testid="loop-run-about-last-woke"
        >
          <Time iso={lastWakeAt} />
        </PropertyRow>
      ) : null}
      <Collapsible className={hasStatusRows ? "mt-2" : undefined}>
        <CollapsibleTrigger className="group/about flex w-full items-center gap-1.5 rounded-xs text-start focus-visible:shadow-focus-ring focus-visible:outline-none">
          <Info aria-hidden="true" className="size-3 text-muted-foreground" />
          <Eyebrow className="text-subtle">{m.loops_about_this_run({}, { locale })}</Eyebrow>
          <ChevronDown
            aria-hidden="true"
            className="ms-auto size-3.5 text-subtle app-motion-safe:transition-transform group-data-panel-open/about:rotate-180"
          />
        </CollapsibleTrigger>
        <CollapsibleContent className="pt-2">
          <PropertyRow label={m.loops_loop({}, { locale })}>
            <Link
              className="inline-flex min-h-6 items-center wrap-anywhere rounded-xs text-small-body font-medium text-fg hover:text-fg-strong focus-visible:outline-none focus-visible:shadow-focus-ring"
              data-testid="loop-run-about-loop"
              params={{ name: run.loop_name }}
              search={bindingSearch}
              to="/loops/$name"
            >
              {run.loop_name}
            </Link>
          </PropertyRow>
          {versionLabel !== undefined ? (
            <PropertyRow
              label={m.loops_version({}, { locale })}
              mono
              data-testid="loop-run-about-version"
            >
              {versionLabel}
            </PropertyRow>
          ) : null}
          {inputRows.map(row =>
            row.isAgent ? (
              <PropertyRow
                key={row.key}
                label={row.label}
                data-testid={`loop-run-input-${row.key}`}
              >
                <span
                  aria-hidden="true"
                  className="grid size-4 shrink-0 place-items-center rounded-xs bg-surface-2 font-mono text-pill-group-badge font-semibold text-muted-foreground"
                >
                  {avatarSeed(row.value)}
                </span>
                <span className="truncate">{row.value}</span>
              </PropertyRow>
            ) : (
              <PropertyRow
                key={row.key}
                label={row.label}
                mono
                data-testid={`loop-run-input-${row.key}`}
              >
                {row.value}
              </PropertyRow>
            )
          )}
          <PropertyRow
            label={m.loops_started_by({}, { locale })}
            data-testid="loop-run-about-started-by"
          >
            {startedBy}
          </PropertyRow>
          <PropertyRow
            label={m.loops_workspace({}, { locale })}
            data-testid="loop-run-about-workspace"
          >
            {workspaceLabel}
          </PropertyRow>
          <PropertyRow label={m.loops_run_id({}, { locale })} mono>
            <MonoId
              className="text-muted-foreground"
              copy
              copyLabel={m.loops_copy_run_id({}, { locale })}
              data-testid="loop-run-about-id"
              value={run.id}
            />
          </PropertyRow>
        </CollapsibleContent>
      </Collapsible>
    </div>
  );
}
