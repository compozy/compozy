import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { RawLoopNode } from "./codec";
import { getAtPath, type NodeFieldEdit } from "./loop-editor-draft";
import { idField, str } from "./loop-node-fields";
import type { FieldSpec, LoopRouteEntry, RoutesFieldSpec } from "./loop-node-schema-types";

export function readRoutes(raw: RawLoopNode): LoopRouteEntry[] {
  const routes = getAtPath(raw, ["routes"]);
  if (!Array.isArray(routes)) return [];
  return routes.map(entry => {
    const record =
      typeof entry === "object" && entry !== null ? (entry as Record<string, unknown>) : {};
    return { when: str(record.when), to: str(record.to) };
  });
}

export function routeFields(
  raw: RawLoopNode,
  targets: string[] = [],
  locale = getLocale()
): FieldSpec[] {
  const routesField: RoutesFieldSpec = {
    type: "routes",
    key: "routes",
    label: m.loops_routes({}, { locale }),
    path: ["routes"],
    defaultPath: ["default"],
    routes: readRoutes(raw),
    defaultRoute: str(getAtPath(raw, ["default"])),
    targets,
    hint: m.loops_evaluated_top_to_bottom_the_first_matching_condition({}, { locale }),
  };
  return [
    idField(locale),
    routesField,
    {
      type: "static",
      key: "on_eval_error",
      label: "on_eval_error",
      value: "fail",
      badge: m.loops_badge_fail_closed({}, { locale }),
      hint: m.loops_a_routing_predicate_that_cannot_be_evaluated_stops({}, { locale }),
    },
    {
      type: "hint",
      key: "hint",
      hint: m.loops_sends_the_run_down_exactly_one_branch_every({}, { locale }),
    },
  ];
}

export function routesEdit(routes: readonly LoopRouteEntry[]): NodeFieldEdit[] {
  return [{ path: ["routes"], value: routes.map(route => ({ when: route.when, to: route.to })) }];
}

export function routeDefaultEdit(target: string): NodeFieldEdit[] {
  return [{ path: ["default"], value: target === "" ? undefined : target }];
}
