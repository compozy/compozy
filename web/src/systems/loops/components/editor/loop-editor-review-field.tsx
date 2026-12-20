import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import {
  Field,
  FieldDescription,
  FieldHeader,
  FieldLabel,
  Input,
  NativeSelect,
  NativeSelectOption,
  Switch,
  Textarea,
  ToggleGroup,
  ToggleGroupItem,
} from "@compozy/ui";

import type { NodeFieldEdit } from "../../lib/loop-editor-draft";
import { reviewEdits, type ReviewDraft } from "../../lib/loop-node-review-fields";
import {
  loopEditorChoiceLabel,
  LOOP_REVIEW_DECISIONS,
  type LoopReviewDecision,
  type ReviewFieldSpec,
} from "../../lib/loop-node-schema-types";
import type { LoopReferenceSuggestion } from "../../lib/loop-references";
import { LoopReferenceInput } from "./loop-reference-input";

export interface LoopEditorReviewFieldProps {
  spec: ReviewFieldSpec;
  disabled?: boolean;
  onChangeFields: (edits: NodeFieldEdit[]) => void;
  suggestions: readonly LoopReferenceSuggestion[];
}

const CONTROL_CLASS = "px-2.5 font-mono text-form-input";

function asDecisions(values: readonly string[]): LoopReviewDecision[] {
  return LOOP_REVIEW_DECISIONS.filter(decision => values.includes(decision));
}

export function LoopEditorReviewField({
  spec,
  disabled = false,
  onChangeFields,
  suggestions,
}: LoopEditorReviewFieldProps) {
  function apply(patch: Partial<ReviewDraft>) {
    onChangeFields(
      reviewEdits({
        enabled: spec.enabled,
        decisions: spec.decisions,
        when: spec.when,
        prompt: spec.prompt,
        agentsAllowed: spec.agentsAllowed,
        onRejectRoute: spec.onRejectRoute,
        expiresAfter: spec.expiresAfter,
        ...patch,
      })
    );
  }

  return (
    <Field className="gap-3" data-slot="loop-node-review-field" data-testid="loop-editor-review">
      <div className="flex items-center gap-3 rounded-md bg-sunken px-3 py-2.5">
        <Switch
          aria-label={spec.label}
          checked={spec.enabled}
          data-testid="loop-review-enabled"
          disabled={disabled}
          onCheckedChange={next => apply({ enabled: next })}
        />
        <span className="block text-form-label font-medium text-fg-strong">{spec.label}</span>
      </div>
      {spec.enabled ? (
        <>
          <ReviewRequestFields
            spec={spec}
            disabled={disabled}
            onApply={apply}
            suggestions={suggestions}
          />
          <ReviewOutcomeFields spec={spec} disabled={disabled} onApply={apply} />
        </>
      ) : null}
      {spec.hint ? <FieldDescription>{spec.hint}</FieldDescription> : null}
    </Field>
  );
}

interface ReviewSectionProps {
  spec: ReviewFieldSpec;
  disabled: boolean;
  onApply: (patch: Partial<ReviewDraft>) => void;
}

