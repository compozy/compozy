import { isAllowPermissionDecision } from "@compozy/client-core";

import type { SessionAsk } from "@/systems/session/asks";

import type { FleetInteraction } from "../contract";

/** Characters of the code font in one row of a question card. */
const ACTION_COLUMNS = 26;
const MOST_ACTION_ROWS = 5;
/** Three rows of the question. A longer one does not name the place completely. */
const MOST_TITLE_LENGTH = 72;

/** Rows that an action fills on a card. */
export function actionRows(action: string): number {
  let rows = 0;
  for (const line of action.split("\n")) {
    rows += Math.max(1, Math.ceil(line.length / ACTION_COLUMNS));
  }
  return rows;
}

/** The card shows this interaction completely, so nothing cuts its question. */
export function showsFullQuestion(interaction?: FleetInteraction): boolean {
  return interaction?.kind === "approval" && interaction.incomplete === undefined;
}

/**
 * What a card offers for one ask. A person allows only an action that the card shows completely, so
 * an action without room on the card opens its session, or is rejected from the card.
 */
export function cardInteraction(ask: SessionAsk): FleetInteraction {
  const { id, kind, createdAt, choices, action = "", title } = ask;
  const base = { id, kind, waitingSince: createdAt };
  const fits = actionRows(action) <= MOST_ACTION_ROWS && title.length <= MOST_TITLE_LENGTH;
  if (kind === "approval" && (ask.incomplete || !fits)) {
    const rejections = choices?.filter(choice => !isAllowPermissionDecision(choice.id)) ?? [];
    return {
      ...base,
      ...(rejections.length > 0 ? { choices: rejections } : {}),
      incomplete: ask.incomplete ?? { hiddenFields: [] },
    };
  }
  return { ...base, ...(choices ? { choices } : {}), ...(action ? { action } : {}) };
}
