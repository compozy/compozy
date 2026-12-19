import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { X } from "@compozy/ui/icons";

import { Button, FieldError, Input, NativeSelect, NativeSelectOption } from "@compozy/ui";

import { conditionFieldLabel, conditionFieldName } from "../../../lib/automation-form-events";
import type { ConditionProblem } from "../../../lib/automation-form-readiness";

const problemTextForLocale = (locale = getLocale()): Record<ConditionProblem, string> => ({
  empty: m.automation_add_a_value_or_remove_this_condition({}, { locale }),
  duplicate: m.automation_this_field_already_has_a_condition_remove_one({}, { locale }),
});

interface ConditionRowProps {
  index: number;
  field: string;
  value: string;
  fieldOptions: readonly string[];
  openPayload: boolean;
  datalistId: string;
  problem?: ConditionProblem;
  onFieldChange: (next: string) => void;
  onValueChange: (next: string) => void;
  onRemove: () => void;
}

const MONO = "font-mono text-form-label";

/** One `field = value` exact-match condition. */
export function ConditionRow({
  index,
  field,
  value,
  fieldOptions,
  openPayload,
  datalistId,
  problem,
  onFieldChange,
  onValueChange,
  onRemove,
}: ConditionRowProps) {
  const locale = useLocale();

  const errorId = `automation-condition-error-${index}`;
  const incomplete = problem !== undefined;
  const valueLabel = field.trim()
    ? m.automation_value_for_value({ value: conditionFieldName(field.trim(), locale) }, { locale })
    : m.automation_condition_value({}, { locale });
  return (
    <div className="@container/condition flex flex-col gap-1">
      <div className="grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-2 @max-sm/condition:[&>*:first-child]:col-span-full @sm/condition:grid-cols-[minmax(0,1.3fr)_auto_minmax(0,1fr)_auto]">
        {openPayload ? (
          <Input
            aria-label={m.automation_condition_field({}, { locale })}
            className={MONO}
            data-testid={`automation-condition-field-${index}`}
            list={datalistId}
            onChange={event => onFieldChange(event.target.value)}
            placeholder="data.…"
            value={field}
          />
        ) : (
          <NativeSelect
            aria-label={m.automation_condition_field({}, { locale })}
            className="w-full"
            data-testid={`automation-condition-field-${index}`}
            onChange={event => onFieldChange(event.target.value)}
            value={field}
          >
            {fieldOptions.map(option => (
              <NativeSelectOption key={option} value={option}>
                {conditionFieldLabel(option, locale)}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        )}
        <span aria-hidden="true" className="font-mono text-small-body text-subtle">
          =
        </span>
        <Input
          aria-describedby={incomplete ? errorId : undefined}
          aria-invalid={incomplete}
          aria-label={valueLabel}
          className={MONO}
          data-testid={`automation-condition-value-${index}`}
          onChange={event => onValueChange(event.target.value)}
          placeholder={m.automation_value({}, { locale })}
          value={value}
        />
        <Button
          aria-label={m.automation_remove_condition({}, { locale })}
          data-testid={`automation-condition-remove-${index}`}
          onClick={onRemove}
          size="icon-sm"
          type="button"
          variant="ghost"
        >
          <X aria-hidden="true" />
        </Button>
      </div>
      {problem ? (
        <FieldError id={errorId}>{problemTextForLocale(locale)[problem]}</FieldError>
      ) : null}
    </div>
  );
}
