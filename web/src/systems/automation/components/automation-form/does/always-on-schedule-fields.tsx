import { Plus, Trash2 } from "@compozy/ui/icons";

import {
  Button,
  DateTimePicker,
  Disclosure,
  Field,
  FieldHeader,
  FieldLabel,
  HelpTip,
  Input,
  PillGroup,
  Switch,
  createDefaultExpiresPresets,
} from "@compozy/ui";

import {
  appendExpectedArgRow,
  patchRequiredRead,
  removeExpectedArgRow,
  stableExpectedArgRows,
  stableRequiredReadUid,
  updateExpectedArgRow,
} from "@/lib/required-reads-identity";

import type { AutomationFormModel } from "../../../hooks/use-automation-form";
import type { AutomationFormDraft } from "../../../lib/automation-form-draft";
import { toRfc3339 } from "../../../lib/cron-engine";
import type { CreateAutomationJobRequest } from "../../../types";

type RequiredReadItem = NonNullable<CreateAutomationJobRequest["required_reads"]>[number];

const DELIVERY_OPTIONS = [
  { value: "check", label: "Quiet check", testId: "automation-delivery-check" },
  { value: "report_always", label: "Always brief", testId: "automation-delivery-report-always" },
];

function parseDateValue(raw: string | null | undefined): Date | null {
  if (!raw) return null;
  const parsed = new Date(raw);
  return Number.isNaN(parsed.getTime()) ? null : parsed;
}

function nextReadId(reads: readonly RequiredReadItem[]): string {
  const used = new Set(reads.map(item => item.id));
  for (let idx = 1; idx <= reads.length + 1; idx += 1) {
    const candidate = `read-${idx}`;
    if (!used.has(candidate)) return candidate;
  }
  return `read-${reads.length + 1}`;
}

interface AlwaysOnScheduleFieldsProps {
  draft: AutomationFormDraft;
  form: AutomationFormModel;
}

function AlwaysOnExpectedArgsEditor({
  index,
  read,
  onReplaceRead,
}: {
  index: number;
  read: RequiredReadItem;
  onReplaceRead: (next: RequiredReadItem) => void;
}) {
  const argRows = stableExpectedArgRows(read);
  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span className="text-eyebrow text-subtle">Expected arguments</span>
        <Button
          data-testid={`automation-required-read-arg-add-${index}`}
          onClick={() => onReplaceRead(appendExpectedArgRow(read))}
          size="xs"
          type="button"
          variant="quiet"
        >
          <Plus aria-hidden="true" className="size-3" />
          Add argument
        </Button>
      </div>
      {argRows.map((row, argIndex) => (
        <div
          className="grid grid-cols-1 gap-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto]"
          data-testid={`automation-required-read-arg-row-${index}-${argIndex}`}
          key={row.uid}
        >
          <Field>
            <FieldLabel htmlFor={`automation-read-arg-key-${index}-${argIndex}`}>
              Argument name
            </FieldLabel>
            <Input
              data-testid={`automation-required-read-arg-key-${index}-${argIndex}`}
              id={`automation-read-arg-key-${index}-${argIndex}`}
              onChange={event =>
                onReplaceRead(updateExpectedArgRow(read, row.uid, { key: event.target.value }))
              }
              placeholder="threadId"
              value={row.key}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor={`automation-read-arg-val-${index}-${argIndex}`}>
              Expected value
            </FieldLabel>
            <Input
              data-testid={`automation-required-read-arg-val-${index}-${argIndex}`}
              id={`automation-read-arg-val-${index}-${argIndex}`}
              onChange={event =>
                onReplaceRead(updateExpectedArgRow(read, row.uid, { value: event.target.value }))
              }
              placeholder="18f2a9c"
              value={row.value}
            />
          </Field>
          <div className="flex items-end">
            <Button
              aria-label={`Remove argument ${row.key || argIndex + 1}`}
              data-testid={`automation-required-read-arg-remove-${index}-${argIndex}`}
              onClick={() => onReplaceRead(removeExpectedArgRow(read, row.uid))}
              size="icon-sm"
              type="button"
              variant="quiet"
            >
              <Trash2 aria-hidden="true" className="size-3.5" />
            </Button>
          </div>
        </div>
      ))}
    </div>
  );
}

