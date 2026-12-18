/**
 * Pure presentational view for the Always-On Companion Panel (S3).
 * Receives pre-shaped view models and handlers — zero TanStack Query or API calls.
 */
import {
  Archive,
  Eye,
  Pause,
  Play,
  RefreshCw,
  Settings,
  ShieldAlert,
  TriangleAlert,
  X,
} from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Alert, AlertActions, AlertDescription, AlertTitle, Button, Pill } from "@compozy/ui";

import {
  AgentMark,
  agentAvatarAppearance,
  agentInstanceResumeBlocked,
  agentNextWakeLine,
  agentPauseCopy,
  agentScopeLabel,
  type AgentInstanceCheckIn,
  type AgentInstancePayload,
  type TriageRemediation,
  type UnsatisfiedRead,
} from "@/systems/agent";
import type { AutomationJob } from "@/systems/automation";

import { CompanionBudgetSection } from "./always-on-companion-budget";
import {
  CompanionNeedsYouSection,
  type CompanionProposalHandlers,
} from "./always-on-companion-needs-you";
import { CompanionPreviewCard } from "./always-on-companion-preview";
import {
  CompanionActivitySection,
  CompanionMemoryToolsSection,
  CompanionSchedulesSection,
} from "./always-on-companion-sections";
import {
  companionStateBadge,
  extractCompanionBudget,
  type CompanionBudgetSnapshot,
  type CompanionMcpServerView,
  type CompanionProposalItem,
  type CompanionReadPreviewState,
  type CompanionSkillReviewSummary,
} from "./always-on-companion-types";

export interface AlwaysOnCompanionPanelViewProps {
  instance: AgentInstancePayload;
  archived?: boolean;
  readOnly?: boolean;
  canOpenSettings?: boolean;
  proposals: readonly CompanionProposalItem[];
  skillReviews?: readonly CompanionSkillReviewSummary[];
  /** Optional container-rendered skill review rows (bound to live skill review queries). */
  skillReviewSlots?: ReactNode;
  jobs: readonly AutomationJob[];
  hasMoreJobs?: boolean;
  loadingMoreJobs?: boolean;
  onLoadMoreJobs?: () => void;
  checkIns: readonly AgentInstanceCheckIn[];
  unsatisfiedReads?: readonly UnsatisfiedRead[];
  memoryRulesCount: number;
  memoryNotesCount: number;
  mcpServers: readonly CompanionMcpServerView[];
  preview: CompanionReadPreviewState;
  now?: Date;
  onClose: () => void;
  onTogglePause: () => void;
  onCheckNow: () => void;
  onPreviewRead: () => void;
  onPreviewJob?: (job: AutomationJob) => void;
  onDismissPreview: () => void;
  onToggleJob?: (job: AutomationJob, enabled: boolean) => void;
  onOpenSettings?: () => void;
  proposalHandlers: CompanionProposalHandlers;
}

function TriageRemediationAlert({
  remediation,
  canOpenSettings,
  onOpenSettings,
}: {
  remediation: TriageRemediation;
  canOpenSettings: boolean;
  onOpenSettings?: () => void;
}) {
  const suggested = remediation.suggested_providers.join(", ");
  return (
    <Alert data-testid="companion-triage-remediation-alert" variant="warning">
      <ShieldAlert aria-hidden="true" className="size-4" />
      <AlertTitle>Choose a check-in model</AlertTitle>
      <AlertDescription>
        {remediation.code === "triage_config_unavailable"
          ? `The configured check-in model for ${remediation.current_provider || "this provider"} was rejected.`
          : `${remediation.current_provider || "This provider"} does not support safe read-only background check-ins.`}
        {suggested ? ` Suggested providers: ${suggested}.` : ""}
      </AlertDescription>
      {canOpenSettings && onOpenSettings ? (
        <AlertActions>
          <Button onClick={onOpenSettings} size="xs" type="button" variant="secondary">
            Choose check-in model
          </Button>
        </AlertActions>
      ) : null}
    </Alert>
  );
}

