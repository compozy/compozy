/**
 * Add / Edit Scheduled Responsibility modal (`S5`) composing `@compozy/ui` `SchedulePicker`,
 * `DateTimePicker` (via `SchedulePicker` `showExpiresAt`), `TimePicker`, `ActiveDaysPicker`,
 * delivery mode, quiet-hours override, and `required_reads` rules.
 */
import { CalendarClock, CircleAlert, Plus, Trash2 } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Alert,
  AlertDescription,
  Button,
  Dialog,
  DialogContent,
  Disclosure,
  EntityDialogFooter,
  EntityDialogHeader,
  Field,
  FieldHeader,
  FieldLabel,
  HelpTip,
  Input,
  PillGroup,
  SchedulePicker,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Switch,
  Textarea,
  dialogShellClass,
} from "@compozy/ui";

import type { AgentToolChoice } from "../../adapters/agent-heartbeat-api";
import { validateScheduleDraft, type AgentScheduleDraft } from "../../lib/agent-schedule-draft";
import type { RequiredReadSpec } from "../../types";

const DELIVERY_OPTIONS = [
  { value: "check", label: "Quiet check" },
  { value: "report_always", label: "Always brief" },
];

const CUSTOM_TOOL_VALUE = "__custom__";

function nextReadId(reads: readonly RequiredReadSpec[]): string {
  const used = new Set(reads.map(item => item.id));
  for (let idx = 1; idx <= reads.length + 1; idx += 1) {
    const candidate = `read-${idx}`;
    if (!used.has(candidate)) return candidate;
  }
  return `read-${reads.length + 1}`;
}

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

