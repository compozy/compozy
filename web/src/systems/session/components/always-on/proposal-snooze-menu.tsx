import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
/**
 * Snooze action menu shared by in-chat `ShoulderTap` proposals and the Always-On Companion Panel.
 * Offers quick presets (`In 1 hour`, `Later today` hidden at/after 17:00 local, `Tomorrow 9:00`)
 * plus a custom `@compozy/ui` `DateTimePicker` dialog bounded to `(now, now + 90 days]`.
 */
import { CalendarClock, ChevronDown, Clock3 } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  DateTimePicker,
  Dialog,
  DialogContent,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  EntityDialogFooter,
  EntityDialogHeader,
  dialogShellClass,
} from "@compozy/ui";

import {
  buildProposalSnoozePresets,
  validateCustomSnoozeUntil,
} from "@/systems/agent/lib/proposal-snooze";

export interface ProposalSnoozeMenuProps {
  disabled?: boolean;
  /** Optional clock reference (primarily for deterministic testing at the 17:00 boundary). */
  now?: Date;
  onSnooze: (untilIso: string) => void;
  size?: "xs" | "sm";
  /** Accessible context appended to the trigger when several proposals sit side by side. */
  proposalTitle?: string;
  followUp?: boolean;
}

export function ProposalSnoozeMenu({
  disabled = false,
  now,
  onSnooze,
  size = "xs",
  proposalTitle,
  followUp = false,
}: ProposalSnoozeMenuProps) {
  const locale = useLocale();

  const [customOpen, setCustomOpen] = useState(false);
  const [customValue, setCustomValue] = useState<Date | null>(null);
  const [customError, setCustomError] = useState<string | null>(null);
  const [clockNow, setClockNow] = useState<Date>(() => now ?? new Date());

  const reference = now ?? clockNow;
  const presets = buildProposalSnoozePresets(reference, locale);
  const minDate = new Date(reference.getTime() + 60_000);

  const handleOpenCustom = () => {
    const freshNow = now ?? new Date();
    if (!now) setClockNow(freshNow);
    const defaultNext = new Date(freshNow.getTime() + 2 * 60 * 60 * 1000);
    setCustomValue(defaultNext);
    setCustomError(null);
    setCustomOpen(true);
  };

  const handleConfirmCustom = () => {
    const currentNow = now ?? new Date();
    const problem = validateCustomSnoozeUntil(customValue, currentNow, locale);
    if (problem) {
      setCustomError(problem);
      return;
    }
    if (!customValue) return;
    setCustomOpen(false);
    setCustomError(null);
    onSnooze(customValue.toISOString());
  };

  return (
    <>
      <DropdownMenu
        onOpenChange={open => {
          if (open && !now) setClockNow(new Date());
        }}
      >
        <DropdownMenuTrigger
          disabled={disabled}
          render={
            <Button
              aria-label={
                proposalTitle
                  ? m.session_background_snooze_proposal_title(
                      { proposal_title: proposalTitle },
                      { locale }
                    )
                  : m.session_background_snooze({}, { locale })
              }
              disabled={disabled}
              size={size}
              type="button"
              variant="secondary"
            />
          }
        >
          <Clock3 aria-hidden="true" className="size-3.5" />
          {m.session_background_snooze({}, { locale })}
          <ChevronDown aria-hidden="true" className="size-3" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          {presets.map(preset => (
            <DropdownMenuItem key={preset.id} onClick={() => onSnooze(preset.until.toISOString())}>
              {preset.label}
            </DropdownMenuItem>
          ))}
          <DropdownMenuSeparator />
          <DropdownMenuItem onClick={handleOpenCustom}>
            <CalendarClock aria-hidden="true" className="size-3.5" />
            {m.session_background_custom_time({}, { locale })}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>

      <Dialog onOpenChange={setCustomOpen} open={customOpen}>
        <DialogContent
          className={`grid-rows-[auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("sm")}`}
          showCloseButton={false}
          unframed
        >
          <EntityDialogHeader
            description={
              followUp
                ? proposalTitle
                : m.session_background_hide_this_proposal_from_needs_you_until_the({}, { locale })
            }
            icon={CalendarClock}
            onClose={() => setCustomOpen(false)}
            title={
              followUp
                ? m.session_background_follow_snooze({}, { locale })
                : m.session_background_snooze_proposal({}, { locale })
            }
          />
          <div className="flex flex-col gap-2 px-5 py-4">
            <DateTimePicker
              aria-invalid={Boolean(customError)}
              data-testid="proposal-snooze-datetime"
              min={minDate}
              onValueChange={next => {
                setCustomValue(next);
                if (customError) setCustomError(null);
              }}
              placeholder={m.session_background_pick_a_date_and_time({}, { locale })}
              presets={presets.map(preset => ({ label: preset.label, value: preset.until }))}
              value={customValue}
            />
            {customError ? (
              <p className="text-small-body text-destructive" role="alert">
                {customError}
              </p>
            ) : null}
          </div>
          <EntityDialogFooter
            cancelLabel={m.session_background_cancel({}, { locale })}
            onCancel={() => setCustomOpen(false)}
            onPrimary={handleConfirmCustom}
            primaryDisabled={disabled || !customValue}
            primaryLabel={m.session_background_snooze({}, { locale })}
          />
        </DialogContent>
      </Dialog>
    </>
  );
}
