/**
 * Needs-you section of the Always-On Companion Panel (S3):
 * - Separated Action Proposals (Pick, Snooze, Dismiss, Unsnooze; legacy untracked preserved)
 * - Separated Pending Skill Reviews with `<HelpTip>` (Review skill only — never Pick/Snooze/Dismiss)
 * - Incomplete-read warning alert with quick Preview read shortcut
 */
import { Clock3, Eye, Play, RotateCcw, Sparkles } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import { Button, Disclosure, Eyebrow, FieldHeader, HelpTip, Pill, cn } from "@compozy/ui";

import {
  IncompleteReadAlert,
  formatRelativeClock,
  formatSnoozedUntilLabel,
  type UnsatisfiedRead,
} from "@/systems/agent";

import { ProposalSnoozeMenu } from "../proposal-snooze-menu";
import type {
  CompanionProposalItem,
  CompanionSkillReviewSummary,
} from "./always-on-companion-types";

export interface CompanionProposalHandlers {
  onPick: (item: CompanionProposalItem) => void;
  onSnooze: (item: CompanionProposalItem, untilIso: string) => void;
  onUnsnooze: (item: CompanionProposalItem) => void;
  onDismiss: (item: CompanionProposalItem) => void;
  busyProposalId?: string | null;
  errorMessage?: string | null;
}

function CompactProposalRow({
  item,
  handlers,
  readOnly,
  now,
}: {
  item: CompanionProposalItem;
  handlers: CompanionProposalHandlers;
  readOnly: boolean;
  now?: Date;
}) {
  const [expanded, setExpanded] = useState(false);
  const busy = handlers.busyProposalId === item.id;

  if (item.state === "snoozed") {
    const untilLabel = formatSnoozedUntilLabel(item.snoozedUntil, now);
    return (
      <div
        className="flex flex-wrap items-center justify-between gap-2 rounded-md bg-sunken px-3 py-2"
        data-testid={`companion-snoozed-${item.id}`}
      >
        <div className="flex min-w-0 items-center gap-1.5 text-small-body text-muted-foreground">
          <Clock3 aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
          <span className="min-w-0 truncate">
            <span className="font-medium text-fg">{item.title}</span>
            {untilLabel ? ` · until ${untilLabel}` : ""}
          </span>
        </div>
        {!readOnly ? (
          <Button
            aria-label={`Unsnooze ${item.title}`}
            disabled={busy}
            onClick={() => handlers.onUnsnooze(item)}
            size="xs"
            type="button"
            variant="secondary"
          >
            <RotateCcw aria-hidden="true" className="size-3" />
            Unsnooze
          </Button>
        ) : null}
      </div>
    );
  }

  return (
    <div
      className="flex flex-col gap-2 rounded-md bg-card p-3 shadow-card"
      data-testid={`companion-proposal-${item.id}`}
    >
      <div className="flex min-w-0 flex-col gap-1">
        <div className="flex items-center gap-1.5 text-eyebrow text-subtle">
          <span className="tabular-nums">{formatRelativeClock(item.createdAt) || "Recent"}</span>
          {item.body ? (
            <button
              aria-expanded={expanded}
              className="ml-auto cursor-pointer text-eyebrow text-subtle hover:text-fg"
              onClick={() => setExpanded(!expanded)}
              type="button"
            >
              {expanded ? "Hide" : "Details"}
            </button>
          ) : null}
        </div>
        <h4 className="truncate text-small-body font-medium text-fg-strong">{item.title}</h4>
        {expanded && item.body ? (
          <p className="text-small-body text-muted-foreground">{item.body}</p>
        ) : null}
        {item.autoAcceptNote ? (
          <span className="text-eyebrow text-warning">{item.autoAcceptNote}</span>
        ) : null}
      </div>

      {item.picksTracked ? (
        !readOnly ? (
          <div className="flex flex-wrap items-center gap-1.5">
            <Button
              aria-label={`Pick ${item.title}`}
              disabled={busy}
              onClick={() => handlers.onPick(item)}
              size="xs"
              type="button"
            >
              <Play aria-hidden="true" className="size-3" />
              Pick
            </Button>
            <ProposalSnoozeMenu
              disabled={busy}
              now={now}
              onSnooze={until => handlers.onSnooze(item, until)}
              proposalTitle={item.title}
              size="xs"
            />
            <Button
              aria-label={`Dismiss ${item.title}`}
              disabled={busy}
              onClick={() => handlers.onDismiss(item)}
              size="xs"
              type="button"
              variant="ghost"
            >
              Dismiss
            </Button>
          </div>
        ) : null
      ) : (
        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line-soft pt-2 text-eyebrow text-subtle">
          <span>Older format · reply in conversation to run.</span>
          <Pill size="xs" tone="neutral">
            Untracked
          </Pill>
        </div>
      )}
    </div>
  );
}

