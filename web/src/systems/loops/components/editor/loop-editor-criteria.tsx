import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Plus, X } from "@compozy/ui/icons";

import { Button, Input, Label, NativeSelect, NativeSelectOption, Pill } from "@compozy/ui";

import { useLocalRowKeys } from "@/hooks/use-local-row-keys";

import type { LoopReferenceSuggestion } from "../../lib/loop-references";
import { LoopReferenceInput } from "./loop-reference-input";

type Criterion = Record<string, unknown> & { id?: string; type?: string };

interface LoopEditorCriteriaProps {
  value: unknown;
  onChange: (criteria: Criterion[]) => void;
  suggestions?: readonly LoopReferenceSuggestion[];
  disabled?: boolean;
  allowedTypes?: readonly CriterionType[];
}

const CRITERION_TYPES = ["command", "agent-judge", "human", "extension"] as const;
type CriterionType = (typeof CRITERION_TYPES)[number];

/** Display-only labels; the submitted `type` / `expect` values stay canonical. */
const criterionTypeLabelForLocale = (locale = getLocale()): Record<CriterionType, string> => ({
  command: m.loops_command_2({}, { locale }),
  "agent-judge": m.loops_agent_review({}, { locale }),
  human: m.loops_you_approve({}, { locale }),
  extension: m.loops_extension_check({}, { locale }),
});

const commandExpectOptionsForLocale = (locale = getLocale()) =>
  [
    { value: "exit_zero", label: m.loops_finishes_without_errors({}, { locale }) },
    { value: "stdout_match", label: m.loops_output_matches({}, { locale }) },
  ] as const;

function criterionTypeLabel(type: string, locale = getLocale()): string {
  return criterionTypeLabelForLocale(locale)[type as CriterionType] ?? type;
}

function asCriteria(value: unknown): Criterion[] {
  return Array.isArray(value)
    ? (value.filter(item => item && typeof item === "object") as Criterion[])
    : [];
}

