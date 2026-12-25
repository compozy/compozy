import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import {
  ArrowRight,
  ChevronDown,
  Clock3,
  Copy,
  History,
  PencilLine,
  Play,
  Radio,
  SlidersHorizontal,
  Trash2,
  Workflow,
  Zap,
} from "@compozy/ui/icons";
import { Link, useNavigate } from "@tanstack/react-router";

import {
  Button,
  buttonVariants,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  HelpTip,
  SkeletonRegion,
  TopbarAction,
  TopbarOverflowIcon,
  useTopbarSlot,
} from "@compozy/ui";

import { LoopPageLede } from "../loop-page-lede";
import { LoopSection } from "../loop-section";

import {
  loopAutomateStarts,
  type LoopAutomateStart,
  type LoopBindingRow,
} from "../../lib/loop-bindings";
import { loopMonthActivity, loopSourceLabel } from "../../lib/loop-catalog";
import type { LoopGraph } from "../../lib/loop-graph";
import type {
  LoopAggregate30d,
  LoopDetail as LoopDetailData,
  LoopEffectiveConfig,
  LoopRun,
} from "../../types";
import { LoopBodyDag } from "./loop-body-dag";
import { LoopContractPanel } from "./loop-contract-panel";
import { LoopDeclaredInputs } from "./loop-declared-inputs";
import { LoopDeleteAction } from "./loop-delete-action";
import { LoopDetailFrame } from "./loop-detail-frame";
import { loopDetailTopbarIdentity } from "./loop-detail-topbar";
import { LoopLimitsPanel } from "./loop-limits-panel";
import { LoopRecentRuns } from "./loop-recent-runs";
import { LoopRecentRunsError } from "./loop-recent-runs-error";
import { LoopRecentRunsSkeleton } from "./loop-recent-runs-skeleton";
import { LoopStartBindingsPanel, type LoopBindingPagination } from "./loop-start-bindings-panel";

interface LoopDetailProps {
  loop: LoopDetailData;
  effectiveConfig: LoopEffectiveConfig;
  graph: LoopGraph;
  recentRuns: readonly LoopRun[];
  /** The recent-runs read has not answered; the list shows its skeleton, not "has not run yet". */
  recentRunsLoading?: boolean;
  /** The recent-runs read failed with nothing cached; the list says so and offers a retry. */
  recentRunsError?: Error | null;
  onRetryRecentRuns?: () => void;
  bindings: readonly LoopBindingRow[];
  bindingsLoading: boolean;
  bindingJobs?: LoopBindingPagination;
  bindingTriggers?: LoopBindingPagination;
  successRate: number | null;
  aggregate: LoopAggregate30d | null;
  onRun: () => void;
  onConfigure: () => void;
  onOpenEditor: () => void;
  onDelete: () => Promise<void>;
  onDeleteReset: () => void;
  deletePending: boolean;
  deleteError: string | null;
  /** Opens the Automations editor locked to this Loop with the chosen start. */
  onAutomate: (start: LoopAutomateStart) => void;
}

