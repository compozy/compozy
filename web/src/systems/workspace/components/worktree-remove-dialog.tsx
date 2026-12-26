import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import { useId, useState } from "react";
import {
  ArrowRight,
  GitCommitHorizontalIcon,
  Trash2,
  TriangleAlert,
  type LucideIcon,
} from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  Button,
  Checkbox,
  ConfirmDialog,
  Field,
  FieldContent,
  FieldDescription,
  FieldLabel,
  MetadataList,
  MonoId,
} from "@compozy/ui";

import type { WorktreeRefusal } from "../lib/worktree-refusal";
import type { WorktreePayload } from "../types";
import {
  boundIdleNote,
  removeDialogDescription,
  removeDialogTitle,
  resolveRemoveStage,
  type WorktreeRemoveStage,
} from "./worktree-remove-copy";
import { WorktreePath } from "./worktree-path";
import { WorktreeRemovalRiskRows } from "./worktree-remove-risk-rows";

export interface WorktreeRemoveDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  worktree: WorktreePayload;
  refusal: WorktreeRefusal | null;
  /** Why the last removal failed. Shown only when the refusal has no step of its own. */
  error?: string | null;
  /** Set once the user has passed through the refusal's force doorway. */
  forceRequested: boolean;
  onRequestForce: () => void;
  boundSessions?: { running: number; idle: number };
  isRemoving: boolean;
  /** Opt-in: also delete the local branch once the checkout is removed. */
  deleteBranch: boolean;
  onDeleteBranchChange: (deleteBranch: boolean) => void;
  onConfirm: (force: boolean, confirmSubmodules?: boolean) => void;
  /** The alternative to destroying the work: the assisted exit flow. */
  onCommitAndPush?: () => void;
  onOpenSession?: () => void;
}

/** The mark of the primary action. Only a stage that deletes something shows a deletion mark. */
function confirmIconForStage(stage: WorktreeRemoveStage): LucideIcon {
  switch (stage) {
    case "dirty-refusal":
      return GitCommitHorizontalIcon;
    case "bound-running":
      return ArrowRight;
    case "force":
    case "submodules":
    case "orphaned":
      return TriangleAlert;
    default:
      return Trash2;
  }
}

function confirmLabelForStage(stage: WorktreeRemoveStage, locale: Locale) {
  switch (stage) {
    case "bound-running":
      return m.workspace_open_session({}, { locale });
    case "dirty-refusal":
      return m.workspace_commit_push_first({}, { locale });
    case "orphaned":
      return m.workspace_force_remove({}, { locale });
    case "submodules":
    case "force":
      return m.workspace_force_remove_9({}, { locale });
    default:
      return m.workspace_remove_worktree({}, { locale });
  }
}

function removalNote(
  stage: WorktreeRemoveStage,
  locale: Locale,
  idle: number,
  keepsBranch: boolean
) {
  switch (stage) {
    case "downgrade":
      return m.workspace_branch_has_unique_local_commits_but_the_branch({}, { locale });
    case "bound-idle":
      return boundIdleNote(idle, locale);
    case "force":
      return m.workspace_this_deletes_work_that_was_never_pushed_anywhere({}, { locale });
    default:
      return keepsBranch
        ? m.workspace_branch_and_run_history_stay_in_the_workspace({}, { locale })
        : m.workspace_run_history_stays_in_the_workspace({}, { locale });
  }
}

/**
 * Two-step removal (ADR-006). A refusal never becomes a confirm by itself: the
 * user must pass the explicit force doorway, and the force step re-states the
 * quantities so the loss is named twice before it happens.
 */
