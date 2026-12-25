import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/**
 * Required-reads & multi-entry expected-arguments editor for `CheckInScheduleModal` (`S5`).
 * Uses stable client identities (`required-reads-identity`) so editing `id` or argument keys
 * never remounts inputs or drops sibling entries.
 */
import { Plus, Trash2 } from "@compozy/ui/icons";

import {
  Button,
  Disclosure,
  Field,
  FieldHeader,
  FieldLabel,
  HelpTip,
  Input,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Switch,
} from "@compozy/ui";

import {
  appendExpectedArgRow,
  patchRequiredRead,
  removeExpectedArgRow,
  stableExpectedArgRows,
  stableRequiredReadUid,
  updateExpectedArgRow,
} from "@/lib/required-reads-identity";

import type { AgentToolChoice } from "../../adapters/agent-heartbeat-api";
import { checkInToolTitle } from "../../lib/check-in-extension-labels";
import type { RequiredReadSpec } from "../../types";

const CUSTOM_TOOL_VALUE = "__custom__";

function nextReadId(reads: readonly RequiredReadSpec[]): string {
  const used = new Set(reads.map(item => item.id));
  for (let idx = 1; idx <= reads.length + 1; idx += 1) {
    const candidate = `read-${idx}`;
    if (!used.has(candidate)) return candidate;
  }
  return `read-${reads.length + 1}`;
}

function ScheduleReadToolField({
  index,
  read,
  readTools,
  disabled,
  onToolChange,
}: {
  index: number;
  read: RequiredReadSpec;
  readTools: readonly AgentToolChoice[];
  disabled: boolean;
  onToolChange: (tool: string) => void;
}) {
  const locale = useLocale();

  const knownTool = readTools.find(item => item.tool_id === read.tool);
  function toolLabel(tool: AgentToolChoice) {
    const title = checkInToolTitle(tool, locale);
    return tool.server ? `${tool.server} · ${title}` : title;
  }
  if (readTools.length === 0) {
    return (
      <Input
        className="bg-canvas font-mono text-small-body"
        disabled={disabled}
        id={`schedule-read-tool-${index}`}
        onChange={event => onToolChange(event.target.value)}
        placeholder="mcp__gmail__get_thread"
        value={read.tool}
      />
    );
  }
  return (
    <div className="flex flex-col gap-1.5">
      <Select
        disabled={disabled}
        onValueChange={next => {
          if (typeof next !== "string") return;
          if (next === CUSTOM_TOOL_VALUE) {
            if (knownTool) onToolChange("");
          } else {
            onToolChange(next);
          }
        }}
        value={knownTool ? knownTool.tool_id : CUSTOM_TOOL_VALUE}
      >
        <SelectTrigger
          aria-labelledby={`schedule-read-tool-label-${index}`}
          className="h-8 bg-canvas text-small-body"
        >
          <SelectValue>
            {knownTool
              ? toolLabel(knownTool)
              : m.agent_editors_custom_tool_selector({}, { locale })}
          </SelectValue>
        </SelectTrigger>
        <SelectContent>
          {readTools.map(tool => (
            <SelectItem key={tool.tool_id} value={tool.tool_id}>
              {toolLabel(tool)}
            </SelectItem>
          ))}
          <SelectItem value={CUSTOM_TOOL_VALUE}>
            {m.agent_editors_custom_tool_selector_9({}, { locale })}
          </SelectItem>
        </SelectContent>
      </Select>
      {!knownTool ? (
        <Input
          className="bg-canvas font-mono text-small-body"
          disabled={disabled}
          id={`schedule-read-tool-${index}`}
          onChange={event => onToolChange(event.target.value)}
          placeholder="mcp__gmail__get_thread"
          value={read.tool}
        />
      ) : null}
    </div>
  );
}

