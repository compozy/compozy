import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import { FileDiff, GitBranch, GitFork, Info } from "@compozy/ui/icons";
import type { FormEvent } from "react";

import {
  Alert,
  AlertDescription,
  Dialog,
  DialogContent,
  dialogShellClass,
  EntityDialogBody,
  EntityDialogFooter,
  EntityDialogHeader,
  Field,
  FieldLabel,
  Spinner,
} from "@compozy/ui";

import type { SessionForkCodeSource } from "../lib/session-move-fork";
import type { SessionDeriveCommittedChildModel } from "../hooks/use-session-derive-committed-child";
import type { SessionDerivePreviewView } from "../lib/session-derive-view";
import { SessionDeriveSubmitOutcome } from "./session-derive-committed-child";
import { SessionDerivePreviewLine } from "./session-derive-preview";
import { SessionForkAgentField } from "./session-fork-agent-field";

export type { SessionForkCodeSource };

const CODE_SOURCE_TEXT = (locale: Locale): Record<SessionForkCodeSource, string> => ({
  get bundle() {
    return m.session_dialogs_code_changes_as_of_the_move({}, { locale });
  },
  get retained_matching() {
    return m.session_dialogs_code_changes_as_of_the_move({}, { locale });
  },
  get retained_changed() {
    return m.session_dialogs_code_current_checkout_changed_after_the_move({}, { locale });
  },
  get branch_tip() {
    return m.session_dialogs_code_branch_tip_only_uncommitted_changes_are_not({}, { locale });
  },
});

/** The fork of a session that moved to another computer. */
export interface SessionForkMovedCopy {
  /** The computer this copy stays on, where the fork runs. */
  sourceName: string;
  /** The computer the session moved to. */
  targetName: string;
  /** The new branch the fork checks out. */
  branch: string;
  codeSource: SessionForkCodeSource;
  /** The move committed, but the target has not started the session yet. */
  waiting?: boolean;
}

export interface SessionForkDialogViewProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  agentName: string;
  provider: string;
  previewView: SessionDerivePreviewView;
  nativeClone: boolean;
  previewRefusal: string | null;
  onRetryPreview: () => void;
  submitError: string | null;
  committedChild: SessionDeriveCommittedChildModel;
  fenceConflict: boolean;
  isSubmitting: boolean;
  canSubmit: boolean;
  onSubmit: () => void;
  /** The source's title, in the footer hint. */
  sourceTitle: string;
  /** Set when the source moved to another computer. */
  moved?: SessionForkMovedCopy | null;
}

function MovedCopyLines({ moved }: { moved: SessionForkMovedCopy }) {
  const locale = useLocale();

  return (
    <>
      <Field>
        <FieldLabel id="session-fork-branch-label">
          {m.session_dialogs_branch({}, { locale })}
        </FieldLabel>
        <div
          aria-labelledby="session-fork-branch-label"
          className="flex min-h-input min-w-0 items-center gap-2 rounded-md border border-line-soft px-2.5 text-form-input"
          data-testid="session-fork-branch"
          role="group"
        >
          <GitBranch aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
          <span className="min-w-0 truncate font-mono text-mono-id text-fg">{moved.branch}</span>
          <span className="ms-auto shrink-0 text-eyebrow text-faint">
            {m.session_dialogs_new({}, { locale })}
          </span>
        </div>
      </Field>
      <p
        className="flex items-start gap-2 text-form-hint text-muted-foreground"
        data-source={moved.codeSource}
        data-testid="session-fork-code-source"
      >
        <FileDiff aria-hidden="true" className="mt-0.5 size-3 shrink-0 text-subtle" />
        <span>{CODE_SOURCE_TEXT(locale)[moved.codeSource]}</span>
      </p>
      <Alert data-testid="session-fork-diverge" role="note" variant="neutral">
        <Info aria-hidden="true" />
        <AlertDescription className="flex flex-col gap-1">
          {moved.waiting ? (
            <span>
              {m.session_dialogs_the_move_to({}, { locale })} {moved.targetName}{" "}
              {m.session_dialogs_has_not_finished({}, { locale })}
            </span>
          ) : null}
          <span>
            {m.session_dialogs_this_creates_a_separate_session_on({}, { locale })}{" "}
            {moved.sourceName}
            {m.session_dialogs_the_session_on({}, { locale })} {moved.targetName}{" "}
            {m.session_dialogs_keeps_going_the_two_can_diverge({}, { locale })}
          </span>
        </AlertDescription>
      </Alert>
    </>
  );
}

/**
 * Fork session, as a pure view: the Continue shell with nothing to choose. The agent is locked,
 * the context line carries the daemon's own decisions, and the source is never touched. A moved
 * copy adds the new branch, where the code comes from, and a neutral note that the two diverge.
 */
export function SessionForkDialogView({
  open,
  onOpenChange,
  agentName,
  provider,
  previewView,
  nativeClone,
  previewRefusal,
  onRetryPreview,
  submitError,
  committedChild,
  fenceConflict,
  isSubmitting,
  canSubmit,
  onSubmit,
  sourceTitle,
  moved = null,
}: SessionForkDialogViewProps) {
  const locale = useLocale();

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    onSubmit();
  };

  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent
        aria-busy={isSubmitting || undefined}
        className={`grid-rows-[auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("sm")}`}
        data-testid="session-fork-dialog"
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          description={m.session_dialogs_start_a_second_session_with_the_same_agent({}, { locale })}
          eyebrow={m.session_dialogs_operate_session({}, { locale })}
          icon={GitFork}
          onClose={() => onOpenChange(false)}
          title={m.session_dialogs_fork_session({}, { locale })}
        />

        <form className="contents" onSubmit={handleSubmit}>
          <EntityDialogBody className="flex flex-col gap-4">
            <SessionForkAgentField agentName={agentName} provider={provider} />

            {moved ? <MovedCopyLines moved={moved} /> : null}

            <SessionDerivePreviewLine
              nativeClone={nativeClone}
              onRetry={onRetryPreview}
              refusal={previewRefusal}
              view={previewView}
            />

            <SessionDeriveSubmitOutcome
              error={submitError}
              model={committedChild}
              testIdPrefix="session-fork"
            />

            {isSubmitting ? (
              <p
                aria-live="polite"
                className="flex items-center gap-2 text-form-hint text-subtle"
                data-testid="session-fork-pending-status"
                role="status"
              >
                <Spinner aria-hidden="true" className="size-3" />
                {m.session_dialogs_starting_the_new_session({}, { locale })}
              </p>
            ) : null}
          </EntityDialogBody>

          <EntityDialogFooter
            cancelTestId="session-fork-cancel"
            // After a fence conflict nothing here can succeed; the way on is to reopen.
            cancelLabel={
              fenceConflict
                ? m.session_dialogs_close({}, { locale })
                : m.session_dialogs_cancel({}, { locale })
            }
            hint={
              <span className="truncate" data-testid="session-fork-source-note">
                {m.session_dialogs_from({}, { locale })}{" "}
                <b className="font-medium text-fg">{sourceTitle}</b>
              </span>
            }
            isSaving={isSubmitting}
            onCancel={() => onOpenChange(false)}
            primaryDisabled={!canSubmit}
            primaryLabel={m.session_dialogs_fork_session({}, { locale })}
            primaryTestId="session-fork-submit"
            primaryType="submit"
          />
        </form>
      </DialogContent>
    </Dialog>
  );
}
