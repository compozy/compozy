import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

import type { ComputerPlacementResponse } from "../types";
import { agentSlotsText, type AgentSlots } from "./agent-capacity";
import type { AddProjectState } from "./computer-projects";

export interface PlacementCandidateView {
  id: string;
  name: string;
  chosen: boolean;
  /** "3 of 8 agents", the state in words, or both for a full computer. */
  detail: string;
  /** The state code of the daemon. */
  state: string;
  /** Present when this device can add the project to the computer. */
  addProject?: AddProjectState;
}

/** The text of a candidate state, or `null` for a state of a later daemon. */
export function knownCandidateStateText(state: string, locale: Locale): string | null {
  switch (state) {
    case "automatic_limit_reached":
      return m.computers_candidate_full({}, { locale });
    case "cpu_busy":
      return m.computers_candidate_cpu_busy({}, { locale });
    case "memory_busy":
      return m.computers_candidate_memory_busy({}, { locale });
    case "low_disk":
      return m.computers_low_disk_space({}, { locale });
    case "on_battery":
      return m.computers_on_battery({}, { locale });
    case "manual_only":
      return m.computers_priority_manual({}, { locale });
    case "computer_offline":
      return m.computers_offline({}, { locale });
    case "computer_disabled":
      return m.computers_turned_off({}, { locale });
    case "local_execution_disabled":
      return m.computers_candidate_execution_off({}, { locale });
    case "project_not_found":
      return m.computers_candidate_project_not_found({}, { locale });
    case "provider_unavailable":
      return m.computers_candidate_provider_unavailable({}, { locale });
    case "model_unavailable":
      return m.computers_candidate_model_unavailable({}, { locale });
    case "agent_unavailable":
      return m.computers_candidate_agent_unavailable({}, { locale });
    case "skill_unavailable":
      return m.computers_candidate_skill_unavailable({}, { locale });
    case "mcp_server_unavailable":
      return m.computers_candidate_mcp_unavailable({}, { locale });
    case "setup_requires_full_access":
      return m.computers_candidate_setup_full_access({}, { locale });
    case "not_permitted":
      return m.computers_candidate_not_permitted({}, { locale });
    case "update_required":
      return m.computers_update_required({}, { locale });
    case "no_answer":
      return m.computers_candidate_no_answer({}, { locale });
    default:
      return null;
  }
}

function candidateDetail(state: string, agents: AgentSlots | null, locale: Locale): string {
  if (state === "selected" || state === "available") return agentSlotsText(agents, locale);
  const text =
    knownCandidateStateText(state, locale) ?? m.computers_candidate_unavailable({}, { locale });
  return state === "automatic_limit_reached" && agents
    ? `${text} · ${agentSlotsText(agents, locale)}`
    : text;
}

/** Shows the candidates of the daemon in the order of the daemon. */
export function placementCandidateViews(
  placement: Pick<ComputerPlacementResponse, "candidates">,
  locale: Locale
): PlacementCandidateView[] {
  return placement.candidates.map(candidate => ({
    id: candidate.computer_id,
    name:
      candidate.computer_id === LOCAL_COMPUTER_ID
        ? m.computers_this_computer({}, { locale })
        : candidate.name,
    chosen: candidate.state === "selected",
    detail: candidateDetail(candidate.state, candidate.agents, locale),
    state: candidate.state,
  }));
}

/** Shows why no computer can run the session, from the `details` of `no_eligible_computer`. */
export function placementExclusionViews(
  states: Record<string, string> | undefined,
  computers: readonly { id: string; name: string }[],
  locale: Locale
): PlacementCandidateView[] {
  return Object.entries(states ?? {}).map(([id, state]) => ({
    id,
    name:
      id === LOCAL_COMPUTER_ID
        ? m.computers_this_computer({}, { locale })
        : (computers.find(computer => computer.id === id)?.name ?? id),
    chosen: false,
    detail: candidateDetail(state, null, locale),
    state,
  }));
}
