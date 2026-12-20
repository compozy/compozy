import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/**
 * Add / Edit Scheduled Responsibility modal (`S5`) composing `@compozy/ui` `SchedulePicker`,
 * `DateTimePicker` (via `SchedulePicker` `showExpiresAt`), `TimePicker`, `ActiveDaysPicker`,
 * delivery mode, quiet-hours override, and `required_reads` rules.
 */
import { CalendarClock, CircleAlert } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Alert,
  AlertDescription,
  Dialog,
  DialogContent,
  EntityDialogFooter,
  EntityDialogHeader,
  Field,
  FieldHeader,
  FieldLabel,
  HelpTip,
  Input,
  PillGroup,
  SchedulePicker,
  Switch,
  Textarea,
  dialogShellClass,
} from "@compozy/ui";

import type { AgentToolChoice } from "../../adapters/agent-heartbeat-api";
import { validateScheduleDraft, type AgentScheduleDraft } from "../../lib/agent-schedule-draft";
import { ScheduleRequiredReadsList } from "./check-in-schedule-required-reads";

const DELIVERY_OPTIONS = (locale: Locale) => [
  {
    value: "check",
    get label() {
      return m.agent_editors_quiet_check({}, { locale });
    },
  },
  {
    value: "report_always",
    get label() {
      return m.agent_editors_always_brief({}, { locale });
    },
  },
];

export interface CheckInScheduleModalProps {
  open: boolean;
  mode: "create" | "edit";
  initialDraft: AgentScheduleDraft;
  readTools: readonly AgentToolChoice[];
  readOnly: boolean;
  saving: boolean;
  onOpenChange: (open: boolean) => void;
  onSubmit: (draft: AgentScheduleDraft) => Promise<void>;
}

function ScheduleModalBody({
  mode,
  initialDraft,
  readTools,
  readOnly,
  saving,
  onClose,
  onSubmit,
}: Omit<CheckInScheduleModalProps, "open" | "onOpenChange"> & { onClose: () => void }) {
  const locale = useLocale();

  const [draft, setDraft] = useState<AgentScheduleDraft>(initialDraft);
  const [error, setError] = useState<string | null>(null);

  const handleSave = async () => {
    const validation = validateScheduleDraft(draft, locale);
    if (validation) {
      setError(validation);
      return;
    }
    setError(null);
    try {
      await onSubmit(draft);
      onClose();
    } catch (caught) {
      setError(
        caught instanceof Error
          ? caught.message
          : m.agent_editors_couldnt_save_this_schedule({}, { locale })
      );
    }
  };

  return (
    <>
      <EntityDialogHeader
        icon={CalendarClock}
        onClose={onClose}
        title={
          mode === "edit"
            ? m.agent_editors_edit_schedule({}, { locale })
            : m.agent_editors_add_schedule({}, { locale })
        }
      />

      <div className="flex min-h-0 flex-col gap-5 overflow-y-auto px-6 py-5">
        {error ? (
          <Alert data-testid="schedule-modal-error" variant="destructive">
            <CircleAlert aria-hidden="true" className="size-4" />
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        ) : null}

        <Field>
          <FieldHeader>
            <FieldLabel htmlFor="check-in-schedule-name">
              {m.agent_editors_name({}, { locale })}
            </FieldLabel>
          </FieldHeader>
          <Input
            disabled={readOnly || saving}
            id="check-in-schedule-name"
            onChange={event => setDraft(prev => ({ ...prev, name: event.target.value }))}
            placeholder={m.agent_editors_morning_calendar_brief({}, { locale })}
            value={draft.name}
          />
        </Field>

        <SchedulePicker
          disabled={readOnly || saving}
          onChange={schedule => setDraft(prev => ({ ...prev, schedule }))}
          showExpiresAt
          testId="check-in-schedule-picker"
          value={draft.schedule}
        />

        <div className="flex flex-wrap items-center justify-between gap-3 border-t border-line-soft pt-4">
          <div className="flex flex-col gap-1.5">
            <FieldHeader>
              <FieldLabel>{m.agent_editors_delivery({}, { locale })}</FieldLabel>
              <HelpTip label={m.agent_editors_about_delivery_modes({}, { locale })}>
                {m.agent_editors_quiet_check_speaks_only_when_something_needs_you({}, { locale })}
              </HelpTip>
            </FieldHeader>
            <PillGroup
              aria-label={m.agent_editors_delivery_mode({}, { locale })}
              items={DELIVERY_OPTIONS(locale)}
              onChange={value =>
                setDraft(prev => ({ ...prev, deliveryMode: value as "check" | "report_always" }))
              }
              size="sm"
              value={draft.deliveryMode}
            />
          </div>

          <div className="flex items-center gap-2.5 rounded-md bg-sunken px-3 py-2 text-small-body text-fg">
            <FieldHeader>
              <FieldLabel htmlFor="check-in-schedule-quiet">
                {m.agent_editors_respect_quiet_hours({}, { locale })}
              </FieldLabel>
              <HelpTip label={m.agent_editors_about_quiet_hours({}, { locale })}>
                {m.agent_editors_leave_off_for_hard_deadlines_that_must_run({}, { locale })}
              </HelpTip>
            </FieldHeader>
            <Switch
              checked={draft.respectQuietWindow}
              disabled={readOnly || saving}
              id="check-in-schedule-quiet"
              onCheckedChange={respectQuietWindow =>
                setDraft(prev => ({ ...prev, respectQuietWindow }))
              }
              size="sm"
            />
          </div>
        </div>

        <ScheduleRequiredReadsList
          disabled={readOnly || saving}
          onChange={requiredReads => setDraft(prev => ({ ...prev, requiredReads }))}
          readTools={readTools}
          reads={draft.requiredReads}
        />

        <Field>
          <FieldHeader>
            <FieldLabel htmlFor="check-in-schedule-prompt">
              {m.agent_editors_what_to_look_for_optional({}, { locale })}
            </FieldLabel>
          </FieldHeader>
          <Textarea
            disabled={readOnly || saving}
            id="check-in-schedule-prompt"
            onChange={event => setDraft(prev => ({ ...prev, prompt: event.target.value }))}
            placeholder={m.agent_editors_summarize_todays_calendar_events_and_highlight_conflicts(
              {},
              { locale }
            )}
            rows={2}
            value={draft.prompt}
          />
        </Field>
      </div>

      <EntityDialogFooter
        cancelLabel={m.agent_editors_cancel({}, { locale })}
        onCancel={onClose}
        onPrimary={() => void handleSave()}
        primaryDisabled={readOnly || saving}
        primaryLabel={
          saving
            ? m.agent_editors_saving({}, { locale })
            : mode === "edit"
              ? m.agent_editors_save_changes({}, { locale })
              : m.agent_editors_save_schedule({}, { locale })
        }
      />
    </>
  );
}

export function CheckInScheduleModal(props: CheckInScheduleModalProps) {
  const modalKey = `${props.mode}:${props.initialDraft.name}:${props.open ? "open" : "closed"}`;
  return (
    <Dialog onOpenChange={props.onOpenChange} open={props.open}>
      <DialogContent
        className={`grid-rows-[auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("lg", { fill: true })}`}
        data-testid="check-in-schedule-modal"
        showCloseButton={false}
        unframed
      >
        <ScheduleModalBody
          key={modalKey}
          initialDraft={props.initialDraft}
          mode={props.mode}
          onClose={() => props.onOpenChange(false)}
          onSubmit={props.onSubmit}
          readOnly={props.readOnly}
          readTools={props.readTools}
          saving={props.saving}
        />
      </DialogContent>
    </Dialog>
  );
}
