import { session_dialogs_use_workspace_root } from "@compozy/i18n/messages/session_dialogs";
import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import { FolderGit2Icon, FolderXIcon, Hourglass } from "@compozy/ui/icons";

import { useState } from "react";
import { Button, cn, ConfirmDialog } from "@compozy/ui";
import type { ComputerId } from "@/lib/computer-scope";
import { useChangeSessionWorktree } from "../hooks/use-change-session-worktree";

import {
  toWorktreeDisplayState,
  WorktreeStateChip,
  worktreeStateLabel,
  type WorktreeChipState,
  type WorktreePayload,
} from "@/systems/workspace";

export interface SessionWorktreeRecovery {
  sessionId: string;
  workspaceId: string;
  computerId: ComputerId;
  name?: string;
}

interface SessionWorktreeBindingChipProps {
  recovery?: SessionWorktreeRecovery;
  /** The bound worktree record, or undefined when the binding no longer resolves. */
  worktree: WorktreePayload | undefined;
  /** The bound id, used when the record itself is gone. */
  worktreeId: string;
  onOpenContext?: () => void;
  onResolve?: () => void;
  /**
   * The session head form: a short `Worktree {state}` warning. A ready binding
   * renders nothing, because the work menu and Session details carry its name.
   */
  compact?: boolean;
}

const CHIP_CLASS =
  "inline-flex h-6 items-center gap-1.5 whitespace-nowrap rounded-pill bg-surface-2 px-2.5 text-badge font-medium text-muted-foreground [&_svg]:size-3 [&_svg]:text-subtle hover:bg-selected hover:text-fg";

const COMPACT_SIGNAL = {
  pending: { label: m.session_work_binding_pending, icon: Hourglass, tone: "text-warning" },
  missing: { label: m.session_work_binding_missing, icon: FolderXIcon, tone: "text-warning" },
  error: { label: m.session_work_binding_error, icon: FolderXIcon, tone: "text-destructive" },
  failed: { label: m.session_work_binding_failed, icon: FolderXIcon, tone: "text-destructive" },
  discovered: {
    label: m.session_work_binding_discovered,
    icon: FolderGit2Icon,
    tone: "text-muted-foreground",
  },
} satisfies Record<
  WorktreeChipState,
  { label: typeof m.session_work_binding_pending; icon: typeof FolderGit2Icon; tone: string }
>;

interface CompactBindingChipProps {
  name: string;
  state: WorktreeChipState;
  onOpenContext?: () => void;
  onResolve?: () => void;
}

/**
 * Keeps a worktree warning visible in a narrow head. A missing worktree opens
 * the resolution; every other warning opens the worktree context to recover.
 */
function CompactSessionWorktreeBindingChip({
  name,
  state,
  onOpenContext,
  onResolve,
}: CompactBindingChipProps) {
  const locale = useLocale();

  const signal = COMPACT_SIGNAL[state];
  const missing = state === "missing";
  const Icon = signal.icon;
  return (
    <Button
      aria-label={
        missing
          ? name
            ? m.session_work_worktree_name_is_missing_resolve({ name }, { locale })
            : m.session_work_binding_missing({}, { locale })
          : m.session_work_worktree_name_is_state_open_its_context(
              { name, state: worktreeStateLabel(state, locale) },
              { locale }
            )
      }
      className={cn("h-6.5 shrink-0 gap-1.5 rounded-md px-2 text-eyebrow", signal.tone)}
      data-compact="true"
      data-slot="session-worktree-binding-chip"
      data-state={state}
      onClick={missing ? onResolve : onOpenContext}
      size="sm"
      title={name}
      type="button"
      variant="quiet"
    >
      <Icon aria-hidden="true" className="size-3.5" />
      {signal.label({}, { locale })}
    </Button>
  );
}

/**
 * States which worktree a session is bound to, in the session header.
 *
 * An unbound session renders nothing — absence is the signal, and a "workspace
 * root" placeholder would add noise to every session that never used a worktree.
 * The exit control deliberately has no mount point here.
 */