function ScheduleRequiredReadsList({
  reads,
  readTools,
  disabled,
  onChange,
}: {
  reads: readonly RequiredReadSpec[];
  readTools: readonly AgentToolChoice[];
  disabled: boolean;
  onChange: (next: RequiredReadSpec[]) => void;
}) {
  const updateRead = (index: number, patch: Partial<RequiredReadSpec>) => {
    onChange(reads.map((item, at) => (at === index ? { ...item, ...patch } : item)));
  };

  const addRequiredRead = () => {
    const firstTool = readTools[0]?.tool_id ?? "";
    onChange([...reads, { id: nextReadId(reads), tool: firstTool, require_complete: true }]);
  };

  const removeRequiredRead = (index: number) => {
    onChange(reads.filter((_, at) => at !== index));
  };

  return (
    <div className="flex flex-col gap-2.5 border-t border-line-soft pt-4">
      <div className="flex items-center justify-between gap-2">
        <FieldHeader>
          <FieldLabel>Required reads</FieldLabel>
          <HelpTip label="About required reads">
            The check must complete each listed read-only call before reporting nothing new or
            proposing a follow-up.
          </HelpTip>
        </FieldHeader>
        <Button
          disabled={disabled}
          onClick={addRequiredRead}
          size="xs"
          type="button"
          variant="secondary"
        >
          <Plus aria-hidden="true" className="size-3" />
          Add read
        </Button>
      </div>

      {reads.map((read, index) => {
        const knownTool = readTools.find(item => item.tool_id === read.tool);
        const [argKey = "", argVal = ""] = Object.entries(read.expected_args ?? {})[0] ?? [];
        return (
          <div
            className="flex flex-col gap-2.5 rounded-lg bg-sunken p-3.5"
            data-testid={`schedule-required-read-${index}`}
            key={read.id || read.tool || "schedule-read"}
          >
            <div className="flex items-start gap-2">
              <div className="grid min-w-0 flex-1 grid-cols-1 gap-2.5 sm:grid-cols-[8.5rem_minmax(0,1fr)]">
                <Field>
                  <FieldLabel htmlFor={`schedule-read-id-${index}`}>Read ID</FieldLabel>
                  <Input
                    className="bg-canvas"
                    disabled={disabled}
                    id={`schedule-read-id-${index}`}
                    onChange={event => updateRead(index, { id: event.target.value })}
                    placeholder="ana-thread"
                    value={read.id}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor={`schedule-read-tool-${index}`}>Read tool</FieldLabel>
                  {readTools.length > 0 ? (
                    <div className="flex flex-col gap-1.5">
                      <Select
                        disabled={disabled}
                        onValueChange={next => {
                          if (typeof next !== "string") return;
                          if (next === CUSTOM_TOOL_VALUE) {
                            if (knownTool) updateRead(index, { tool: "" });
                          } else {
                            updateRead(index, { tool: next });
                          }
                        }}
                        value={knownTool ? knownTool.tool_id : CUSTOM_TOOL_VALUE}
                      >
                        <SelectTrigger className="h-8 bg-canvas text-small-body">
                          <SelectValue>
                            {knownTool
                              ? knownTool.server
                                ? `${knownTool.server} · ${knownTool.title}`
                                : knownTool.title
                              : "Custom tool selector"}
                          </SelectValue>
                        </SelectTrigger>
                        <SelectContent>
                          {readTools.map(tool => (
                            <SelectItem key={tool.tool_id} value={tool.tool_id}>
                              {tool.server ? `${tool.server} · ${tool.title}` : tool.title}
                            </SelectItem>
                          ))}
                          <SelectItem value={CUSTOM_TOOL_VALUE}>Custom tool selector…</SelectItem>
                        </SelectContent>
                      </Select>
                      {!knownTool ? (
                        <Input
                          className="bg-canvas font-mono text-small-body"
                          disabled={disabled}
                          id={`schedule-read-tool-${index}`}
                          onChange={event => updateRead(index, { tool: event.target.value })}
                          placeholder="mcp__gmail__get_thread"
                          value={read.tool}
                        />
                      ) : null}
                    </div>
                  ) : (
                    <Input
                      className="bg-canvas font-mono text-small-body"
                      disabled={disabled}
                      id={`schedule-read-tool-${index}`}
                      onChange={event => updateRead(index, { tool: event.target.value })}
                      placeholder="mcp__gmail__get_thread"
                      value={read.tool}
                    />
                  )}
                </Field>
              </div>
              <Button
                aria-label="Remove required read"
                className="mt-6"
                disabled={disabled}
                onClick={() => removeRequiredRead(index)}
                size="icon-xs"
                type="button"
                variant="quiet"
              >
                <Trash2 aria-hidden="true" className="size-3.5" />
              </Button>
            </div>

            <Disclosure label="Match rules (optional)">
              <div className="flex flex-col gap-3 pt-2.5">
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <Field>
                    <FieldLabel htmlFor={`schedule-read-arg-key-${index}`}>Field</FieldLabel>
                    <Input
                      className="bg-canvas"
                      disabled={disabled}
                      id={`schedule-read-arg-key-${index}`}
                      onChange={event => {
                        const trimmed = event.target.value.trim();
                        updateRead(index, {
                          expected_args: trimmed ? { [trimmed]: argVal } : undefined,
                        });
                      }}
                      placeholder="threadId"
                      value={argKey}
                    />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor={`schedule-read-arg-val-${index}`}>
                      Expected value
                    </FieldLabel>
                    <Input
                      className="bg-canvas"
                      disabled={disabled}
                      id={`schedule-read-arg-val-${index}`}
                      onChange={event => {
                        const trimmed = argKey.trim();
                        updateRead(index, {
                          expected_args: trimmed ? { [trimmed]: event.target.value } : undefined,
                        });
                      }}
                      placeholder="18f2a9c"
                      value={argVal}
                    />
                  </Field>
                </div>
                <div className="flex items-center justify-between gap-2 text-small-body text-fg">
                  <span className="truncate font-mono text-micro text-subtle">
                    {read.tool || "Set a read tool selector"}
                  </span>
                  <label className="flex cursor-pointer items-center gap-2 text-eyebrow text-fg">
                    <span>Reject partial pages</span>
                    <Switch
                      checked={read.require_complete ?? true}
                      disabled={disabled}
                      onCheckedChange={checked => updateRead(index, { require_complete: checked })}
                      size="sm"
                    />
                  </label>
                </div>
              </div>
            </Disclosure>
          </div>
        );
      })}
    </div>
  );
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
