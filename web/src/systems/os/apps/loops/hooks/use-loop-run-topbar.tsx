import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import type { useNavigate } from "@tanstack/react-router";
import { Pill, useRelativeTick, useTopbarSlot } from "@compozy/ui";
import { LoopRunControls, LoopRunOverflowMenu, LoopStatusMark } from "@/systems/loops";
import { loopRunCrumbLabel, loopRunsTrail } from "../loop-window-crumbs";
import type { useLoopRunDetail } from "../use-loop-run-detail";

interface LoopRunTopbarNavigation {
  openLoops: () => void;
  openRuns: () => void;
  navigate: ReturnType<typeof useNavigate>;
  /** Keeps the run's Loop link on this window's binding. */
  bindingSearch: { workspace?: string };
}

/** Publishes run navigation, status, and controls into the owning window's top bar. */
export function useLoopRunTopbar(
  { page, dialogs }: ReturnType<typeof useLoopRunDetail>,
  { openLoops, openRuns, navigate, bindingSearch }: LoopRunTopbarNavigation
) {
  const locale = useLocale();
  const now = useRelativeTick(page.run?.created_at ?? "");
  const loopName = page.run?.loop_name;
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
        runLabel: loopRunCrumbLabel(page.run, now, locale),
      },
      locale
    ),
    status: page.run ? (
      // A narrow head has room for the page name and the actions only.
      <span className="flex items-center gap-2 @max-md/topbar:sr-only">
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
