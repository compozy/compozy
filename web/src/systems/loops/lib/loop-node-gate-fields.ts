import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { RawLoopNode } from "./codec";
import { LOOP_CEILINGS } from "./loop-limits";
import { idField } from "./loop-node-fields";
import type { FieldSpec } from "./loop-node-schema-types";

const routeExample = '{"route":"node_id"}';
const haltExample = '{"action":"halt","terminal_status":"blocked"}';

export function gateFields(_raw: RawLoopNode, locale = getLocale()): FieldSpec[] {
  return [
    idField(locale),
    {
      type: "criteria",
      key: "criteria",
      label: m.loops_criteria({}, { locale }),
      path: ["criteria"],
    },
    {
      type: "select",
      key: "verdict_policy",
      label: m.loops_verdict_policy({}, { locale }),
      path: ["verdict_policy"],
      options: ["revise_until_clean", "fixed_passes"],
      hint: m.loops_revise_until_clean_requires_an_agent_judge_or({}, { locale }),
    },
    {
      type: "text",
      key: "on_pass",
      label: m.loops_on_pass_target({}, { locale }),
      path: ["on_result", "pass"],
      mono: true,
      json: true,
      placeholder: m.loops_continue_or_routeexample({ routeExample }, { locale }),
      hint: m.loops_a_string_action_advances_the_run_routeexample_must(
        { routeExample, haltExample },
        { locale }
      ),
    },
    {
      type: "text",
      key: "on_fail",
      label: m.loops_on_fail_target({}, { locale }),
      path: ["on_result", "fail"],
      mono: true,
      json: true,
      placeholder: m.loops_revise_or_routeexample({ routeExample }, { locale }),
      hint: m.loops_a_string_action_revises_or_advances_the_run(
        { routeExample, haltExample },
        { locale }
      ),
    },
    {
      type: "number",
      key: "max_revisions",
      label: m.loops_max_revisions({}, { locale }),
      path: ["max_revisions"],
      ceiling: LOOP_CEILINGS.gateMaxRevisions,
    },
    {
      type: "hint",
      key: "hint",
      hint: m.loops_the_judge_emits_a_structured_verdict_malformed_output({}, { locale }),
    },
  ];
}
