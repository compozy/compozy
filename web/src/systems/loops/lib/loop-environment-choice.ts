import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { LOOP_ENVIRONMENT_MODE_LABELS } from "./loop-node-schema-types";
import type { LoopEnvironmentMode, LoopEnvironmentSpec } from "../types";

export const INHERIT_ENVIRONMENT = "__inherit__";
export type LoopEnvironmentChoice = LoopEnvironmentMode | typeof INHERIT_ENVIRONMENT;

const WEB_EDITABLE_ENVIRONMENT_MODES = ["root", "worktree"] as const;

function isReadOnlyWebMode(
  mode: LoopEnvironmentChoice
): mode is Extract<LoopEnvironmentMode, "directory" | "per_run"> {
  return mode === "directory" || mode === "per_run";
}

export function loopEnvironmentItems(
  gitBacked: boolean,
  disabled: boolean,
  current: LoopEnvironmentChoice,
  locale = getLocale()
) {
  const items = [
    {
      value: INHERIT_ENVIRONMENT as LoopEnvironmentChoice,
      label: m.loops_inherit({}, { locale }),
      disabled,
    },
    ...WEB_EDITABLE_ENVIRONMENT_MODES.map(mode => ({
      value: mode as LoopEnvironmentChoice,
      label: LOOP_ENVIRONMENT_MODE_LABELS(locale)[mode],
      disabled: disabled || (!gitBacked && mode === "worktree"),
    })),
  ];
  if (isReadOnlyWebMode(current)) {
    items.push({
      value: current,
      label: m.loops_value_read_only(
        { value: LOOP_ENVIRONMENT_MODE_LABELS(locale)[current] },
        { locale }
      ),
      disabled: true,
    });
  }
  return items;
}

export function environmentSpecForChoice(
  choice: LoopEnvironmentChoice,
  current: LoopEnvironmentSpec | null
): LoopEnvironmentSpec | null {
  if (choice === INHERIT_ENVIRONMENT) return null;
  if (choice === "worktree") {
    return { mode: choice, worktree_ref: current?.worktree_ref ?? "" };
  }
  if (choice === "directory") {
    return { mode: choice, directory: current?.directory ?? "" };
  }
  return { mode: choice };
}
