import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { LoopEnvironmentMode } from "../types";

export type FieldPath = (string | number)[];

interface FieldCommon {
  key: string;
  label: string;
  hint?: string;
}

export interface TextFieldSpec extends FieldCommon {
  type: "text" | "textarea";
  path: FieldPath;
  mono?: boolean;
  required?: boolean;
  optionalLabel?: string;
  placeholder?: string;

  reference?: boolean;
  /**
   * The field holds an object/array in the definition (rendered as JSON, parsed back
   * on edit). Set for `params`, `output_schema`, `map`, `watch`, `allowed_tools` so a
   * scalar text edit never coerces a structured field to a string (round-trip safety).
   */
  json?: boolean;

  cel?: boolean;
}

export interface NumberFieldSpec extends FieldCommon {
  type: "number";
  path: FieldPath;
  ceiling?: number;
}

export interface SelectFieldSpec extends FieldCommon {
  type: "select";
  path: FieldPath;
  options: string[];
  optionalLabel?: string;
  /**
   * A leading option that CLEARS the key instead of writing a value. Optional DSL enums
   * (`ahead_arrival`, `on_parent_close`) have no authored default, so without this the select
   * would claim the first member the moment the inspector renders — an untruthful control.
   */
  clearOption?: { value: string; label: string };
}

export interface SwitchFieldSpec extends FieldCommon {
  type: "switch";
  path: FieldPath;
  subLabel?: string;
}

export interface StaticFieldSpec extends FieldCommon {
  type: "static";
  value: string;
  badge?: string;
}

export interface HintFieldSpec {
  type: "hint";
  key: string;
  hint: string;
}

export interface CriteriaFieldSpec extends FieldCommon {
  type: "criteria";
  path: FieldPath;
  allowedTypes?: readonly ("command" | "agent-judge" | "human" | "extension")[];
}

export interface EventsFieldSpec extends FieldCommon {
  type: "events";
  path: FieldPath;
}

/**
 * One effect list (`on_retry`, `contract.on_failed`, `expires.escalate`, …). Each entry
 * is exactly one of `{emit:{kind,payload?}}` or `{tool,with}` — the editor constructs the
 * shape rather than validating it, so `effect_shape_invalid` can only come from the daemon.
 */
export interface EffectsFieldSpec extends FieldCommon {
  type: "effects";
  path: FieldPath;
}

/** The closed `wait` discriminator vocabulary (`dsl.WaitParams`). */
export const WAIT_MODES = ["for", "until", "event"] as const;
export type LoopWaitMode = (typeof WAIT_MODES)[number];

/**
 * The `wait` mode switch. It is NOT a plain select: `wait_shape_invalid` fires on any extra
 * `params` key, so selecting a mode must write the winner and clear BOTH losers in one draft
 * transition (see `waitModeEdits` + `setNodeFields`).
 */
export interface WaitModeFieldSpec extends FieldCommon {
  type: "wait-mode";
  /** The container the three discriminators live under — `["params"]`. */
  basePath: FieldPath;
  /** The discriminator currently declared, or `null` when the node declares none. */
  mode: LoopWaitMode | null;
}

/**
 * The locked environment-mode vocabulary shared by every CompozyOS surface. Wire
 * values come from the contract (`LoopEnvironmentMode`); the labels are the only
 * mode wording allowed anywhere.
 */
export const LOOP_ENVIRONMENT_MODES = [
  "root",
  "worktree",
  "per_run",
  "directory",
] as const satisfies readonly LoopEnvironmentMode[];

export const LOOP_ENVIRONMENT_MODE_LABELS = (
  locale = getLocale()
): Record<LoopEnvironmentMode, string> => ({
  root: m.loops_workspace_root({}, { locale }),
  worktree: m.loops_named_worktree({}, { locale }),
  per_run: m.loops_per_run({}, { locale }),
  directory: m.loops_directory({}, { locale }),
});

/**
 * The single execution-environment control on agent-executing nodes.
 *
 * It is not a plain select: `root` and `per_run` must carry neither
 * `worktree_ref` nor `directory`, `worktree` requires only `worktree_ref`, and
 * `directory` requires only `directory`. Switching therefore writes the winner
 * and clears the losers in one transition (`environmentModeEdits` +
 * `setNodeFields`), so no rejected intermediate shape is ever observable.
 */
