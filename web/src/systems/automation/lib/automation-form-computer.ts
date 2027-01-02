/**
 * The computer of a new schedule, and the check that depends on it. A secret of the Vault and the
 * confirmation of a tool belong to one computer, so they never go to another one.
 */

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { AutomationPrecheck } from "../types";
import type { AutomationFormDraft } from "./automation-form-draft";
import {
  automationCheckChoice,
  checkHasComputerChoice,
  clearComputerChoice,
  createCheck,
  type AutomationCheckChoice,
} from "./automation-precheck";

/** Clears what belongs to the previous computer in the check, and in the kept one of each kind. */
function clearComputerChecks(
  draft: AutomationFormDraft
): Pick<AutomationFormDraft, "precheck" | "keptChecks" | "clearedChecks"> {
  const cleared = new Set(draft.clearedChecks);
  const clear = (check: AutomationPrecheck) => {
    if (checkHasComputerChoice(check)) cleared.add(automationCheckChoice(check));
    return clearComputerChoice(check);
  };
  const keptChecks: AutomationFormDraft["keptChecks"] = {};
  for (const check of Object.values(draft.keptChecks ?? {})) {
    if (check) keptChecks[automationCheckChoice(check)] = clear(check);
  }
  return {
    ...(draft.precheck ? { precheck: clear(draft.precheck) } : {}),
    keptChecks,
    clearedChecks: [...cleared],
  };
}

/**
 * The draft on the computer that runs it. That computer can change without the person, when the
 * chosen one is not available. The same computer gives the same draft.
 */
export function automationFormOnComputer(
  draft: AutomationFormDraft,
  computerId: ComputerId
): AutomationFormDraft {
  const next = normalizeComputerId(computerId);
  if (normalizeComputerId(draft.computerId) === next) return draft;
  return { ...draft, ...clearComputerChecks(draft), computerId: next };
}

/** Switches the computer of a new schedule. A project and an action belong to one computer. */
export function setAutomationFormComputer(
  draft: AutomationFormDraft,
  computerId: ComputerId
): AutomationFormDraft {
  const next = automationFormOnComputer(draft, computerId);
  if (next === draft) return draft;
  return { ...next, scope: "global", workspace_id: undefined, action_id: undefined };
}

/** Changes the check. A new secret or confirmation is a choice for the present computer. */
export function setAutomationFormCheck(
  draft: AutomationFormDraft,
  precheck: AutomationPrecheck
): AutomationFormDraft {
  const next = { ...draft, precheck };
  if (!draft.clearedChecks || !checkHasComputerChoice(precheck)) return next;
  const choice = automationCheckChoice(precheck);
  return { ...next, clearedChecks: draft.clearedChecks.filter(item => item !== choice) };
}

/** Switches the kind. The fields of each kind stay, so a person can compare two kinds. */
export function setAutomationFormCheckKind(
  draft: AutomationFormDraft,
  next: AutomationCheckChoice
): AutomationFormDraft {
  const choice = automationCheckChoice(draft.precheck);
  if (next === choice) return draft;
  const keptChecks = draft.precheck
    ? { ...draft.keptChecks, [choice]: draft.precheck }
    : draft.keptChecks;
  if (next === "none") return { ...draft, keptChecks, precheck: null };
  const precheck = keptChecks?.[next] ?? (next === "extension" ? null : createCheck(next));
  return precheck ? { ...draft, keptChecks, precheck } : draft;
}
