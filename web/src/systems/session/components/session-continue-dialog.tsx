import { ArrowRightLeft } from "@compozy/ui/icons";
import type { FormEvent } from "react";

import { isRemoteComputerId } from "@/lib/computer-scope";

import {
  Dialog,
  DialogContent,
  dialogShellClass,
  EntityDialogBody,
  EntityDialogFooter,
  EntityDialogHeader,
  Spinner,
} from "@compozy/ui";

import type { SessionDerivePlacementHandlers } from "../hooks/use-session-derive";
import { useSessionContinueDialog } from "../hooks/use-session-continue-dialog";
import { useSessionTitleOf } from "../hooks/use-session-display-title";
import type { SessionPayload } from "../types";
import { SessionContinueFields } from "./session-continue-fields";
import { SessionDeriveSubmitOutcome } from "./session-derive-committed-child";
import { SessionDerivePreviewLine } from "./session-derive-preview";
import { AgentIdentityLabel } from "@/systems/agent/components/agent-identity-mark";

export interface SessionContinueDialogProps {
  source: SessionPayload;
  /** The source's workspace: the child is created there. */
  workspaceId: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  placement: SessionDerivePlacementHandlers;
}

/**
 * Continue with another agent: the Start-session shell with the source already
 * known. The context line is measured on open and gates the primary; the
 * source is never touched.
 */
export function SessionContinueDialog({
  source,
  workspaceId,
  open,
  onOpenChange,
  placement,
}: SessionContinueDialogProps) {
  const agentScope = isRemoteComputerId(source.computerId)
    ? { computerId: source.computerId, workspace: workspaceId, profile: source.profile_name }
    : undefined;
  const titleOf = useSessionTitleOf(agentScope);
  const model = useSessionContinueDialog({
    source,
    workspaceId,
    open,
    onClose: () => onOpenChange(false),
    placement,
  });

  // Leaving while a submit runs stops waiting on it; the dialog never traps the operator.
  const handleOpenChange = (nextOpen: boolean) => {
    if (model.isSubmitting && !nextOpen) model.cancel();
    onOpenChange(nextOpen);
  };

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    model.submit();
  };

  return (
    <Dialog onOpenChange={handleOpenChange} open={open}>
      <DialogContent
        aria-busy={model.isSubmitting || undefined}
        className={`grid-rows-[auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("sm")}`}
        data-testid="session-continue-dialog"
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          description={
            model.replaceSource
              ? "Continue this conversation with another agent. It keeps its place in your session list."
              : "Start a new session for another agent and keep this session in the list."
          }
          eyebrow="Operate · Session"
          icon={ArrowRightLeft}
          onClose={() => handleOpenChange(false)}
          title="Continue with another agent"
        />

        <form className="contents" onSubmit={handleSubmit}>
          <EntityDialogBody className="flex flex-col gap-4">
            <SessionContinueFields model={model} runtimeOptions={model.runtimeOptions} />

            <SessionDerivePreviewLine
              onRetry={model.retryPreview}
              turnInProgressText={
                model.replaceSource
                  ? "Wait for the current turn to finish before you switch agents."
                  : undefined
              }
              view={model.previewView}
            />

            <SessionDeriveSubmitOutcome
              error={model.submitError}
              model={model.committedChild}
              testIdPrefix="session-continue"
            />

            {model.isSubmitting ? (
              <p
                aria-live="polite"
                className="flex items-center gap-2 text-form-hint text-subtle"
                data-testid="session-continue-pending-status"
                role="status"
              >
                <Spinner aria-hidden="true" className="size-3" />
                Switching agents…
              </p>
            ) : null}
          </EntityDialogBody>

          <EntityDialogFooter
            hint={
              <span className="wrap-anywhere" data-testid="session-continue-source-note">
                From <b className="font-medium text-fg">{titleOf(source)}</b> ·{" "}
                <AgentIdentityLabel agentScope={agentScope} name={source.agent_name} />
              </span>
            }
            isSaving={model.isSubmitting}
            onCancel={() => handleOpenChange(false)}
            primaryDisabled={!model.canSubmit}
            primaryLabel="Continue"
            primaryTestId="session-continue-submit"
            primaryType="submit"
          />
        </form>
      </DialogContent>
    </Dialog>
  );
}
