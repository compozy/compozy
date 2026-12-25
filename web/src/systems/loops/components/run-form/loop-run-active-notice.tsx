import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { Activity, ArrowRight } from "@compozy/ui/icons";

import { buttonVariants, cn, formatRelativeTime, useRelativeTick } from "@compozy/ui";

import { loopRunOriginLine } from "../../lib/loop-runs-view";
import type { LoopRun } from "../../types";
import { LoopRailSection } from "../loop-rail-section";
import { LoopStatusMark } from "../loop-status-mark";
import { useWindowBindingSearch } from "@/systems/workspace";

interface LoopRunActiveNoticeProps {
  run: LoopRun;
  /** The definition's declared concurrency policy, when it declares one. */
  concurrency?: string;
}

/**
 * What the declared `concurrency` policy means for starting a second run, in the
 * operator's terms. An unrecognized policy says nothing rather than guessing.
 */
function concurrencyNote(concurrency: string | undefined, locale = getLocale()): string | null {
  if (concurrency === "forbid") {
    return m.loops_this_loop_runs_one_at_a_time_cancel({}, { locale });
  }
  if (concurrency === "queue")
    return m.loops_starting_another_run_makes_it_wait_for_the({}, { locale });
  if (concurrency === "allow")
    return m.loops_starting_another_run_leaves_this_one_running({}, { locale });
  return null;
}

/**
 * The run of this loop that is already live when the form opens.
 *
 * Informative only: the run's own page owns pause/resume/cancel, so this notice
 * links there instead of duplicating controls that would need their own confirmation
 * and lifecycle truth.
 */
export function LoopRunActiveNotice({ run, concurrency }: LoopRunActiveNoticeProps) {
  const locale = useLocale();

  const bindingSearch = useWindowBindingSearch();
  const note = concurrencyNote(concurrency, locale);
  const now = useRelativeTick(run.created_at);
  return (
    <LoopRailSection
      data-testid="loop-run-active-notice"
      defaultOpen
      gist={m.loops_started_value(
        { value: formatRelativeTime(run.created_at, now, locale) },
        { locale }
      )}
      icon={<Activity aria-hidden="true" className="size-3.5" />}
      title={m.loops_already_running({}, { locale })}
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3">
        <LoopStatusMark status={run.status} />
        <span
          className="min-w-0 wrap-anywhere text-form-hint text-subtle"
          data-testid="loop-run-active-id"
          title={run.id}
        >
          {loopRunOriginLine(run, locale)}
        </span>
        <Link
          className={cn(buttonVariants({ size: "sm", variant: "ghost" }), "ms-auto")}
          data-testid="loop-run-active-link"
          params={{ runId: run.id }}
          search={bindingSearch}
          to="/loop-runs/$runId"
        >
          {m.loops_view_run({}, { locale })}
          <ArrowRight aria-hidden="true" className="size-3" />
        </Link>
      </div>
      {note ? (
        <p className="border-t border-line-soft px-4 py-3 text-form-hint leading-relaxed text-subtle">
          {note}
        </p>
      ) : null}
    </LoopRailSection>
  );
}
