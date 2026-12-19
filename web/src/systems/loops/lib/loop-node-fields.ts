import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { RawLoopNode } from "./codec";
import { environmentFields } from "./loop-node-environment-fields";
import type { FieldSpec, TextFieldSpec } from "./loop-node-schema-types";

export function str(value: unknown): string {
  if (typeof value === "string") return value;
  if (typeof value === "number" || typeof value === "boolean") return String(value);
  return "";
}

export function idField(locale = getLocale()): TextFieldSpec {
  return {
    type: "text",
    key: "id",
    label: m.loops_node_id_2({}, { locale }),
    path: ["id"],
    mono: true,
  };
}

export function inputFields(
  raw: RawLoopNode,
  inputNames: string[],
  locale = getLocale()
): FieldSpec[] {
  const current = str(raw.input_ref);
  const options = current && !inputNames.includes(current) ? [current, ...inputNames] : inputNames;
  const refField: FieldSpec =
    options.length > 0
      ? {
          type: "select",
          key: "input_ref",
          label: m.loops_input_ref({}, { locale }),
          path: ["input_ref"],
          options,
          hint: m.loops_the_declared_loop_input_this_node_exposes_into({}, { locale }),
        }
      : {
          type: "text",
          key: "input_ref",
          label: m.loops_input_ref({}, { locale }),
          path: ["input_ref"],
          mono: true,
          hint: m.loops_must_name_a_declared_input_add_inputs_in({}, { locale }),
        };
  return [
    idField(locale),
    refField,
    {
      type: "static",
      key: "produces",
      label: m.loops_produces({}, { locale }),
      value: `nodes.${str(raw.id)}.output`,
      badge: m.loops_badge_derived({}, { locale }),
    },
    {
      type: "hint",
      key: "hint",
      hint: m.loops_exposes_a_declared_typed_input_into_the_graph({}, { locale }),
    },
  ];
}

export function fileImportFields(raw: RawLoopNode, locale = getLocale()): FieldSpec[] {
  return [
    idField(locale),
    {
      type: "text",
      key: "pattern",
      label: m.loops_pattern({}, { locale }),
      path: ["pattern"],
      mono: true,
      reference: true,
      hint: m.loops_template_over_the_loop_namespace_globs_workspace_files({}, { locale }),
    },
    {
      type: "select",
      key: "parse",
      label: m.loops_parse({}, { locale }),
      path: ["parse"],
      options: ["json", "text"],
    },
    {
      type: "static",
      key: "produces",
      label: m.loops_produces({}, { locale }),
      value: `nodes.${str(raw.id)}.output`,
      badge: m.loops_badge_derived({}, { locale }),
    },
    {
      type: "hint",
      key: "hint",
      hint: m.loops_large_payloads_are_never_inlined_files_land_in({}, { locale }),
    },
  ];
}

export function watchSourceFields(raw: RawLoopNode, locale = getLocale()): FieldSpec[] {
  return [
    idField(locale),
    {
      type: "textarea",
      key: "watch",
      label: m.loops_watch_spec({}, { locale }),
      path: ["watch"],
      mono: true,
      json: true,
      hint: m.loops_the_poll_ready_settle_confirm_watch_specification({}, { locale }),
    },
    {
      type: "static",
      key: "produces",
      label: m.loops_produces({}, { locale }),
      value: `nodes.${str(raw.id)}.output`,
      badge: m.loops_badge_derived({}, { locale }),
    },
  ];
}

export function watchEventsFields(raw: RawLoopNode, locale = getLocale()): FieldSpec[] {
  return [
    idField(locale),
    {
      type: "events",
      key: "events",
      label: m.loops_subscriptions({}, { locale }),
      path: ["events"],
      hint: m.loops_one_or_more_internal_event_subscriptions_each_names({}, { locale }),
    },
    {
      type: "static",
      key: "produces",
      label: m.loops_produces({}, { locale }),
      value: `nodes.${str(raw.id)}.output`,
      badge: m.loops_badge_derived({}, { locale }),
    },
    {
      type: "hint",
      key: "hint",
      hint: m.loops_parks_the_loop_at_zero_cost_until_a({}, { locale }),
    },
  ];
}

