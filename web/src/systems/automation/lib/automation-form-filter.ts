import { getLocale } from "@compozy/i18n";
/**
 * The conditions of an event or a link in the editor. A saved exact condition stays exact until the
 * person changes its operator. Each new condition is a typed rule.
 */

import { automationFormRules } from "./automation-form-conditions";
import {
  automationFormEventDef,
  automationFormTriggerDraft,
  DEFAULT_EVENT,
  type AutomationFormDraft,
} from "./automation-form-draft";
import type { SampleEvent } from "./automation-filter-match";
import type { FilterRuleRow } from "./automation-filter-rules";
import { buildSampleEvent } from "./trigger-preview";

/** Changes the typed rules. A link with rules of its own no longer keeps a ready trigger. */
export function setAutomationFormRules(
  draft: AutomationFormDraft,
  rules: FilterRuleRow[]
): AutomationFormDraft {
  if (!draft.template_id || draft.start === "event") return { ...draft, rules };
  const { template_id: _template, template_config: _config, ...rest } = draft;
  return { ...rest, event: DEFAULT_EVENT, rules };
}

/** Gives an exact condition an operator. It becomes the first typed rule, with the same identity. */
export function setAutomationConditionOperator(
  draft: AutomationFormDraft,
  id: string,
  op: string
): AutomationFormDraft {
  const condition = draft.conditions.find(item => item.id === id);
  if (!condition) return draft;
  const text = op === "exists" ? "true" : condition.value;
  const rule: FilterRuleRow = { id, field: condition.key, op, text };
  return setAutomationFormRules(
    { ...draft, conditions: draft.conditions.filter(item => item.id !== id) },
    [rule, ...automationFormRules(draft)]
  );
}

/** The example that the conditions are compared with. `null` when CompozyOS has no example. */
export function automationFormSample(
  draft: AutomationFormDraft,
  templateData: SampleEvent["data"] | undefined,
  locale = getLocale()
): SampleEvent | null {
  if (!templateData && !automationFormEventDef(draft, locale)) return null;
  const event = buildSampleEvent(automationFormTriggerDraft(draft), locale);
  return templateData ? { ...event, data: templateData } : event;
}
