import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, GitCompare } from "@compozy/ui/icons";

import { Empty, ListingPage, useRelativeTick, useTopbarSlot } from "@compozy/ui";

import { loopRunCrumbLabel, loopRunsTrail } from "./loop-window-crumbs";
import { useLoopRunDiffPage } from "./use-loop-run-diff-page";

import {
  LoopRunDiffPageSkeleton,
  LoopRunDiffPickers,
  LoopRunDiffView,
  type LoopRunDiffRouteSearch,
  LoopStatusMark,
  loopRunDiffQuery,
} from "@/systems/loops";
import { useLoopWindowScope } from "./hooks/use-loop-window-scope";
import { LoopUnboundState } from "./loop-unbound-state";

export function LoopRunDiffLocation({
  runId,
  search,
}: {
  runId: string;
  search: LoopRunDiffRouteSearch;
}) {
  const locale = useLocale();
  const { scope, workspaceId } = useLoopWindowScope();
  return (
    <div className="flex min-h-0 flex-1 flex-col" data-testid="loop-run-diff-location">
      {workspaceId === "" ? (
        <LoopUnboundState
          description={m.shell_apps_open_this_run_from_runs_to_compare_it({}, { locale })}
          scope={scope}
          testId="loop-run-diff-no-workspace"
        />
      ) : (
        <LoopRunDiffPage key={runId} runId={runId} search={search} workspaceId={workspaceId} />
      )}
    </div>
  );
}

interface LoopRunDiffPageProps {
  runId: string;
  search: LoopRunDiffRouteSearch;
  workspaceId: string;
}

function LoopRunDiffPage({ runId, search, workspaceId }: LoopRunDiffPageProps) {
  const locale = useLocale();
  const page = useLoopRunDiffPage(workspaceId, runId, search);
  const now = useRelativeTick(page.run?.created_at ?? "");
  useTopbarSlot({
    ...loopRunsTrail(
      {
        level: "compare",
        loopName: page.loopName === "" ? undefined : page.loopName,
        onBack: page.goToRun,
        openLoop: page.loopName === "" ? undefined : page.goToLoop,
        openLoops: page.goToLoops,
        openRun: page.goToRun,
        openRuns: page.goToRuns,
        runLabel: loopRunCrumbLabel(page.run, now, locale),
      },
      locale
    ),
    status: page.run ? <LoopStatusMark status={page.run.status} /> : undefined,
  });

  if (page.isRunLoading) {
    return (
      <ListingPage>
        <LoopRunDiffPageSkeleton hasComparison={loopRunDiffQuery(search) !== null} />
      </ListingPage>
    );
  }

  if (page.runError || !page.run) {
    return (
      <DiffState
        description={page.runError?.message ?? m.shell_apps_run_not_found({ runId }, { locale })}
        icon={AlertCircle}
        role="alert"
        testId="loop-run-diff-not-found"
        title={m.shell_apps_unable_to_load_run({}, { locale })}
      />
    );
  }

  return (
    <ListingPage data-testid="loop-run-diff-page">
      <LoopRunDiffView
        error={page.diffError}
        isLoading={page.isDiffLoading}
        pickers={
          <LoopRunDiffPickers
            againstGeneration={page.againstGeneration}
            againstRunId={page.againstRunId}
            againstStatus={page.diffView?.terminalAgainst}
            baseGeneration={page.baseGeneration}
            baseStatus={page.diffView?.terminalBase}
            generations={page.generations}
            mode={page.mode}
            onAgainstGenerationChange={page.onAgainstGenerationChange}
            onAgainstRunChange={page.onAgainstRunChange}
            onBaseGenerationChange={page.onBaseGenerationChange}
            onModeChange={page.onModeChange}
            runs={page.runOptions}
          />
        }
        view={page.diffView}
      />
      {page.hasComparison ? null : (
        <Empty
          className="mt-4"
          data-testid="loop-run-diff-unselected"
          description={m.shell_apps_pick_what_to_compare_with_another_round_of({}, { locale })}
          framed
          icon={GitCompare}
          title={m.shell_apps_nothing_compared_yet({}, { locale })}
          titleAs="h3"
        />
      )}
    </ListingPage>
  );
}

interface DiffStateProps {
  description: string;
  icon?: typeof GitCompare;
  role?: "alert";
  testId: string;
  title: string;
}

function DiffState({ description, icon = GitCompare, role, testId, title }: DiffStateProps) {
  return (
    <div
      className="flex min-h-0 flex-1 items-center justify-center py-10"
      data-testid={testId}
      role={role}
    >
      <Empty className="max-w-md" description={description} icon={icon} title={title} />
    </div>
  );
}
