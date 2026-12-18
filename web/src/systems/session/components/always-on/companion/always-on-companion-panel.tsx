/**
 * Live container for the Always-On Companion Panel (S3).
 * Connects daemon reads and actions via `useAlwaysOnCompanionPanel` and renders the view.
 */
import { Archive, Sparkles, X } from "@compozy/ui/icons";
import { useState } from "react";

import { Alert, AlertDescription, AlertTitle, Button } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import {
  AgentSkillViewerDialog,
  formatRelativeClock,
  useAgentSkillReview,
  type AgentInstancePayload,
} from "@/systems/agent";

import { AlwaysOnCompanionPanelView } from "./always-on-companion-panel-view";
import { useAlwaysOnCompanionPanel } from "./use-always-on-companion-panel";

function CompanionSkillReviewRow({
  agentLabel,
  reviewId,
  createdAt,
  profile,
  computerId,
  readOnly = false,
}: {
  agentLabel: string;
  reviewId: string;
  createdAt: string;
  profile: string;
  computerId: ComputerId;
  readOnly?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const view = useAgentSkillReview({
    id: reviewId,
    profile,
    ...(isRemoteComputerId(computerId) ? { computerId } : {}),
  });
  const review = view.review;
  // Hide closed skill reviews (`approved`, `rejected`, `reverted`) from the Needs you section.
  if (!review || view.state !== "pending") return null;

  return (
    <>
      <div
        className="flex flex-col gap-2 rounded-md bg-card p-3 shadow-card"
        data-testid={`companion-skill-review-${reviewId}`}
      >
        <div className="flex items-center gap-1.5 text-eyebrow text-subtle">
          <Sparkles aria-hidden="true" className="size-3 text-attn" />
          <span>Skill review</span>
          <span aria-hidden="true">·</span>
          <span className="tabular-nums">{formatRelativeClock(createdAt)}</span>
        </div>
        <h4 className="truncate text-small-body font-medium text-fg-strong">{review.name}</h4>
        <div>
          <Button onClick={() => setOpen(true)} size="xs" type="button" variant="secondary">
            {view.stale ? "Review the latest" : "Review skill"}
          </Button>
        </div>
      </div>
      <AgentSkillViewerDialog
        agentLabel={agentLabel}
        approveDisabled={readOnly || view.invalid}
        automaticComparison={view.automaticComparison}
        decided={readOnly}
        deciding={view.deciding}
        error={view.decideError?.message}
        evidenceSessionIds={review.evidence_session_ids}
        files={view.files}
        installConflictOp={view.installConflictOp}
        key={review.digest}
        lesson={review.lesson}
        name={review.name}
        onApprove={() => {
          if (!readOnly) view.decide("approve");
        }}
        onOpenChange={setOpen}
        onReject={() => {
          if (!readOnly) view.decide("reject");
        }}
        open={open}
        stale={view.stale}
        unavailableEvidenceSessionIds={view.unavailableEvidenceSessionIds}
      />
    </>
  );
}

function ArchivedCompanionFallback({
  fallbackLabel,
  onClose,
}: {
  fallbackLabel?: string;
  onClose: () => void;
}) {
  return (
    <aside
      aria-label={`${fallbackLabel || "Always-on"} companion`}
      className="flex h-full min-h-0 flex-col bg-canvas text-fg"
      data-testid="always-on-companion-panel"
    >
      <header className="flex shrink-0 items-center justify-between gap-2 border-b border-line px-4 py-3.5">
        <h2 className="truncate text-item-title font-medium text-fg-strong">
          {fallbackLabel || "Companion"}
        </h2>
        <Button
          aria-label="Close companion panel"
          onClick={onClose}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" />
        </Button>
      </header>
      <div className="p-4">
        <Alert data-testid="companion-archived-alert" variant="neutral">
          <Archive aria-hidden="true" className="size-4" />
          <AlertTitle>This always-on agent is archived</AlertTitle>
          <AlertDescription>
            Companion controls are read-only while the agent is archived.
          </AlertDescription>
        </Alert>
      </div>
    </aside>
  );
}

export interface AlwaysOnCompanionPanelProps {
  instance: AgentInstancePayload | null;
  /** Fallback agent title if the instance was archived while the panel remained open. */
  fallbackLabel?: string;
  /** True when the instance was archived while the panel remained open. */
  archived?: boolean;
  /** True when mutations are unavailable (e.g., remote offline/read-only session). */
  readOnly?: boolean;
  computerId: ComputerId;
  onClose: () => void;
}

export function AlwaysOnCompanionPanel({
  instance,
  fallbackLabel,
  archived = false,
  readOnly = false,
  computerId,
  onClose,
}: AlwaysOnCompanionPanelProps) {
  const model = useAlwaysOnCompanionPanel({ instance, archived, computerId });

  if (!instance || !model.proposalHandlers) {
    if (!archived) return null;
    return <ArchivedCompanionFallback fallbackLabel={fallbackLabel} onClose={onClose} />;
  }

  const effectiveReadOnly = readOnly || archived;
  const skillReviewSlots =
    model.pendingSkillReviewItems.length > 0 ? (
      <>
        {model.pendingSkillReviewItems.map(item => (
          <CompanionSkillReviewRow
            agentLabel={instance.label}
            computerId={computerId}
            createdAt={item.createdAt}
            key={item.reviewId}
            profile={instance.profile_name}
            readOnly={effectiveReadOnly}
            reviewId={item.reviewId}
          />
        ))}
      </>
    ) : undefined;

  return (
    <AlwaysOnCompanionPanelView
      archived={archived}
      canOpenSettings={model.canOpenSettings}
      checkIns={model.checkIns}
      hasMoreJobs={model.hasMoreJobs}
      instance={instance}
      jobs={model.jobs}
      loadingMoreJobs={model.loadingMoreJobs}
      mcpServers={model.mcpServers}
      memoryNotesCount={model.memoryNotesCount}
      memoryRulesCount={model.memoryRulesCount}
      onCheckNow={model.onCheckNow}
      onClose={onClose}
      onDismissPreview={model.onDismissPreview}
      onLoadMoreJobs={model.onLoadMoreJobs}
      onOpenSettings={model.onOpenSettings}
      onPreviewJob={model.onPreviewJob}
      onPreviewRead={model.onPreviewRead}
      onToggleJob={model.onToggleJob}
      onTogglePause={model.onTogglePause}
      preview={model.preview}
      proposalHandlers={model.proposalHandlers}
      proposals={model.proposals}
      readOnly={readOnly}
      skillReviewSlots={skillReviewSlots}
      skillReviews={model.skillReviewSummaries}
      unsatisfiedReads={model.unsatisfiedReads}
    />
  );
}