function CompanionPanelHeader({
  instance,
  badge,
  readOnly,
  previewRunning,
  canOpenSettings,
  onClose,
  onTogglePause,
  onCheckNow,
  onPreviewRead,
  onOpenSettings,
}: {
  instance: AgentInstancePayload;
  badge: ReturnType<typeof companionStateBadge>;
  readOnly: boolean;
  previewRunning: boolean;
  canOpenSettings: boolean;
  onClose: () => void;
  onTogglePause: () => void;
  onCheckNow: () => void;
  onPreviewRead: () => void;
  onOpenSettings?: () => void;
}) {
  const paused = instance.state === "paused";
  const resumeBlocked = agentInstanceResumeBlocked(instance);
  const appearance = agentAvatarAppearance(instance.resolved_appearance, instance.agent_name);
  return (
    <header className="flex shrink-0 flex-col gap-3 border-b border-line px-4 py-3.5">
      <div className="flex items-center gap-2.5">
        <AgentMark
          appearance={appearance}
          label={instance.label}
          provider={instance.provider}
          quietIdle
          size={28}
          state={badge.avatarState}
        />
        <div className="flex min-w-0 flex-1 flex-col">
          <div className="flex items-center gap-1.5">
            <h2 className="truncate text-item-title font-medium text-fg-strong">
              {instance.label}
            </h2>
            <Pill size="xs" tone="neutral">
              {agentScopeLabel(instance.scope)}
            </Pill>
          </div>
          {instance.provider ? (
            <span className="truncate text-eyebrow text-subtle">{instance.provider}</span>
          ) : null}
        </div>
        <Pill size="xs" tone={badge.tone}>
          {badge.label}
        </Pill>
        <Button
          aria-label="Close companion panel"
          onClick={onClose}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" />
        </Button>
      </div>

      <div className="flex flex-wrap items-center gap-1.5">
        {!readOnly ? (
          <>
            <Button
              disabled={paused && resumeBlocked}
              onClick={onTogglePause}
              size="xs"
              type="button"
              variant="secondary"
            >
              {paused ? (
                <Play aria-hidden="true" className="size-3" />
              ) : (
                <Pause aria-hidden="true" className="size-3" />
              )}
              {paused ? "Resume" : "Pause"}
            </Button>
            <Button
              disabled={paused}
              onClick={onCheckNow}
              size="xs"
              type="button"
              variant="secondary"
            >
              <RefreshCw aria-hidden="true" className="size-3" />
              Check now
            </Button>
            <Button
              disabled={previewRunning}
              onClick={onPreviewRead}
              size="xs"
              type="button"
              variant="secondary"
            >
              <Eye aria-hidden="true" className="size-3" />
              Preview read
            </Button>
          </>
        ) : null}
        {canOpenSettings && onOpenSettings ? (
          <Button
            className="ml-auto"
            onClick={onOpenSettings}
            size="xs"
            type="button"
            variant="quiet"
          >
            <Settings aria-hidden="true" className="size-3" />
            Open settings
          </Button>
        ) : null}
      </div>
    </header>
  );
}

function CompanionPauseAlert({
  instance,
  budget,
  readOnly,
  canOpenSettings,
  onOpenSettings,
  onTogglePause,
}: {
  instance: AgentInstancePayload;
  budget: CompanionBudgetSnapshot;
  readOnly: boolean;
  canOpenSettings: boolean;
  onOpenSettings?: () => void;
  onTogglePause: () => void;
}) {
  const resumeBlocked = agentInstanceResumeBlocked(instance);
  const title = budget.pausedForBudget ? "Paused on daily budget" : "Agent paused";
  const description =
    budget.pausedForBudget && budget.hasUnpricedUsage
      ? "Daily cap latched because today includes unpriced model usage. Raise the cap or wait until midnight UTC."
      : agentPauseCopy(instance);
  const showAdjustBudget = Boolean(budget.pausedForBudget && canOpenSettings && onOpenSettings);
  const showResume = !readOnly && !resumeBlocked;

  return (
    <Alert data-testid="companion-pause-alert" variant="warning">
      <TriangleAlert aria-hidden="true" className="size-4" />
      <AlertTitle>{title}</AlertTitle>
      <AlertDescription>{description}</AlertDescription>
      <AlertActions>
        {showAdjustBudget ? (
          <Button onClick={onOpenSettings} size="xs" type="button" variant="secondary">
            Adjust budget
          </Button>
        ) : null}
        {showResume ? (
          <Button onClick={onTogglePause} size="xs" type="button" variant="quiet">
            Resume
          </Button>
        ) : null}
      </AlertActions>
    </Alert>
  );
}

function CompanionStatusAlerts({
  instance,
  archived,
  readOnly,
  budget,
  canOpenSettings,
  onOpenSettings,
  onTogglePause,
}: {
  instance: AgentInstancePayload;
  archived: boolean;
  readOnly: boolean;
  budget: CompanionBudgetSnapshot;
  canOpenSettings: boolean;
  onOpenSettings?: () => void;
  onTogglePause: () => void;
}) {
  if (archived) {
    return (
      <section className="p-4">
        <Alert data-testid="companion-archived-alert" variant="neutral">
          <Archive aria-hidden="true" className="size-4" />
          <AlertTitle>This always-on agent is archived</AlertTitle>
          <AlertDescription>
            Companion controls are read-only while the agent is archived.
          </AlertDescription>
        </Alert>
      </section>
    );
  }

  const nonManualPause = instance.state === "paused" && instance.pause_reason !== "manual";
  const remediation = instance.triage_remediation ?? null;
  if (!nonManualPause && !remediation) return null;

  return (
    <section className="flex flex-col gap-3 p-4">
      {nonManualPause ? (
        <CompanionPauseAlert
          budget={budget}
          canOpenSettings={canOpenSettings}
          instance={instance}
          onOpenSettings={onOpenSettings}
          onTogglePause={onTogglePause}
          readOnly={readOnly}
        />
      ) : null}
      {remediation ? (
        <TriageRemediationAlert
          canOpenSettings={canOpenSettings}
          onOpenSettings={onOpenSettings}
          remediation={remediation}
        />
      ) : null}
    </section>
  );
}

