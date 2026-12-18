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

const DELIVERY_OPTIONS = [
  { value: "check", label: "Quiet check" },
  { value: "report_always", label: "Always brief" },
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
  const [draft, setDraft] = useState<AgentScheduleDraft>(initialDraft);
  const [error, setError] = useState<string | null>(null);

  const handleSave = async () => {
    const validation = validateScheduleDraft(draft);
    if (validation) {
      setError(validation);
      return;
    }
    setError(null);
    try {
      await onSubmit(draft);
      onClose();
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : "Couldn't save this schedule.");
    }
  };

  return (
    <>
      <EntityDialogHeader
        icon={CalendarClock}
        onClose={onClose}
        title={mode === "edit" ? "Edit schedule" : "Add schedule"}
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
            <FieldLabel htmlFor="check-in-schedule-name">Name</FieldLabel>
          </FieldHeader>
          <Input
            disabled={readOnly || saving}
            id="check-in-schedule-name"
            onChange={event => setDraft(prev => ({ ...prev, name: event.target.value }))}
            placeholder="Morning calendar brief"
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
              <FieldLabel>Delivery</FieldLabel>
              <HelpTip label="About delivery modes">
                Quiet check speaks only when something needs you. Always brief posts a summary on
                every run.
              </HelpTip>
            </FieldHeader>
            <PillGroup
              aria-label="Delivery mode"
              items={DELIVERY_OPTIONS}
              onChange={value =>
                setDraft(prev => ({ ...prev, deliveryMode: value as "check" | "report_always" }))
              }
              size="sm"
              value={draft.deliveryMode}
            />
          </div>

          <div className="flex items-center gap-2.5 rounded-md bg-sunken px-3 py-2 text-small-body text-fg">
            <FieldHeader>
              <FieldLabel htmlFor="check-in-schedule-quiet">Respect quiet hours</FieldLabel>
              <HelpTip label="About quiet hours">
                Leave off for hard deadlines that must run even outside active hours or days.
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
            <FieldLabel htmlFor="check-in-schedule-prompt">What to look for (optional)</FieldLabel>
          </FieldHeader>
          <Textarea
            disabled={readOnly || saving}
            id="check-in-schedule-prompt"
            onChange={event => setDraft(prev => ({ ...prev, prompt: event.target.value }))}
            placeholder="Summarize today's calendar events and highlight conflicts."
            rows={2}
            value={draft.prompt}
          />
        </Field>
      </div>

      <EntityDialogFooter
        cancelLabel="Cancel"
        onCancel={onClose}
        onPrimary={() => void handleSave()}
        primaryDisabled={readOnly || saving}
        primaryLabel={saving ? "Saving…" : mode === "edit" ? "Save changes" : "Save schedule"}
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
