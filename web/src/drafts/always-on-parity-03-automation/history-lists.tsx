/** Runs with quiet lines, and the events that the filter stopped. */
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import {
  ArrowRight,
  ChevronRight,
  CircleSlash,
  History,
  ListFilter,
  Play,
} from "@compozy/ui/icons";
import { useEffect, useState } from "react";

import { Button, cn, Spinner, StateGlyph } from "@compozy/ui";

import { AutomationDetailSection } from "@/systems/automation/components/automation-detail/automation-detail-section";
import {
  PANEL_SHELL,
  RUN_ITEM_GRID,
  RUN_LIST_GRID,
  RUN_ROW_CHEVRON,
  RUN_ROW_GRID,
  RUN_ROW_RESULT,
} from "@/systems/automation/components/automation-detail/automation-run-list-classes";

import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import { AUTOMATION_COPY } from "./copy";
import { rowPhrase } from "./filter-rules";
import { DISCARDED, type DiscardedEvent, type HistoryRow } from "./history";

export function RunHistory({ runs }: { runs: readonly HistoryRow[] }) {
  const locale = useLocale();
  const [open, setOpen] = useState<string | null>(null);
  return (
    <AutomationDetailSection
      gist={m.automation_last_10_recorded({}, { locale })}
      icon={History}
      label={m.automation_runs_2({}, { locale })}
    >
      <div className={PANEL_SHELL}>
        <ul className={RUN_LIST_GRID}>
          {runs.map(run =>
            run.quiet ? (
              <QuietRow key={run.id} run={run} />
            ) : (
              <RunRow
                key={run.id}
                onToggle={() => setOpen(current => (current === run.id ? null : run.id))}
                open={open === run.id}
                run={run}
              />
            )
          )}
        </ul>
      </div>
    </AutomationDetailSection>
  );
}

/** Many checks without a change take one line, and there is nothing to open. */
function QuietRow({ run }: { run: HistoryRow }) {
  return (
    <li className={cn(RUN_ITEM_GRID, "border-t border-line-soft first:border-t-0")}>
      <div className={cn(RUN_ROW_GRID, "text-small-body text-subtle")}>
        <span className="inline-flex min-w-0 items-center gap-1.5">
          <StateGlyph state="idle" />
          {run.status}
        </span>
        <span className={RUN_ROW_RESULT}>{run.quiet}</span>
        <span aria-hidden="true" />
        <span className="text-end text-meta whitespace-nowrap tabular-nums">{run.at}</span>
      </div>
    </li>
  );
}

function RunRow({ run, open, onToggle }: { run: HistoryRow; open: boolean; onToggle: () => void }) {
  return (
    <li className={cn(RUN_ITEM_GRID, "border-t border-line-soft first:border-t-0")}>
      <button
        aria-expanded={open}
        className={cn(
          RUN_ROW_GRID,
          "text-start transition-colors duration-base ease-out hover:bg-surface-2 focus-visible:shadow-focus-inset focus-visible:outline-none",
          open && "bg-selected"
        )}
        onClick={onToggle}
        type="button"
      >
        <span className="inline-flex min-w-0 items-center gap-1.5 text-small-body text-fg-2">
          <StateGlyph state={run.glyph} />
          <span className="wrap-anywhere">{run.status}</span>
        </span>
        <span
          className={cn(
            RUN_ROW_RESULT,
            "truncate text-small-body text-muted-foreground @max-lg/runs:whitespace-normal"
          )}
        >
          {run.result}
        </span>
        <span className="text-end text-meta tabular-nums text-subtle">{run.took}</span>
        <span className="text-end text-meta whitespace-nowrap tabular-nums text-muted-foreground">
          {run.at}
        </span>
        <ChevronRight
          aria-hidden="true"
          className={cn(
            RUN_ROW_CHEVRON,
            "text-subtle app-motion-safe:transition-transform duration-base ease-out",
            open && "rotate-90 text-fg"
          )}
        />
      </button>
      {open ? (
        <div className="col-span-full bg-sunken px-4 pt-2.5 pb-3.5">
          <p className="text-small-body leading-relaxed text-pretty text-muted-foreground">
            {run.detail}
          </p>
          <OpenRun className="mt-2.5" />
        </div>
      ) : null}
    </li>
  );
}

function OpenRun({ className }: { className?: string }) {
  const t = useDraftCopy(AUTOMATION_COPY);
  return (
    <Button className={className} size="xs" type="button" variant="neutral">
      <ArrowRight aria-hidden="true" />
      {t.openRun}
    </Button>
  );
}

export function DiscardedEvents({ started }: { started?: string }) {
  const t = useDraftCopy(AUTOMATION_COPY);
  return (
    <AutomationDetailSection gist={t.discardedGist} icon={ListFilter} label={t.discarded}>
      <div className={PANEL_SHELL}>
        <ul className="divide-y divide-line-soft">
          {DISCARDED.map(event => (
            <DiscardedRow event={event} key={event.id} started={started === event.id} />
          ))}
        </ul>
      </div>
    </AutomationDetailSection>
  );
}

function DiscardedRow({ event, started }: { event: DiscardedEvent; started: boolean }) {
  const t = useDraftCopy(AUTOMATION_COPY);
  const at = useDraftCopy(event.at);
  const [phase, setPhase] = useState<"idle" | "starting" | "started">(started ? "started" : "idle");
  useEffect(() => {
    if (phase !== "starting") return;
    const timer = window.setTimeout(() => setPhase("started"), 900);
    return () => window.clearTimeout(timer);
  }, [phase]);

  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3">
      <div className="min-w-0 flex-1 basis-64">
        <p className="text-small-body font-medium text-pretty text-fg">{event.title}</p>
        <p className="mt-1 flex items-start gap-1.5 text-eyebrow text-subtle">
          <CircleSlash aria-hidden="true" className="mt-0.5 size-3 shrink-0" />
          <span className="min-w-0 text-pretty">
            {event.absent
              ? `${t.fields[event.failed.field]}: ${t.absent}`
              : t.noMatch(rowPhrase(t, event.failed))}
          </span>
        </p>
      </div>
      <span className="text-meta whitespace-nowrap tabular-nums text-muted-foreground">{at}</span>
      <div className="flex min-w-34 justify-end @max-lg/runs:ms-auto">
        {phase === "started" ? (
          <OpenRun />
        ) : (
          <Button
            disabled={phase === "starting"}
            onClick={() => setPhase("starting")}
            size="xs"
            type="button"
            variant="secondary"
          >
            {phase === "starting" ? <Spinner className="size-3" /> : <Play aria-hidden="true" />}
            {phase === "starting" ? t.starting : t.runAnyway}
          </Button>
        )}
      </div>
    </li>
  );
}