const EMPTY_SKILL_REVIEWS: readonly CompanionSkillReviewSummary[] = [];
const EMPTY_UNSATISFIED_READS: readonly UnsatisfiedRead[] = [];

export function AlwaysOnCompanionPanelView({
  instance,
  archived = false,
  readOnly = false,
  canOpenSettings = true,
  proposals,
  skillReviews = EMPTY_SKILL_REVIEWS,
  skillReviewSlots,
  jobs,
  hasMoreJobs = false,
  loadingMoreJobs = false,
  onLoadMoreJobs,
  checkIns,
  unsatisfiedReads = EMPTY_UNSATISFIED_READS,
  memoryRulesCount,
  memoryNotesCount,
  mcpServers,
  preview,
  now,
  onClose,
  onTogglePause,
  onCheckNow,
  onPreviewRead,
  onPreviewJob,
  onDismissPreview,
  onToggleJob,
  onOpenSettings,
  proposalHandlers,
}: AlwaysOnCompanionPanelViewProps) {
  const effectiveReadOnly = readOnly || archived;
  const budget = extractCompanionBudget(instance);
  const pendingCount =
    proposals.filter(item => item.picksTracked && item.state === "pending").length +
    skillReviews.length +
    (unsatisfiedReads.length > 0 ? 1 : 0);
  const badge = companionStateBadge(instance, pendingCount, archived);
  const nonManualPause =
    !archived && instance.state === "paused" && instance.pause_reason !== "manual";
  const ambientNextWake = agentNextWakeLine(instance, now?.getTime());

  return (
    <aside
      aria-label={`${instance.label} companion`}
      className="flex h-full min-h-0 flex-col bg-canvas text-fg"
      data-testid="always-on-companion-panel"
    >
      <CompanionPanelHeader
        badge={badge}
        canOpenSettings={canOpenSettings}
        instance={instance}
        onCheckNow={onCheckNow}
        onClose={onClose}
        onOpenSettings={onOpenSettings}
        onPreviewRead={onPreviewRead}
        onTogglePause={onTogglePause}
        previewRunning={preview.phase === "running"}
        readOnly={effectiveReadOnly}
      />

      <div className="flex min-h-0 flex-1 flex-col divide-y divide-line-soft overflow-y-auto">
        <CompanionStatusAlerts
          archived={archived}
          budget={budget}
          canOpenSettings={canOpenSettings}
          instance={instance}
          onOpenSettings={onOpenSettings}
          onTogglePause={onTogglePause}
          readOnly={effectiveReadOnly}
        />

        <CompanionPreviewCard onDismiss={onDismissPreview} preview={preview} />

        <CompanionNeedsYouSection
          handlers={proposalHandlers}
          now={now}
          onPreviewRead={onPreviewRead}
          proposals={proposals}
          readOnly={effectiveReadOnly}
          skillReviewSlots={skillReviewSlots}
          skillReviews={skillReviews}
          unsatisfiedReads={unsatisfiedReads}
        />

        <CompanionSchedulesSection
          ambientNextWake={ambientNextWake}
          canOpenSettings={canOpenSettings}
          checksEnabled={instance.checks_enabled}
          hasMoreJobs={hasMoreJobs}
          jobs={jobs}
          loadingMoreJobs={loadingMoreJobs}
          onAddWatch={onOpenSettings}
          onLoadMoreJobs={onLoadMoreJobs}
          onPreviewJob={onPreviewJob}
          onToggleJob={onToggleJob}
          readOnly={effectiveReadOnly}
        />

        <CompanionActivitySection checkIns={checkIns} />

        <section
          aria-label="Budget, memory, and connected tools"
          className="flex flex-col gap-4 p-4"
        >
          <CompanionBudgetSection
            budget={budget}
            budgetAlertShownInHeader={nonManualPause && budget.pausedForBudget}
            canOpenSettings={canOpenSettings}
            onEditBudget={onOpenSettings}
          />
          <CompanionMemoryToolsSection
            mcpServers={mcpServers}
            memoryNotesCount={memoryNotesCount}
            memoryRulesCount={memoryRulesCount}
          />
        </section>
      </div>
    </aside>
  );
}
