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

import type { SessionDeriveCommittedChildModel } from "../hooks/use-session-derive-committed-child";
import type { SessionDerivePreviewView } from "../lib/session-derive-view";
import { SessionDeriveSubmitOutcome } from "./session-derive-committed-child";
import { SessionDerivePreviewLine } from "./session-derive-preview";
import { SessionForkAgentField } from "./session-fork-agent-field";

/**
 * Where the fork of a moved copy takes its code (`_uiux.md` S9): the saved changes as of the
 * move, a kept worktree that matches them, a kept worktree that changed after the move, or only
 * the branch tip once the saved changes expired.
 */
export type SessionForkCodeSource = "bundle" | "retained_matching" | "retained_changed" | "branch_tip";

const CODE_SOURCE_TEXT: Record<SessionForkCodeSource, string> = {
  bundle: "Code: changes as of the move",
  retained_matching: "Code: changes as of the move",
  retained_changed: "Code: current checkout (changed after the move)",
  branch_tip: "Code: branch tip only. Uncommitted changes are not available.",
};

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
  return (
    <>
      <Field>
        <FieldLabel id="session-fork-branch-label">Branch</FieldLabel>
        <div
          aria-labelledby="session-fork-branch-label"
          className="flex min-h-input min-w-0 items-center gap-2 rounded-md border border-line-soft px-2.5 text-form-input"
          data-testid="session-fork-branch"
          role="group"
        >
          <GitBranch aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
          <span className="min-w-0 truncate font-mono text-mono-id text-fg">{moved.branch}</span>
          <span className="ms-auto shrink-0 text-eyebrow text-faint">New</span>
        </div>
      </Field>
      <p
        className="flex items-start gap-2 text-form-hint text-muted-foreground"
        data-source={moved.codeSource}
        data-testid="session-fork-code-source"
      >
        <FileDiff aria-hidden="true" className="mt-0.5 size-3 shrink-0 text-subtle" />
        <span>{CODE_SOURCE_TEXT[moved.codeSource]}</span>
      </p>
      <Alert data-testid="session-fork-diverge" role="note" variant="neutral">
        <Info aria-hidden="true" />
        <AlertDescription className="flex flex-col gap-1">
          {moved.waiting ? <span>The move to {moved.targetName} has not finished.</span> : null}
          <span>
            This creates a separate session on {moved.sourceName}. The session on{" "}
            {moved.targetName} keeps going. The two can diverge.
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
          description="Start a second session with the same agent and this conversation. This session stays unchanged."
          eyebrow="Operate · Session"
          icon={GitFork}
          onClose={() => onOpenChange(false)}
          title="Fork session"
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
                Starting the new session…
              </p>
            ) : null}
          </EntityDialogBody>

          <EntityDialogFooter
            cancelTestId="session-fork-cancel"
            // After a fence conflict nothing here can succeed; the way on is to reopen.
            cancelLabel={fenceConflict ? "Close" : "Cancel"}
            hint={
              <span className="truncate" data-testid="session-fork-source-note">
                From <b className="font-medium text-fg">{sourceTitle}</b>
              </span>
            }
            isSaving={isSubmitting}
            onCancel={() => onOpenChange(false)}
            primaryDisabled={!canSubmit}
            primaryLabel="Fork session"
            primaryTestId="session-fork-submit"
            primaryType="submit"
          />
        </form>
      </DialogContent>
    </Dialog>
  );
}
