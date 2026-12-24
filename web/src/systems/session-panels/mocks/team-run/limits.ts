/** The form that the program sends for the limits of a swarm. */
import type { TeamRun } from "../../lib/team-run/types";
import type { PanelAction, PanelBlock } from "../../types";
import { teamAction } from "./build-run";

const SAVE_LIMITS: PanelAction = {
  ...teamAction("limits", "Save limits"),
  fields: ["live_members", "spend_tokens", "helpers"],
};

/** The program refuses a number of members that is out of its range. */
export const LIMITS_OUT_OF_RANGE = {
  members: 80,
  actionId: SAVE_LIMITS.id,
  message: "Invalid live_members: use an integer from 1 to 64.",
};

export function limitsForm(run: TeamRun, members: number | undefined): PanelBlock {
  const limit = run.usage?.limit ?? undefined;
  const remove = teamAction("limits-remove-spend", "Remove spend limit");
  return {
    type: "form",
    id: SAVE_LIMITS.id,
    role: "limits",
    title: "Limits",
    fields: [
      { id: "live_members", label: "Live members (1–64)", type: "number", default: members },
      { id: "spend_tokens", label: "Spend limit (tokens)", type: "number", default: limit },
      { id: "helpers", label: "Allow members to add helpers", type: "toggle", default: true },
    ],
    submit: { action: SAVE_LIMITS },
    blocks: limit === undefined ? [] : [{ type: "action", action: remove }],
  };
}