export function SessionWorktreeBindingChip({
  worktree,
  worktreeId,
  onOpenContext,
  onResolve,
  compact = false,
  recovery,
}: SessionWorktreeBindingChipProps) {
  if (worktreeId.trim() === "") return null;

  if (recovery) {
    return (
      <RecoverBinding
        key={JSON.stringify([
          recovery.computerId,
          recovery.workspaceId,
          recovery.sessionId,
          worktreeId,
        ])}
        recovery={recovery}
        worktreeId={worktreeId}
        compact={compact}
      />
    );
  }
  const name = worktree?.name ?? worktreeId;
  // No record for a bound id means the row is gone, which is the missing state.
  const state = worktree ? toWorktreeDisplayState(worktree) : "missing";
  if (compact) {
    if (state === "ready") return null;
    return (
      <CompactSessionWorktreeBindingChip
        name={name}
        onOpenContext={onOpenContext}
        onResolve={onResolve}
        state={state}
      />
    );
  }

  return (
    <BindingDetails name={name} state={state} onResolve={onResolve} onOpenContext={onOpenContext} />
  );
}

function RecoverBinding({
  recovery,
  worktreeId,
  compact,
}: {
  recovery: SessionWorktreeRecovery;
  worktreeId: string;
  compact: boolean;
}) {
  const [open, setOpen] = useState(false);
  const change = useChangeSessionWorktree(
    recovery.workspaceId,
    recovery.sessionId,
    recovery.computerId
  );
  return (
    <RecoverBindingView
      compact={compact}
      name={recovery.name?.trim() || ""}
      open={open}
      isPending={change.isPending}
      onOpenChange={setOpen}
      onConfirm={() =>
        change.mutate(
          { worktree: "", expectedWorktreeId: worktreeId },
          { onSuccess: () => setOpen(false) }
        )
      }
    />
  );
}

export function RecoverBindingView({
  compact,
  name,
  open,
  isPending,
  onOpenChange,
  onConfirm,
}: {
  compact: boolean;
  name: string;
  open: boolean;
  isPending: boolean;
  onOpenChange(open: boolean): void;
  onConfirm(): void;
}) {
  const locale = useLocale();
  const Chip = compact ? CompactSessionWorktreeBindingChip : BindingDetails;
  return (
    <>
      <Chip name={name} state="missing" onResolve={() => onOpenChange(true)} />
      {open && (
        <ConfirmDialog
          open
          title={m.session_work_binding_missing({}, { locale })}
          description={
            name
              ? m.session_work_return_to_project({ name }, { locale })
              : m.session_work_return_to_project_unnamed({}, { locale })
          }
          confirmLabel={session_dialogs_use_workspace_root({}, { locale })}
          cancelLabel={m.session_work_cancel({}, { locale })}
          isPending={isPending}
          onOpenChange={onOpenChange}
          onConfirm={onConfirm}
        />
      )}
    </>
  );
}

function BindingDetails({
  name,
  state,
  onResolve,
  onOpenContext,
}: Omit<CompactBindingChipProps, "state"> & { state: WorktreeChipState | "ready" }) {
  const locale = useLocale();

  const missing = state === "missing";
  return (
    <span
      className="inline-flex items-center gap-1.5"
      data-slot="session-worktree-binding-chip"
      data-state={missing ? "missing" : state === "ready" ? "bound" : state}
    >
      <Button
        aria-label={
          missing
            ? name
              ? m.session_work_worktree_name_is_missing_resolve({ name }, { locale })
              : m.session_work_binding_missing({}, { locale })
            : m.session_work_worktree_name_open_its_context({ name }, { locale })
        }
        className={cn(
          CHIP_CLASS,
          missing && "border border-dashed border-line-strong text-warning [&_svg]:text-warning"
        )}
        onClick={missing ? onResolve : onOpenContext}
        size="sm"
        type="button"
        variant="secondary"
      >
        {missing ? <FolderXIcon aria-hidden="true" /> : <FolderGit2Icon aria-hidden="true" />}
        {name || m.session_work_worktree({}, { locale })}
        {missing ? (
          <span className="text-subtle" data-slot="binding-missing-suffix">
            {m.session_work_missing({}, { locale })}
          </span>
        ) : null}
      </Button>
      {!missing && state !== "ready" ? <WorktreeStateChip state={state} /> : null}
      {missing && onResolve ? (
        <Button onClick={onResolve} size="sm" type="button" variant="secondary">
          {m.session_work_resolve({}, { locale })}
        </Button>
      ) : null}
    </span>
  );
}
