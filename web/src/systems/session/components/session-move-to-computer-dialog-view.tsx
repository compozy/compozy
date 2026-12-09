import { ArrowRight, CircleSlash, MonitorUp, TriangleAlert } from "@compozy/ui/icons";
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
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Skeleton,
} from "@compozy/ui";

import { ComputerPlatformIcon } from "@/systems/computers/components/computer-platform-icon";
import {
  StepProgressList,
  type StepProgressItem,
} from "@/systems/computers/components/step-progress-list";

import {
  type SessionMoveCapture,
  type SessionMoveComputer,
  type SessionMoveNote,
  type SessionMoveProfileChoice,
  type SessionMoveTargetRow,
  type SessionMoveWriter,
  type SessionMoveDialogPhase,
  type SessionMoveWritersNotice,
  sessionMoveProfileName,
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
import { SessionMoveTargetPicker } from "./session-move-target-picker";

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
  /** Replaces the list with one reason (`_dx.md` §Errors). */
  sessionRefusal?: SessionMoveRefusal | null;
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

function TargetSkeleton() {
  return (
    <div aria-busy="true" className="grid gap-2" data-testid="session-move-targets-loading">
      <Skeleton className="h-input w-full rounded-md" />
      <Skeleton className="h-4 w-48 rounded-sm" />
    </div>
  );
}

function ProfileRow({ target, profile }: { target: string; profile: SessionMoveProfileChoice }) {
  return (
    <div className="flex items-center justify-between gap-4 text-small-body">
      <span className="text-muted-foreground">Profile on {target}</span>
      <Select onValueChange={value => profile.onChange(String(value))} value={profile.value}>
        <SelectTrigger aria-label={`Profile on ${target}`} className="w-36" size="sm">
          <SelectValue>{sessionMoveProfileName(profile)}</SelectValue>
        </SelectTrigger>
        <SelectContent>
          {profile.options.map(option => (
            <SelectItem key={option.id} value={option.id}>
              {option.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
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

function DestinationHero(
  props: SessionMoveToComputerDialogViewProps & { target: SessionMoveTargetRow | null }
) {
  const { source, target, targets, loading, pending } = props;
  const unavailableCount = targets.filter(row => row.refusal !== null).length;
  return (
    <div className="flex flex-col gap-3" data-testid="session-move-destination">
      {loading ? (
        <TargetSkeleton />
      ) : (
        <div className="flex flex-col gap-2">
          <div
            className="grid grid-cols-[auto_auto_minmax(0,1fr)] items-center gap-2.5"
            data-testid="session-move-route"
          >
            <span className="inline-flex h-input max-w-36 items-center gap-1.5 rounded-md border border-line-soft bg-sunken px-2.5 text-small-body text-muted-foreground">
              <ComputerPlatformIcon
                className="size-3.5 shrink-0"
                iconKind={source.iconKind}
                platform={source.platform}
                size="sm"
                tone="muted"
              />
              <span className="truncate">{source.name}</span>
            </span>
            <ArrowRight aria-label="to" className="size-3.5 shrink-0 text-faint" />
            <SessionMoveTargetPicker
              defaultOpen={props.defaultPickerOpen}
              defaultUnavailableOpen={props.defaultUnavailableOpen}
              disabled={pending}
              onSelect={props.onSelect}
              selectedId={props.selectedId}
              targets={targets}
            />
          </div>
          {target ? (
            <div className="flex items-center justify-between gap-3 px-0.5 text-meta">
              <span className="min-w-0 truncate font-mono text-mono-id text-subtle">
                {target.projectPath ?? "No project yet · clones from origin"}
              </span>
              {unavailableCount > 0 ? (
                <span className="shrink-0 text-micro text-faint tabular-nums">
                  {unavailableCount} unavailable
                </span>
              ) : null}
            </div>
          ) : null}
        </div>
      )}
      {target && props.profile ? <ProfileRow profile={props.profile} target={target.name} /> : null}
    </div>
  );
}

function ChooseBody(
  props: SessionMoveToComputerDialogViewProps & { target: SessionMoveTargetRow | null }
) {
  const { target, targets, loading, sessionRefusal, onOpenComputers } = props;
  if (sessionRefusal) return <RefusalBody refusal={sessionRefusal} />;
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
      <DestinationHero {...props} />

      {props.releaseBlock}

      {target ? (
        <SessionMoveHeadsUp notes={notes} sourceName={props.source.name} targetName={targetName} />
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
  const hasIgnoredNote = notes.some(note => note.kind === "ignored-not-copied");
  return (
    <SessionMoveSection
      data-testid="session-move-what-moves"
      helpContent={
        <>
          Moves the conversation, unpushed commits, and uncommitted changes. This copy on{" "}
          {sourceName} becomes read-only.
          {hasIgnoredNote ? " Ignored files such as .env are not copied." : ""}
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
  const blocked =
    phase === "choose" &&
    (props.sessionRefusal != null || target === null || target.refusal !== null);
  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (blocked || pending) return;
    props.onSubmit();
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
            blocked={blocked}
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
  blocked,
  onClose,
}: {
  props: SessionMoveToComputerDialogViewProps;
  blocked: boolean;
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
      primaryDisabled={blocked || pending}
      primaryLabel={props.primaryLabel}
      primaryTestId="session-move-submit"
      primaryType="submit"
    />
  );
}