function ScheduleReadExpectedArgs({
  index,
  read,
  disabled,
  onReplaceRead,
}: {
  index: number;
  read: RequiredReadSpec;
  disabled: boolean;
  onReplaceRead: (next: RequiredReadSpec) => void;
}) {
  const locale = useLocale();

  const argRows = stableExpectedArgRows(read);
  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span className="text-eyebrow text-subtle">
          {m.agent_editors_expected_arguments({}, { locale })}
        </span>
        <Button
          data-testid={`schedule-read-arg-add-${index}`}
          disabled={disabled}
          onClick={() => onReplaceRead(appendExpectedArgRow(read))}
          size="xs"
          type="button"
          variant="quiet"
        >
          <Plus aria-hidden="true" className="size-3" />
          {m.agent_editors_add_argument({}, { locale })}
        </Button>
      </div>
      {argRows.map((row, argIndex) => (
        <div
          className="grid grid-cols-1 gap-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto]"
          data-testid={`schedule-read-arg-row-${index}-${argIndex}`}
          key={row.uid}
        >
          <Field>
            <FieldLabel htmlFor={`schedule-read-arg-key-${index}-${argIndex}`}>
              {m.agent_editors_field({}, { locale })}
            </FieldLabel>
            <Input
              className="bg-canvas"
              disabled={disabled}
              id={`schedule-read-arg-key-${index}-${argIndex}`}
              onChange={event =>
                onReplaceRead(updateExpectedArgRow(read, row.uid, { key: event.target.value }))
              }
              placeholder="threadId"
              value={row.key}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor={`schedule-read-arg-val-${index}-${argIndex}`}>
              {m.agent_editors_expected_value({}, { locale })}
            </FieldLabel>
            <Input
              className="bg-canvas"
              disabled={disabled}
              id={`schedule-read-arg-val-${index}-${argIndex}`}
              onChange={event =>
                onReplaceRead(updateExpectedArgRow(read, row.uid, { value: event.target.value }))
              }
              placeholder="18f2a9c"
              value={row.value}
            />
          </Field>
          <div className="flex items-end">
            <Button
              aria-label={m.agent_editors_remove_expected_argument_value(
                { value: String(row.key || argIndex + 1) },
                { locale }
              )}
              disabled={disabled}
              onClick={() => onReplaceRead(removeExpectedArgRow(read, row.uid))}
              size="icon-xs"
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

function ScheduleRequiredReadRow({
  index,
  read,
  readTools,
  disabled,
  onReplace,
  onRemove,
}: {
  index: number;
  read: RequiredReadSpec;
  readTools: readonly AgentToolChoice[];
  disabled: boolean;
  onReplace: (next: RequiredReadSpec) => void;
  onRemove: () => void;
}) {
  const locale = useLocale();

  return (
    <div
      className="flex flex-col gap-2.5 rounded-lg bg-sunken p-3.5"
      data-testid={`schedule-required-read-${index}`}
    >
      <div className="flex items-start gap-2">
        <div className="grid min-w-0 flex-1 grid-cols-1 gap-2.5 sm:grid-cols-[8.5rem_minmax(0,1fr)]">
          <Field>
            <FieldLabel htmlFor={`schedule-read-id-${index}`}>
              {m.agent_editors_read_id({}, { locale })}
            </FieldLabel>
            <Input
              className="bg-canvas"
              disabled={disabled}
              id={`schedule-read-id-${index}`}
              onChange={event => onReplace(patchRequiredRead(read, { id: event.target.value }))}
              placeholder="ana-thread"
              value={read.id}
            />
          </Field>
          <Field>
            <FieldLabel
              htmlFor={`schedule-read-tool-${index}`}
              id={`schedule-read-tool-label-${index}`}
            >
              {m.agent_editors_read_tool({}, { locale })}
            </FieldLabel>
            <ScheduleReadToolField
              disabled={disabled}
              index={index}
              onToolChange={tool => onReplace(patchRequiredRead(read, { tool }))}
              read={read}
              readTools={readTools}
            />
          </Field>
        </div>
        <Button
          aria-label={m.agent_editors_remove_required_read({}, { locale })}
          className="mt-6"
          disabled={disabled}
          onClick={onRemove}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <Trash2 aria-hidden="true" className="size-3.5" />
        </Button>
      </div>

      <Disclosure label={m.agent_editors_match_rules_optional({}, { locale })}>
        <div className="flex flex-col gap-3 pt-2.5">
          <ScheduleReadExpectedArgs
            disabled={disabled}
            index={index}
            onReplaceRead={onReplace}
            read={read}
          />
          <div className="flex items-center justify-between gap-2 text-small-body text-fg">
            <span className="truncate font-mono text-micro text-subtle">
              {read.tool || m.agent_editors_set_a_read_tool_selector({}, { locale })}
            </span>
            <label className="flex cursor-pointer items-center gap-2 text-eyebrow text-fg">
              <span>{m.agent_editors_reject_partial_pages({}, { locale })}</span>
              <Switch
                checked={read.require_complete ?? true}
                disabled={disabled}
                onCheckedChange={checked =>
                  onReplace(patchRequiredRead(read, { require_complete: checked }))
                }
                size="sm"
              />
            </label>
          </div>
        </div>
      </Disclosure>
    </div>
  );
}

export function ScheduleRequiredReadsList({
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
  const locale = useLocale();

  const replaceRead = (index: number, next: RequiredReadSpec) => {
    onChange(reads.map((item, at) => (at === index ? next : item)));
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
          <FieldLabel>{m.agent_editors_required_reads({}, { locale })}</FieldLabel>
          <HelpTip label={m.agent_editors_about_required_reads({}, { locale })}>
            {m.agent_editors_the_check_must_complete_each_listed_read_only({}, { locale })}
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
          {m.agent_editors_add_read({}, { locale })}
        </Button>
      </div>

      {reads.map((read, index) => (
        <ScheduleRequiredReadRow
          disabled={disabled}
          index={index}
          key={stableRequiredReadUid(read)}
          onRemove={() => removeRequiredRead(index)}
          onReplace={next => replaceRead(index, next)}
          read={read}
          readTools={readTools}
        />
      ))}
    </div>
  );
}
