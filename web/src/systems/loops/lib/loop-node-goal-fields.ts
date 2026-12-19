import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { RawLoopNode } from "./codec";
import { environmentFields } from "./loop-node-environment-fields";
import type { FieldSpec } from "./loop-node-schema-types";

function nodeID(value: unknown): string {
  if (typeof value === "string") return value;
  if (typeof value === "number" || typeof value === "boolean") return String(value);
  return "";
}

export function goalFields(raw: RawLoopNode, locale = getLocale()): FieldSpec[] {
  return [
    { type: "text", key: "id", label: m.loops_node_id_2({}, { locale }), path: ["id"], mono: true },
    {
      type: "text",
      key: "agent",
      label: m.loops_agent_2({}, { locale }),
      path: ["params", "agent"],
      mono: true,
      required: true,
      reference: true,
    },
    {
      type: "textarea",
      key: "objective",
      label: m.loops_objective({}, { locale }),
      path: ["params", "objective"],
      required: true,
      reference: true,
    },
    {
      type: "criteria",
      key: "judge",
      label: m.loops_judge_criteria({}, { locale }),
      path: ["params", "judge"],
      allowedTypes: ["command", "agent-judge", "extension"],
      hint: m.loops_goal_v1_rejects_human_criteria_use_command_agent({}, { locale }),
    },
    {
      type: "number",
      key: "max_turns",
      label: m.loops_max_turns({}, { locale }),
      path: ["params", "max_turns"],
    },
    {
      type: "select",
      key: "on_exhausted",
      label: m.loops_on_exhausted({}, { locale }),
      path: ["params", "on_exhausted"],
      options: ["halt", "escalate"],
    },
    {
      type: "select",
      key: "session_mode",
      label: m.loops_session_mode({}, { locale }),
      path: ["session", "mode"],
      options: ["continuous"],
      hint: m.loops_goal_turns_reuse_one_durable_continuous_session_binding({}, { locale }),
    },
    ...environmentFields(raw, m.loops_inherit({}, { locale }), locale),
    {
      type: "fold",
      key: "retry",
      label: m.loops_operational_retry({}, { locale }),
      subLabel: m.loops_pre_submit_only({}, { locale }),
      fields: [
        {
          type: "number",
          key: "max_attempts",
          label: m.loops_max_attempts({}, { locale }),
          path: ["retry", "max_attempts"],
        },
        {
          type: "select",
          key: "on_failure",
          label: m.loops_on_failure({}, { locale }),
          path: ["retry", "on_failure"],
          options: ["fresh_session"],
        },
      ],
    },
    {
      type: "textarea",
      key: "output_schema",
      label: m.loops_output_schema({}, { locale }),
      path: ["params", "output_schema"],
      mono: true,
      json: true,
      optionalLabel: m.loops_optional_json_schema({}, { locale }),
    },
    {
      type: "static",
      key: "produces",
      label: m.loops_produces({}, { locale }),
      value: `nodes.${nodeID(raw.id)}.output`,
      badge: m.loops_goal_result({}, { locale }),
    },
  ];
}
