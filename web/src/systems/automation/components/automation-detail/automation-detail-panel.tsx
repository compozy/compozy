import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { useState, type ComponentProps } from "react";
import { Workflow } from "@compozy/ui/icons";

import { PAGE_CONTENT_GUTTER, cn, useTopbarSlot } from "@compozy/ui";

import type { AutomationCheckTest, AutomationDiscarded } from "../../hooks/use-automation-checks";
import type { LinkedActions } from "../../hooks/use-linked-actions";
import { automationDeleteConsequence, describeScheduleStarts } from "../../lib/automation-detail";
import { isAutomationTrigger, type AutomationEntity } from "../../lib/automation-entity";
import { triggerEventLabel } from "../../lib/automation-rule";
import { projectAutomationTarget } from "../../lib/automation-target";
import { isRetiredAutomationTarget, type SentenceContext } from "../../lib/automation-sentence";
import type { AutomationView } from "../../lib/automation-view";
import type { AutomationRun } from "../../types";
import { AutomationDeleteAction } from "../automation-delete-action";
import { AutomationDetailActions, AutomationDetailOverflow } from "./automation-detail-actions";
import { AutomationDetailHead } from "./automation-detail-head";
import { AutomationDetailSection } from "./automation-detail-section";
import { AutomationDetailSkeleton } from "./automation-detail-skeleton";
import {
  AutomationDetailUnavailable,
  type AutomationDetailUnavailableReason,
} from "./automation-detail-states";
import { AutomationDiscardedEvents } from "./automation-discarded-events";
import { AutomationInspectSheet } from "./automation-inspect-sheet";
import { AutomationLockbar } from "./automation-lockbar";
import { AutomationOffNotice } from "./automation-off-notice";
import { AutomationRail } from "./automation-rail";
import { AutomationRuleCard } from "./automation-rule-card";
import { AutomationRunList } from "./automation-run-list";
import type { WorkspaceBadgeIdentity } from "@/systems/workspace";

export type AutomationDetailStatus = "loading" | "ready" | AutomationDetailUnavailableReason;

export interface AutomationDetailState {
  isDeleting: boolean;
  isTogglePending: boolean;
  isRunNowPending: boolean;
  /** Automations are unavailable, so Run now would be refused. */
  isRunNowDisabled: boolean;
}

export interface AutomationDetailPanelProps {
  status: AutomationDetailStatus;
  /** The entity the route names; the loading skeleton holds the bands that kind has. */
  kind?: "job" | "trigger";
  /** Shown by the missing / other-project / error states. */
  statusMessage: string;
  entity: AutomationEntity | undefined;
  view: AutomationView | undefined;
  sentenceContext: SentenceContext;
  /** Display name of a Loop target's project. */
  loopWorkspaceName: string | null;
  /** The Loop target no longer exists in its project. */
  loopMissing: boolean;
  lastRanAt: string | null;
  runs: AutomationRun[];
  runsError: Error | null;
  runsLoading: boolean;
  /** Under All projects: the project each run is attributed to. */
  runProject?: (run: AutomationRun) => WorkspaceBadgeIdentity;
  /** Test now for the saved check of a schedule. */
  check?: AutomationCheckTest;
  /** The linked action of a schedule. */
  linkedAction?: LinkedActions | null;
  /** The events that the filter stopped. Absent without a filter, or with an older CompozyOS. */
  discarded?: AutomationDiscarded;
  state: AutomationDetailState;
  onBack: () => void;
  onDelete: () => void | Promise<void>;
  onEdit: () => void;
  onRetryRuns: () => void;
  onRunNow: () => void;
  onSetUpRetries: () => void;
  onToggleEnabled: (enabled: boolean) => void;
}

/**
 * One detail page for every automation: the sentence with its switch, "How
 * it works", the runs, and one rail card — the same grammar whether it
 * starts on a schedule, on an event or from a link.
 */
export function AutomationDetailPanel(props: AutomationDetailPanelProps) {
  // `status`/`statusMessage` belong to the unavailable states; the loaded page spreads the rest.
  const { status, statusMessage, kind, ...loaded } = props;
  const { entity, view, onBack } = loaded;
  // Transient overlays live above the branch that unmounts: a refetch that
  // briefly empties the record must not slam a sheet shut mid-read.
  const [deleteOverlay, setDeleteOverlay] = useState({ open: false, id: "" });
  const [inspectOverlay, setInspectOverlay] = useState({ open: false, id: "" });
  const id = entity?.id ?? "";

  if (status === "loading") {
    return (
      <>
        <AutomationDetailLoadingChrome onBack={onBack} />
        <AutomationDetailSkeleton kind={kind} />
      </>
    );
  }
  if (status !== "ready" || !entity || !view) {
    return (
      <AutomationDetailUnavailable
        description={statusMessage}
        onBack={onBack}
        reason={status === "ready" ? "missing" : status}
      />
    );
  }

  return (
    <AutomationDetailLoaded
      {...loaded}
      deleteOpen={deleteOverlay.open && deleteOverlay.id === id}
      entity={entity}
      inspectOpen={inspectOverlay.open && inspectOverlay.id === id}
      onDeleteOpenChange={open => setDeleteOverlay({ open, id })}
      onInspectOpenChange={open => setInspectOverlay({ open, id })}
      view={view}
    />
  );
}

