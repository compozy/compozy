import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import { Clock, Play, TriangleAlert } from "@compozy/ui/icons";
import { type FormEvent, type ReactNode, useId, useLayoutEffect, useRef } from "react";

import {
  Dialog,
  DialogContent,
  dialogShellClass,
  EntityDialogBody,
  EntityDialogFooter,
  EntityDialogHeader,
  EntityModeToolbar,
  FieldError,
  type EntityMode,
} from "@compozy/ui";

import { SessionCreateAdvancedSection } from "./session-create-advanced-section";
import { SessionEnvironmentField } from "./session-environment-field";
import { SessionCreateSimpleSection } from "./session-create-simple-section";
import type { AgentPayload } from "@/systems/agent/types";
import {
  SessionDestinationRow,
  type SessionDestinationAxis,
} from "@/systems/workspace/components/create-destination-session";
import type { DestinationKind } from "@/systems/workspace/lib/workspace-scope-copy";

export interface SessionCreateDialogProps {
  /** Inline pickers, present only for the aggregated axes (ADR-003). */
  destinationAxes?: { project?: SessionDestinationAxis; profile?: SessionDestinationAxis };
  /** Optional computer selector placed before the session fields (Remote Computers U4). */
  runOn?: ReactNode;
  /** Optional inline notice (e.g. offline computer or Auto status) inside the dialog body. */
  notice?: ReactNode;
  /** Blocks launch when an external precondition (e.g. offline computer) prevents creation. */
  submitDisabled?: boolean;
  open: boolean;
  restoreFocusOnClose: boolean;
  onOpenChange: (open: boolean) => void;
  mode: EntityMode;
  onModeChange: (mode: EntityMode) => void;
  agents: AgentPayload[];
  scope: DestinationKind;
  destinationLabel: string;
  sessionRoot: string;
  destinationReady: boolean;
  sessionName: string;
  onSessionNameChange: (next: string) => void;
  selectedAgentName: string;
  onAgentChange: (agentName: string) => void;
  /** Absent when the selected workspace is not git-backed. */
  environment?: React.ComponentProps<typeof SessionEnvironmentField>;
  environmentListingState?: "loading" | "ready" | "error" | "unsupported";
  environmentListingError?: string;
  onSubmit: () => void;
  isSubmitting: boolean;
  /** A submit is waiting on its worktree; Cancel stops that, not the dialog. */
  isAwaitingEnvironment: boolean;
  onCancelEnvironment: () => void;
  submitError: string | null;
}

