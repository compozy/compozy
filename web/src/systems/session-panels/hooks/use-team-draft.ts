import { useSelector } from "@xstate/store-react";
import { useEffect } from "react";

import type { TeamFocus } from "../lib/team-run/types";
import { teamDraftKey } from "../stores/panel-drafts-store";
import { usePanelDrafts, type PanelDraftSlot } from "./use-panel-draft";

export interface UseTeamDraftInput {
  swarmId: string;
  /** The text of the field without a recipient. */
  initial: string;
  /** Another surface asked to write to a member or a group. */
  request?: Extract<TeamFocus, { tab: "messages" }>;
}

/**
 * The text of the operator for one swarm and one recipient. The recipient stays after a change of the
 * tab, until the message goes or another surface names a new one.
 */
export function useTeamDraft({ swarmId, initial, request }: UseTeamDraftInput): PanelDraftSlot {
  const drafts = usePanelDrafts();
  const recipient = useSelector(drafts, snapshot => snapshot.context.recipients[swarmId]);
  const asked = request?.to !== undefined && recipient?.request !== request;
  const to = asked ? request?.to : recipient?.to;

  useEffect(() => {
    if (!asked || request?.to === undefined) return;
    drafts.trigger.addressed({ swarmId, to: request.to, request });
  }, [drafts, swarmId, asked, request]);

  return {
    drafts,
    key: teamDraftKey(swarmId, to),
    start: to === undefined ? initial : `@${to} `,
  };
}
