import { CircleSlash, MonitorUp } from "@compozy/ui/icons";
import type { FormEvent, ReactNode } from "react";

import {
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

import {
  StepProgressList,
  type StepProgressItem,
} from "@/systems/computers/components/step-progress-list";

import type {
  SessionMoveCapture,
  SessionMoveComputer,
  SessionMoveNote,
  SessionMoveProfileChoice,
  SessionMoveTargetRow,
  SessionMoveWriter,
} from "../lib/session-move-view";
import {
  SessionMoveLedger,
  SessionMoveMessageField,
  SessionMoveNotes,
  SessionMoveRoute,
  SessionMoveSection,
  SessionMoveWriterList,
} from "./session-move-dialog-parts";
import { SessionMoveTargetList } from "./session-move-target-list";

/** `choose` picks a computer; `writers-changed` asks again (Q21); `progress` and `failed` run it. */
export type SessionMoveDialogPhase = "choose" | "writers-changed" | "progress" | "failed";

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
  /** The session's display title, in the footer. */
  title: string;
  source: SessionMoveComputer;
  phase: SessionMoveDialogPhase;
  targets: readonly SessionMoveTargetRow[];
  selectedId: string | null;
  onSelect: (computerId: string) => void;
  /** Preflight is still reading the computers: skeleton rows. */
  loading?: boolean;
  /** Replaces the list with one reason (`_dx.md` §Errors). */
  sessionRefusal?: SessionMoveRefusal | null;
  /** Shown with the empty state when no other computer is linked. */
  onOpenComputers?: () => void;
  profile?: SessionMoveProfileChoice | null;
  capture?: SessionMoveCapture | null;
  writers?: readonly SessionMoveWriter[];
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
      {[0, 1].map(index => (
        <Skeleton className="h-15 w-full rounded-lg" key={index} />
      ))}
    </div>
  );
}

function ProfileLine({ target, profile }: { target: string; profile: SessionMoveProfileChoice }) {
  return (
    <div className="flex items-center justify-between gap-4 text-small-body">
      <span className="text-muted-foreground">Profile on {target}</span>
      <Select onValueChange={value => profile.onChange(String(value))} value={profile.value}>
        <SelectTrigger aria-label={`Profile on ${target}`} className="w-44" size="sm">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {profile.options.map(option => (
            <SelectItem key={option} value={option}>
              {option}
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

function ChooseBody(props: SessionMoveToComputerDialogViewProps & { target: SessionMoveTargetRow | null }) {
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
  return (
    <>
      <SessionMoveSection label="Continue on">
        {loading ? (
          <TargetSkeleton />
        ) : (
          <SessionMoveTargetList
            disabled={props.pending}
            onSelect={props.onSelect}
            selectedId={props.selectedId}
            targets={targets}
          />
        )}
        {target && props.profile ? <ProfileLine profile={props.profile} target={target.name} /> : null}
      </SessionMoveSection>
      {props.capture ? (
        <SessionMoveSection data-testid="session-move-what-moves" label="What moves">
          <SessionMoveLedger capture={props.capture} />
        </SessionMoveSection>
      ) : null}
      {props.writers && props.writers.length > 0 ? (
        <SessionMoveSection label="These stop before the copy">
          <SessionMoveWriterList writers={props.writers} />
        </SessionMoveSection>
      ) : null}
      <SessionMoveNotes
        notes={props.notes ?? []}
        sourceName={props.source.name}
        targetName={targetName}
      />
      {props.releaseBlock}
      {props.onMessageChange ? (
        <SessionMoveMessageField
          disabled={props.pending}
          onChange={props.onMessageChange}
          value={props.message ?? ""}
        />
      ) : null}
    </>
  );
}

/**
 * The Continue on another computer dialog: from → to, the computers with their status, what
 * moves, what stops, the notes that apply, and the confirm that names the target. The same frame
 * then shows the steps while the move runs, and what was restored when it fails.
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
  const description =
    phase === "choose"
      ? "The session moves with its conversation and its code, including commits you have not pushed and uncommitted changes. This copy becomes read-only."
      : undefined;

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
          description={description}
          eyebrow="Operate · Session"
          icon={MonitorUp}
          onClose={pending ? undefined : () => handleOpenChange(false)}
          title={
            phase === "progress"
              ? `Moving to ${target?.name ?? "the other computer"}`
              : phase === "failed"
                ? `Move to ${target?.name ?? "the other computer"} failed`
                : "Continue on another computer"
          }
        />
        <form className="contents" onSubmit={handleSubmit}>
          <EntityDialogBody className="flex flex-col gap-6 pb-6">
            <SessionMoveRoute source={props.source} target={target} />
            {phase === "choose" ? <ChooseBody {...props} target={target} /> : null}
            {phase === "writers-changed" ? (
              <SessionMoveSection label="The running processes changed">
                <p className="text-small-body text-muted-foreground">
                  These stop before the copy. Review them, then continue.
                </p>
                <SessionMoveWriterList writers={props.writers ?? []} />
              </SessionMoveSection>
            ) : null}
            {phase === "progress" || phase === "failed" ? (
              <div className="flex flex-col gap-4">
                <StepProgressList data-testid="session-move-steps" steps={props.steps ?? []} />
                {props.stepsNote ? (
                  <p className="text-small-body text-muted-foreground">{props.stepsNote}</p>
                ) : null}
              </div>
            ) : null}
            {error ? (
              <p className="text-small-body text-destructive" role="alert">
                {error}
              </p>
            ) : null}
          </EntityDialogBody>
          {running ? (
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
              hint={<b className="font-medium text-fg">{props.title}</b>}
              isSaving={pending}
              onCancel={
                phase === "writers-changed" && props.onCancelMove
                  ? props.onCancelMove
                  : () => handleOpenChange(false)
              }
              primaryDisabled={blocked || pending}
              primaryLabel={props.primaryLabel}
              primaryTestId="session-move-submit"
              primaryType="submit"
            />
          )}
        </form>
      </DialogContent>
    </Dialog>
  );
}
