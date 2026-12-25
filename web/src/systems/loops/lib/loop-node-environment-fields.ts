import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { LoopEnvironmentMode, LoopEnvironmentSpec } from "../types";
import type { RawLoopNode } from "./codec";
import { getAtPath, type NodeFieldEdit } from "./loop-editor-draft";
import {
  LOOP_ENVIRONMENT_MODE_LABELS,
  LOOP_ENVIRONMENT_MODES,
  type EnvironmentFieldSpec,
  type FieldSpec,
} from "./loop-node-schema-types";

/**
 * The one execution-environment control on agent-executing nodes (`run-agent`,
 * `goal`). It replaced the retired `params.cwd` field outright — a definition
 * still carrying `cwd` fails validation with `environment_cwd_removed`, and
 * there is never a second directory field anywhere on a node.
 */

const ENVIRONMENT_BASE_PATH = ["params", "environment"] as const;

/** Daemon `environment_cwd_removed` payload. Web authors nothing here. */
export const ENVIRONMENT_CWD_REMOVED_CODE = "environment_cwd_removed";
export const ENVIRONMENT_CWD_REMOVED_MESSAGE = (locale = getLocale()) =>
  m.loops_params_cwd_is_retired_use_params_environment_directory({}, { locale });

function environmentPath(key: string): (string | number)[] {
  return [...ENVIRONMENT_BASE_PATH, key];
}

/** The mode this node declares, or `null` when it declares none (inherits the loop default). */
export function environmentMode(raw: RawLoopNode): LoopEnvironmentMode | null {
  const value = getAtPath(raw, environmentPath("mode"));
  if (typeof value !== "string") return null;
  return LOOP_ENVIRONMENT_MODES.find(mode => mode === value) ?? null;
}

export function hasRetiredCwd(raw: RawLoopNode): boolean {
  const params = raw.params;
  if (typeof params !== "object" || params === null) return false;
  return (params as Record<string, unknown>).cwd !== undefined;
}

/**
 * Writes the chosen mode and clears whichever companion key the daemon forbids
 * for it, in one edit. `root` and `per_run` carry neither companion; `worktree`
 * carries only `worktree_ref`; `directory` carries only `directory`. Choosing
 * any environment also drops retired `params.cwd`.
 */
export function environmentModeEdits(
  raw: RawLoopNode,
  mode: LoopEnvironmentMode | null
): NodeFieldEdit[] {
  const clearCwd: NodeFieldEdit = { path: ["params", "cwd"], value: undefined };
  if (mode === null) {
    // Clearing the whole descriptor is what "inherit the loop default" means —
    // an empty object would still be a declaration.
    return [{ path: [...ENVIRONMENT_BASE_PATH], value: undefined }, clearCwd];
  }
  const carriedRef = getAtPath(raw, environmentPath("worktree_ref"));
  const carriedDirectory = getAtPath(raw, environmentPath("directory"));
  return [
    { path: environmentPath("mode"), value: mode },
    {
      path: environmentPath("worktree_ref"),
      value: mode === "worktree" ? (carriedRef ?? "") : undefined,
    },
    {
      path: environmentPath("directory"),
      value: mode === "directory" ? (carriedDirectory ?? "") : undefined,
    },
    clearCwd,
  ];
}

/** Mode-specific inspector hint. Inherit has none. */
export function environmentHint(
  mode: LoopEnvironmentMode | null,
  loopDefault?: LoopEnvironmentSpec,
  locale = getLocale()
): string | undefined {
  if (mode === "root") {
    return m.loops_runs_at_the_workspace_root_part_of_the({}, { locale });
  }
  if (mode === "worktree") {
    if (!loopDefault) return undefined;
    return m.loops_overrides_the_loop_default_value_for_this_node(
      { value: LOOP_ENVIRONMENT_MODE_LABELS(locale)[loopDefault.mode] },
      { locale }
    );
  }
  if (mode === "per_run") {
    return m.loops_name_and_branch_are_generated_at_run_start({}, { locale });
  }
  if (mode === "directory") {
    return m.loops_resolved_when_the_run_starts_type_opening_to({ opening }, { locale });
  }
  return undefined;
}

/** The Environment descriptor. Companion inputs belong to the environment renderer. */
export function environmentFields(
  raw: RawLoopNode,
  inheritLabel: string,
  locale = getLocale()
): FieldSpec[] {
  const mode = environmentMode(raw);
  const descriptor: EnvironmentFieldSpec = {
    type: "environment",
    key: "environment",
    label: m.loops_environment({}, { locale }),
    basePath: [...ENVIRONMENT_BASE_PATH],
    mode,
    inheritLabel,
  };
  return [descriptor];
}

const opening = "{{";
