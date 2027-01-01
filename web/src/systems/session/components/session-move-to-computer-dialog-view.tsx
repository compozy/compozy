import type { SessionMoveCapture } from "@compozy/client-core/transcript";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_moves";
import { useLocale } from "@compozy/i18n/react";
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
  const locale = useLocale();

  const names = warnings
    .map(warning => warning.path)
    .filter((path): path is string => Boolean(path));
  const label =
    names.length > 0
      ? names.join(", ")
      : m.session_moves_an_extra_workspace_directory({}, { locale });
  return (
    <Alert data-testid="session-move-permission-warning" role="status" variant="warning">
      <TriangleAlert aria-hidden="true" />
      <AlertDescription>
        {names.length > 1
          ? m.session_moves_the_extra_directories({}, { locale })
          : m.session_moves_the_extra_directory({}, { locale })}
        <span className="font-medium">{label}</span>{" "}
        {m.session_moves_cant_be_matched_on({}, { locale })} {targetName}
        {m.session_moves_they_wont_be_available_in_the_moved_session({}, { locale })}
      </AlertDescription>
    </Alert>
  );
}

function ChooseBody(
  props: SessionMoveToComputerDialogViewProps & { target: SessionMoveTargetRow | null }
) {
  const locale = useLocale();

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
              {m.session_moves_open_computers({}, { locale })}
            </Button>
          ) : undefined
        }
        data-testid="session-move-empty"
        description={m.session_moves_link_another_computer_to_continue_there({}, { locale })}
        fill={false}
        icon={MonitorUp}
        size="compact"
        title={m.session_moves_no_other_computer({}, { locale })}
      />
    );
  }
  const targetName = target?.name ?? m.session_moves_the_other_computer({}, { locale });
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
  const locale = useLocale();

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
          targetName={target?.name ?? m.session_moves_the_other_computer({}, { locale })}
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
  const locale = useLocale();

  return (
    <SessionMoveSection
      data-testid="session-move-what-moves"
      helpContent={
        <>
          {m.session_moves_moves_the_conversation_unpushed_commits_and_uncommitted_changes(
            {},
            { locale }
          )}{" "}
          {sourceName} {m.session_moves_becomes_read_only({}, { locale })}
        </>
      }
      helpLabel={m.session_moves_about_what_moves({}, { locale })}
      label={m.session_moves_what_moves({}, { locale })}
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
  const locale = useLocale();

  return (
    <SessionMoveSection
      helpContent={m.session_moves_these_stop_on_source_name_before_the_copy(
        { source_name: sourceName, target_name: targetName },
        { locale }
      )}
      helpLabel={m.session_moves_about_stopped_processes({}, { locale })}
      label={m.session_moves_stops_before_copy({}, { locale })}
    >
      {notice === "changed" ? (
        <Alert data-testid="session-move-writers-changed" role="status" variant="warning">
          <TriangleAlert aria-hidden="true" />
          <AlertDescription>
            {m.session_moves_the_running_processes_changed_review_them_again({}, { locale })}
          </AlertDescription>
        </Alert>
      ) : null}
      <SessionMoveWriterList writers={writers} />
    </SessionMoveSection>
  );
}

function movePrimaryAction(
  props: SessionMoveToComputerDialogViewProps,
  target: SessionMoveTargetRow | null,
  locale: Locale
) {
  const primary = { label: props.primaryLabel, submit: props.onSubmit };
  if (props.phase !== "choose") return { ...primary, blocked: false };

  const allRefused = props.targets.length > 0 && props.targets.every(row => row.refusal !== null);
  if (props.onRetryPreflight && (props.sessionRefusal || allRefused)) {
    return {
      label: m.session_moves_try_again({}, { locale }),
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
  const locale = useLocale();

  const { open, onOpenChange, phase, pending = false, error = null } = props;
  const target = props.targets.find(row => row.computerId === props.selectedId) ?? null;
  const running = phase === "progress";
  const handleOpenChange = (next: boolean) => {
    if (pending && !next) return;
    onOpenChange(next);
  };
  const primary = movePrimaryAction(props, target, locale);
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
          title={moveDialogTitle(phase, target?.name, locale)}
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

function moveDialogTitle(
  phase: SessionMoveDialogPhase,
  targetName: string | undefined,
  locale: Locale
) {
  const target = targetName ?? m.session_moves_the_other_computer({}, { locale });
  switch (phase) {
    case "progress":
      return m.session_moves_moving_to_target({ target }, { locale });
    case "failed":
      return m.session_moves_move_to_target_failed({ target }, { locale });
    default:
      return m.session_moves_continue_on_another_computer({}, { locale });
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
  const locale = useLocale();

  const { phase, pending = false } = props;
  return phase === "progress" ? (
    <DialogFooter className="min-h-editor-footer items-center gap-3" variant="ruled">
      <span className="min-w-0 flex-1 text-form-hint text-muted-foreground">
        {props.committed
          ? m.session_moves_the_move_is_committed_it_finishes_on_its({}, { locale })
          : m.session_moves_you_can_close_this_the_move_keeps_going({}, { locale })}
      </span>
      {props.committed ? null : (
        <Button onClick={props.onCancelMove} type="button" variant="outline">
          {m.session_moves_cancel_move({}, { locale })}
        </Button>
      )}
    </DialogFooter>
  ) : (
    <EntityDialogFooter
      cancelDisabled={pending}
      cancelLabel={
        phase === "writers-changed"
          ? m.session_moves_cancel_move({}, { locale })
          : phase === "failed"
            ? m.session_moves_close({}, { locale })
            : m.session_moves_cancel({}, { locale })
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
