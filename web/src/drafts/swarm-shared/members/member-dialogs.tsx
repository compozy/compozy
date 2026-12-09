/**
 * Member action dialogs for S9 and S12:
 * - `ChangeModelDialog` with the real `RuntimeSelector` (US-015); Save stays disabled
 *   while the selection matches the member's current model/provider/effort.
 * - `StopTurnDialog` using `ConfirmDialog` with verbatim `_uiux.md` §S12 copy and a neutral icon plate.
 * - `RetireMemberDialog` using `ConfirmDialog` with verbatim `_uiux.md` §S12 copy and mono branch name.
 */
import { Cpu, Square, UserCheck } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  ConfirmDialog,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@compozy/ui";

import { RuntimeSelector } from "@/systems/runtime/components/runtime-selector/runtime-selector";
import type { RuntimeSelectorValue } from "@/systems/runtime/components/runtime-selector/types";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import type { SwarmMember } from "../model";
import {
  runtimeValueForMember,
  SWARM_RUNTIME_MODELS,
  SWARM_RUNTIME_PROVIDERS,
} from "./member-presets";
import { formatHelperCount } from "./roster-model";

const NEUTRAL_ICON_PLATE_CLASS =
  "[&_[data-slot=confirm-dialog-icon]]:bg-surface-2 [&_[data-slot=confirm-dialog-icon]]:text-muted-foreground";
const FULL_WIDTH_NOTE_CLASS = "[&_[data-slot=alert-description]]:[text-wrap:wrap]";

export interface ChangeModelDialogProps {
  member: SwarmMember | null;
  initialSelection?: RuntimeSelectorValue;
  onOpenChange: (open: boolean) => void;
  onSave: (memberName: string, nextValue: RuntimeSelectorValue) => void;
}

function ChangeModelForm({
  member,
  initialSelection,
  onCancel,
  onSave,
}: {
  member: SwarmMember;
  initialSelection?: RuntimeSelectorValue;
  onCancel: () => void;
  onSave: (memberName: string, nextValue: RuntimeSelectorValue) => void;
}) {
  const currentValue = runtimeValueForMember(member);
  const [value, setValue] = useState<RuntimeSelectorValue>(() => initialSelection ?? currentValue);
  const isUnchanged =
    value.provider === currentValue.provider &&
    value.model === currentValue.model &&
    value.reasoning_effort === currentValue.reasoning_effort;

  return (
    <form
      className="flex max-h-[calc(100dvh-2rem)] min-h-0 flex-col overflow-hidden"
      onSubmit={event => {
        event.preventDefault();
        if (!isUnchanged) onSave(member.name, value);
      }}
    >
      <DialogHeader className="shrink-0" variant="ruled">
        <div className="flex items-center gap-2.5">
          <AgentAvatar
            appearance={{ avatar: "generated", seed: member.name }}
            label={member.name}
            quietIdle
            size={28}
            state="idle"
            still
          />
          <div className="min-w-0 flex-1">
            <DialogTitle>Change model for {member.name}</DialogTitle>
            <DialogDescription className="mt-0.5">
              Applies from {member.name}&apos;s next turn. The change is recorded in Messages.
            </DialogDescription>
          </div>
        </div>
      </DialogHeader>

      <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-5 py-4">
        {member.rateLimited ? (
          <p className="m-0 rounded-md border border-line bg-surface-2 px-3 py-2 text-meta leading-snug text-muted-foreground">
            {member.name} is rate limited on {member.provider}. Switching to another provider lets
            the next wake run.
          </p>
        ) : null}

        <div className="flex flex-col gap-1.5">
          <span
            className="text-form-label font-medium text-fg-strong"
            id="swarm-change-model-label"
          >
            Provider, model, and effort
          </span>
          <RuntimeSelector
            ariaLabelledby="swarm-change-model-label"
            className="w-full"
            models={SWARM_RUNTIME_MODELS}
            onChange={setValue}
            providers={SWARM_RUNTIME_PROVIDERS}
            triggerTestId="change-model-runtime-selector"
            value={value}
            variant="default"
          />
          <p className="m-0 text-form-hint text-muted-foreground">
            Current: {member.model} ({member.effort})
          </p>
        </div>
      </div>

      <DialogFooter className="shrink-0" variant="ruled">
        <Button onClick={onCancel} type="button" variant="ghost">
          Cancel
        </Button>
        <Button
          data-testid="change-model-save"
          disabled={isUnchanged}
          type="submit"
          variant="primary"
        >
          <Cpu aria-hidden="true" className="size-3.5" />
          Save model
        </Button>
      </DialogFooter>
    </form>
  );
}