function ReviewRequestFields({
  spec,
  disabled,
  onApply,
  suggestions,
}: ReviewSectionProps & { suggestions: readonly LoopReferenceSuggestion[] }) {
  const locale = useLocale();

  return (
    <>
      <Field>
        <FieldHeader>
          <FieldLabel>{m.loops_decisions({}, { locale })}</FieldLabel>
        </FieldHeader>
        <ToggleGroup
          aria-label={m.loops_review_decisions({}, { locale })}
          className="flex-wrap"
          disabled={disabled}
          multiple
          onValueChange={next => onApply({ decisions: asDecisions(next) })}
          spacing={1.5}
          value={spec.decisions}
        >
          {LOOP_REVIEW_DECISIONS.map(decision => (
            <ToggleGroupItem
              className="font-mono"
              data-testid={`loop-review-decision-${decision}`}
              key={decision}
              value={decision}
              variant="outline"
            >
              {loopEditorChoiceLabel(decision, locale)}
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
        <FieldDescription>
          {m.loops_no_selection_means_approve_and_reject({}, { locale })}
        </FieldDescription>
      </Field>
      <Field>
        <FieldHeader>
          <FieldLabel>{m.loops_when({}, { locale })}</FieldLabel>
        </FieldHeader>
        <CelConditionInput
          ariaLabel={m.loops_review_when({}, { locale })}
          disabled={disabled}
          onChange={next => onApply({ when: next })}
          placeholder="true"
          suggestions={suggestions}
          testId="loop-review-when"
          value={spec.when}
        />
        <FieldDescription>
          {m.loops_a_cel_condition_that_decides_whether_the_review({}, { locale })}
        </FieldDescription>
      </Field>
      <Field>
        <FieldHeader>
          <FieldLabel>{m.loops_prompt_2({}, { locale })}</FieldLabel>
        </FieldHeader>
        <Textarea
          aria-label={m.loops_review_prompt({}, { locale })}
          className="min-h-18.5 resize-y text-form-input leading-relaxed"
          data-testid="loop-review-prompt"
          disabled={disabled}
          onChange={event => onApply({ prompt: event.target.value })}
          placeholder={m.loops_apply_the_migration_as_proposed({}, { locale })}
          value={spec.prompt}
        />
      </Field>
      <div className="flex items-center gap-3 rounded-md bg-sunken px-3 py-2.5">
        <Switch
          aria-label={m.loops_agents_may_respond({}, { locale })}
          checked={spec.agentsAllowed}
          data-testid="loop-review-agents"
          disabled={disabled}
          onCheckedChange={next => onApply({ agentsAllowed: next })}
        />
        <span className="block text-form-label font-medium text-fg-strong">
          {m.loops_agents_may_respond({}, { locale })}
        </span>
      </div>
    </>
  );
}

interface CelConditionInputProps {
  ariaLabel: string;
  disabled: boolean;
  onChange: (next: string) => void;
  placeholder: string;
  suggestions: readonly LoopReferenceSuggestion[];
  testId: string;
  value: string;
}

function CelConditionInput({
  ariaLabel,
  disabled,
  onChange,
  placeholder,
  suggestions,
  testId,
  value,
}: CelConditionInputProps) {
  if (suggestions.length === 0) {
    return (
      <Input
        aria-label={ariaLabel}
        className={CONTROL_CLASS}
        data-testid={testId}
        disabled={disabled}
        onChange={event => onChange(event.target.value)}
        placeholder={placeholder}
        type="text"
        value={value}
      />
    );
  }
  return (
    <LoopReferenceInput
      ariaLabel={ariaLabel}
      cel
      disabled={disabled}
      mono
      onChange={onChange}
      placeholder={placeholder}
      suggestions={suggestions}
      testId={testId}
      value={value}
    />
  );
}

function ReviewOutcomeFields({ spec, disabled, onApply }: ReviewSectionProps) {
  const locale = useLocale();

  const stale = spec.onRejectRoute !== "" && !spec.targets.includes(spec.onRejectRoute);
  return (
    <>
      <Field>
        <FieldHeader>
          <FieldLabel>on_reject.route</FieldLabel>
        </FieldHeader>
        <NativeSelect
          aria-label={m.loops_on_reject_route({}, { locale })}
          data-testid="loop-review-on-reject"
          disabled={disabled}
          onChange={event => onApply({ onRejectRoute: event.target.value })}
          value={spec.onRejectRoute}
        >
          <NativeSelectOption value="">
            {spec.targets.length === 0
              ? m.loops_no_forward_nodes({}, { locale })
              : m.loops_not_set({}, { locale })}
          </NativeSelectOption>
          {stale ? (
            <NativeSelectOption value={spec.onRejectRoute}>
              {spec.onRejectRoute} {m.loops_not_forward({}, { locale })}
            </NativeSelectOption>
          ) : null}
          {spec.targets.map(target => (
            <NativeSelectOption key={target} value={target}>
              {target}
            </NativeSelectOption>
          ))}
        </NativeSelect>
        <FieldDescription>
          {m.loops_where_a_rejected_run_continues_forward_nodes_only({}, { locale })}
        </FieldDescription>
      </Field>
      <Field>
        <FieldHeader>
          <FieldLabel>expires.after</FieldLabel>
        </FieldHeader>
        <Input
          aria-label={m.loops_review_expires_after({}, { locale })}
          className={`${CONTROL_CLASS} w-28`}
          data-testid="loop-review-expires"
          disabled={disabled}
          onChange={event => onApply({ expiresAfter: event.target.value })}
          placeholder="24h"
          type="text"
          value={spec.expiresAfter}
        />
      </Field>
    </>
  );
}
