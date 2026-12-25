import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { RawLoopNode } from "./codec";
import { idField } from "./loop-node-fields";
import { gateExpiryFold } from "./loop-node-wait-fields";
import type { FieldSpec } from "./loop-node-schema-types";

export function askFields(_raw: RawLoopNode, locale = getLocale()): FieldSpec[] {
  return [
    idField(locale),
    {
      type: "textarea",
      key: "ask_prompt",
      label: m.loops_prompt({}, { locale }),
      path: ["params", "prompt"],
      required: true,
      reference: true,
      hint: m.loops_what_the_responder_is_being_asked_rendered_once({}, { locale }),
    },
    {
      type: "text",
      key: "ask_context",
      label: m.loops_context({}, { locale }),
      path: ["params", "context"],
      json: true,
      hint: m.loops_extra_facts_shown_with_the_prompt_redacted_and({}, { locale }),
    },
    {
      type: "text",
      key: "ask_expect",
      label: m.loops_expected_answer_shape({}, { locale }),
      path: ["params", "expect"],
      json: true,
      required: true,
      hint: m.loops_json_schema_the_answer_must_satisfy_the_run({}, { locale }),
    },
    {
      type: "switch",
      key: "ask_responders_agents",
      label: m.loops_agents_may_answer({}, { locale }),
      path: ["params", "responders", "agents"],
      subLabel: m.loops_operators_may_always_answer_agents_are_denied_unless({}, { locale }),
    },
    gateExpiryFold(_raw, ["params", "expires"], "ask", locale),
    {
      type: "hint",
      key: "hint",
      hint: m.loops_parks_the_run_until_a_human_or_a({}, { locale }),
    },
  ];
}
