import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Plus } from "@compozy/ui/icons";
import { useId } from "react";

import { Button, FieldDescription } from "@compozy/ui";

import type { AutomationFormModel } from "../../../hooks/use-automation-form";
import {
  filterRulesRequest,
  type FilterRuleRow,
  type SampleFields,
} from "../../../lib/automation-filter-rules";
import { automationCondition, type AutomationCondition } from "../../../lib/automation-form-draft";
import { conditionFieldLabel, conditionFieldOptions } from "../../../lib/automation-form-events";
import { AutomationFormSection } from "../automation-form-section";
import { ConditionRow } from "./condition-row";
import { FilterRuleRows } from "./filter-rule-rows";
import { FilterSample } from "./filter-sample";

interface OnlyIfSectionProps {
  conditions: readonly AutomationCondition[];
  rules: readonly FilterRuleRow[];
  form: AutomationFormModel;
  number: number;
  /** The draft starts from a source, so its rows have an operator. */
  template: boolean;
  /** The example that CompozyOS gives for this source. */
  sample?: SampleFields;
}

/** Only if (events and links): optional conditions, all of which must match. */
export function OnlyIfSection({
  conditions,
  rules,
  form,
  number,
  template,
  sample,
}: OnlyIfSectionProps) {
  const locale = useLocale();
  // A saved automation can have both kinds. Each kind shows when it applies or has rows.
  const showRules = template || rules.length > 0;
  const showConditions = !template || conditions.length > 0;
  return (
    <AutomationFormSection
      data-testid="automation-form-only-if"
      description={m.automation_optional_every_condition_must_match({}, { locale })}
      number={number}
      title={m.automation_only_if({}, { locale })}
    >
      {showConditions ? <ExactConditions conditions={conditions} form={form} /> : null}
      {showRules ? <TypedRules form={form} rules={rules} sample={sample} /> : null}
      <FieldDescription>
        {m.automation_with_no_conditions_every_event_of_this_kind({}, { locale })}
      </FieldDescription>
    </AutomationFormSection>
  );
}

function TypedRules({
  rules,
  form,
  sample,
}: Pick<OnlyIfSectionProps, "rules" | "form" | "sample">) {
  const def = form.eventDef;
  const example = sample ?? def?.sample.data;
  const fields = example
    ? Object.keys(example)
    : conditionFieldOptions(def).map(field => field.replace(/^data\./, ""));
  return (
    <>
      <FilterRuleRows
        fields={fields}
        onRows={form.onRulesChange}
        problems={form.ruleProblems}
        rows={rules}
      />
      {example ? (
        <FilterSample
          envelope={def ? { kind: def.sample.kind, source: def.sample.source } : undefined}
          rules={filterRulesRequest(rules.filter(rule => !form.ruleProblems.has(rule.id)))}
          sample={example}
          trigger={form.readyTrigger}
        />
      ) : null}
    </>
  );
}

/** Conditions that compare one field with one exact value. */
function ExactConditions({ conditions, form }: Pick<OnlyIfSectionProps, "conditions" | "form">) {
  const locale = useLocale();

  const datalistId = useId();
  const fieldOptions = conditionFieldOptions(form.eventDef);
  const openPayload = form.eventDef ? form.eventDef.openPayload === true : true;

  const update = (id: string, patch: Partial<AutomationCondition>) =>
    form.onConditionsChange(
      conditions.map(condition => (condition.id === id ? { ...condition, ...patch } : condition))
    );
  const handleAdd = () => {
    const used = new Set(conditions.map(condition => condition.key));
    // Prefer a payload field: envelope keys rarely narrow an event.
    const candidates = [
      ...fieldOptions.filter(option => option.startsWith("data.")),
      ...fieldOptions,
    ];
    const nextKey = candidates.find(option => !used.has(option)) ?? "";
    form.onConditionsChange([...conditions, automationCondition(nextKey)]);
  };

  return (
    <>
      {openPayload ? (
        <datalist id={datalistId}>
          {fieldOptions.map(option => (
            <option key={option} value={option}>
              {conditionFieldLabel(option, locale)}
            </option>
          ))}
        </datalist>
      ) : null}
      {conditions.length > 0 ? (
        <div className="flex flex-col gap-2">
          {conditions.map((condition, index) => (
            <ConditionRow
              datalistId={datalistId}
              field={condition.key}
              fieldOptions={fieldOptions}
              index={index}
              key={condition.id}
              onFieldChange={key => update(condition.id, { key })}
              onRemove={() =>
                form.onConditionsChange(conditions.filter(row => row.id !== condition.id))
              }
              onValueChange={value => update(condition.id, { value })}
              openPayload={openPayload}
              problem={form.conditionProblems.get(index)}
              value={condition.value}
            />
          ))}
        </div>
      ) : null}
      <Button
        className="self-start"
        data-testid="automation-condition-add"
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
