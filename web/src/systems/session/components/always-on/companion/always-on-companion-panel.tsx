import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
/**
 * Live container for the Always-On Companion Panel (S3).
 * Connects daemon reads and actions via `useAlwaysOnCompanionPanel` and renders the view.
 */
import { Archive, Sparkles, X } from "@compozy/ui/icons";
import { useState } from "react";

import { Alert, AlertDescription, AlertTitle, Button, useRelativeTick } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import {
  AgentSkillViewerDialog,
  formatRelativeClock,
  useAgentSkillReview,
  type AgentInstancePayload,
} from "@/systems/agent";

import { openSwarmPanel } from "@/systems/session-panels/right-region";

import { useCompanionSections } from "../../../hooks/use-companion-sections";
import type { AgentMoveNotice } from "../../../lib/agent-move-copy";
import { CompanionHeldDecision } from "./companion-held-decision";
import { CompanionMoveAlert } from "./companion-move-alert";
import type { CompanionScope } from "./always-on-companion-types";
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
  const locale = useLocale();

  const [open, setOpen] = useState(false);
  const now = useRelativeTick(createdAt);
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
          <span>{m.session_background_skill_review({}, { locale })}</span>
          <span aria-hidden="true">·</span>
          <span className="tabular-nums">{formatRelativeClock(createdAt, now, locale)}</span>
        </div>
        <h4 className="truncate text-small-body font-medium text-fg-strong">{review.name}</h4>
        <div>
          <Button onClick={() => setOpen(true)} size="xs" type="button" variant="secondary">
            {view.stale
              ? m.session_background_review_the_latest({}, { locale })
              : m.session_background_review_skill({}, { locale })}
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
  moveNotice,
  onClose,
}: {
  fallbackLabel?: string;
  moveNotice: AgentMoveNotice | null;
  onClose: () => void;
}) {
  const locale = useLocale();

  return (
    <aside
      aria-label={m.session_background_label_companion(
        { label: fallbackLabel || m.session_background_always_on({}, { locale }) },
        { locale }
      )}
      className="flex h-full min-h-0 flex-col bg-canvas text-fg"
      data-testid="always-on-companion-panel"
    >
      <header className="flex shrink-0 items-center justify-between gap-2 border-b border-line px-4 py-3.5">
        <h2 className="truncate text-item-title font-medium text-fg-strong">
          {fallbackLabel || m.session_background_companion({}, { locale })}
        </h2>
        <Button
          aria-label={m.session_background_close_companion_panel({}, { locale })}
          onClick={onClose}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" />
        </Button>
      </header>
      <div className="p-4">
        {moveNotice ? (
          <CompanionMoveAlert notice={moveNotice} />
        ) : (
          <Alert data-testid="companion-archived-alert" variant="neutral">
            <Archive aria-hidden="true" className="size-4" />
            <AlertTitle>
              {m.session_background_this_always_on_agent_is_archived({}, { locale })}
            </AlertTitle>
            <AlertDescription>
              {m.session_background_companion_controls_are_read_only_while_the_agent(
                {},
                { locale }
              )}
            </AlertDescription>
          </Alert>
        )}
      </div>
    </aside>
  );
}

export interface AlwaysOnCompanionPanelProps {
  session?: CompanionScope["session"];
  instance: AgentInstancePayload | null;
  /** Fallback agent title if the instance was archived while the panel remained open. */
  fallbackLabel?: string;
  /** True when the instance was archived while the panel remained open. */
  archived?: boolean;
  /** True when mutations are unavailable (e.g., remote offline/read-only session). */
  readOnly?: boolean;
  /** A move holds the agent, or the agent works on another computer now. */
  moveNotice?: AgentMoveNotice | null;
  computerId: ComputerId;
  onClose: () => void;
}

export function AlwaysOnCompanionPanel({
  session,
  instance,
  fallbackLabel,
  archived = false,
  readOnly = false,
  moveNotice = null,
  computerId,
  onClose,
}: AlwaysOnCompanionPanelProps) {
  const effectiveReadOnly = readOnly || archived || moveNotice !== null;
  const model = useAlwaysOnCompanionPanel({ instance, archived, computerId });
  const sections = useCompanionSections({
    session,
    instance,
    archived,
    computerId,
    readOnly: effectiveReadOnly,
  });

  if (!instance || !model.proposalHandlers) {
    if (!archived) return null;
    return (
      <ArchivedCompanionFallback
        fallbackLabel={fallbackLabel}
        moveNotice={moveNotice}
        onClose={onClose}
      />
    );
  }

  const skillReviewSlots = model.pendingSkillReviewItems.length
    ? model.pendingSkillReviewItems.map(item => (
        <CompanionSkillReviewRow
          agentLabel={instance.label}
          computerId={computerId}
          createdAt={item.createdAt}
          key={item.reviewId}
          profile={instance.profile_name}
          readOnly={effectiveReadOnly}
          reviewId={item.reviewId}
        />
      ))
    : undefined;

  return (
    <AlwaysOnCompanionPanelView
      {...sections}
      reportsState={model.reportsState}
      onRetryReports={model.onRetryReports}
      needs={{
        ...sections.needs,
        renderHeld: approval => (
          <CompanionHeldDecision approval={approval} needs={sections.needs} />
        ),
      }}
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
      onOpenTeam={session ? () => openSwarmPanel(session.id) : undefined}
      onPreviewJob={model.onPreviewJob}
      onPreviewRead={model.onPreviewRead}
      onToggleJob={model.onToggleJob}
      onTogglePause={model.onTogglePause}
      preview={model.preview}
      proposalHandlers={model.proposalHandlers}
      proposals={model.proposals}
      moveNotice={moveNotice}
      readOnly={effectiveReadOnly}
      skillReviewSlots={skillReviewSlots}
      skillReviews={model.skillReviewSummaries}
      timeZone={model.timeZone}
      unsatisfiedReads={model.unsatisfiedReads}
    />
  );
}
