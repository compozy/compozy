import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Plus } from "@compozy/ui/icons";
import { useId } from "react";

import { Button, FieldDescription } from "@compozy/ui";

import type { AutomationFormModel } from "../../../hooks/use-automation-form";
import { rowPath, rulePath, type SampleEvent } from "../../../lib/automation-filter-match";
import {
  exactConditionRow,
  filterRuleRow,
  listedRuleValues,
  ruleFieldLabel,
  type FilterRuleRow,
} from "../../../lib/automation-filter-rules";
import {
  automationCondition,
  automationFormRules,
  type AutomationCondition,
} from "../../../lib/automation-form-conditions";
import type { AutomationFormDraft } from "../../../lib/automation-form-draft";
import { conditionFieldLabel, conditionFieldOptions } from "../../../lib/automation-form-events";
import { automationFormSample } from "../../../lib/automation-form-filter";
import { AutomationFormSection } from "../automation-form-section";
import { FilterRuleFields, type FilterFieldChoices } from "./filter-rule-fields";
import { FilterSample } from "./filter-sample";

interface OnlyIfSectionProps {
  draft: AutomationFormDraft;
  form: AutomationFormModel;
  number: number;
  /** False for an older CompozyOS, which compares only exact values. */
  operators: boolean;
  /** The example that CompozyOS gives for the source of a ready trigger. */
  templateData?: SampleEvent["data"];
}

/** Only if (events and links): optional conditions, all of which must match. */
export function OnlyIfSection({
  draft,
  form,
  number,
  operators,
  templateData,
}: OnlyIfSectionProps) {
  const locale = useLocale();
  const sample = automationFormSample(draft, templateData, locale);
  const conditions = draft.conditions.map(exactConditionRow);
  const rules = automationFormRules(draft);
  const complete = [
    ...conditions.filter((_, index) => !form.conditionProblems.has(index)),
    ...rules.filter(rule => !form.ruleProblems.has(rule.id)),
  ];
  return (
    <AutomationFormSection
      data-testid="automation-form-only-if"
      description={m.automation_optional_every_condition_must_match({}, { locale })}
      number={number}
      title={m.automation_only_if({}, { locale })}
    >
      <ConditionRows
        conditions={draft.conditions}
        form={form}
        operators={operators || rules.length > 0}
        rules={rules}
        templateFields={
          draft.start === "event" && draft.template_id && sample
            ? Object.keys(sample.data)
            : undefined
        }
      />
      {sample ? <FilterSample event={sample} rows={complete} trigger={form.readyTrigger} /> : null}
      <FieldDescription>
        {m.automation_with_no_conditions_every_event_of_this_kind({}, { locale })}
      </FieldDescription>
    </AutomationFormSection>
  );
}

/** The first field that no row has. A field of the event comes before one that each event has. */
function nextField({ options, open }: FilterFieldChoices, rows: readonly FilterRuleRow[]): string {
  const used = new Set(rows.map(rowPath));
  const fields = options.map(option => option.value);
  const candidates = [...fields.filter(field => field.startsWith("data.")), ...fields];
  const unused = candidates.find(field => !used.has(rulePath(field)));
  return unused ?? (open ? "" : (fields[0] ?? ""));
}

/** Each condition of the draft: the saved exact ones, and then the ones with an operator. */
function ConditionRows({
  conditions,
  form,
  operators,
  rules,
  templateFields,
}: {
  conditions: readonly AutomationCondition[];
  form: AutomationFormModel;
  operators: boolean;
  rules: readonly FilterRuleRow[];
  /** The fields of a ready trigger. Its rules use their short names. */
  templateFields?: readonly string[];
}) {
  const locale = useLocale();
  const datalistId = useId();
  // A payload can have a field with the same name and other values.
  const listedValues = form.readyTrigger === "file.changed" ? listedRuleValues : undefined;
  const fullNames: FilterFieldChoices = {
    options: conditionFieldOptions(form.eventDef).map(value => ({
      value,
      label: conditionFieldLabel(value, locale),
    })),
    open: form.eventDef ? form.eventDef.openPayload === true : true,
    datalistId,
    listedValues,
  };
  const ruleFields: FilterFieldChoices = templateFields
    ? {
        options: templateFields.map(value => ({ value, label: ruleFieldLabel(value, locale) })),
        open: false,
        datalistId,
        listedValues,
      }
    : fullNames;

  const patchCondition = (id: string, next: Partial<FilterRuleRow>) => {
    if (next.op) {
      form.onConditionOperator(id, next.op);
      return;
    }
    form.onConditionsChange(
      conditions.map(item =>
        item.id === id
          ? { ...item, key: next.field ?? item.key, value: next.text ?? item.value }
          : item
      )
    );
  };
  const patchRule = (id: string, next: Partial<FilterRuleRow>) =>
    form.onRulesChange(
      // The saved list of values ends when the person changes the row.
      rules.map(row => (row.id === id ? { ...row, values: undefined, ...next } : row))
    );
  const handleAdd = () => {
    const rows = [...conditions.map(exactConditionRow), ...rules];
    if (!operators) {
      form.onConditionsChange([...conditions, automationCondition(nextField(fullNames, rows))]);
      return;
    }
    const field = nextField(ruleFields, rows);
    const op = templateFields && !listedValues?.(field) ? "contains" : "equals";
    form.onRulesChange([...rules, filterRuleRow(field, op)]);
  };

  return (
    <>
      {fullNames.open ? (
        <datalist id={datalistId}>
          {fullNames.options.map(({ value, label }) => (
            <option key={value} value={value}>
              {label}
            </option>
          ))}
        </datalist>
      ) : null}
      {conditions.length + rules.length > 0 ? (
        <div className="flex flex-col gap-2">
          {/* One list, so a row keeps the focus when its operator makes it a typed rule. */}
          {[
            ...conditions.map((condition, index) => (
              <FilterRuleFields
                fields={fullNames}
                key={condition.id}
                onPatch={next => patchCondition(condition.id, next)}
                onRemove={() =>
                  form.onConditionsChange(conditions.filter(item => item.id !== condition.id))
                }
                operators={operators}
                problem={form.conditionProblems.get(index)}
                row={exactConditionRow(condition)}
                testId={part => `automation-condition-${part}-${index}`}
              />
            )),
            ...rules.map((row, index) => (
              <FilterRuleFields
                fields={ruleFields}
                key={row.id}
                onPatch={next => patchRule(row.id, next)}
                onRemove={() => form.onRulesChange(rules.filter(item => item.id !== row.id))}
                operators
                problem={form.ruleProblems.has(row.id) ? "empty" : undefined}
                row={row}
                testId={part => `automation-rule-${part}-${index}`}
              />
            )),
          ]}
        </div>
      ) : null}
      <Button
        className="self-start"
        data-testid={operators ? "automation-rule-add" : "automation-condition-add"}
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
