import { CircleSlash, MonitorUp, TriangleAlert } from "@compozy/ui/icons";
import type { FormEvent, ReactNode } from "react";

import {
  Alert,
  AlertDescription,
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  dialogShellClass,
  Empty,
  EntityDialogBody,
  EntityDialogFooter,
  EntityDialogHeader,
} from "@compozy/ui";

import {
  StepProgressList,
  type StepProgressItem,
} from "@/systems/computers/components/step-progress-list";

import {
  type SessionMoveCapture,
  type SessionMoveComputer,
  type SessionMoveNote,
  type SessionMovePermissionWarning,
  type SessionMoveProfileChoice,
  type SessionMoveTargetRow,
  type SessionMoveWriter,
  type SessionMoveDialogPhase,
  type SessionMoveWritersNotice,
} from "../lib/session-move-view";
import {
  SessionMoveHeadsUp,
  SessionMoveLedger,
  SessionMoveMessageField,
  SessionMoveNotes,
  SessionMoveRoute,
  SessionMoveSection,
  SessionMoveWriterList,
  SessionMoveWritersReview,
} from "./session-move-dialog-parts";
import { SessionMoveDestinationHero } from "./session-move-destination-hero";

/** One reason the whole session cannot move, with the action that fixes it when one exists. */
export interface SessionMoveRefusal {
  message: string;
  hint?: string;
  actionLabel?: string;
  onAction?: () => void;
}

export interface SessionMoveToComputerDialogViewProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  source: SessionMoveComputer;
  phase: SessionMoveDialogPhase;
  targets: readonly SessionMoveTargetRow[];
  selectedId: string | null;
  onSelect: (computerId: string) => void;
  /** Opens the computer picker popover at mount (gallery states inspecting the fleet). */
  defaultPickerOpen?: boolean;
  /** Expands unavailable computers inside the picker at mount. */
  defaultUnavailableOpen?: boolean;
  /** Preflight is still reading the computers: skeleton rows. */
  loading?: boolean;
  /** The chosen profile's preflight reads: the chosen computer's facts show as loading. */
  targetLoading?: boolean;
  /** False while a read the start depends on runs; the primary action waits. */
  canSubmit?: boolean;
  /** Replaces the list with one reason (`_dx.md` §Errors). */
  sessionRefusal?: SessionMoveRefusal | null;
  refusalDetails?: ReactNode;
  onRetryPreflight?: () => void;
  refreshing?: boolean;
  /** Shown with the empty state when no other computer is linked. */
  onOpenComputers?: () => void;
  profile?: SessionMoveProfileChoice | null;
  capture?: SessionMoveCapture | null;
  writers?: readonly SessionMoveWriter[];
  /**
   * The writer list on screen is a refresh after `409 move_writers_changed`. In `choose` the start
   * found a new list. In `writers-changed`, `changed-again` means the review itself went stale.
   */
  writersNotice?: SessionMoveWritersNotice | null;
  notes?: readonly SessionMoveNote[];
  message?: string;
  onMessageChange?: (value: string) => void;
  /** Steps while the move runs or after it failed. */
  steps?: readonly StepProgressItem[];
  /** One line under the steps: what was restored, or what the move waits for. */
  stepsNote?: ReactNode;
  /** The move committed: it can no longer be cancelled. */
  committed?: boolean;
  error?: string | null;
  pending?: boolean;
  /** "Move to devbox", "Add project and move", "Release and move", "Stop and move", "Try again". */
  primaryLabel: string;
  onSubmit: () => void;
  onCancelMove?: () => void;
  /** The "Release and move" block (`SessionMoveReleaseBlock`) when a kept worktree holds the branch. */
  releaseBlock?: ReactNode;
}

function RefusalBody({ refusal }: { refusal: SessionMoveRefusal }) {
  return (
    <Empty
      action={
        refusal.actionLabel && refusal.onAction ? (
          <Button onClick={refusal.onAction} size="sm" type="button" variant="secondary">
            {refusal.actionLabel}
          </Button>
        ) : undefined
      }
      data-testid="session-move-refusal"
      description={refusal.hint}
      fill={false}
      icon={CircleSlash}
      role="alert"
      size="compact"
      title={refusal.message}
    />
  );
}

function PermissionWarningsAlert({
  warnings,
  targetName,
}: {
  warnings: readonly SessionMovePermissionWarning[];
  targetName: string;
}) {
  const names = warnings
    .map(warning => warning.path)
    .filter((path): path is string => Boolean(path));
  const label = names.length > 0 ? names.join(", ") : "an extra workspace directory";
  return (
    <Alert data-testid="session-move-permission-warning" role="status" variant="warning">
      <TriangleAlert aria-hidden="true" />
      <AlertDescription>
        {names.length > 1 ? "The extra directories " : "The extra directory "}
        <span className="font-medium">{label}</span> can't be matched on {targetName}. They won't be
        available in the moved session, and the move continues without them.
      </AlertDescription>
    </Alert>
  );
}