export function fanOutFields(_raw: RawLoopNode, locale = getLocale()): FieldSpec[] {
  return [
    idField(locale),
    {
      type: "text",
      key: "collection",
      label: m.loops_collection({}, { locale }),
      path: ["collection"],
      mono: true,
      reference: true,
      hint: m.loops_template_resolving_to_a_finite_collection_validated_against({}, { locale }),
    },
    {
      type: "number",
      key: "batch_size",
      label: m.loops_batch_size({}, { locale }),
      path: ["batch_size"],
    },
    {
      type: "number",
      key: "max_parallel",
      label: m.loops_max_parallel({}, { locale }),
      path: ["max_parallel"],
    },
    { type: "text", key: "bind_as", label: m.loops_item_name({}, { locale }), path: ["bind_as"] },
    {
      type: "text",
      key: "index_as",
      label: m.loops_index_name({}, { locale }),
      path: ["index_as"],
    },
    {
      type: "number",
      key: "max_fan_out",
      label: m.loops_max_fan_out({}, { locale }),
      path: ["max_fan_out"],
      hint: m.loops_required_positive_author_bound_on_the_total_logical({}, { locale }),
    },
    {
      type: "hint",
      key: "hint",
      hint: m.loops_fans_the_collection_into_batch_branches_item_and({}, { locale }),
    },
  ];
}

export function collectFields(_raw: RawLoopNode, locale = getLocale()): FieldSpec[] {
  return [
    idField(locale),
    {
      type: "static",
      key: "joins",
      label: m.loops_joins({}, { locale }),
      value: m.loops_paired_fan_out({}, { locale }),
      badge: m.loops_badge_barrier({}, { locale }),
    },
    {
      type: "hint",
      key: "hint",
      hint: m.loops_barrier_that_waits_for_every_fanned_branch_before({}, { locale }),
    },
  ];
}

export function branchFields(_raw: RawLoopNode, locale = getLocale()): FieldSpec[] {
  return [
    idField(locale),
    {
      type: "text",
      key: "condition",
      label: m.loops_condition({}, { locale }),
      path: ["condition"],
      mono: true,
      reference: true,
      cel: true,
      hint: m.loops_a_cel_boolean_over_the_loop_namespace_autocompleted({}, { locale }),
    },
  ];
}

export function subLoopFields(_raw: RawLoopNode, locale = getLocale()): FieldSpec[] {
  return [
    idField(locale),
    {
      type: "static",
      key: "body",
      label: m.loops_nested_body({}, { locale }),
      value: m.loops_inline_sub_loop({}, { locale }),
      badge: m.loops_badge_nested({}, { locale }),
    },
    {
      type: "hint",
      key: "hint",
      hint: m.loops_an_in_graph_nested_body_cross_definition_composition({}, { locale }),
    },
  ];
}

export function runAgentFields(raw: RawLoopNode, locale = getLocale()): FieldSpec[] {
  return [
    idField(locale),
    {
      type: "text",
      key: "agent",
      label: m.loops_agent_2({}, { locale }),
      path: ["params", "agent"],
      mono: true,
      required: true,
      reference: true,
      hint: m.loops_interpolable_agent_profile_ref_the_profile_stays_the({}, { locale }),
    },
    {
      type: "textarea",
      key: "prompt",
      label: m.loops_prompt({}, { locale }),
      path: ["params", "prompt"],
      mono: true,
      required: true,
      reference: true,
      hint: m.loops_the_nodes_work_order_a_template_over_the({ opening }, { locale }),
    },
    {
      type: "textarea",
      key: "output_schema",
      label: m.loops_output_schema({}, { locale }),
      path: ["params", "output_schema"],
      mono: true,
      json: true,
      optionalLabel: m.loops_optional_json_schema({}, { locale }),
      hint: m.loops_structured_harvest_a_validation_failure_feeds_one_free({}, { locale }),
    },
    {
      type: "fold",
      key: "overrides",
      label: m.loops_overrides({}, { locale }),
      subLabel: "model · allowed_tools · max_turns",
      fields: [
        {
          type: "text",
          key: "model",
          label: "model",
          path: ["params", "model"],
          mono: true,
          placeholder: m.loops_profile_default({}, { locale }),
        },
        {
          type: "text",
          key: "allowed_tools",
          label: "allowed_tools",
          path: ["params", "allowed_tools"],
          mono: true,
          json: true,
          placeholder: m.loops_profile_default({}, { locale }),
        },
        { type: "number", key: "max_turns", label: "max_turns", path: ["params", "max_turns"] },
      ],
    },
    ...environmentFields(raw, m.loops_inherit({}, { locale }), locale),
    {
      type: "switch",
      key: "isolated",
      label: m.loops_isolated_session({}, { locale }),
      path: ["session", "isolated"],
      subLabel: m.loops_each_task_runs_in_its_own_one_shot({}, { locale }),
    },
    {
      type: "text",
      key: "timeout",
      label: m.loops_timeout({}, { locale }),
      path: ["timeout"],
      mono: true,
      hint: m.loops_per_attempt_must_not_exceed_the_deadline_in({}, { locale }),
    },
    {
      type: "static",
      key: "produces",
      label: m.loops_produces({}, { locale }),
      value: `nodes.${str(raw.id)}.output`,
      badge: m.loops_from_schema({}, { locale }),
    },
  ];
}

