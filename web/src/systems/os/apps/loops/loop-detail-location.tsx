import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, Repeat2 } from "@compozy/ui/icons";

import { Empty } from "@compozy/ui";

import { LoopUnboundState } from "./loop-unbound-state";
import { useLoopDetail } from "./use-loop-detail";
import { LoopDetailSkeleton, LoopDetailView } from "@/systems/loops";

export function LoopDetailLocation({ name }: { name: string }) {
  const locale = useLocale();
  const {
    scope,
    workspaceId,
    loopQuery,
    configQuery,
    catalogEntry,
    runsQuery,
    bindings,
    deleteLoop,
    readGraph,
    handlers,
  } = useLoopDetail(name);
  if (workspaceId === "") {
    return (
      <LoopUnboundState
        description={m.shell_apps_open_this_loop_from_the_loops_catalog({}, { locale })}
        scope={scope}
        testId="loop-detail-no-workspace"
      />
    );
  }
  // "No data yet" rather than "fetching": a window outside the live-data budget has not
  // started its reads, and must not read as a missing Loop.
  if (loopQuery.isPending || configQuery.isPending) {
    return <LoopDetailSkeleton name={name} />;
  }
  if (loopQuery.error || configQuery.error || !loopQuery.data) {
    return (
      <DetailState
        description={
          loopQuery.error?.message ??
          configQuery.error?.message ??
          m.shell_apps_loop_not_found({ name }, { locale })
        }
        icon={AlertCircle}
        testId="loop-detail-not-found"
        title={m.shell_apps_couldnt_open_this_loop({}, { locale })}
      />
    );
  }

  if (!configQuery.effectiveConfig) {
    return (
      <DetailState
        description={m.shell_apps_couldnt_load_this_loops_settings_try_again_in({}, { locale })}
        icon={AlertCircle}
        testId="loop-detail-config-error"
        title={m.shell_apps_couldnt_load_settings({}, { locale })}
      />
    );
  }

  const loop = loopQuery.data;
  return (
    <LoopDetailView
      loop={loop}
      effectiveConfig={configQuery.effectiveConfig}
      graph={readGraph(loop.definition)}
      recentRuns={runsQuery.data?.runs ?? []}
      recentRunsLoading={runsQuery.isPending}
      recentRunsError={runsQuery.data ? null : runsQuery.error}
      onRetryRecentRuns={() => void runsQuery.refetch()}
      bindings={bindings.rows}
      bindingsLoading={bindings.isPending}
      bindingJobs={bindings.jobs}
      bindingTriggers={bindings.triggers}
      successRate={catalogEntry?.success_rate_30d ?? null}
      aggregate={catalogEntry?.aggregate_30d ?? null}
      onRun={handlers.onRun}
      onConfigure={handlers.onConfigure}
      onOpenEditor={handlers.onOpenEditor}
      onDelete={handlers.onDelete}
      onDeleteReset={handlers.onDeleteReset}
      deletePending={deleteLoop.isPending}
      deleteError={deleteLoop.error?.message ?? null}
      onAutomate={handlers.onAutomate}
    />
  );
}

interface DetailStateProps {
  title: string;
  description: string;
  testId: string;
  icon?: typeof Repeat2;
}

function DetailState({ title, description, testId, icon = Repeat2 }: DetailStateProps) {
  return (
    <div className="flex min-h-0 flex-1 items-center justify-center py-10" data-testid={testId}>
      <Empty className="max-w-md" description={description} icon={icon} title={title} />
    </div>
  );
}