function str(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function nextCriterionId(criteria: readonly Criterion[]): string {
  const maxSuffix = criteria.reduce((max, criterion) => {
    const match = /^criterion_(\d+)$/.exec(str(criterion.id));
    return match ? Math.max(max, Number(match[1])) : max;
  }, 0);
  return `criterion_${maxSuffix + 1}`;
}

function criterionForType(id: string, type: CriterionType): Criterion {
  switch (type) {
    case "command":
      return { id, type, check: "", expect: "exit_zero" };
    case "agent-judge":
      return { id, type, agent: "", rubric: "" };
    case "human":
      return { id, type, prompt: "" };
    case "extension":
      return { id, type, tool: "" };
  }
}

export function LoopEditorCriteria({
  value,
  onChange,
  suggestions = [],
  disabled = false,
  allowedTypes = CRITERION_TYPES,
}: LoopEditorCriteriaProps) {
  const locale = useLocale();

  const defaultType = allowedTypes[0];
  const allowedTypeSet = new Set(allowedTypes);
  const criteria = asCriteria(value).map(criterion => {
    const type = str(criterion.type) as CriterionType;
    return defaultType && !allowedTypeSet.has(type)
      ? { ...criterion, type: defaultType }
      : criterion;
  });
  const rowKeys = useLocalRowKeys(criteria, "criterion");

  const update = (index: number, patch: Record<string, unknown>) => {
    onChange(
      criteria.map((criterion, i) => (i === index ? { ...criterion, ...patch } : criterion))
    );
  };
  const remove = (index: number) => {
    rowKeys.remove(index);
    onChange(criteria.filter((_, i) => i !== index));
  };
  const add = () => {
    if (!defaultType) return;
    rowKeys.append();
    onChange([...criteria, criterionForType(nextCriterionId(criteria), defaultType)]);
  };

  return (
    <div className="flex flex-col gap-2" data-testid="loop-editor-criteria">
      {criteria.map((criterion, index) => (
        <div key={rowKeys.keys[index]} className="rounded-md bg-sunken p-3">
          <div className="mb-2 flex items-center gap-2">
            <span className="font-mono text-mono-id text-fg-strong">
              {str(criterion.id) || m.loops_criterion({}, { locale })}
            </span>
            <Pill size="xs" tone="neutral" className="ml-auto">
              {criterionTypeLabel(str(criterion.type) || "command", locale)}
            </Pill>
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              disabled={disabled}
              onClick={() => remove(index)}
              aria-label={m.loops_remove_criterion_value(
                { value: str(criterion.id) || index + 1 },
                { locale }
              )}
            >
              <X aria-hidden="true" />
            </Button>
          </div>
          <CriterionBody
            criterion={criterion}
            disabled={disabled}
            suggestions={suggestions}
            allowedTypes={allowedTypes}
            onChange={patch => update(index, patch)}
          />
        </div>
      ))}
      <Button
        type="button"
        variant="quiet"
        size="sm"
        disabled={disabled || !defaultType}
        onClick={add}
        data-testid="loop-editor-criteria-add"
      >
        <Plus aria-hidden="true" />
        {m.loops_add_criterion({}, { locale })}
      </Button>
    </div>
  );
}

interface CriterionBodyProps {
  criterion: Criterion;
  disabled: boolean;
  suggestions: readonly LoopReferenceSuggestion[];
  onChange: (patch: Record<string, unknown>) => void;
  allowedTypes: readonly CriterionType[];
}

const fieldClass = "px-2.5 font-mono text-form-input";

function CriterionBody({
  criterion,
  disabled,
  suggestions,
  onChange,
  allowedTypes,
}: CriterionBodyProps) {
  const locale = useLocale();

  const type = str(criterion.type);
  return (
    <div className="flex flex-col gap-2">
      <NativeSelect
        value={type}
        disabled={disabled}
        onChange={event => onChange({ type: event.target.value })}
        aria-label={m.loops_criterion_type({}, { locale })}
      >
        {allowedTypes.map(option => (
          <NativeSelectOption key={option} value={option}>
            {criterionTypeLabel(option, locale)}
          </NativeSelectOption>
        ))}
      </NativeSelect>
      {type === "command" ? (
        <div className="flex gap-2">
          <div className="flex-1">
            <LoopReferenceInput
              value={str(criterion.check)}
              onChange={next => onChange({ check: next })}
              suggestions={suggestions}
              disabled={disabled}
              mono
              placeholder="{{ .inputs.verify_command }}"
              ariaLabel={m.loops_command_check({}, { locale })}
            />
          </div>
          <NativeSelect
            className="w-44 shrink-0"
            value={str(criterion.expect) || "exit_zero"}
            disabled={disabled}
            onChange={event => onChange({ expect: event.target.value })}
            aria-label={m.loops_passes_when({}, { locale })}
          >
            {commandExpectOptionsForLocale(locale).map(option => (
              <NativeSelectOption key={option.value} value={option.value}>
                {option.label}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        </div>
      ) : null}
      {type === "agent-judge" ? (
        <>
          <Input
            className={fieldClass}
            value={str(criterion.agent)}
            disabled={disabled}
            placeholder="reviewer"
            onChange={event => onChange({ agent: event.target.value })}
            aria-label={m.loops_judge_agent({}, { locale })}
          />
          <LoopReferenceInput
            value={str(criterion.rubric)}
            onChange={next => onChange({ rubric: next })}
            suggestions={suggestions}
            disabled={disabled}
            multiline
            placeholder={m.loops_judge_the_diff_against_each_tasks_acceptance({}, { locale })}
            ariaLabel={m.loops_rubric({}, { locale })}
          />
        </>
      ) : null}
      {type === "human" ? (
        <LoopReferenceInput
          value={str(criterion.prompt)}
          onChange={next => onChange({ prompt: next })}
          suggestions={suggestions}
          disabled={disabled}
          mono
          placeholder={m.loops_approve_the_delivered_work({}, { locale })}
          ariaLabel={m.loops_human_prompt({}, { locale })}
        />
      ) : null}
      {type === "extension" ? (
        <Input
          className={fieldClass}
          value={str(criterion.tool)}
          disabled={disabled}
          placeholder="ext__gate_check"
          onChange={event => onChange({ tool: event.target.value })}
          aria-label={m.loops_extension_tool({}, { locale })}
        />
      ) : null}
      <Label className="text-badge text-faint">
        id
        <Input
          className={`${fieldClass} mt-1`}
          value={str(criterion.id)}
          disabled={disabled}
          onChange={event => onChange({ id: event.target.value })}
          aria-label={m.loops_criterion_id({}, { locale })}
        />
      </Label>
    </div>
  );
}