function ChooseBody(
  props: SessionMoveToComputerDialogViewProps & { target: SessionMoveTargetRow | null }
) {
  const { target, targets, loading, sessionRefusal, onOpenComputers } = props;
  if (sessionRefusal)
    return (
      <>
        <RefusalBody refusal={sessionRefusal} />
        {props.refusalDetails}
      </>
    );
  if (!loading && targets.length === 0) {
    return (
      <Empty
        action={
          onOpenComputers ? (
            <Button onClick={onOpenComputers} size="sm" type="button" variant="secondary">
              Open Computers
            </Button>
          ) : undefined
        }
        data-testid="session-move-empty"
        description="Link another computer to continue there."
        fill={false}
        icon={MonitorUp}
        size="compact"
        title="No other computer"
      />
    );
  }
  const targetName = target?.name ?? "the other computer";
  const notes = props.notes ?? [];

  return (
    <div className="flex flex-col gap-4">
      <SessionMoveDestinationHero {...props} />

      {props.releaseBlock}

      {target ? (
        <SessionMoveHeadsUp notes={notes} sourceName={props.source.name} targetName={targetName} />
      ) : null}

      {target && (target.permissionWarnings?.length ?? 0) > 0 ? (
        <PermissionWarningsAlert
          warnings={target.permissionWarnings ?? []}
          targetName={targetName}
        />
      ) : null}

      <MoveTransferDetails {...props} target={target} />

      {props.onMessageChange ? (
        <div className="border-t border-line-soft pt-3">
          <SessionMoveMessageField
            disabled={props.pending}
            onChange={props.onMessageChange}
            value={props.message ?? ""}
          />
        </div>
      ) : null}
    </div>
  );
}

function MoveTransferDetails(
  props: SessionMoveToComputerDialogViewProps & { target: SessionMoveTargetRow | null }
) {
  const { source, target, capture, writers = [], notes = [] } = props;
  if (!capture && writers.length === 0) return null;
  return (
    <div className="flex flex-col gap-4 border-t border-line-soft pt-4">
      {capture ? (
        <MoveCaptureDetails
          capture={capture}
          notes={notes}
          sourceName={source.name}
          target={target}
        />
      ) : null}
      {writers.length > 0 ? (
        <MoveWritersDetails
          notice={props.writersNotice}
          sourceName={source.name}
          targetName={target?.name ?? "the other computer"}
          writers={writers}
        />
      ) : null}
    </div>
  );
}

function MoveCaptureDetails({
  capture,
  notes,
  sourceName,
  target,
}: {
  capture: SessionMoveCapture;
  notes: readonly SessionMoveNote[];
  sourceName: string;
  target: SessionMoveTargetRow | null;
}) {
  return (
    <SessionMoveSection
      data-testid="session-move-what-moves"
      helpContent={
        <>
          Moves the conversation, unpushed commits, and uncommitted changes. This copy on{" "}
          {sourceName} becomes read-only.
        </>
      }
      helpLabel="About what moves"
      label="What moves"
    >
      <SessionMoveLedger capture={capture} />
      {target ? (
        <SessionMoveNotes notes={notes} sourceName={sourceName} targetName={target.name} />
      ) : null}
    </SessionMoveSection>
  );
}

function MoveWritersDetails({
  notice,
  sourceName,
  targetName,
  writers,
}: {
  notice?: SessionMoveWritersNotice | null;
  sourceName: string;
  targetName: string;
  writers: readonly SessionMoveWriter[];
}) {
  return (
    <SessionMoveSection
      helpContent={`These stop on ${sourceName} before the copy and do not start automatically on ${targetName}.`}
      helpLabel="About stopped processes"
      label="Stops before copy"
    >
      {notice === "changed" ? (
        <Alert data-testid="session-move-writers-changed" role="status" variant="warning">
          <TriangleAlert aria-hidden="true" />
          <AlertDescription>The running processes changed. Review them again.</AlertDescription>
        </Alert>
      ) : null}
      <SessionMoveWriterList writers={writers} />
    </SessionMoveSection>
  );
}

