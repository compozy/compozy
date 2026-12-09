/**
 * Swarm-level control dialogs for S12 (US-025, US-016):
 * - `StopSwarmDialog`: neutral tone matching the neutral "Stop swarm" menu item,
 *   neutral icon well, verbatim `_uiux.md` §S12 copy.
 * - `FinishSwarmDialog`: destructive `ConfirmDialog` with full-width note wrapping
 *   and verbatim `_uiux.md` §S12 copy.
 * - `LimitsDialog`: `Dialog` stacked above mobile drawers (`z-[60]`), scrollable body
 *   for 390x844 viewports, disabled Save while errors exist, ported `NumberStepper`,
 *   and `@compozy/ui` `Switch`.
 */
import { CheckCircle2, SlidersHorizontal, Square } from "@compozy/ui/icons";

import {
  Button,
  ConfirmDialog,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Switch,
} from "@compozy/ui";

import { formatTokens } from "../fixtures/time";
import type { SwarmMember } from "../model";
import type { LimitsFormDraft, LimitsFormErrors } from "./hooks/use-controls-state";
import { NumberStepper } from "./number-stepper";
import { formatMemberCount } from "./roster-model";

const NEUTRAL_ICON_PLATE_CLASS =
  "[&_[data-slot=confirm-dialog-icon]]:bg-surface-2 [&_[data-slot=confirm-dialog-icon]]:text-muted-foreground";
const FULL_WIDTH_NOTE_CLASS = "[&_[data-slot=alert-description]]:[text-wrap:wrap]";

export interface StopSwarmDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onConfirm: () => void;
}

export function StopSwarmDialog({ open, onOpenChange, onConfirm }: StopSwarmDialogProps) {
  return (
    <ConfirmDialog
      cancelLabel="Cancel"
      className={NEUTRAL_ICON_PLATE_CLASS}
      confirmLabel="Stop swarm"
      contentProps={{ className: "z-[60]", "data-testid": "stop-swarm-dialog" }}
      description="Every member stops now. The swarm pauses. You can resume it."
      icon={Square}
      onConfirm={onConfirm}
      onOpenChange={onOpenChange}
      open={open}
      title="Stop the swarm?"
      tone="neutral"
    />
  );
}

export interface FinishSwarmDialogProps {
  open: boolean;
  members: readonly SwarmMember[];
  onOpenChange: (open: boolean) => void;
  onConfirm: () => void;
}

export function FinishSwarmDialog({
  open,
  members,
  onOpenChange,
  onConfirm,
}: FinishSwarmDialogProps) {
  const dirtyBranches: string[] = [];
  for (const member of members) {
    if (!member.retired && member.branch && member.branch.uncommitted > 0) {
      dirtyBranches.push(member.name);
    }
  }
  const note =
    dirtyBranches.length > 0
      ? `Uncommitted files will be kept in working copies for ${dirtyBranches.join(", ")}.`
      : undefined;

  return (
    <ConfirmDialog
      cancelLabel="Cancel"
      confirmLabel="Finish swarm"
      contentProps={{ className: "z-[60]", "data-testid": "finish-swarm-dialog" }}
      description="Every member is retired. Messages and captures stay readable. Work that is not landed stays in its working copy."
      icon={CheckCircle2}
      note={note}
      noteProps={{ className: FULL_WIDTH_NOTE_CLASS }}
      noteTone="neutral"
      onConfirm={onConfirm}
      onOpenChange={onOpenChange}
      open={open}
      title="Finish the swarm?"
      tone="destructive"
    />
  );
}

export interface LimitsDialogProps {
  open: boolean;
  liveMemberCount: number;
  currentUsageTokens: number;
  draft: LimitsFormDraft;
  errors: LimitsFormErrors;
  onDraftChange: (patch: Partial<LimitsFormDraft>) => void;
  onSubmit: () => void;
  onOpenChange: (open: boolean) => void;
}

export function LimitsDialog({
  open,
  liveMemberCount,
  currentUsageTokens,
  draft,
  errors,
  onDraftChange,
  onSubmit,
  onOpenChange,
}: LimitsDialogProps) {
  const hasErrors = Boolean(errors.liveMembers || errors.spendTokens);
  const belowUsage =
    draft.spendTokens !== null &&
    draft.spendTokens > 0 &&
    draft.spendTokens < currentUsageTokens;

  const spendHint = belowUsage
    ? `Below current usage (${formatTokens(currentUsageTokens)}). Saving pauses the swarm at once.`
    : `Leave empty for no spend limit. Currently ${formatTokens(currentUsageTokens)} tokens used.`;

  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent
        className="z-[60] max-h-[calc(100dvh-2rem)] sm:max-w-md"
        data-testid="swarm-limits-dialog"
        showCloseButton={false}
        unframed
      >
        <form
          className="flex max-h-[calc(100dvh-2rem)] min-h-0 flex-col overflow-hidden"
          onSubmit={event => {
            event.preventDefault();
            if (!hasErrors) onSubmit();
          }}
        >
          <DialogHeader className="shrink-0" variant="ruled">
            <div className="flex items-start gap-2.5">
              <span className="mt-0.5 grid size-6.5 shrink-0 place-items-center rounded-icon-well bg-surface-2 text-muted-foreground">
                <SlidersHorizontal aria-hidden="true" className="size-3.5" />
              </span>
              <div className="min-w-0 flex-1">
                <DialogTitle>Swarm limits</DialogTitle>
                <DialogDescription className="mt-0.5">
                  Bound how many live members can run and how many tokens the swarm can use.
                </DialogDescription>
              </div>
            </div>
          </DialogHeader>

          <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-5 py-4">
            <NumberStepper
              allowOutOfRangeDraft
              error={errors.liveMembers}
              hint={`Standing-by members count as live. Currently ${formatMemberCount(liveMemberCount)} live.`}
              label="Live members"
              largeStep={5}
              max={32}
              min={1}
              onValueChange={next => onDraftChange({ liveMembers: next })}
              step={1}
              testId="limits-live-members"
              unit="members"
              value={draft.liveMembers}
            />

            <NumberStepper
              allowOutOfRangeDraft
              error={errors.spendTokens}
              hint={spendHint}
              label="Spend limit"
              largeStep={1_000_000}
              max={50_000_000}
              min={100_000}
              onValueChange={next => onDraftChange({ spendTokens: next })}
              optionalLabel="Optional"
              placeholder="No limit"
              step={100_000}
              testId="limits-spend-tokens"
              unit="tokens"
              value={draft.spendTokens}
            />

            <div className="flex items-start justify-between gap-3 border-t border-line-soft pt-3.5">
              <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                <label
                  className="text-form-label font-medium text-fg-strong"
                  htmlFor="limits-helpers-switch"
                >
                  Allow helpers
                </label>
                <p className="m-0 text-form-hint leading-snug text-muted-foreground">
                  Members can add helpers for part of an assignment. Helpers count toward the
                  live-member limit.
                </p>
              </div>
              <Switch
                checked={draft.helpersEnabled}
                className="mt-0.5"
                data-testid="limits-helpers-switch"
                id="limits-helpers-switch"
                onCheckedChange={checked => onDraftChange({ helpersEnabled: checked })}
              />
            </div>
          </div>

          <DialogFooter className="shrink-0" variant="ruled">
            <Button onClick={() => onOpenChange(false)} type="button" variant="ghost">
              Cancel
            </Button>
            <Button
              data-testid="limits-save-button"
              disabled={hasErrors}
              type="submit"
              variant="primary"
            >
              Save limits
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
