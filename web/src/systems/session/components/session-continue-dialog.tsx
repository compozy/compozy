import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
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
  const locale = useLocale();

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
              ? m.session_dialogs_continue_this_conversation_with_another_agent_it_keeps(
                  {},
                  { locale }
                )
              : m.session_dialogs_start_a_new_session_for_another_agent_and({}, { locale })
          }
          eyebrow={m.session_dialogs_operate_session({}, { locale })}
          icon={ArrowRightLeft}
          onClose={() => handleOpenChange(false)}
          title={m.session_dialogs_continue_with_another_agent({}, { locale })}
        />

        <form className="contents" onSubmit={handleSubmit}>
          <EntityDialogBody className="flex flex-col gap-4">
            <SessionContinueFields model={model} runtimeOptions={model.runtimeOptions} />

            <SessionDerivePreviewLine
              onRetry={model.retryPreview}
              turnInProgressText={
                model.waitingForTurn
                  ? m.session_dialogs_wait_for_the_current_turn_to_finish_before({}, { locale })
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
                {m.session_dialogs_switching_agents({}, { locale })}
              </p>
            ) : null}
          </EntityDialogBody>

          <EntityDialogFooter
            hint={
              <span className="wrap-anywhere" data-testid="session-continue-source-note">
                {m.session_dialogs_from({}, { locale })}{" "}
                <b className="font-medium text-fg">{titleOf(source)}</b> ·{" "}
                <AgentIdentityLabel agentScope={agentScope} name={source.agent_name} />
              </span>
            }
            isSaving={model.isSubmitting}
            onCancel={() => handleOpenChange(false)}
            primaryDisabled={!model.canSubmit}
            primaryLabel={m.session_dialogs_continue({}, { locale })}
            primaryTestId="session-continue-submit"
            primaryType="submit"
          />
        </form>
      </DialogContent>
    </Dialog>
  );
}