export function LoopDetailView({
  loop,
  effectiveConfig,
  graph,
  recentRuns,
  recentRunsLoading = false,
  recentRunsError = null,
  onRetryRecentRuns,
  bindings,
  bindingsLoading,
  bindingJobs,
  bindingTriggers,
  successRate,
  aggregate,
  onRun,
  onConfigure,
  onOpenEditor,
  onDelete,
  onDeleteReset,
  deletePending,
  deleteError,
  onAutomate,
}: LoopDetailProps) {
  const locale = useLocale();

  const definition = loop.definition;
  const category = loop.catalog?.category;
  const sourceLabel = loopSourceLabel(loop, locale);
  const writable = loop.source === "workspace";
  const declaredKinds = (definition.start ?? []).map(binding => binding.kind);
  const navigate = useNavigate();
  const [deleteOpen, setDeleteOpen] = useState(false);
  const backToLoops = () => {
    void navigate({ to: "/loops" });
  };
  useTopbarSlot({
    ...loopDetailTopbarIdentity(loop.name, backToLoops, locale),
    actions: (
      <div className="flex items-center gap-1.5" data-testid="loop-detail-actions">
        <TopbarAction
          type="button"
          variant="secondary"
          icon={<Play aria-hidden="true" />}
          label={m.loops_run_loop({}, { locale })}
          onClick={onRun}
          data-testid="loop-run-action"
        />
        <LoopAutomateMenu starts={loopAutomateStarts(declaredKinds)} onAutomate={onAutomate} />
      </div>
    ),
    overflow: (
      <DropdownMenu>
        <DropdownMenuTrigger
          aria-label={m.loops_more_actions({}, { locale })}
          data-testid="loop-detail-overflow"
          render={<Button type="button" variant="ghost" size="icon-sm" />}
        >
          <TopbarOverflowIcon aria-hidden="true" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" data-testid="loop-detail-overflow-menu">
          <DropdownMenuItem data-testid="loop-edit-action" onClick={onOpenEditor}>
            {writable ? (
              <PencilLine aria-hidden="true" className="size-3.5" />
            ) : (
              <Copy aria-hidden="true" className="size-3.5" />
            )}
            {writable ? m.loops_edit({}, { locale }) : m.loops_copy_and_edit({}, { locale })}
          </DropdownMenuItem>
          <DropdownMenuItem data-testid="loop-configure-action" onClick={onConfigure}>
            <SlidersHorizontal aria-hidden="true" className="size-3.5" />
            {m.loops_configure({}, { locale })}
          </DropdownMenuItem>
          {writable ? (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                data-testid="loop-delete-action"
                onClick={() => setDeleteOpen(true)}
                variant="destructive"
              >
                <Trash2 aria-hidden="true" className="size-3.5" />
                {m.loops_delete_loop({}, { locale })}
              </DropdownMenuItem>
            </>
          ) : null}
        </DropdownMenuContent>
      </DropdownMenu>
    ),
  });
  return (
    <LoopDetailFrame
      data-testid="loop-detail"
      lede={
        <LoopPageLede
          lede={loop.description}
          meta={[
            ...(category ? [category] : []),
            `${graph.nodes.length} ${graph.nodes.length === 1 ? m.loops_step({}, { locale }) : m.loops_steps({}, { locale })}`,
            ...(aggregate && successRate !== null
              ? [detailActivityLine(aggregate.runs, successRate, locale)]
              : []),
          ]}
          name={loop.name}
          tags={[sourceLabel, `v${loop.version}`]}
          testId="loop-detail-header"
        />
      }
      main={
        <>
          <LoopContractPanel contract={definition.contract} concurrency={definition.concurrency} />
          <LoopSection
            icon={<Workflow aria-hidden="true" />}
            right={
              <span className="flex items-center gap-1">
                {writable ? null : (
                  <HelpTip label={m.loops_about_copying_built_in_loops({}, { locale })}>
                    {m.loops_built_in_loops_are_read_only_editing_makes({}, { locale })}
                  </HelpTip>
                )}
                <Button
                  data-testid="loop-open-builder"
                  onClick={onOpenEditor}
                  size="sm"
                  type="button"
                  variant="ghost"
                >
                  {writable ? <PencilLine aria-hidden="true" /> : <Copy aria-hidden="true" />}
                  {writable
                    ? m.loops_edit_steps({}, { locale })
                    : m.loops_copy_and_edit({}, { locale })}
                </Button>
              </span>
            }
            title={m.loops_steps_2({}, { locale })}
          >
            <LoopBodyDag graph={graph} />
          </LoopSection>
          <LoopSection
            icon={<History aria-hidden="true" />}
            right={
              <Link
                to="/loop-runs"
                className={buttonVariants({ size: "sm", variant: "ghost" })}
                data-testid="loop-all-runs"
              >
                {m.loops_all_loop_runs({}, { locale })}
                <ArrowRight aria-hidden="true" className="size-3" />
              </Link>
            }
            title={m.loops_recent_runs({}, { locale })}
          >
            {recentRunsLoading ? (
              <SkeletonRegion label={m.loops_loading_recent_runs({}, { locale })}>
                <LoopRecentRunsSkeleton />
              </SkeletonRegion>
            ) : recentRunsError ? (
              <LoopRecentRunsError error={recentRunsError} onRetry={onRetryRecentRuns} />
            ) : (
              <LoopRecentRuns runs={recentRuns} />
            )}
          </LoopSection>
        </>
      }
      rail={
        <>
          <LoopDeclaredInputs inputs={definition.inputs} />
          <LoopStartBindingsPanel
            loopName={loop.name}
            declaredKinds={declaredKinds}
            bindings={bindings}
            jobs={bindingJobs}
            isLoading={bindingsLoading}
            triggers={bindingTriggers}
          />
          <LoopLimitsPanel effectiveConfig={effectiveConfig} />
        </>
      }
    >
      {writable ? (
        <LoopDeleteAction
          error={deleteError}
          hideTrigger
          isPending={deletePending}
          loopName={loop.name}
          onConfirm={onDelete}
          onOpenChange={setDeleteOpen}
          onReset={onDeleteReset}
          open={deleteOpen}
        />
      ) : null}
    </LoopDetailFrame>
  );
}

const automateItemsForLocale = (locale = getLocale()) =>
  ({
    schedule: { icon: Clock3, label: m.loops_on_a_schedule_2({}, { locale }) },
    event: { icon: Radio, label: m.loops_when_something_happens({}, { locale }) },
  }) as const;

/** One "Automate ▾" menu with the starts the Loop's allowlist permits; absent when none. */
function LoopAutomateMenu({
  starts,
  onAutomate,
}: {
  starts: readonly LoopAutomateStart[];
  onAutomate: (start: LoopAutomateStart) => void;
}) {
  const locale = useLocale();

  if (starts.length === 0) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        data-testid="loop-automate-action"
        render={
          <TopbarAction
            type="button"
            variant="ghost"
            icon={<Zap aria-hidden="true" />}
            label={m.loops_automate({}, { locale })}
          />
        }
      >
        <ChevronDown aria-hidden="true" className="size-3" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" data-testid="loop-automate-menu">
        {starts.map(start => {
          const { icon: Icon, label } = automateItemsForLocale(locale)[start];
          return (
            <DropdownMenuItem
              data-testid={`loop-automate-${start}`}
              key={start}
              onClick={() => onAutomate(start)}
            >
              <Icon aria-hidden="true" className="size-3.5" />
              {label}
            </DropdownMenuItem>
          );
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** The lede's 30-day line; a Loop with no runs states that instead of "0% success". */
function detailActivityLine(runs: number, successRate: number, locale = getLocale()): string {
  const activity = loopMonthActivity(runs, successRate, locale);
  return activity.hasRuns
    ? m.loops_rate_success_runs({ rate: activity.rate, runs: activity.runs }, { locale })
    : activity.runs;
}