function AlwaysOnRequiredReadRow({
  index,
  read,
  onReplace,
  onRemove,
}: {
  index: number;
  read: RequiredReadItem;
  onReplace: (next: RequiredReadItem) => void;
  onRemove: () => void;
}) {
  return (
    <div
      className="flex flex-col gap-2.5 rounded-md border border-line-soft bg-canvas p-3"
      data-testid={`automation-required-read-${index}`}
    >
      <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-[9rem_minmax(0,1fr)_auto]">
        <Field>
          <FieldLabel htmlFor={`automation-read-id-${index}`}>Read ID</FieldLabel>
          <Input
            data-testid={`automation-required-read-id-${index}`}
            id={`automation-read-id-${index}`}
            onChange={event => onReplace(patchRequiredRead(read, { id: event.target.value }))}
            placeholder="ana-thread"
            value={read.id}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor={`automation-read-tool-${index}`}>Read tool</FieldLabel>
          <Input
            className="font-mono text-small-body"
            data-testid={`automation-required-read-tool-${index}`}
            id={`automation-read-tool-${index}`}
            onChange={event => onReplace(patchRequiredRead(read, { tool: event.target.value }))}
            placeholder="mcp__gmail__get_thread"
            value={read.tool}
          />
        </Field>
        <div className="flex items-end">
          <Button
            aria-label={`Remove required read ${read.id || index + 1}`}
            data-testid={`automation-required-read-remove-${index}`}
            onClick={onRemove}
            size="icon-sm"
            type="button"
            variant="quiet"
          >
            <Trash2 aria-hidden="true" className="size-3.5" />
          </Button>
        </div>
      </div>

      <Disclosure label="Match rules (optional)">
        <div className="flex flex-col gap-3 pt-2">
          <AlwaysOnExpectedArgsEditor index={index} onReplaceRead={onReplace} read={read} />
          <div className="flex items-center justify-between gap-2 text-eyebrow text-fg">
            <span className="text-subtle">Require complete coverage</span>
            <Switch
              aria-label={`Reject partial pages for ${read.id || index + 1}`}
              checked={read.require_complete ?? true}
              onCheckedChange={checked =>
                onReplace(patchRequiredRead(read, { require_complete: checked }))
              }
              size="sm"
            />
          </div>
        </div>
      </Disclosure>
    </div>
  );
}

function AlwaysOnRequiredReadsEditor({
  reads,
  onChange,
}: {
  reads: readonly RequiredReadItem[];
  onChange: (next: RequiredReadItem[]) => void;
}) {
  const replaceRead = (index: number, next: RequiredReadItem) => {
    onChange(reads.map((item, at) => (at === index ? next : item)));
  };

  const addRead = () => {
    onChange([...reads, { id: nextReadId(reads), tool: "", require_complete: true }]);
  };

  const removeRead = (index: number) => {
    onChange(reads.filter((_, at) => at !== index));
  };

  return (
    <div className="flex flex-col gap-2.5">
      <div className="flex items-center justify-between gap-2">
        <FieldHeader>
          <FieldLabel>Required reads</FieldLabel>
          <HelpTip label="About required reads">
            Every listed read-only tool call must succeed with complete coverage before reporting
            nothing new or proposing a follow-up.
          </HelpTip>
        </FieldHeader>
        <Button
          data-testid="automation-required-read-add"
          onClick={addRead}
          size="xs"
          type="button"
          variant="secondary"
        >
          <Plus aria-hidden="true" className="size-3" />
          Add read
        </Button>
      </div>

      {reads.map((read, index) => (
        <AlwaysOnRequiredReadRow
          index={index}
          key={stableRequiredReadUid(read)}
          onRemove={() => removeRead(index)}
          onReplace={next => replaceRead(index, next)}
          read={read}
        />
      ))}
    </div>
  );
}

/** Schedule-only responsibility controls for `target_kind: "agent_instance"`. */
export function AlwaysOnScheduleFields({ draft, form }: AlwaysOnScheduleFieldsProps) {
  const deliveryMode = draft.delivery_mode === "report_always" ? "report_always" : "check";
  const respectQuiet = draft.respect_quiet_window ?? true;
  const expiresAt = parseDateValue(draft.expires_at);
  const reads = draft.required_reads ?? [];

  return (
    <div
      className="flex flex-col gap-4 border-t border-line-soft pt-4"
      data-testid="automation-always-on-schedule-fields"
    >
      <div className="flex flex-wrap items-start justify-between gap-4">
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
            onChange={value => form.onDeliveryMode(value as "check" | "report_always")}
            size="sm"
            value={deliveryMode}
          />
        </div>

        <div className="flex items-center gap-2.5 rounded-md bg-canvas px-3 py-2 text-small-body text-fg">
          <FieldHeader>
            <FieldLabel htmlFor="automation-respect-quiet">Respect quiet hours</FieldLabel>
            <HelpTip label="About quiet hours">
              Leave off for hard deadlines that must run even outside active hours or days.
            </HelpTip>
          </FieldHeader>
          <Switch
            checked={respectQuiet}
            data-testid="automation-respect-quiet-switch"
            id="automation-respect-quiet"
            onCheckedChange={form.onRespectQuietWindow}
            size="sm"
          />
        </div>
      </div>

      <Field>
        <FieldHeader>
          <FieldLabel id="automation-expires-at-label">Expires at (optional)</FieldLabel>
          <HelpTip label="About schedule expiration">
            Stops firing automatically after this time and never runs late.
          </HelpTip>
        </FieldHeader>
        <DateTimePicker
          aria-labelledby="automation-expires-at-label"
          clearLabel="Clear expiration"
          data-testid="automation-expires-at-picker"
          id="automation-expires-at"
          onValueChange={date => form.onExpiresAt(date ? toRfc3339(date) : null)}
          placeholder="Never expires"
          presets={createDefaultExpiresPresets(() => new Date(form.now))}
          value={expiresAt}
        />
      </Field>

      <AlwaysOnRequiredReadsEditor onChange={form.onRequiredReadsChange} reads={reads} />
    </div>
  );
}
