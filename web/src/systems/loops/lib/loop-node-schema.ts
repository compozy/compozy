import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { RawLoopNode } from "./codec";
import type { LoopDefinition } from "../types";
import {
  branchFields,
  collectFields,
  fallbackFields,
  fanOutFields,
  fileImportFields,
  inputFields,
  runAgentFields,
  runLoopFields,
  str,
  subLoopFields,
  toolActionFields,
  transformFields,
  watchEventsFields,
  watchSourceFields,
} from "./loop-node-fields";
import { gateFields } from "./loop-node-gate-fields";
import { goalFields } from "./loop-node-goal-fields";
import { reliabilityFold, triggersFold } from "./loop-node-lifecycle-fields";
import { askFields } from "./loop-node-ask-fields";
import { readReview } from "./loop-node-review-fields";
import { routeFields } from "./loop-node-route-fields";
import { readStrategy } from "./loop-node-strategy-fields";
import { gateExpiryFold, waitFields } from "./loop-node-wait-fields";

export type {
  CriteriaFieldSpec,
  EffectsFieldSpec,
  FieldPath,
  FieldSpec,
  FoldFieldSpec,
  HintFieldSpec,
  LoopReviewDecision,
  LoopStrategyKind,
  LoopWaitMode,
  NumberFieldSpec,
  ReviewFieldSpec,
  RoutesFieldSpec,
  SelectFieldSpec,
  StaticFieldSpec,
  StrategyFieldSpec,
  SwitchFieldSpec,
  TextFieldSpec,
  WaitModeFieldSpec,
} from "./loop-node-schema-types";

import type { FieldSpec } from "./loop-node-schema-types";

export interface LoopNodeFieldContext {
  forwardNodeIds?: string[];
}

function evalErrorField(locale = getLocale()): FieldSpec {
  return {
    type: "select",
    key: "on_eval_error",
    label: "on_eval_error",
    path: ["on_eval_error"],
    options: ["fail", "exit"],
    clearOption: { value: "", label: m.loops_inherit_the_loop_policy({}, { locale }) },
    hint: m.loops_what_happens_when_this_nodes_condition_cannot_be({}, { locale }),
  };
}

/** The kind-specific form for one control node, before the shared lifecycle envelope. */
function controlKindFields(
  raw: RawLoopNode,
  kind: string,
  context: LoopNodeFieldContext,
  locale = getLocale()
): FieldSpec[] | null {
  if (kind === "fan-out") return [...fanOutFields(raw, locale), readStrategy(raw, locale)];
  if (kind === "collect") return collectFields(raw, locale);
  if (kind === "gate")
    return [
      ...gateFields(raw, locale),
      gateExpiryFold(raw, undefined, undefined, locale),
      evalErrorField(locale),
    ];
  if (kind === "branch") return [...branchFields(raw, locale), evalErrorField(locale)];
  if (kind === "route") return routeFields(raw, context.forwardNodeIds ?? [], locale);
  if (kind === "ask") return askFields(raw, locale);
  if (kind === "sub-loop") return subLoopFields(raw, locale);
  if (kind === "wait") return waitFields(raw, locale);
  return null;
}

/** The kind-specific form for one action node, before the shared lifecycle envelope. */
function actionKindFields(raw: RawLoopNode, kind: string, locale = getLocale()): FieldSpec[] {
  if (kind === "goal") return goalFields(raw, locale);
  if (kind === "run-agent") return runAgentFields(raw, locale);
  if (kind === "run-loop") return runLoopFields(raw, locale);
  if (kind === "transform") return transformFields(raw, locale);
  return toolActionFields(raw, locale);
}

export function buildNodeFields(
  raw: RawLoopNode,
  definition?: Pick<LoopDefinition, "inputs" | "start">,
  context: LoopNodeFieldContext = {},
  locale = getLocale()
): FieldSpec[] {
  const nodeClass = str(raw.class);
  const kind = str(raw.kind);
  if (nodeClass === "source") {
    if (kind === "input") return inputFields(raw, Object.keys(definition?.inputs ?? {}), locale);
    if (kind === "file-import") return fileImportFields(raw, locale);
    if (kind === "watch-source") return watchSourceFields(raw, locale);
    if (kind === "watch-events") return watchEventsFields(raw, locale);
  }
  if (nodeClass === "control") {
    const kindFields = controlKindFields(raw, kind, context, locale);
    if (kindFields) {
      return [...kindFields, reliabilityFold(raw, "control", locale), triggersFold(raw, locale)];
    }
  }
  if (nodeClass === "action") {
    const variant = kind === "goal" ? "goal" : "action";

    return [
      ...actionKindFields(raw, kind, locale),
      readReview(raw, context.forwardNodeIds ?? [], locale),
      reliabilityFold(raw, variant, locale),
      triggersFold(raw, locale),
    ];
  }
  return fallbackFields(raw, locale);
}