export function runLoopFields(_raw: RawLoopNode, locale = getLocale()): FieldSpec[] {
  return [
    idField(locale),
    {
      type: "text",
      key: "loop",
      label: m.loops_loop({}, { locale }),
      path: ["params", "loop"],
      mono: true,
      required: true,
      reference: true,
      hint: m.loops_the_child_loop_name_interpolable_so_the_executor({}, { locale }),
    },
    {
      type: "select",
      key: "mode",
      label: m.loops_mode({}, { locale }),
      path: ["params", "mode"],
      options: ["await", "detach"],
    },
    {
      type: "textarea",
      key: "inputs",
      label: m.loops_inputs({}, { locale }),
      path: ["params", "inputs"],
      mono: true,
      json: true,
      optionalLabel: m.loops_optional_template_interpolated_map({}, { locale }),
      hint: m.loops_the_child_loops_declared_inputs_each_value_template({}, { locale }),
    },
    {
      type: "textarea",
      key: "config_overrides",
      label: m.loops_child_config_overrides({}, { locale }),
      path: ["params", "config_overrides"],
      mono: true,
      json: true,
      optionalLabel: m.loops_optional_child_only_json({}, { locale }),
      placeholder: '{"iteration_cap": 4, "budget_tokens": 250000}',
      hint: m.loops_these_settings_apply_only_to_this_child_run({}, { locale }),
    },
    {
      type: "select",
      key: "on_parent_close",
      label: "on_parent_close",
      path: ["on_parent_close"],
      options: ["terminate", "cancel", "abandon"],
      clearOption: { value: "", label: m.loops_engine_default_terminate({}, { locale }) },
      hint: m.loops_what_happens_to_the_child_when_this_run({}, { locale }),
    },
    {
      type: "hint",
      key: "hint",
      hint: m.loops_await_yields_and_rewakes_never_a_held_lease({}, { locale }),
    },
  ];
}

export function transformFields(_raw: RawLoopNode, locale = getLocale()): FieldSpec[] {
  return [
    idField(locale),
    {
      type: "textarea",
      key: "map",
      label: m.loops_map({}, { locale }),
      path: ["params", "map"],
      mono: true,
      json: true,
      hint: m.loops_pure_declarative_reshaping_each_output_key_is_variants(
        { variants },
        { locale }
      ),
    },
  ];
}

export function toolActionFields(_raw: RawLoopNode, locale = getLocale()): FieldSpec[] {
  return [
    idField(locale),
    {
      type: "text",
      key: "kind",
      label: m.loops_tool({}, { locale }),
      path: ["kind"],
      mono: true,
      required: true,
      hint: m.loops_the_literal_toolid_this_action_calls_e_g({}, { locale }),
    },
    {
      type: "textarea",
      key: "params",
      label: m.loops_params({}, { locale }),
      path: ["params"],
      mono: true,
      json: true,
      hint: m.loops_the_tools_input_arguments_template_interpolated_a_schema({}, { locale }),
    },
    {
      type: "hint",
      key: "hint",
      hint: m.loops_an_actions_kind_is_the_tool_it_calls({}, { locale }),
    },
  ];
}

/** The id + kind static fallback for an unrecognized class/kind. */
export function fallbackFields(raw: RawLoopNode, locale = getLocale()): FieldSpec[] {
  const nodeClass = str(raw.class);
  const kind = str(raw.kind);
  return [
    idField(locale),
    {
      type: "static",
      key: "kind",
      label: m.loops_kind({}, { locale }),
      value: kind || "—",
      badge: nodeClass || m.loops_node({}, { locale }),
    },
  ];
}

const opening = "{{";
const variants = "{ from } | { value } | { template }";