function CompanionSkillReviewsBlock({
  skillReviews,
  skillReviewSlots,
  hasPendingProposals,
}: {
  skillReviews: readonly CompanionSkillReviewSummary[];
  skillReviewSlots?: ReactNode;
  hasPendingProposals: boolean;
}) {
  if (skillReviews.length === 0 && !skillReviewSlots) return null;
  return (
    <div
      className={cn("flex flex-col gap-2", hasPendingProposals && "border-t border-line-soft pt-3")}
      data-testid="companion-skill-reviews"
    >
      <FieldHeader>
        <Eyebrow className="text-subtle">Pending skill reviews</Eyebrow>
        <HelpTip label="About pending skill reviews">
          Skills wait for your review before the agent can use them. They never run as action
          proposals.
        </HelpTip>
      </FieldHeader>
      {skillReviewSlots ??
        skillReviews.map(review => (
          <div
            className="flex flex-col gap-2 rounded-md bg-card p-3 shadow-card"
            data-testid={`companion-skill-review-${review.reviewId}`}
            key={review.reviewId}
          >
            <div className="flex items-center gap-1.5 text-eyebrow text-subtle">
              <Sparkles aria-hidden="true" className="size-3 text-attn" />
              <span>Skill review</span>
              {review.when ? (
                <>
                  <span aria-hidden="true">·</span>
                  <span className="tabular-nums">{review.when}</span>
                </>
              ) : null}
            </div>
            <h4 className="truncate text-small-body font-medium text-fg-strong">{review.name}</h4>
            <div>
              <Button onClick={review.onReview} size="xs" type="button" variant="secondary">
                {review.stale ? "Review the latest" : "Review skill"}
              </Button>
            </div>
          </div>
        ))}
    </div>
  );
}

function CompanionIncompleteReadBlock({
  unsatisfiedReads,
  readOnly,
  onPreviewRead,
}: {
  unsatisfiedReads: readonly UnsatisfiedRead[];
  readOnly: boolean;
  onPreviewRead?: () => void;
}) {
  if (unsatisfiedReads.length === 0) return null;
  return (
    <div className="flex flex-col gap-2">
      <IncompleteReadAlert readStatus="incomplete_read" unsatisfied={unsatisfiedReads} />
      {!readOnly && onPreviewRead ? (
        <div className="flex justify-end">
          <Button onClick={onPreviewRead} size="xs" type="button" variant="secondary">
            <Eye aria-hidden="true" className="size-3" />
            Preview read
          </Button>
        </div>
      ) : null}
    </div>
  );
}

export function CompanionNeedsYouSection({
  proposals,
  skillReviews,
  skillReviewSlots,
  unsatisfiedReads,
  readOnly,
  now,
  handlers,
  onPreviewRead,
}: {
  proposals: readonly CompanionProposalItem[];
  skillReviews: readonly CompanionSkillReviewSummary[];
  /** Optional container-rendered skill review rows (e.g. bound to `useAgentSkillReview`). */
  skillReviewSlots?: ReactNode;
  unsatisfiedReads: readonly UnsatisfiedRead[];
  readOnly: boolean;
  now?: Date;
  handlers: CompanionProposalHandlers;
  onPreviewRead?: () => void;
}) {
  const pendingProposals = proposals.filter(item => item.state === "pending");
  const snoozedProposals = proposals.filter(item => item.picksTracked && item.state === "snoozed");
  const hasSkillBlock = skillReviews.length > 0 || Boolean(skillReviewSlots);
  const needsYouCount =
    pendingProposals.filter(item => item.picksTracked).length +
    skillReviews.length +
    (unsatisfiedReads.length > 0 ? 1 : 0);
  const allClear = pendingProposals.length === 0 && !hasSkillBlock && unsatisfiedReads.length === 0;

  return (
    <section aria-label="Needs you" className="flex flex-col gap-3 p-4">
      <div className="flex items-center justify-between gap-2">
        <Eyebrow className="text-fg">Needs you</Eyebrow>
        <Pill size="xs" tone={needsYouCount > 0 ? "attn" : "neutral"}>
          {needsYouCount}
        </Pill>
      </div>

      <CompanionIncompleteReadBlock
        onPreviewRead={onPreviewRead}
        readOnly={readOnly}
        unsatisfiedReads={unsatisfiedReads}
      />

      {handlers.errorMessage ? (
        <p className="text-small-body text-destructive" role="alert">
          {handlers.errorMessage}
        </p>
      ) : null}

      {pendingProposals.length > 0 ? (
        <div className="flex flex-col gap-2" data-testid="companion-action-proposals">
          <FieldHeader>
            <Eyebrow className="text-subtle">Action proposals</Eyebrow>
            <HelpTip label="About action proposals">
              Action proposals queue work into this conversation only when you pick them. Skill
              reviews stay separate below.
            </HelpTip>
          </FieldHeader>
          {pendingProposals.map(item => (
            <CompactProposalRow
              handlers={handlers}
              item={item}
              key={item.id}
              now={now}
              readOnly={readOnly}
            />
          ))}
        </div>
      ) : null}

      <CompanionSkillReviewsBlock
        hasPendingProposals={pendingProposals.length > 0}
        skillReviewSlots={skillReviewSlots}
        skillReviews={skillReviews}
      />

      {allClear ? (
        <p className="text-small-body text-muted-foreground">
          All clear. Nothing waiting for your decision.
        </p>
      ) : null}

      {snoozedProposals.length > 0 ? (
        <Disclosure defaultOpen label={`Snoozed (${snoozedProposals.length})`}>
          <div className="flex flex-col gap-2 pt-2">
            {snoozedProposals.map(item => (
              <CompactProposalRow
                handlers={handlers}
                item={item}
                key={item.id}
                now={now}
                readOnly={readOnly}
              />
            ))}
          </div>
        </Disclosure>
      ) : null}
    </section>
  );
}