export function ChangeModelDialog({
  member,
  initialSelection,
  onOpenChange,
  onSave,
}: ChangeModelDialogProps) {
  return (
    <Dialog onOpenChange={onOpenChange} open={member !== null}>
      <DialogContent
        className="z-[60] max-h-[calc(100dvh-2rem)] sm:max-w-md"
        data-testid="change-model-dialog"
        showCloseButton={false}
        unframed
      >
        {member ? (
          <ChangeModelForm
            initialSelection={initialSelection}
            key={member.id}
            member={member}
            onCancel={() => onOpenChange(false)}
            onSave={onSave}
          />
        ) : null}
      </DialogContent>
    </Dialog>
  );
}

export interface StopTurnDialogProps {
  member: SwarmMember | null;
  onOpenChange: (open: boolean) => void;
  onConfirm: (memberName: string) => void;
}

export function StopTurnDialog({
  member,
  onOpenChange,
  onConfirm,
}: StopTurnDialogProps) {
  return (
    <ConfirmDialog
      cancelLabel="Cancel"
      className={NEUTRAL_ICON_PLATE_CLASS}
      confirmLabel="Stop turn"
      contentProps={{ className: "z-[60]", "data-testid": "stop-turn-dialog" }}
      description={
        member
          ? `${member.name} stops what it is doing and stands by. It stays in the swarm.`
          : ""
      }
      icon={Square}
      onConfirm={() => {
        if (member) onConfirm(member.name);
      }}
      onOpenChange={onOpenChange}
      open={member !== null}
      title={member ? `Stop ${member.name}'s turn?` : ""}
      tone="neutral"
    />
  );
}

export interface RetireMemberDialogProps {
  member: SwarmMember | null;
  liveHelpers: readonly SwarmMember[];
  onOpenChange: (open: boolean) => void;
  onConfirm: (memberName: string) => void;
}

export function RetireMemberDialog({
  member,
  liveHelpers,
  onOpenChange,
  onConfirm,
}: RetireMemberDialogProps) {
  const hasUnlanded = Boolean(
    member?.branch && (member.branch.ahead > 0 || member.branch.uncommitted > 0)
  );
  const note =
    hasUnlanded || liveHelpers.length > 0 ? (
      <>
        {hasUnlanded && member?.branch ? (
          <>
            Unlanded work stays in{" "}
            <span className="font-mono text-fg">{member.branch.name}</span>.
          </>
        ) : null}
        {hasUnlanded && liveHelpers.length > 0 ? " " : null}
        {liveHelpers.length > 0
          ? `Its ${formatHelperCount(liveHelpers.length)} (${liveHelpers.map(h => h.name).join(", ")}) will also be retired.`
          : null}
      </>
    ) : undefined;

  return (
    <ConfirmDialog
      cancelLabel="Cancel"
      confirmLabel="Retire"
      contentProps={{ className: "z-[60]", "data-testid": "retire-member-dialog" }}
      description={
        member
          ? `${member.name} stops and leaves the swarm. Its session stays in your history and its name stays taken.`
          : ""
      }
      icon={UserCheck}
      note={note}
      noteProps={{ className: FULL_WIDTH_NOTE_CLASS }}
      noteTone="neutral"
      onConfirm={() => {
        if (member) onConfirm(member.name);
      }}
      onOpenChange={onOpenChange}
      open={member !== null}
      title={member ? `Retire ${member.name}?` : ""}
      tone="destructive"
    />
  );
}
