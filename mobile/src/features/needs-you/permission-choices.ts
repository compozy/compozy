import type { PermissionChoice } from "@compozy/client-core";

import type { ButtonVariant } from "@/components/ui";

import type { TerminalRisk } from "./terminal-request";

export const MAX_ROW = 3;
/** The places of the row, in the desktop order: refuse, allow for longer, allow one time. */
const ROW: readonly (readonly string[])[] = [
  ["reject-once", "reject-always"],
  ["allow-session", "allow-always"],
  ["allow-once"],
];
/** The computer never remembers an answer to these commands, so it does not accept one. */
const REMEMBERED: ReadonlySet<string> = new Set(["allow-always", "reject-always"]);

export interface PermissionChoiceLayout {
  /** Up to three choices that show at once. The main action is the last one. */
  row: readonly PermissionChoice[];
  /** Every other choice, under "More choices". */
  more: readonly PermissionChoice[];
}

/** Puts each choice that the agent offers in the row or under "More choices". None is lost. */
export function permissionChoiceLayout(
  offered: readonly PermissionChoice[],
  risk: TerminalRisk = "ordinary"
): PermissionChoiceLayout {
  const choices =
    risk === "ordinary" ? offered : offered.filter(({ decision }) => !REMEMBERED.has(decision));
  const offers = new Map(choices.map(choice => [choice.decision, choice]));
  const row = ROW.flatMap(place => {
    const match = place.map(decision => offers.get(decision)).find(choice => choice !== undefined);
    return match ? [match] : [];
  });
  // An agent can use its own words. The row then takes its first choices, refusals first.
  const known = row.length > 0 ? row : refusalsFirst(choices.slice(0, MAX_ROW));
  const shown = new Set(known);
  return { row: known, more: choices.filter(choice => !shown.has(choice)) };
}

function refusalsFirst(choices: readonly PermissionChoice[]): PermissionChoice[] {
  return [
    ...choices.filter(({ destructive }) => destructive),
    ...choices.filter(({ destructive }) => !destructive),
  ];
}

/**
 * One main action: the one-time approval, and only when the card shows what the person allows. A
 * command that nobody can undo gets the destructive style.
 */
export function choiceVariant(
  { decision }: PermissionChoice,
  { detailsShown, risk = "ordinary" }: { detailsShown: boolean; risk?: TerminalRisk }
): ButtonVariant {
  if (decision !== "allow-once") return "secondary";
  if (risk === "irreversible") return "destructive";
  return detailsShown ? "primary" : "secondary";
}
