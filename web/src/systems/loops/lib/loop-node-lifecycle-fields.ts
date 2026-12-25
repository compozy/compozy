import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { RawLoopNode } from "./codec";
import type { EffectsFieldSpec, FieldPath, FieldSpec } from "./loop-node-schema-types";

/** Which reliability keys a node class may author. */
export type LoopLifecycleVariant = "action" | "goal" | "control";

/** The six node lifecycle triggers, in `dsl.TriggerEffects` declaration order. */
const NODE_TRIGGERS: { key: string; label: string }[] = [
  { key: "on_retry", label: "on_retry" },
  { key: "on_success", label: "on_success" },
  { key: "on_pause", label: "on_pause" },
  { key: "on_timeout", label: "on_timeout" },
  { key: "on_cancel", label: "on_cancel" },
  { key: "on_quarantine", label: "on_quarantine" },
];

/** One effect-list descriptor at a raw-node path. */
export function effectsField(key: string, label: string, path: FieldPath): EffectsFieldSpec {
  return { type: "effects", key, label, path };
}

function deadlineField(locale = getLocale()): FieldSpec {
  return {
    type: "text",
    key: "deadline",
    label: m.loops_deadline_total({}, { locale }),
    path: ["deadline"],
    mono: true,
    optionalLabel: m.loops_optional({}, { locale }),
    placeholder: "2h",
    hint: m.loops_total_budget_across_every_attempt_and_backoff_wait({}, { locale }),
  };
}

function retryFields(locale = getLocale()): FieldSpec[] {
  return [
    {
      type: "number",
      key: "max_attempts",
      label: m.loops_retry_max_attempts({}, { locale }),
      path: ["retry", "max_attempts"],
      hint: m.loops_attempts_in_total_not_extra_tries_leave_empty({}, { locale }),
    },
    {
      type: "text",
      key: "backoff_base",
      label: m.loops_retry_backoff_base({}, { locale }),
      path: ["retry", "backoff", "base"],
      mono: true,
      optionalLabel: m.loops_optional({}, { locale }),
      placeholder: "30s",
    },
    {
      type: "text",
      key: "backoff_max",
      label: m.loops_retry_backoff_max({}, { locale }),
      path: ["retry", "backoff", "max"],
      mono: true,
      optionalLabel: m.loops_optional({}, { locale }),
      placeholder: "5m",
      hint: m.loops_the_growing_pause_between_attempts_capped_here_the({}, { locale }),
    },
    {
      type: "textarea",
      key: "non_retryable",
      label: m.loops_retry_non_retryable({}, { locale }),
      path: ["retry", "non_retryable"],
      mono: true,
      json: true,
      optionalLabel: m.loops_optional_list_of_strings({}, { locale }),
      placeholder: '["tool_invalid_input"]',
      hint: m.loops_failure_classes_or_machine_codes_that_skip_retries({}, { locale }),
    },
  ];
}

function resultContractFields(locale = getLocale()): FieldSpec[] {
  return [
    {
      type: "text",
      key: "result_failure_field",
      label: "result_contract · failure_field",
      path: ["result_contract", "failure_field"],
      mono: true,
      optionalLabel: m.loops_optional({}, { locale }),
      placeholder: "err",
      hint: m.loops_where_the_output_payload_reports_failure_so_a({}, { locale }),
    },
    {
      type: "text",
      key: "result_message_field",
      label: "result_contract · message_field",
      path: ["result_contract", "message_field"],
      mono: true,
      optionalLabel: m.loops_optional({}, { locale }),
      placeholder: "err.message",
    },
  ];
}

function errorPolicyFields(locale = getLocale()): FieldSpec[] {
  return [
    {
      type: "text",
      key: "on_error_route",
      label: "on_error · route",
      path: ["on_error", "route"],
      mono: true,
      optionalLabel: m.loops_optional({}, { locale }),
      placeholder: m.loops_next_node_id({}, { locale }),
      hint: m.loops_a_forward_only_edge_target_taken_after_retries({}, { locale }),
    },
    {
      type: "switch",
      key: "on_error_allow_fail",
      label: "on_error · allow_fail",
      path: ["on_error", "allow_fail"],
      subLabel: m.loops_absorb_the_failure_and_continue_instead_of_routing({}, { locale }),
    },
    effectsField("on_error_effects", "on_error · effects", ["on_error", "effects"]),
  ];
}

/** The reliability fold for one node class. */
export function reliabilityFold(
  _raw: RawLoopNode,
  variant: LoopLifecycleVariant,
  locale = getLocale()
): FieldSpec {
  if (variant === "control") {
    return {
      type: "fold",
      key: "error_handling",
      label: m.loops_error_handling({}, { locale }),
      subLabel: "on_error",
      fields: errorPolicyFields(locale),
    };
  }
  if (variant === "goal") {
    return {
      type: "fold",
      key: "reliability",
      label: m.loops_reliability({}, { locale }),
      subLabel: "result_contract · on_error",
      defaultOpen: true,
      fields: [
        {
          type: "hint",
          key: "goal_retry_hint",
          hint: m.loops_a_goal_node_owns_its_own_attempt_budget({}, { locale }),
        },
        ...resultContractFields(locale),
        ...errorPolicyFields(locale),
      ],
    };
  }
  return {
    type: "fold",
    key: "reliability",
    label: m.loops_reliability({}, { locale }),
    subLabel: "deadline · retry · result_contract · on_error",
    defaultOpen: true,
    fields: [
      deadlineField(locale),
      ...retryFields(locale),
      ...resultContractFields(locale),
      ...errorPolicyFields(locale),
    ],
  };
}

/** The six node triggers as plain effect lists. */
export function triggersFold(_raw: RawLoopNode, locale = getLocale()): FieldSpec {
  return {
    type: "fold",
    key: "reactions",
    label: m.loops_reactions({}, { locale }),
    subLabel: "on_retry · on_success · on_pause · on_timeout · on_cancel · on_quarantine",
    fields: [
      {
        type: "hint",
        key: "reactions_hint",
        hint: m.loops_effects_are_fail_open_and_observe_only_a({}, { locale }),
      },
      ...NODE_TRIGGERS.map(trigger => effectsField(trigger.key, trigger.label, [trigger.key])),
    ],
  };
}