export interface EnvironmentFieldSpec extends FieldCommon {
  type: "environment";
  /** The container the descriptor lives under — `["params","environment"]`. */
  basePath: FieldPath;
  /** The declared mode, or `null` when the node declares none and inherits the loop default. */
  mode: LoopEnvironmentMode | null;
  /** Label for the inherit choice. Never "None", "Unset", or "Root". */
  inheritLabel: string;
}

export const LOOP_STRATEGY_KINDS = ["wait_all", "fail_fast", "best_effort", "race"] as const;
export type LoopStrategyKind = (typeof LOOP_STRATEGY_KINDS)[number];

export interface StrategyFieldSpec extends FieldCommon {
  type: "strategy";

  basePath: FieldPath;

  kind: LoopStrategyKind | null;

  threshold: string;

  missingAcceptable: boolean;
}

export interface LoopRouteEntry {
  when: string;
  to: string;
}

export interface RoutesFieldSpec extends FieldCommon {
  type: "routes";

  path: FieldPath;

  defaultPath: FieldPath;
  routes: LoopRouteEntry[];
  defaultRoute: string;

  targets: string[];
}

export const LOOP_REVIEW_DECISIONS = ["approve", "edit", "reject", "respond"] as const;
export type LoopReviewDecision = (typeof LOOP_REVIEW_DECISIONS)[number];

export interface ReviewFieldSpec extends FieldCommon {
  type: "review";

  basePath: FieldPath;
  enabled: boolean;

  decisions: LoopReviewDecision[];
  when: string;
  prompt: string;
  agentsAllowed: boolean;
  onRejectRoute: string;
  expiresAfter: string;

  targets: string[];
}

export interface FoldFieldSpec extends FieldCommon {
  type: "fold";
  subLabel?: string;
  defaultOpen?: boolean;
  fields: FieldSpec[];
}

export type FieldSpec =
  | TextFieldSpec
  | NumberFieldSpec
  | SelectFieldSpec
  | SwitchFieldSpec
  | StaticFieldSpec
  | HintFieldSpec
  | CriteriaFieldSpec
  | EventsFieldSpec
  | EffectsFieldSpec
  | WaitModeFieldSpec
  | EnvironmentFieldSpec
  | StrategyFieldSpec
  | RoutesFieldSpec
  | ReviewFieldSpec
  | FoldFieldSpec;

/** Translate the fixed choices in the editor. Keep their DSL values intact. */
export function loopEditorChoiceLabel(choice: string, locale = getLocale()): string {
  switch (choice) {
    case "json":
      return m.loops_choice_json({}, { locale });
    case "text":
      return m.loops_choice_text({}, { locale });
    case "revise_until_clean":
      return m.loops_choice_revise_until_clean({}, { locale });
    case "fixed_passes":
      return m.loops_choice_fixed_passes({}, { locale });
    case "await":
      return m.loops_choice_await({}, { locale });
    case "detach":
      return m.loops_choice_detach({}, { locale });
    case "terminate":
      return m.loops_choice_terminate({}, { locale });
    case "cancel":
      return m.loops_choice_cancel({}, { locale });
    case "abandon":
      return m.loops_choice_abandon({}, { locale });
    case "halt":
      return m.loops_choice_halt({}, { locale });
    case "escalate":
      return m.loops_choice_escalate({}, { locale });
    case "continuous":
      return m.loops_choice_continuous({}, { locale });
    case "fresh_session":
      return m.loops_choice_fresh_session({}, { locale });
    case "fail":
      return m.loops_choice_fail({}, { locale });
    case "exit":
      return m.loops_choice_exit({}, { locale });
    case "consume_on_entry":
      return m.loops_choice_consume_on_entry({}, { locale });
    case "reject":
      return m.loops_choice_reject({}, { locale });
    case "approve":
      return m.loops_choice_approve({}, { locale });
    case "edit":
      return m.loops_choice_edit({}, { locale });
    case "respond":
      return m.loops_choice_respond({}, { locale });
    case "for":
      return m.loops_choice_for({}, { locale });
    case "until":
      return m.loops_choice_until({}, { locale });
    case "event":
      return m.loops_choice_event({}, { locale });
    case "wait_all":
      return m.loops_choice_wait_all({}, { locale });
    case "fail_fast":
      return m.loops_choice_fail_fast({}, { locale });
    case "best_effort":
      return m.loops_choice_best_effort({}, { locale });
    case "race":
      return m.loops_choice_race({}, { locale });
    default:
      return choice;
  }
}
