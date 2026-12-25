import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { type LoopGraphNode, nodeClassLabel } from "./loop-graph";

/**
 * Plain words for a node, owned by nobody in particular.
 *
 * The panel, the DAG, the roster, the lifecycle rows, the inventory and the verb
 * bridge all name the same nodes. Letting one concrete projection own the naming
 * made every other projection depend on that view's refactors, so the labels sit
 * here instead — pure, view-free, and safe for any consumer to import.
 */

/** `fix_batches` → "fix batches" — the generic humanization of a node id. */
export function humanizeLoopNodeId(nodeId: string): string {
  return nodeId.replace(/[_-]+/g, " ").trim();
}

/** Plain words for the authored kind. The DSL spelling stays in the definition. */
const createKindLabels = (locale = getLocale()): Record<string, string> => ({
  "run-agent": m.loops_agent({}, { locale }),
  "fan-out": m.loops_fan_out_2({}, { locale }),
  gate: m.loops_gate_2({}, { locale }),
  collect: m.loops_collect_2({}, { locale }),
  route: m.loops_route_2({}, { locale }),
  ask: m.loops_ask_2({}, { locale }),
  wait: m.loops_wait_2({}, { locale }),
  goal: m.loops_goal_2({}, { locale }),
  transform: m.loops_transform_2({}, { locale }),
  "run-loop": m.loops_child_run({}, { locale }),
  "sub-loop": m.loops_sub_loop_2({}, { locale }),
  "watch-source": m.loops_watch({}, { locale }),
  "watch-events": m.loops_watch({}, { locale }),
  "file-import": m.loops_file_import_2({}, { locale }),
  input: m.loops_input_2({}, { locale }),
});

export function loopDagKindLabel(node: LoopGraphNode | undefined, locale = getLocale()): string {
  if (!node) return m.loops_step({}, { locale });
  return kindLabelsForLocale(locale)[node.kind] ?? nodeClassLabel(node, locale);
}

const kindLabelsByLocale = new Map<string, ReturnType<typeof createKindLabels>>();
function kindLabelsForLocale(locale = getLocale()) {
  let value = kindLabelsByLocale.get(locale);
  if (!value) {
    value = createKindLabels(locale);
    kindLabelsByLocale.set(locale, value);
  }
  return value;
}