export function WorktreeRemoveDialog({
  open,
  onOpenChange,
  worktree,
  refusal,
  error,
  forceRequested,
  onRequestForce,
  boundSessions = { running: 0, idle: 0 },
  isRemoving,
  deleteBranch,
  onDeleteBranchChange,
  onConfirm,
  onCommitAndPush,
  onOpenSession,
}: WorktreeRemoveDialogProps) {
  const locale = useLocale();

  const branchId = useId();
  const consentId = useId();
  const [acceptedWorktree, setAcceptedWorktree] = useState<string | null>(null);
  const stage = resolveRemoveStage(refusal, forceRequested, boundSessions);
  const risk = refusal?.risk ?? null;
  const needsConsent = stage === "submodules" && acceptedWorktree !== worktree.id;
  const isRefusal =
    stage === "submodules" ||
    stage === "dirty-refusal" ||
    stage === "orphaned" ||
    stage === "bound-running";
  // These two primaries leave the checkout as it is, so they do not wear the destructive fill.
  const keepsWork = stage === "dirty-refusal" || stage === "bound-running";
  const branchOptIn =
    !isRefusal && worktree.branch !== "" ? (
      <Field orientation="horizontal">
        <Checkbox
          id={branchId}
          aria-describedby={`${branchId}-hint`}
          checked={deleteBranch}
          disabled={isRemoving}
          data-testid="worktree-remove-delete-branch"
          onCheckedChange={checked => onDeleteBranchChange(checked === true)}
        />
        <FieldContent>
          <FieldLabel htmlFor={branchId}>
            {m.workspace_also_delete_local_branch({}, { locale })}
          </FieldLabel>
          <FieldDescription
            className="rtl:text-right rtl:[unicode-bidi:plaintext]"
            id={`${branchId}-hint`}
          >
            {stage === "force"
              ? m.workspace_force_remove_also_deletes_this_branch_when_it({}, { locale })
              : m.workspace_kept_if_it_is_the_main_checkouts_branch_or_the_default({}, { locale })}
          </FieldDescription>
        </FieldContent>
      </Field>
    ) : null;

  const facts = (
    <MetadataList data-testid="worktree-remove-facts">
      {worktree.branch ? (
        <MetadataList.Row label={m.workspace_branch({}, { locale })}>
          <MonoId
            dir="ltr"
            className="max-w-full text-muted-foreground [&>[data-slot=mono-id-value]]:whitespace-normal [&>[data-slot=mono-id-value]]:wrap-anywhere"
            value={worktree.branch}
            preserveCase
            size="sm"
          />
        </MetadataList.Row>
      ) : null}
      <MetadataList.Row label={m.workspace_path({}, { locale })}>
        <WorktreePath wrap path={worktree.path} />
      </MetadataList.Row>
    </MetadataList>
  );

  return (
    <ConfirmDialog
      open={open}
      onOpenChange={next => {
        if (!next) setAcceptedWorktree(null);
        onOpenChange(next);
      }}
      tone={isRefusal && stage !== "submodules" ? "warning" : "destructive"}
      title={removeDialogTitle(stage, worktree.name, locale)}
      description={removeDialogDescription(stage, worktree.branch, risk, deleteBranch, locale)}
      note={removalNote(
        stage,
        locale,
        boundSessions.idle,
        Boolean(worktree.branch) && (stage === "submodules" || !deleteBranch)
      )}
      noteTone={stage === "downgrade" ? "info" : stage === "force" ? "warning" : "neutral"}
      body={
        <div className="flex flex-col gap-4">
          {risk && (stage === "dirty-refusal" || stage === "orphaned" || stage === "force") ? (
            <WorktreeRemovalRiskRows
              risk={risk}
              worktreeName={worktree.name}
              // A detached checkout has no branch; the risk copy still needs a subject.
              branch={worktree.branch || m.workspace_this_detached_checkout({}, { locale })}
            />
          ) : null}
          {facts}
          {branchOptIn}
          {stage === "submodules" ? (
            <Field orientation="horizontal">
              <Checkbox
                id={consentId}
                checked={!needsConsent}
                disabled={isRemoving}
                onCheckedChange={checked =>
                  setAcceptedWorktree(checked === true ? worktree.id : null)
                }
              />
              <FieldLabel htmlFor={consentId}>
                {m.workspace_acknowledge_submodule_loss({}, { locale })}
              </FieldLabel>
            </Field>
          ) : null}
          {stage === "bound-running" ? (
            <Alert variant="warning" data-testid="worktree-remove-session-running">
              <AlertDescription>
                {m.workspace_a_session_is_running_a_turn_on_this({}, { locale })}
              </AlertDescription>
            </Alert>
          ) : null}
          {stage === "dirty-refusal" ? (
            // Ghost-danger doorway to the second confirm — never the direct
            // action, and it sits after Cancel in DOM and tab order.
            <div className="flex flex-wrap items-center gap-2">
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="text-destructive hover:bg-destructive-tint"
                data-testid="worktree-remove-force-doorway"
                onClick={onRequestForce}
              >
                <TriangleAlert className="size-3.5" />
                {m.workspace_force_remove({}, { locale })}
              </Button>
            </div>
          ) : null}
        </div>
      }
      confirmLabel={confirmLabelForStage(stage, locale)}
      cancelLabel={m.workspace_cancel({}, { locale })}
      isPending={isRemoving}
      error={isRefusal || stage === "downgrade" ? null : error}
      confirmIcon={confirmIconForStage(stage)}
      onConfirm={() => {
        if (isRemoving) return;
        if (stage === "bound-running") return onOpenSession?.();
        // The refusal's primary is the way out that keeps the work.
        if (stage === "dirty-refusal") return onCommitAndPush?.();
        // Nothing can be committed without Git metadata; force is the only way on,
        // and it still passes the second confirm that re-states the loss.
        if (stage === "orphaned") return onRequestForce();
        if (stage === "submodules") {
          if (needsConsent) return;
          setAcceptedWorktree(null);
          // Older daemons ignore confirm_submodules. Never grant unrestricted force.
          return onConfirm(false, true);
        }
        onConfirm(stage === "force");
      }}
      contentProps={{ "data-testid": "worktree-remove-dialog", "data-stage": stage }}
      confirmButtonProps={{
        "data-testid": "worktree-remove-submit",
        ...(keepsWork ? { variant: "default" as const } : {}),
        disabled:
          isRemoving ||
          needsConsent ||
          (stage === "bound-running" && !onOpenSession) ||
          (stage === "dirty-refusal" && !onCommitAndPush),
        title:
          stage === "dirty-refusal" && !onCommitAndPush
            ? m.workspace_commit_and_push_is_available_from_worktree_details({}, { locale })
            : undefined,
      }}
      cancelButtonProps={{ "data-testid": "worktree-remove-cancel" }}
    />
  );
}
