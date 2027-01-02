import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

import type { ComputerPlacementResponse } from "../types";
import type { AgentSlots } from "./agent-capacity";

export interface PlacementReason {
  reason: string;
  /** Separates the reasons that have more than one text. */
  cause?: string;
  /** The text of the daemon. It shows for a reason or cause that this app does not know. */
  message: string;
  /** Agents in a turn on the computer that made the choice. */
  agents: AgentSlots | null;
  /** The selected computer. Absent when its name is not known. */
  computerName?: string;
  /** The computer that made the choice, when the reader looks at another one. */
  sourceName?: string;
}

/** Says why Auto selected a computer, in the language of the app. */
export function placementReasonText(placement: PlacementReason, locale: Locale): string {
  const sourceText = placement.sourceName
    ? sourceReasonText(placement, placement.sourceName, locale)
    : null;
  if (sourceText) return sourceText;

  const { agents, cause, computerName, message, reason } = placement;
  const slots = agents && {
    occupied: agents.occupied.toLocaleString(locale),
    limit: agents.limit.toLocaleString(locale),
  };
  switch (reason) {
    case "local_available":
      return slots
        ? m.computers_placement_local_available(slots, { locale })
        : m.computers_placement_local_available_plain({}, { locale });
    case "local_full":
      return slots
        ? m.computers_placement_local_full(slots, { locale })
        : m.computers_placement_local_full_plain({}, { locale });
    case "preferred_computer":
      return computerName
        ? m.computers_placement_preferred({ computer: computerName }, { locale })
        : m.computers_placement_preferred_unnamed({}, { locale });
    case "local_pressure":
      return pressureText(cause, locale) ?? message;
    case "local_checkout_state":
      return checkoutText(cause, locale) ?? message;
    case "local_execution_disabled":
      return m.computers_placement_execution_disabled({}, { locale });
    case "all_full":
      return m.computers_placement_all_full({}, { locale });
    case "no_other_computer":
      return m.computers_placement_no_other_computer({}, { locale });
    case "local_unavailable":
      return m.computers_placement_local_unavailable({}, { locale });
    case "local_on_battery":
      return m.computers_placement_on_battery({}, { locale });
    case "local_low_disk":
      return m.computers_placement_low_disk({}, { locale });
    case "named":
      return m.computers_placement_named({}, { locale });
    case "shared_checkout":
      return m.computers_placement_shared_checkout({}, { locale });
    case "local_resource":
      return m.computers_placement_local_resource({}, { locale });
    case "not_permitted":
      return m.computers_placement_not_permitted({}, { locale });
    default:
      return message;
  }
}

/**
 * Names the computer that made the choice in the reasons about its state. On the selected computer,
 * "this computer" would mean the wrong one.
 */
function sourceReasonText(
  { agents, cause, reason }: PlacementReason,
  computer: string,
  locale: Locale
): string | null {
  switch (reason) {
    case "local_full":
      return agents
        ? m.computers_placement_source_full(
            {
              computer,
              occupied: agents.occupied.toLocaleString(locale),
              limit: agents.limit.toLocaleString(locale),
            },
            { locale }
          )
        : m.computers_placement_source_full_plain({ computer }, { locale });
    case "local_pressure":
      if (cause === "cpu_busy") {
        return m.computers_placement_source_cpu_busy({ computer }, { locale });
      }
      return cause === "memory_busy"
        ? m.computers_placement_source_memory_busy({ computer }, { locale })
        : null;
    case "local_execution_disabled":
      return m.computers_placement_source_execution_disabled({ computer }, { locale });
    case "local_unavailable":
      return m.computers_placement_source_unavailable({ computer }, { locale });
    case "local_on_battery":
      return m.computers_placement_source_on_battery({ computer }, { locale });
    case "local_low_disk":
      return m.computers_placement_source_low_disk({ computer }, { locale });
    default:
      return null;
  }
}

function pressureText(cause: string | undefined, locale: Locale): string | null {
  switch (cause) {
    case "cpu_busy":
      return m.computers_placement_cpu_busy({}, { locale });
    case "memory_busy":
      return m.computers_placement_memory_busy({}, { locale });
    default:
      return null;
  }
}

function checkoutText(cause: string | undefined, locale: Locale): string | null {
  switch (cause) {
    case "operation_in_progress":
      return m.computers_placement_operation_in_progress({}, { locale });
    case "lfs_changes":
      return m.computers_placement_lfs_changes({}, { locale });
    case "submodule_changes":
      return m.computers_placement_submodule_changes({}, { locale });
    case "no_origin":
      return m.computers_placement_no_origin({}, { locale });
    default:
      return null;
  }
}

/** Says why Auto selects the computer of a preview. */
export function previewReasonText(placement: ComputerPlacementResponse, locale: Locale): string {
  const local = placement.candidates.find(item => item.computer_id === LOCAL_COMPUTER_ID);
  return placementReasonText(
    {
      reason: placement.reason,
      cause: placement.cause,
      message: placement.message,
      agents: local?.agents ?? null,
      computerName: placement.name,
    },
    locale
  );
}
