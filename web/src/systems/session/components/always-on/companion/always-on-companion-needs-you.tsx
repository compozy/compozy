import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
/**
 * Needs-you section of the Always-On Companion Panel (S3):
 * - Separated Action Proposals (Pick, Snooze, Dismiss, Unsnooze; legacy untracked preserved)
 * - Separated Pending Skill Reviews with `<HelpTip>` (Review skill only — never Pick/Snooze/Dismiss)
 * - Incomplete-read warning alert with quick Preview read shortcut
 */
import { Clock3, Eye, Play, RotateCcw, Sparkles } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import {
  Button,
  Disclosure,
  Eyebrow,
  FieldHeader,
  HelpTip,
  Pill,
  cn,
  useRelativeTick,
} from "@compozy/ui";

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
  const locale = useLocale();

  const [expanded, setExpanded] = useState(false);
  const tick = useRelativeTick(item.createdAt);
  const at = now ?? new Date(tick);

  if (item.state === "snoozed") {
    return <SnoozedProposalRow at={at} handlers={handlers} item={item} readOnly={readOnly} />;
  }

  return (
    <div
      className="flex flex-col gap-2 rounded-md bg-card p-3 shadow-card"
      data-testid={`companion-proposal-${item.id}`}
    >
      <div className="flex min-w-0 flex-col gap-1">
        <div className="flex items-center gap-1.5 text-eyebrow text-subtle">
          <span className="tabular-nums">
            {formatRelativeClock(item.createdAt, at.getTime(), locale) ||
              m.session_background_recent({}, { locale })}
          </span>
          {item.body ? (
            <button
              aria-expanded={expanded}
              className="ml-auto cursor-pointer text-eyebrow text-subtle hover:text-fg"
              onClick={() => setExpanded(!expanded)}
              type="button"
            >
              {expanded
                ? m.session_background_hide({}, { locale })
                : m.session_background_details({}, { locale })}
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
        readOnly ? null : (
          <ProposalActions handlers={handlers} item={item} now={now} />
        )
      ) : (
        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line-soft pt-2 text-eyebrow text-subtle">
          <span>
            {m.session_background_older_format_reply_in_conversation_to_run({}, { locale })}
          </span>
          <Pill size="xs" tone="neutral">
            {m.session_background_untracked({}, { locale })}
          </Pill>
        </div>
      )}
    </div>
  );
}

function SnoozedProposalRow({
  item,
  handlers,
  readOnly,
  at,
}: {
  item: CompanionProposalItem;
  handlers: CompanionProposalHandlers;
  readOnly: boolean;
  at: Date;
}) {
  const locale = useLocale();
  const untilLabel = formatSnoozedUntilLabel(item.snoozedUntil, at, locale);
  return (
    <div
      className="flex flex-wrap items-center justify-between gap-2 rounded-md bg-sunken px-3 py-2"
      data-testid={`companion-snoozed-${item.id}`}
    >
      <div className="flex min-w-0 items-center gap-1.5 text-small-body text-muted-foreground">
        <Clock3 aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        <span className="min-w-0 truncate">
          <span className="font-medium text-fg">{item.title}</span>
          {untilLabel
            ? m.session_background_until_until_label({ until_label: untilLabel }, { locale })
            : ""}
        </span>
      </div>
      {!readOnly ? (
        <Button
          aria-label={m.session_background_unsnooze_title({ title: item.title }, { locale })}
          disabled={handlers.busyProposalId === item.id}
          onClick={() => handlers.onUnsnooze(item)}
          size="xs"
          type="button"
          variant="secondary"
        >
          <RotateCcw aria-hidden="true" className="size-3" />
          {m.session_background_unsnooze({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

function ProposalActions({
  item,
  handlers,
  now,
}: {
  item: CompanionProposalItem;
  handlers: CompanionProposalHandlers;
  now?: Date;
}) {
  const locale = useLocale();
  const busy = handlers.busyProposalId === item.id;
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      <Button
        aria-label={m.session_background_pick_title({ title: item.title }, { locale })}
        disabled={busy}
        onClick={() => handlers.onPick(item)}
        size="xs"
        type="button"
      >
        <Play aria-hidden="true" className="size-3" />
        {m.session_background_pick({}, { locale })}
      </Button>
      <ProposalSnoozeMenu
        disabled={busy}
        now={now}
        onSnooze={until => handlers.onSnooze(item, until)}
        proposalTitle={item.title}
        size="xs"
      />
      <Button
        aria-label={m.session_background_dismiss_title({ title: item.title }, { locale })}
        disabled={busy}
        onClick={() => handlers.onDismiss(item)}
        size="xs"
        type="button"
        variant="ghost"
      >
        {m.session_background_dismiss({}, { locale })}
      </Button>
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
  const locale = useLocale();

  if (skillReviews.length === 0 && !skillReviewSlots) return null;
  return (
    <div
      className={cn("flex flex-col gap-2", hasPendingProposals && "border-t border-line-soft pt-3")}
      data-testid="companion-skill-reviews"
    >
      <FieldHeader>
        <Eyebrow className="text-subtle">
          {m.session_background_pending_skill_reviews({}, { locale })}
        </Eyebrow>
        <HelpTip label={m.session_background_about_pending_skill_reviews({}, { locale })}>
          {m.session_background_skills_wait_for_your_review_before_the_agent({}, { locale })}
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
              <span>{m.session_background_skill_review({}, { locale })}</span>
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
                {review.stale
                  ? m.session_background_review_the_latest({}, { locale })
                  : m.session_background_review_skill({}, { locale })}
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
  const locale = useLocale();

  if (unsatisfiedReads.length === 0) return null;
  return (
    <div className="flex flex-col gap-2">
      <IncompleteReadAlert readStatus="incomplete_read" unsatisfied={unsatisfiedReads} />
      {!readOnly && onPreviewRead ? (
        <div className="flex justify-end">
          <Button onClick={onPreviewRead} size="xs" type="button" variant="secondary">
            <Eye aria-hidden="true" className="size-3" />
            {m.session_background_preview_read({}, { locale })}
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
  const locale = useLocale();

  const pendingProposals = proposals.filter(item => item.state === "pending");
  const snoozedProposals = proposals.filter(item => item.picksTracked && item.state === "snoozed");
  const hasSkillBlock = skillReviews.length > 0 || Boolean(skillReviewSlots);
  const needsYouCount =
    pendingProposals.filter(item => item.picksTracked).length +
    skillReviews.length +
    (unsatisfiedReads.length > 0 ? 1 : 0);
  const allClear = pendingProposals.length === 0 && !hasSkillBlock && unsatisfiedReads.length === 0;

  return (
    <section
      aria-label={m.session_background_needs_you({}, { locale })}
      className="flex flex-col gap-3 p-4"
    >
      <div className="flex items-center justify-between gap-2">
        <Eyebrow className="text-fg">{m.session_background_needs_you({}, { locale })}</Eyebrow>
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
            <Eyebrow className="text-subtle">
              {m.session_background_action_proposals({}, { locale })}
            </Eyebrow>
            <HelpTip label={m.session_background_about_action_proposals({}, { locale })}>
              {m.session_background_action_proposals_queue_work_into_this_conversation_only(
                {},
                { locale }
              )}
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
          {m.session_background_all_clear_nothing_waiting_for_your_decision({}, { locale })}
        </p>
      ) : null}

      {snoozedProposals.length > 0 ? (
        <Disclosure
          defaultOpen
          label={m.session_background_snoozed_length(
            { length: snoozedProposals.length },
            { locale }
          )}
        >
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
