import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { X } from "@compozy/ui/icons";

import { Button, FieldError, Input, NativeSelect, NativeSelectOption } from "@compozy/ui";

import { rowPath, rulePath } from "../../../lib/automation-filter-match";
import {
  EXACT_OPERATOR,
  FILTER_OPERATORS,
  ruleOperatorLabel,
} from "../../../lib/automation-filter-operators";
import {
  ruleFieldLabel,
  ruleValueLabel,
  type FilterRuleRow,
} from "../../../lib/automation-filter-rules";
import type { ConditionProblem } from "../../../lib/automation-form-readiness";

export interface FilterFieldChoices {
  options: readonly { value: string; label: string }[];
  /** The event can have any field, so the person can write one. */
  open: boolean;
  datalistId: string;
  /** The closed list of values of a field. Only an event that defines such a list has it. */
  listedValues?: (field: string) => readonly string[] | undefined;
}

interface FilterRuleFieldsProps {
  row: FilterRuleRow;
  fields: FilterFieldChoices;
  /** False when CompozyOS compares only exact values. */
  operators: boolean;
  problem?: ConditionProblem;
  testId: (part: "field" | "operator" | "value" | "remove" | "error") => string;
  onPatch: (next: Partial<FilterRuleRow>) => void;
  onRemove: () => void;
}

function withCurrent(options: readonly string[], current: string): readonly string[] {
  return current === "" || options.includes(current) ? options : [current, ...options];
}

function problemText(problem: ConditionProblem, locale: Locale): string {
  return problem === "empty"
    ? m.automation_add_a_value_or_remove_this_condition({}, { locale })
    : m.automation_this_field_already_has_a_condition_remove_one({}, { locale });
}

/** One condition: a field, an operator and a value. An exact one has the operator "is exactly". */
export function FilterRuleFields({
  row,
  fields,
  operators,
  problem,
  testId,
  onPatch,
  onRemove,
}: FilterRuleFieldsProps) {
  const locale = useLocale();
  const errorId = testId("error");
  const exact = row.op === EXACT_OPERATOR;
  const choices = operators ? FILTER_OPERATORS : [];
  const handleOperator = (op: string) => {
    // "Is present" takes Yes or No, and the other operators take the text of the field.
    if (op === "exists") onPatch({ op, text: "true" });
    else onPatch(row.op === "exists" ? { op, text: "" } : { op });
  };
  return (
    <div className="@container/condition flex flex-col gap-1">
      <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] items-center gap-2 @md/condition:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1.6fr)_auto]">
        <FilterField fields={fields} onPatch={onPatch} row={row} testId={testId("field")} />
        <NativeSelect
          aria-label={m.automation_condition_operator({}, { locale })}
          className="w-full"
          data-testid={testId("operator")}
          onChange={event => handleOperator(event.target.value)}
          value={row.op}
        >
          {(exact ? [EXACT_OPERATOR, ...choices] : withCurrent(choices, row.op)).map(op => (
            <NativeSelectOption key={op} value={op}>
              {ruleOperatorLabel(op, locale)}
            </NativeSelectOption>
          ))}
        </NativeSelect>
        <div className="min-w-0 @max-md/condition:col-span-2 @max-md/condition:row-start-2">
          <FilterRuleValue
            errorId={problem ? errorId : undefined}
            listedValues={fields.listedValues}
            onText={text => onPatch({ text })}
            row={row}
            testId={testId("value")}
          />
        </div>
        <Button
          aria-label={m.automation_remove_condition({}, { locale })}
          className="@max-md/condition:col-start-3 @max-md/condition:row-start-1"
          data-testid={testId("remove")}
          onClick={onRemove}
          size="icon-sm"
          type="button"
          variant="ghost"
        >
          <X aria-hidden="true" />
        </Button>
      </div>
      {problem ? <FieldError id={errorId}>{problemText(problem, locale)}</FieldError> : null}
    </div>
  );
}

function FilterField({
  row,
  fields: { datalistId, open, options },
  testId,
  onPatch,
}: Pick<FilterRuleFieldsProps, "row" | "fields" | "onPatch"> & { testId: string }) {
  const locale = useLocale();
  const label = m.automation_condition_field({}, { locale });
  if (open) {
    return (
      <Input
        aria-label={label}
        className="font-mono text-form-label"
        data-testid={testId}
        list={datalistId}
        onChange={event => onPatch({ field: event.target.value })}
        placeholder="data.branch"
        value={row.field}
      />
    );
  }
  // A saved rule can have the short name of a field that the list shows with its full name.
  const exact = row.op === EXACT_OPERATOR;
  const path = rowPath(row);
  const known = options.find(({ value }) => (exact ? value : rulePath(value)) === path);
  // Another field has other values. An exact condition and "is present" keep theirs.
  const keepsText = exact || row.op === "exists";
  return (
    <NativeSelect
      aria-label={label}
      className="w-full"
      data-testid={testId}
      onChange={event => onPatch({ field: event.target.value, ...(keepsText ? {} : { text: "" }) })}
      value={known?.value ?? row.field}
    >
      {known || row.field === "" ? null : (
        <NativeSelectOption value={row.field}>
          {ruleFieldLabel(row.field, locale)}
        </NativeSelectOption>
      )}
      {options.map(option => (
        <NativeSelectOption key={option.value} value={option.value}>
          {option.label}
        </NativeSelectOption>
      ))}
    </NativeSelect>
  );
}

function FilterRuleValue({
  row,
  testId,
  errorId,
  listedValues,
  onText,
}: Pick<FilterFieldChoices, "listedValues"> & {
  row: FilterRuleRow;
  testId: string;
  /** The error of this row, while the person must repair it. */
  errorId: string | undefined;
  onText: (text: string) => void;
}) {
  const locale = useLocale();
  const field = row.field.trim();
  const shared = {
    "aria-describedby": errorId,
    "aria-invalid": errorId !== undefined || undefined,
    "aria-label": field
      ? m.automation_value_for_value({ value: ruleFieldLabel(field, locale) }, { locale })
      : m.automation_condition_value({}, { locale }),
    "data-testid": testId,
  };
  if (row.op === "exists") {
    return (
      <NativeSelect
        {...shared}
        className="w-full"
        onChange={event => onText(event.target.value)}
        value={row.text.toLowerCase()}
      >
        <NativeSelectOption value="true">{m.automation_yes({}, { locale })}</NativeSelectOption>
        <NativeSelectOption value="false">{m.automation_no({}, { locale })}</NativeSelectOption>
      </NativeSelect>
    );
  }
  // An exact condition shows its own text, because the case of each letter counts.
  const listed =
    row.op === "in" || row.op === EXACT_OPERATOR ? undefined : listedValues?.(row.field);
  if (listed) {
    return (
      <NativeSelect
        {...shared}
        className="w-full"
        onChange={event => onText(event.target.value)}
        value={row.text}
      >
        <NativeSelectOption disabled value="">
          {m.automation_value({}, { locale })}
        </NativeSelectOption>
        {withCurrent(listed, row.text).map(value => (
          <NativeSelectOption key={value} value={value}>
            {ruleValueLabel(row.field, value, locale)}
          </NativeSelectOption>
        ))}
      </NativeSelect>
    );
  }
  return (
    <Input
      {...shared}
      onChange={event => onText(event.target.value)}
      placeholder={
        row.op === "in"
          ? m.automation_values_with_commas({}, { locale })
          : m.automation_value({}, { locale })
      }
      value={row.text}
    />
  );
}
