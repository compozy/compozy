import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
/**
 * S9: a skill the agent proposed. The card says why and what would run on its own, first; Review
 * skill opens the exact contents, where the operator approves or rejects them.
 */
import { Check, FileCode, Plug, Terminal, Undo2, X } from "@compozy/ui/icons";
import { useState } from "react";

import { Alert, AlertDescription, Button, Eyebrow, Item, Receipt } from "@compozy/ui";

import type { AgentSkillReviewView, SkillAutomaticItem } from "@/systems/agent";
import {
  AgentSkillViewerDialog,
  SkillInstallConflictAlert,
} from "@/systems/agent/skill-review-view";

import type { ReportAgent } from "../../../lib/session-report-identity";
import { Notice } from "./report-entry";

const AUTOMATIC_ICON = { hook: Terminal, mcp: Plug, script: FileCode };

export function RunsAutomatically({ items }: { items: readonly SkillAutomaticItem[] }) {
  const locale = useLocale();

  if (items.length === 0) {
    return (
      <p className="text-small-body text-muted-foreground">
        {m.session_background_nothing_runs_automatically_this_skill_is_only_instructions(
          {},
          { locale }
        )}
      </p>
    );
  }
  return (
    <div className="flex flex-col gap-1.5" data-testid="skill-review-automatic">
      <Eyebrow className="text-subtle">
        {m.session_background_runs_automatically({}, { locale })}
      </Eyebrow>
      <ul className="flex flex-col gap-1">
        {items.map(item => {
          const Glyph = AUTOMATIC_ICON[item.kind];
          return (
            <li key={item.kind}>
              <Item className="gap-2.5 px-0 py-1">
                <Glyph aria-hidden="true" className="size-4 shrink-0 text-subtle" />
                <span className="flex min-w-0 flex-col">
                  <span className="text-body text-fg">{item.label}</span>
                  {item.detail ? (
                    <span className="truncate font-mono text-small-body text-muted-foreground">
                      {item.detail}
                    </span>
                  ) : null}
                </span>
              </Item>
            </li>
          );
        })}
      </ul>
    </div>
  );
}

/** A review whose stored draft no longer verifies: nothing to read, so the only way out is Reject. */
function UnreadableSkillReview({
  agent,
  name,
  view,
  when,
}: {
  agent: ReportAgent;
  name: string;
  view: AgentSkillReviewView;
  when: string;
}) {
  const locale = useLocale();

  return (
    <Notice
      actions={
        <Button
          disabled={view.deciding}
          onClick={() => view.decide("reject")}
          size="sm"
          type="button"
          variant="secondary"
        >
          {m.session_background_reject({}, { locale })}
        </Button>
      }
      agent={agent}
      body={m.session_background_compozy_os_cant_read_this_version_reject_it({}, { locale })}
      detail={
        view.decideError ? (
          <Alert variant="destructive">
            <AlertDescription>{view.decideError.message}</AlertDescription>
          </Alert>
        ) : null
      }
      state="needs-you"
      title={m.session_background_new_skill_to_review_name({ name }, { locale })}
      when={when}
    />
  );
}

/**
 * An approved review: the receipt, and Revert only while the detail says the daemon would accept it.
 * A refusal rereads the review, so Revert disappears when a newer change or an edit on disk won.
 */
function ApprovedSkillReview({
  name,
  view,
  onReview,
}: {
  name: string;
  view: AgentSkillReviewView;
  /** Set for an automatic approval, which the operator never read: opens the exact contents. */
  onReview?: () => void;
}) {
  const locale = useLocale();

  return (
    <div className="flex min-w-0 flex-col gap-1.5" data-testid="skill-review-approved">
      <div className="flex min-w-0 items-center gap-2">
        <Receipt className="min-w-0 flex-1" icon={<Check aria-hidden="true" />} tone="allowed">
          {onReview
            ? m.session_background_approved_automatically({}, { locale })
            : m.session_background_you_approved({}, { locale })}
          <b>{name}</b>
          {m.session_background_its_active_now({}, { locale })}
        </Receipt>
        {onReview ? (
          <Button onClick={onReview} size="sm" type="button" variant="secondary">
            {m.session_background_review({}, { locale })}
          </Button>
        ) : null}
        {view.revertAllowed ? (
          <Button
            disabled={view.deciding}
            onClick={() => view.decide("revert")}
            size="sm"
            type="button"
            variant="secondary"
          >
            {m.session_background_revert({}, { locale })}
          </Button>
        ) : null}
      </div>
      {view.installConflictOp !== null ? (
        <SkillInstallConflictAlert op={view.installConflictOp} />
      ) : null}
      {view.decideError ? (
        <Alert variant="destructive">
          <AlertDescription>{view.decideError.message}</AlertDescription>
        </Alert>
      ) : null}
    </div>
  );
}