/** The topbar while the automation loads: the way back and the kind of page, never the routed id. */
function AutomationDetailLoadingChrome({ onBack }: { onBack: () => void }) {
  const locale = useLocale();

  useTopbarSlot({
    onBack,
    crumbs: [{ id: "catalog", label: m.automation_automations({}, { locale }), onSelect: onBack }],
    crumb: m.automation_automation({}, { locale }),
  });
  return null;
}

type LoadedProps = Omit<
  AutomationDetailPanelProps,
  "entity" | "view" | "status" | "statusMessage" | "kind"
> &
  Omit<ComponentProps<"section">, "children"> & {
    entity: AutomationEntity;
    view: AutomationView;
    deleteOpen: boolean;
    inspectOpen: boolean;
    onDeleteOpenChange: (open: boolean) => void;
    onInspectOpenChange: (open: boolean) => void;
  };

/** `Weekdays 09:00 → summarizer` / `Session stopped → software-delivery`. */
function ruleGist(entity: AutomationEntity, ctx: SentenceContext, locale = getLocale()): string {
  const starts = isAutomationTrigger(entity)
    ? triggerEventLabel(entity, locale)
    : describeScheduleStarts(entity, ctx, undefined, locale).headline;
  const target = projectAutomationTarget(entity);
  const does = isRetiredAutomationTarget(entity)
    ? m.automation_retired_task_target_2({}, { locale })
    : target.kind === "loop"
      ? target.loopName
      : (ctx.agentLabel?.(target.agentName) ?? target.agentName);
  return `${starts} → ${does}`;
}

function AutomationDetailLoaded({
  entity,
  view,
  sentenceContext,
  loopWorkspaceName,
  loopMissing,
  lastRanAt,
  runs,
  runsError,
  runsLoading,
  runProject,
  check,
  linkedAction,
  discarded,
  state,
  deleteOpen,
  inspectOpen,
  onBack,
  onDelete,
  onDeleteOpenChange,
  onEdit,
  onInspectOpenChange,
  onRetryRuns,
  onRunNow,
  onSetUpRetries,
  onToggleEnabled,
  className,
  ...props
}: LoadedProps) {
  const locale = useLocale();

  useTopbarSlot({
    onBack,
    crumbs: [{ id: "catalog", label: m.automation_automations({}, { locale }), onSelect: onBack }],
    crumb: view.name,
    actions: (
      <AutomationDetailActions
        onEdit={onEdit}
        onRunNow={onRunNow}
        runNow={{ disabled: state.isRunNowDisabled, pending: state.isRunNowPending }}
        view={view}
      />
    ),
    overflow: (
      <AutomationDetailOverflow
        onDelete={() => onDeleteOpenChange(true)}
        onEdit={onEdit}
        onInspect={() => onInspectOpenChange(true)}
        onRunNow={onRunNow}
        runNow={{ disabled: state.isRunNowDisabled, pending: state.isRunNowPending }}
        view={view}
      />
    ),
  });

  return (
    <section
      className={cn(PAGE_CONTENT_GUTTER, "flex min-h-0 flex-1 flex-col overflow-hidden", className)}
      data-testid="automation-detail-panel"
      {...props}
    >
      {view.source === "dynamic" ? (
        <AutomationDeleteAction
          consequence={automationDeleteConsequence(entity, sentenceContext.agentLabel, locale)}
          hideTrigger
          isPending={state.isDeleting}
          key={`delete:${entity.id}`}
          name={view.name}
          onConfirm={onDelete}
          onOpenChange={onDeleteOpenChange}
          open={deleteOpen}
        />
      ) : null}

      <div className="@container min-h-0 flex-1 overflow-y-auto pt-5 pb-16">
        <AutomationLockbar view={view} />
        <AutomationDetailHead
          isTogglePending={state.isTogglePending}
          lastRanAt={lastRanAt}
          onToggleEnabled={onToggleEnabled}
          updatedAt={entity.updated_at}
          view={view}
        />
        <AutomationOffNotice entity={entity} />
        <div className="grid grid-cols-1 items-start gap-8 @3xl:grid-cols-[minmax(0,1fr)_var(--width-detail-inspector-inline)]">
          <main className="flex min-w-0 flex-col gap-6">
            <AutomationDetailSection
              data-testid="automation-rule-section"
              gist={ruleGist(entity, sentenceContext, locale)}
              icon={Workflow}
              label={m.automation_how_it_works({}, { locale })}
            >
              <AutomationRuleCard
                check={check}
                entity={entity}
                linkedAction={linkedAction}
                loopMissing={loopMissing}
                loopWorkspaceName={loopWorkspaceName}
                sentenceContext={sentenceContext}
                view={view}
              />
            </AutomationDetailSection>
            <AutomationRunList
              entity={entity}
              error={runsError}
              isLoading={runsLoading}
              nextRunAt={view.enabled ? view.nextRunAt : undefined}
              onRetry={onRetryRuns}
              onSetUpRetries={view.canEdit ? onSetUpRetries : undefined}
              runProject={runProject}
              runs={runs}
            />
            {discarded ? <AutomationDiscardedEvents discarded={discarded} /> : null}
          </main>
          <AutomationRail
            entity={entity}
            lastRanAt={lastRanAt}
            loopWorkspaceName={loopWorkspaceName}
            onInspect={() => onInspectOpenChange(true)}
            sentenceContext={sentenceContext}
            view={view}
          />
        </div>
      </div>

      <AutomationInspectSheet
        entity={entity}
        key={`inspect:${entity.id}`}
        onOpenChange={onInspectOpenChange}
        open={inspectOpen}
      />
    </section>
  );
}
