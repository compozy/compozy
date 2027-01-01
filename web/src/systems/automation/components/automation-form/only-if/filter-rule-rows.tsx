import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Plus, X } from "@compozy/ui/icons";

import { Button, FieldError, Input, NativeSelect, NativeSelectOption } from "@compozy/ui";

import {
  FILTER_OPERATORS,
  filterRuleRow,
  listedRuleValues,
  ruleFieldLabel,
  ruleOperatorLabel,
  ruleValueLabel,
  type FilterRuleRow,
} from "../../../lib/automation-filter-rules";

interface FilterRuleRowsProps {
  rows: readonly FilterRuleRow[];
  /** The fields of the event. A saved field that is not in the list stays. */
  fields: readonly string[];
  problems: ReadonlySet<string>;
  onRows: (rows: FilterRuleRow[]) => void;
}

/** Only if, for a ready trigger: rows with a field, an operator and a value. */
export function FilterRuleRows({ rows, fields, problems, onRows }: FilterRuleRowsProps) {
  const locale = useLocale();
  const patch = (id: string, next: Partial<FilterRuleRow>) =>
    onRows(
      // The saved list of values ends when the person changes the row.
      rows.map(row => (row.id === id ? { ...row, values: undefined, ...next } : row))
    );
  const handleAdd = () => {
    const used = new Set(rows.map(row => row.field));
    const field = fields.find(name => !used.has(name)) ?? fields[0] ?? "";
    onRows([...rows, filterRuleRow(field, listedRuleValues(field) ? "equals" : "contains")]);
  };
  return (
    <>
      {rows.length > 0 ? (
        <div className="flex flex-col gap-2">
          {rows.map((row, index) => (
            <FilterRuleFields
              fields={fields}
              incomplete={problems.has(row.id)}
              index={index}
              key={row.id}
              onPatch={next => patch(row.id, next)}
              onRemove={() => onRows(rows.filter(item => item.id !== row.id))}
              row={row}
            />
          ))}
        </div>
      ) : null}
      <Button
        className="self-start"
        data-testid="automation-rule-add"
        onClick={handleAdd}
        size="xs"
        type="button"
        variant="ghost"
      >
        <Plus aria-hidden="true" />
        {m.automation_add_condition({}, { locale })}
      </Button>
    </>
  );
}

interface FilterRuleFieldsProps {
  row: FilterRuleRow;
  index: number;
  fields: readonly string[];
  incomplete: boolean;
  onPatch: (next: Partial<FilterRuleRow>) => void;
  onRemove: () => void;
}

function withCurrent(options: readonly string[], current: string): readonly string[] {
  return current === "" || options.includes(current) ? options : [current, ...options];
}

function FilterRuleFields({
  row,
  index,
  fields,
  incomplete,
  onPatch,
  onRemove,
}: FilterRuleFieldsProps) {
  const locale = useLocale();
  const errorId = `automation-rule-error-${index}`;
  const handleOperator = (op: string) => {
    // "Is present" takes Yes or No, and the other operators take the text of the field.
    if (op === "exists") onPatch({ op, text: "true" });
    else onPatch(row.op === "exists" ? { op, text: "" } : { op });
  };
  return (
    <div className="@container/condition flex flex-col gap-1">
      <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] items-center gap-2 @md/condition:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1.6fr)_auto]">
        <NativeSelect
          aria-label={m.automation_condition_field({}, { locale })}
          className="w-full"
          data-testid={`automation-rule-field-${index}`}
          onChange={event =>
            onPatch({ field: event.target.value, text: row.op === "exists" ? row.text : "" })
          }
          value={row.field}
        >
          {withCurrent(fields, row.field).map(field => (
            <NativeSelectOption key={field} value={field}>
              {ruleFieldLabel(field, locale)}
            </NativeSelectOption>
          ))}
        </NativeSelect>
        <NativeSelect
          aria-label={m.automation_condition_operator({}, { locale })}
          className="w-full"
          data-testid={`automation-rule-operator-${index}`}
          onChange={event => handleOperator(event.target.value)}
          value={row.op}
        >
          {withCurrent(FILTER_OPERATORS, row.op).map(op => (
            <NativeSelectOption key={op} value={op}>
              {ruleOperatorLabel(op, locale)}
            </NativeSelectOption>
          ))}
        </NativeSelect>
        <div className="min-w-0 @max-md/condition:col-span-2 @max-md/condition:row-start-2">
          <FilterRuleValue
            errorId={incomplete ? errorId : undefined}
            index={index}
            onText={text => onPatch({ text })}
            row={row}
          />
        </div>
        <Button
          aria-label={m.automation_remove_condition({}, { locale })}
          className="@max-md/condition:col-start-3 @max-md/condition:row-start-1"
          data-testid={`automation-rule-remove-${index}`}
          onClick={onRemove}
          size="icon-sm"
          type="button"
          variant="ghost"
        >
          <X aria-hidden="true" />
        </Button>
      </div>
      {incomplete ? (
        <FieldError id={errorId}>
          {m.automation_add_a_value_or_remove_this_condition({}, { locale })}
        </FieldError>
      ) : null}
    </div>
  );
}

function FilterRuleValue({
  row,
  index,
  errorId,
  onText,
}: {
  row: FilterRuleRow;
  index: number;
  /** The error of this row. It is set only while the value is missing. */
  errorId: string | undefined;
  onText: (text: string) => void;
}) {
  const locale = useLocale();
  const shared = {
    "aria-describedby": errorId,
    "aria-invalid": errorId !== undefined || undefined,
    "aria-label": m.automation_value_for_value(
      { value: ruleFieldLabel(row.field, locale) },
      { locale }
    ),
    "data-testid": `automation-rule-value-${index}`,
  };
  const listed = row.op === "in" ? undefined : listedRuleValues(row.field);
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