function ClosedSkillReview({
  name,
  edit,
  state,
}: {
  name: string;
  edit: boolean;
  state: "rejected" | "reverted";
}) {
  const locale = useLocale();

  if (state === "reverted") {
    return (
      <Receipt icon={<Undo2 aria-hidden="true" />} tone="rejected">
        {m.session_background_reverted({}, { locale })} <b>{name}</b>
        {edit ? m.session_background_to_its_previous_contents({}, { locale }) : "."}
      </Receipt>
    );
  }
  return (
    <Receipt icon={<X aria-hidden="true" />} tone="rejected">
      {edit ? (
        <>
          {m.session_background_you_rejected_the_change_to({}, { locale })} <b>{name}</b>
          {m.session_background_the_installed_skill_stays_as_it_is({}, { locale })}
        </>
      ) : (
        <>
          {m.session_background_you_rejected({}, { locale })} <b>{name}</b>
          {m.session_background_it_stays_off_unless_its_contents_change({}, { locale })}
        </>
      )}
    </Receipt>
  );
}

/** The card for a loaded review; the container below reads and decides it. */
export function SkillReviewCardView({
  agent,
  when,
  view,
  defaultOpen = false,
  initialPath,
}: {
  initialPath?: string;
  agent: ReportAgent;
  when: string;
  view: AgentSkillReviewView;
  defaultOpen?: boolean;
}) {
  const locale = useLocale();

  const [open, setOpen] = useState(defaultOpen);
  const { review } = view;
  if (!review) return null;
  const autoApproved = view.state === "approved" && review.decided_via === "auto_approve";
  if (view.state === "approved" && !autoApproved) {
    return <ApprovedSkillReview name={review.name} view={view} />;
  }
  if (view.state === "reverted" || view.state === "rejected") {
    return (
      <ClosedSkillReview edit={review.kind === "edit"} name={review.name} state={view.state} />
    );
  }
  if (view.state === "pending" && view.unreadable) {
    return <UnreadableSkillReview agent={agent} name={review.name} view={view} when={when} />;
  }
  const dialog = (
    <AgentSkillViewerDialog
      agentLabel={agent.label}
      decided={autoApproved}
      deciding={view.deciding}
      approveDisabled={view.invalid}
      automaticComparison={view.automaticComparison}
      error={view.decideError?.message}
      installConflictOp={view.installConflictOp}
      evidenceSessionIds={review.evidence_session_ids}
      files={view.files}
      lesson={review.lesson}
      unavailableEvidenceSessionIds={view.unavailableEvidenceSessionIds}
      initialPath={initialPath}
      key={review.digest}
      name={review.name}
      onApprove={() => view.decide("approve")}
      onOpenChange={setOpen}
      onReject={() => view.decide("reject")}
      open={open}
      stale={view.stale}
    />
  );
  if (autoApproved) {
    return (
      <>
        <ApprovedSkillReview name={review.name} onReview={() => setOpen(true)} view={view} />
        {dialog}
      </>
    );
  }
  return (
    <>
      <Notice
        actions={
          <Button onClick={() => setOpen(true)} size="sm" type="button">
            {view.stale
              ? m.session_background_review_the_latest({}, { locale })
              : m.session_background_review_skill({}, { locale })}
          </Button>
        }
        agent={agent}
        body={view.why ?? m.session_background_i_wrote_down_a_procedure_as_a_skill({}, { locale })}
        detail={
          <div className="flex min-w-0 flex-col gap-3">
            {view.stale ? (
              <Alert variant="warning">
                <AlertDescription>
                  {m.session_background_this_changed_after_you_opened_it_read_the({}, { locale })}
                </AlertDescription>
              </Alert>
            ) : null}
            {review.lesson ? (
              <p className="text-small-body text-muted-foreground" data-testid="skill-review-cue">
                {m.session_background_when({}, { locale })} {review.lesson.cue}
              </p>
            ) : null}
            <RunsAutomatically items={view.automatic} />
          </div>
        }
        state="needs-you"
        title={
          review.kind === "edit"
            ? m.session_background_change_to_review_name({ name: review.name }, { locale })
            : m.session_background_new_skill_to_review_name({ name: review.name }, { locale })
        }
        when={when}
      />
      {dialog}
    </>
  );
}