function SessionCreateDialog({
  open,
  restoreFocusOnClose,
  onOpenChange,
  mode,
  onModeChange,
  agents,
  scope,
  destinationLabel,
  sessionRoot,
  destinationReady,
  sessionName,
  onSessionNameChange,
  selectedAgentName,
  onAgentChange,
  environment,
  environmentListingState = "unsupported",
  environmentListingError,
  onSubmit,
  isSubmitting,
  isAwaitingEnvironment,
  onCancelEnvironment,
  submitError,
  destinationAxes,
  runOn,
  notice,
  submitDisabled = false,
}: SessionCreateDialogProps) {
  const locale = useLocale();

  const submitErrorId = useId();
  const restoreFocusOnCloseRef = useRef(restoreFocusOnClose);
  useLayoutEffect(() => {
    restoreFocusOnCloseRef.current = restoreFocusOnClose;
  }, [restoreFocusOnClose]);

  const trimmedSelectedAgentName = selectedAgentName.trim();
  const hasAgents = agents.length > 0;
  const hasSelectedAgent = agents.some(agent => agent.name === trimmedSelectedAgentName);
  // A pending worktree already has a captured launch request. Keep its choices
  // visible and stable until Cancel restores the draft or creation completes.
  const launchPending = isSubmitting || isAwaitingEnvironment;
  const canSubmit =
    !launchPending && !submitDisabled && destinationReady && hasAgents && hasSelectedAgent;

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!canSubmit) return;
    onSubmit();
  };

  const handleOpenChange = (nextOpen: boolean) => {
    if (isSubmitting && !nextOpen) return;
    onOpenChange(nextOpen);
  };

  // While a worktree is being created, Cancel is about that creation — the
  // operator asked to stop making an environment, not to discard what they wrote.
  const handleCancel = () => {
    if (isAwaitingEnvironment) {
      onCancelEnvironment();
      return;
    }
    handleOpenChange(false);
  };

  return (
    <Dialog onOpenChange={handleOpenChange} open={open}>
      <DialogContent
        className={`grid-rows-[auto_auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("sm")}`}
        data-testid="session-create-dialog"
        finalFocus={isSubmitting ? false : () => restoreFocusOnCloseRef.current}
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          icon={Play}
          onClose={isSubmitting ? undefined : () => handleOpenChange(false)}
          title={m.session_dialogs_start_session({}, { locale })}
        />

        <fieldset className="min-w-0 border-0 p-0" disabled={launchPending}>
          <EntityModeToolbar
            mode={mode}
            onModeChange={onModeChange}
            testIdPrefix="session-create"
          />
        </fieldset>

        <form
          aria-label={m.session_dialogs_start_session({}, { locale })}
          aria-describedby={submitError ? submitErrorId : undefined}
          className="contents"
          onSubmit={handleSubmit}
        >
          <EntityDialogBody className="flex flex-col gap-4">
            {runOn}

            <SessionCreateSimpleSection
              agents={agents}
              isSubmitting={launchPending}
              onAgentChange={onAgentChange}
              selectedAgentName={selectedAgentName}
              workspaceSelected={destinationReady}
            />

            {mode === "advanced" ? (
              <SessionCreateAdvancedSection
                environment={environment}
                environmentListingError={environmentListingError}
                environmentListingState={environmentListingState}
                isSubmitting={launchPending}
                onSessionNameChange={onSessionNameChange}
                sessionName={sessionName}
              />
            ) : null}

            {notice}

            {submitError ? (
              <FieldError
                className="flex items-start gap-2"
                data-testid="session-create-submit-error"
                id={submitErrorId}
              >
                <TriangleAlert aria-hidden="true" className="mt-0.5 size-3.5 shrink-0" />
                <span className="min-w-0 wrap-anywhere">{submitError}</span>
              </FieldError>
            ) : null}

            {isAwaitingEnvironment ? (
              <p
                aria-live="polite"
                className="flex items-start gap-2 text-form-hint leading-snug text-muted-foreground"
                data-testid="session-create-environment-status"
                role="status"
              >
                <Clock aria-hidden="true" className="mt-0.5 size-3.5 shrink-0" />
                <span>
                  {m.session_dialogs_creating_the_environment_the_session_starts_once_it(
                    {},
                    { locale }
                  )}
                </span>
              </p>
            ) : null}

            {isSubmitting ? (
              <p
                aria-live="polite"
                className="text-form-hint leading-snug text-muted-foreground"
                data-testid="session-create-pending-status"
                role="status"
              >
                {m.session_dialogs_starting_your_session({}, { locale })}
              </p>
            ) : null}
          </EntityDialogBody>

          <EntityDialogFooter
            cancelDisabled={isSubmitting && !isAwaitingEnvironment}
            hint={
              <SessionDestinationRow
                className="wrap-anywhere"
                destination={destinationLabel}
                disabled={launchPending}
                profile={destinationAxes?.profile}
                project={destinationAxes?.project}
                root={sessionRoot}
                scope={scope}
              />
            }
            isSaving={isSubmitting}
            onCancel={handleCancel}
            primaryDisabled={!canSubmit}
            primaryLabel={m.session_dialogs_start_session({}, { locale })}
            primaryTestId="session-create-submit"
            primaryType="submit"
          />
        </form>
      </DialogContent>
    </Dialog>
  );
}

export { SessionCreateDialog };
