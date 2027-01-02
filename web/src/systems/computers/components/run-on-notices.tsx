import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { RefreshCw, Scale, TriangleAlert, WifiOff } from "@compozy/ui/icons";

import { Alert, AlertActions, AlertDescription, Button, cn, Pill, Spinner } from "@compozy/ui";

import type { PlacementCandidateView } from "../lib/placement-candidates";
import { AddProjectAction, AddProjectError } from "./add-project-action";

export interface RunOnNoticesProps {
  /** Why Auto selects the computer. */
  autoReason?: string | null;
  /** The candidates of the daemon, in its order. */
  autoCandidates?: readonly PlacementCandidateView[];
  /** Adds the project to a candidate that has `addProject`. */
  onAddProject?: (computerId: string) => void;
  /** True when no computer can run the session. `autoCandidates` then says why. */
  autoNoEligible?: boolean;
  /** Why the daemon could not answer. The create can still work. */
  autoError?: string | null;
  /** Offline computer selected for drafting (`_uiux.md` U4, UT-083). */
  offlineComputer?: { id: string; name: string } | null;
  isReconnectingOffline?: boolean;
  onReconnectOffline?: (computerId: string) => void;
  /** Shown when local execution is off and no enabled remote computer is selectable. */
  localExecutionBlocked?: boolean;
}

/**
 * Inline status notices for the `Run on` picker inside Session Create and Kanban New session
 * (`_uiux.md` U4, `remote-computers-05-run-on` parity).
 */
export function RunOnNotices({
  autoReason = null,
  autoCandidates = [],
  onAddProject,
  autoNoEligible = false,
  autoError = null,
  offlineComputer = null,
  isReconnectingOffline = false,
  onReconnectOffline,
  localExecutionBlocked = false,
}: RunOnNoticesProps) {
  const locale = useLocale();

  if (!autoReason && !autoNoEligible && !autoError && !offlineComputer && !localExecutionBlocked) {
    return null;
  }

  return (
    <div className="flex flex-col gap-3">
      {autoReason ? (
        <div
          className="flex flex-col gap-2 rounded-md border border-line-soft bg-sunken px-3 py-2.5"
          data-testid="auto-resolution-panel"
        >
          <p
            aria-live="polite"
            className="flex items-start gap-1.5 text-eyebrow font-medium text-fg"
            data-testid="auto-resolution-reason"
          >
            <Scale aria-hidden="true" className="mt-px size-3.5 shrink-0 text-subtle" />
            <span className="min-w-0 wrap-anywhere">{autoReason}</span>
          </p>
          <PlacementCandidates
            candidates={autoCandidates}
            className="border-t border-line-soft pt-2"
            onAddProject={onAddProject}
          />
        </div>
      ) : null}

      {autoNoEligible ? (
        <Alert data-testid="auto-no-eligible-alert" variant="warning">
          <TriangleAlert aria-hidden="true" className="size-4" />
          <AlertDescription>
            <span className="font-medium text-fg">
              {m.computers_no_computer_can_run_this_project({}, { locale })}
            </span>{" "}
            {m.computers_pick_another_project_or_choose_a_specific_computer({}, { locale })}
            <PlacementCandidates
              candidates={autoCandidates}
              className="mt-2"
              onAddProject={onAddProject}
            />
          </AlertDescription>
        </Alert>
      ) : null}

      {autoError ? (
        <Alert data-testid="auto-preview-error" variant="warning">
          <TriangleAlert aria-hidden="true" className="size-4" />
          <AlertDescription>
            <span className="font-medium text-fg">
              {m.computers_auto_preview_failed({}, { locale })}
            </span>{" "}
            {autoError}
          </AlertDescription>
        </Alert>
      ) : null}

      {offlineComputer ? (
        <Alert data-testid="session-create-offline-notice" variant="warning">
          <WifiOff aria-hidden="true" className="size-4" />
          <AlertDescription>
            <span className="font-medium text-fg">
              {offlineComputer.name}
              {m.computers_is_offline({}, { locale })}
            </span>
            {m.computers_your_draft_is_kept_here_reconnect_or_pick({}, { locale })}
          </AlertDescription>
          {onReconnectOffline ? (
            <AlertActions>
              <Button
                disabled={isReconnectingOffline}
                onClick={() => onReconnectOffline(offlineComputer.id)}
                size="xs"
                type="button"
                variant="secondary"
              >
                {isReconnectingOffline ? (
                  <Spinner aria-hidden="true" data-icon="inline-start" />
                ) : (
                  <RefreshCw aria-hidden="true" data-icon="inline-start" />
                )}
                {isReconnectingOffline
                  ? m.computers_reconnecting({}, { locale })
                  : m.computers_reconnect({}, { locale })}
              </Button>
            </AlertActions>
          ) : null}
        </Alert>
      ) : null}

      {localExecutionBlocked ? (
        <Alert data-testid="local-execution-disabled-alert" variant="warning">
          <TriangleAlert aria-hidden="true" className="size-4" />
          <AlertDescription>
            <span className="font-medium text-fg">
              {m.computers_running_agents_on_this_computer_is_turned_off({}, { locale })}
            </span>{" "}
            {m.computers_connect_another_computer_or_turn_local_execution_back({}, { locale })}
          </AlertDescription>
        </Alert>
      ) : null}
    </div>
  );
}

function PlacementCandidates({
  candidates,
  className,
  onAddProject,
}: {
  candidates: readonly PlacementCandidateView[];
  className?: string;
  onAddProject?: (computerId: string) => void;
}) {
  const locale = useLocale();
  if (candidates.length === 0) return null;

  return (
    <ul
      aria-label={m.computers_computers({}, { locale })}
      className={cn("flex flex-col gap-1.5", className)}
    >
      {candidates.map(candidate => (
        <li
          className={cn(
            "flex flex-col gap-1 text-eyebrow",
            candidate.chosen ? "text-fg" : "text-muted-foreground"
          )}
          data-testid={`auto-candidate-${candidate.id}`}
          key={candidate.id}
        >
          <div className="flex items-center justify-between gap-3">
            <span className="flex min-w-0 items-center gap-1.5">
              <span className={cn("truncate", candidate.chosen && "font-medium")}>
                {candidate.name}
              </span>
              {candidate.chosen ? (
                <Pill form="tint" size="sm" tone="success">
                  {m.computers_chosen({}, { locale })}
                </Pill>
              ) : null}
            </span>
            <span className="flex shrink-0 items-center gap-2 tabular-nums">
              {candidate.addProject?.status === "adding" ? null : candidate.detail}
              {candidate.addProject && onAddProject ? (
                <AddProjectAction
                  onAdd={() => onAddProject(candidate.id)}
                  state={candidate.addProject}
                  subject={candidate.name}
                />
              ) : null}
            </span>
          </div>
          {candidate.addProject ? <AddProjectError state={candidate.addProject} /> : null}
        </li>
      ))}
    </ul>
  );
}
