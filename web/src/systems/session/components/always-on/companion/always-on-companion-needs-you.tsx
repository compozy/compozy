import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { Eye, Sparkles } from "@compozy/ui/icons";
import type { ReactNode } from "react";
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
import { IncompleteReadAlert, type UnsatisfiedRead } from "@/systems/agent/companion-view";
import { companionNextCheckAt, type CheckClock } from "../../../lib/companion-next-check";
import { reportClock } from "../../../lib/session-away";
import {
  companionPendingCount,
  type CompanionProposalItem,
  type CompanionSkillReviewSummary,
} from "./always-on-companion-types";
import {
  CompanionPriorityRows,
  CompanionRows,
  HeldKinds,
  NeedsStatus,
  SuspiciousRows,
  type NeedsSources,
} from "./companion-needs-rows";
import {
  CompactProposalRow,
  PendingProposals,
  type CompanionProposalHandlers,
} from "./companion-proposal-row";
export type { CompanionProposalHandlers } from "./companion-proposal-row";
function CompanionSkillReviewsBlock({
  skillReviews,
  skillReviewSlots,
  hasPendingProposals,
}: {
  skillReviews: readonly CompanionSkillReviewSummary[];
  skillReviewSlots?: readonly ReactNode[];
  hasPendingProposals: boolean;
}) {
  const locale = useLocale();

  if (skillReviews.length === 0 && !skillReviewSlots?.length) return null;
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
      <CompanionRows
        rows={
          skillReviewSlots?.length
            ? skillReviewSlots
            : skillReviews.map(review => (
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
                  <h4 className="truncate text-small-body font-medium text-fg-strong">
                    {review.name}
                  </h4>
                  <div>
                    <Button onClick={review.onReview} size="xs" type="button" variant="secondary">
                      {review.stale
                        ? m.session_background_review_the_latest({}, { locale })
                        : m.session_background_review_skill({}, { locale })}
                    </Button>
                  </div>
                </div>
              ))
        }
      />
    </div>
  );
}

function CompanionIncompleteReadBlock({
  unsatisfiedReads,
  instance,
  now,
  readOnly,
  onPreviewRead,
}: {
  unsatisfiedReads: readonly UnsatisfiedRead[];
  instance?: CheckClock;
  now?: Date;
  readOnly: boolean;
  onPreviewRead?: () => void;
}) {
  const locale = useLocale();
  const tick = useRelativeTick(instance?.next_wake_at ?? "");

  if (unsatisfiedReads.length === 0) return null;
  const nextCheckAt = companionNextCheckAt(instance, now?.getTime() ?? tick);
  return (
    <div className="flex flex-col gap-2">
      <IncompleteReadAlert readStatus="incomplete_read" unsatisfied={unsatisfiedReads} />
      {nextCheckAt ? (
        <p className="text-small-body text-muted-foreground tabular-nums">
          {m.session_background_next_check_retries({ time: reportClock(nextCheckAt) }, { locale })}
        </p>
      ) : null}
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

interface CompanionNeedsYouProps extends NeedsSources {
  onRetryReports?: () => void;
  proposals: readonly CompanionProposalItem[];
  skillReviews: readonly CompanionSkillReviewSummary[];
  /** Optional container-rendered skill review rows (e.g. bound to `useAgentSkillReview`). */
  skillReviewSlots?: readonly ReactNode[];
  unsatisfiedReads: readonly UnsatisfiedRead[];
  /** When the agent checks again, for the next step of an incomplete check. */
  instance?: CheckClock;
  readOnly: boolean;
  now?: Date;
  handlers: CompanionProposalHandlers;
  onPreviewRead?: () => void;
}

function needsLoading({ needs, uncertain, followUps, reportsState }: NeedsSources) {
  return Boolean(
    needs?.loading || uncertain?.loading || followUps?.loading || reportsState === "loading"
  );
}

function needsError({ needs, uncertain, followUps, reportsState }: NeedsSources, locale: Locale) {
  const failed = reportsState === "error" || followUps?.loadFailed;
  return (
    needs?.error ||
    uncertain?.error ||
    (failed ? m.session_background_needs_partial({}, { locale }) : undefined)
  );
}

function needsRetry({
  needs,
  uncertain,
  followUps,
  reportsState,
  onRetryReports,
}: CompanionNeedsYouProps) {
  if (!needs?.error && !uncertain?.error && !followUps?.loadFailed && !onRetryReports) {
    return undefined;
  }
  return () => {
    if (needs?.error) needs.onRetry();
    if (uncertain?.error) uncertain.onRetry();
    if (followUps?.loadFailed) followUps.onRetry();
    if (reportsState === "error") onRetryReports?.();
  };
}

function needsSummary(props: CompanionNeedsYouProps, locale: Locale) {
  const pendingProposals = props.proposals.filter(item => item.state === "pending");
  const snoozedProposals = props.proposals.filter(
    item => item.picksTracked && item.state === "snoozed"
  );
  const needsYouCount = companionPendingCount(props);
  const loading = needsLoading(props);
  const error = needsError(props, locale);
  const allClear =
    !loading &&
    !error &&
    !props.handlers.errorMessage &&
    !pendingProposals.length &&
    !needsYouCount &&
    !props.skillReviewSlots?.length &&
    !props.needs?.heldKinds.length;
  return { pendingProposals, snoozedProposals, needsYouCount, loading, error, allClear };
}

export function CompanionNeedsYouSection(props: CompanionNeedsYouProps) {
  const locale = useLocale();
  const {
    needs,
    uncertain,
    followUps,
    skillReviews,
    skillReviewSlots,
    unsatisfiedReads,
    instance,
    readOnly,
    now,
    handlers,
    onPreviewRead,
  } = props;
  const { pendingProposals, snoozedProposals, needsYouCount, loading, error, allClear } =
    needsSummary(props, locale);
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

      <NeedsStatus loading={loading} error={error} retry={needsRetry(props)} />
      <CompanionPriorityRows
        needs={needs}
        uncertain={uncertain}
        followUps={followUps}
        readOnly={readOnly}
      />
      <CompanionIncompleteReadBlock
        instance={instance}
        now={now}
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
          <PendingProposals
            items={pendingProposals}
            handlers={handlers}
            readOnly={readOnly}
            now={now}
            onSeen={needs?.onSeen}
          />
        </div>
      ) : null}

      <SuspiciousRows needs={needs} readOnly={readOnly} />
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
      <HeldKinds needs={needs} readOnly={readOnly} />
    </section>
  );
}