function movePrimaryAction(
  props: SessionMoveToComputerDialogViewProps,
  target: SessionMoveTargetRow | null
) {
  const primary = { label: props.primaryLabel, submit: props.onSubmit };
  if (props.phase !== "choose") return { ...primary, blocked: false };

  const allRefused = props.targets.length > 0 && props.targets.every(row => row.refusal !== null);
  if (props.onRetryPreflight && (props.sessionRefusal || allRefused)) {
    return {
      label: "Try again",
      submit: props.onRetryPreflight,
      blocked: props.refreshing === true,
    };
  }
  return {
    ...primary,
    blocked: props.sessionRefusal != null || target?.refusal !== null || props.canSubmit === false,
  };
}

/**
 * The Continue on another computer dialog: calm from → to hero with a searchable computer picker
 * that scales to 10+ devices, warnings and release previews directly below the destination, a
 * concise transfer summary with (?) explanations, and clean step progress on the same frame.
 */
export function SessionMoveToComputerDialogView(props: SessionMoveToComputerDialogViewProps) {
  const { open, onOpenChange, phase, pending = false, error = null } = props;
  const target = props.targets.find(row => row.computerId === props.selectedId) ?? null;
  const running = phase === "progress";
  const handleOpenChange = (next: boolean) => {
    if (pending && !next) return;
    onOpenChange(next);
  };
  const primary = movePrimaryAction(props, target);
  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!pending && !primary.blocked) primary.submit();
  };

  return (
    <Dialog onOpenChange={handleOpenChange} open={open}>
      <DialogContent
        aria-busy={pending || running || undefined}
        className={`grid-rows-[auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("sm")}`}
        data-phase={phase}
        data-testid="session-move-dialog"
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          icon={MonitorUp}
          onClose={pending ? undefined : () => handleOpenChange(false)}
          title={moveDialogTitle(phase, target?.name)}
        />
        <form className="contents" onSubmit={handleSubmit}>
          <EntityDialogBody className="flex flex-col gap-4 pb-5">
            <MoveDialogPhaseContent props={props} target={target} />
            {error ? (
              <p className="text-small-body text-destructive" role="alert">
                {error}
              </p>
            ) : null}
          </EntityDialogBody>
          <MoveDialogFooter
            primary={primary}
            onClose={() => handleOpenChange(false)}
            props={props}
          />
        </form>
      </DialogContent>
    </Dialog>
  );
}

function moveDialogTitle(phase: SessionMoveDialogPhase, target = "the other computer") {
  switch (phase) {
    case "progress":
      return `Moving to ${target}`;
    case "failed":
      return `Move to ${target} failed`;
    default:
      return "Continue on another computer";
  }
}

function MoveDialogPhaseContent({
  props,
  target,
}: {
  props: SessionMoveToComputerDialogViewProps;
  target: SessionMoveTargetRow | null;
}) {
  const { phase } = props;
  if (phase === "choose") return <ChooseBody {...props} target={target} />;
  return (
    <>
      <SessionMoveRoute source={props.source} target={target} />
      {phase === "writers-changed" ? (
        <SessionMoveWritersReview
          notice={props.writersNotice ?? "changed"}
          writers={props.writers ?? []}
        />
      ) : null}
      {phase === "progress" || phase === "failed" ? (
        <div className="flex flex-col gap-4">
          <StepProgressList data-testid="session-move-steps" steps={props.steps ?? []} />
          {props.stepsNote ? (
            <p className="text-small-body text-muted-foreground">{props.stepsNote}</p>
          ) : null}
        </div>
      ) : null}
    </>
  );
}

function MoveDialogFooter({
  props,
  primary,
  onClose,
}: {
  props: SessionMoveToComputerDialogViewProps;
  primary: ReturnType<typeof movePrimaryAction>;
  onClose: () => void;
}) {
  const { phase, pending = false } = props;
  return phase === "progress" ? (
    <DialogFooter className="min-h-editor-footer items-center gap-3" variant="ruled">
      <span className="min-w-0 flex-1 text-form-hint text-muted-foreground">
        {props.committed
          ? "The move is committed. It finishes on its own."
          : "You can close this. The move keeps going."}
      </span>
      {props.committed ? null : (
        <Button onClick={props.onCancelMove} type="button" variant="outline">
          Cancel move
        </Button>
      )}
    </DialogFooter>
  ) : (
    <EntityDialogFooter
      cancelDisabled={pending}
      cancelLabel={
        phase === "writers-changed" ? "Cancel move" : phase === "failed" ? "Close" : "Cancel"
      }
      isSaving={pending}
      onCancel={phase === "writers-changed" && props.onCancelMove ? props.onCancelMove : onClose}
      primaryDisabled={primary.blocked || pending}
      primaryLabel={primary.label}
      primaryTestId="session-move-submit"
      primaryType="submit"
    />
  );
}
