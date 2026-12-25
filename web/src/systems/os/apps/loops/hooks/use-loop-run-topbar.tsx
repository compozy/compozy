import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import type { useNavigate } from "@tanstack/react-router";
import { Pill, formatRelativeTime, useRelativeTick, useTopbarSlot } from "@compozy/ui";
import { LoopRunControls, LoopRunOverflowMenu, LoopStatusMark } from "@/systems/loops";
import { loopRunsTrail } from "../loop-window-crumbs";
import type { useLoopRunDetail } from "../use-loop-run-detail";

interface LoopRunTopbarNavigation {
  runId: string;
  openLoops: () => void;
  openRuns: () => void;
  navigate: ReturnType<typeof useNavigate>;
  /** Keeps the run's Loop link on this window's binding. */
  bindingSearch: { workspace?: string };
}

/** Publishes run navigation, status, and controls into the owning window's top bar. */
export function useLoopRunTopbar(
  { page, dialogs }: ReturnType<typeof useLoopRunDetail>,
  { runId, openLoops, openRuns, navigate, bindingSearch }: LoopRunTopbarNavigation
) {
  const locale = useLocale();
  const loopName = page.run?.loop_name;
  const now = useRelativeTick(page.run?.created_at ?? "");
  // The run id stays in About; the crumb names the run by when it started.
  const runLabel = page.run
    ? m.shell_apps_run_from(
        { relativeTime: formatRelativeTime(page.run.created_at, now, locale) },
        { locale }
      )
    : undefined;
  useTopbarSlot({
    ...loopRunsTrail(
      {
        level: "run",
        loopName,
        onBack: openRuns,
        openLoop:
          loopName === undefined
            ? undefined
            : () => {
                void navigate({
                  to: "/loops/$name",
                  params: { name: loopName },
                  search: bindingSearch,
                });
              },
        openLoops,
        openRuns,
        runId,
        runLabel,
      },
      locale
    ),
    status: page.run ? (
      <span className="flex items-center gap-2">
        <LoopStatusMark status={page.run.status} data-testid="loop-run-status-pill" />
        {page.run.historical ? (
          <Pill data-testid="loop-run-history-pill" size="xs" tone="neutral">
            {m.shell_apps_history({}, { locale })}
          </Pill>
        ) : null}
      </span>
    ) : undefined,
    actions:
      page.run && !page.run.historical ? (
        <div className="flex items-center gap-2">
          <LoopRunControls
            status={page.run.status}
            pauseRequested={page.run.pause_requested}
            pendingVerb={page.pendingRunVerb}
            onPause={page.handlePause}
            onResume={page.handleResume}
            onCancel={() => dialogs.openRunControl("cancel")}
          />
          <LoopRunOverflowMenu loopName={page.run.loop_name} />
        </div>
      ) : undefined,
  });
}
