import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Pencil } from "@compozy/ui/icons";

import {
  Button,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@compozy/ui";

import { WAIT_EVENT_OPTIONS, plainWaitEventLabel } from "../../../lib/loop-quarantine-recovery";

const CUSTOM_SENTINEL = "__custom__";

interface LoopWatchEventFieldProps {
  id: string;
  value: string;
  savedKind: string;
  isTechnical: boolean;
  onToggleTechnical: (next: boolean) => void;
  onChange: (value: string) => void;
  disabled?: boolean;
}

/**
 * Plain-language wait event picker with an inline toggle to edit the raw technical event kind.
 */
export function LoopWatchEventField({
  id,
  value,
  savedKind,
  isTechnical,
  onToggleTechnical,
  onChange,
  disabled = false,
}: LoopWatchEventFieldProps) {
  const locale = useLocale();

  const isKnownOption = WAIT_EVENT_OPTIONS.some(option => option.value === value);
  const selectValue = isKnownOption ? value : CUSTOM_SENTINEL;
  const selectLabel = isKnownOption
    ? plainWaitEventLabel(value, locale)
    : value.trim() !== ""
      ? value
      : m.loops_choose_an_event({}, { locale });

  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex items-center justify-between gap-2">
        <Label htmlFor={id}>{m.loops_wait_for_2({}, { locale })}</Label>
        <Button
          data-testid="loop-quarantine-wait-edit-toggle"
          disabled={disabled}
          onClick={() => onToggleTechnical(!isTechnical)}
          size="xs"
          type="button"
          variant="ghost"
        >
          <Pencil aria-hidden="true" className="size-3" />
          {isTechnical ? m.loops_choose_from_list({}, { locale }) : m.loops_edit({}, { locale })}
        </Button>
      </div>
      {isTechnical ? (
        <Input
          autoComplete="off"
          className="font-mono text-mono-id"
          data-testid="loop-quarantine-wait-technical-input"
          disabled={disabled}
          id={id}
          onChange={event => onChange(event.target.value)}
          placeholder="loop.execution.completed"
          value={value}
        />
      ) : (
        <Select
          disabled={disabled}
          onValueChange={next => {
            if (typeof next !== "string") return;
            if (next === CUSTOM_SENTINEL) {
              onToggleTechnical(true);
              return;
            }
            onChange(next);
          }}
          value={selectValue}
        >
          <SelectTrigger className="w-full" data-testid="loop-quarantine-wait-select" id={id}>
            <SelectValue>{selectLabel}</SelectValue>
          </SelectTrigger>
          <SelectContent>
            {WAIT_EVENT_OPTIONS.map(option => (
              <SelectItem key={option.value} value={option.value}>
                {option.label}
              </SelectItem>
            ))}
            <SelectItem value={CUSTOM_SENTINEL}>{m.loops_another_event({}, { locale })}</SelectItem>
          </SelectContent>
        </Select>
      )}
      {savedKind ? (
        <p className="text-form-hint text-subtle" data-testid="loop-quarantine-wait-saved">
          {m.loops_now({}, { locale })} <span className="font-mono text-mono-id">{savedKind}</span>
        </p>
      ) : null}
    </div>
  );
}

interface LoopWatchFilterFieldProps {
  id: string;
  field: string;
  operator: "==" | "!=";
  literal: string;
  customFilter: string;
  useCustom: boolean;
  savedFilter: string;
  required: boolean;
  onLiteralChange: (value: string) => void;
  onCustomFilterChange: (value: string) => void;
  onToggleCustom: (next: boolean) => void;
  disabled?: boolean;
}

/**
 * Filter editor for retired watch fields. Prefills the replacement field (`event.execution_id`)
 * while keeping the compared literal cleared and required because old Task IDs never match
 * execution IDs.
 */
export function LoopWatchFilterField({
  id,
  field,
  operator,
  literal,
  customFilter,
  useCustom,
  savedFilter,
  required,
  onLiteralChange,
  onCustomFilterChange,
  onToggleCustom,
  disabled = false,
}: LoopWatchFilterFieldProps) {
  const locale = useLocale();

  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex items-center justify-between gap-2">
        <Label htmlFor={id}>
          {required ? m.loops_match_filter({}, { locale }) : m.loops_filter({}, { locale })}{" "}
          {!required ? (
            <span className="text-muted-foreground">{m.loops_optional({}, { locale })}</span>
          ) : null}
        </Label>
        {required ? (
          <Button
            data-testid="loop-quarantine-filter-mode-toggle"
            disabled={disabled}
            onClick={() => onToggleCustom(!useCustom)}
            size="xs"
            type="button"
            variant="ghost"
          >
            {useCustom
              ? m.loops_use_simple_match({}, { locale })
              : m.loops_edit_expression({}, { locale })}
          </Button>
        ) : null}
      </div>
      {required && !useCustom ? (
        <div className="flex items-center gap-2">
          <span
            className="inline-flex h-input shrink-0 items-center rounded-md border border-line bg-sunken px-2.5 font-mono text-mono-id text-fg"
            data-testid="loop-quarantine-filter-field"
          >
            {`${field} ${operator}`}
          </span>
          <Input
            autoComplete="off"
            className="min-w-0 flex-1 font-mono text-mono-id"
            data-testid="loop-quarantine-filter-literal"
            disabled={disabled}
            id={id}
            onChange={event => onLiteralChange(event.target.value)}
            placeholder={m.loops_execution_id_to_match({}, { locale })}
            required
            value={literal}
          />
        </div>
      ) : (
        <Input
          autoComplete="off"
          className="font-mono text-mono-id"
          data-testid="loop-quarantine-filter-custom"
          disabled={disabled}
          id={id}
          onChange={event => onCustomFilterChange(event.target.value)}
          placeholder={`${field} == "exec_..."`}
          required={required}
          value={customFilter}
        />
      )}
      {required ? (
        <p className="text-form-hint text-muted-foreground">
          {m.loops_enter_the_new_value_to_match_old_task({}, { locale })}
        </p>
      ) : null}
      {savedFilter ? (
        <p className="text-form-hint text-subtle" data-testid="loop-quarantine-filter-saved">
          {m.loops_now({}, { locale })}{" "}
          <span className="font-mono text-mono-id">{savedFilter}</span>
        </p>
      ) : null}
    </div>
  );
}
