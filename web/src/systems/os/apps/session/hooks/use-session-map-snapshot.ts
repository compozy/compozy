import { useLocale } from "@compozy/i18n/react";
import { replaceEqualDeep } from "@tanstack/react-query";
import { useState } from "react";

import { useMinuteClock } from "@/systems/agent";
import {
  buildFleetSnapshot,
  type FleetComputerRead,
  type FleetMachine,
  type FleetMessageItem,
  type FleetSnapshot,
} from "@/systems/fleet";
import { useSessionAgentLabelOf } from "@/systems/session";
import type { AllComputersSessionCatalog, ComputerSessionCatalog } from "@/systems/session/catalog";

/** The input for the messages between sessions. The web does not read their catalog yet. */
const NO_MESSAGES: readonly FleetMessageItem[] = [];

/**
 * The machine of a computer. The view of this computer drops its account id, so a record of another
 * computer cannot name it yet.
 */
function machineOf({ deviceKind, model }: ComputerSessionCatalog["computer"]): FleetMachine {
  return { device_kind: deviceKind, model };
}

/** The picture that the map draws. The builder reads the creator from the row itself. */
export function useSessionMapSnapshot({
  computers,
  sessions,
  labelState: { hasFilters },
}: Pick<AllComputersSessionCatalog, "computers" | "sessions" | "labelState">): FleetSnapshot {
  const locale = useLocale();
  const nowMs = useMinuteClock().getTime();
  // The names of the agents of this computer. The rows of another computer use other agents.
  const agentLabelOf = useSessionAgentLabelOf();
  const next = buildFleetSnapshot({
    status: computers.length === 0 ? "loading" : "ready",
    computers: computers.map((read): FleetComputerRead => ({
      ...read,
      machine: machineOf(read.computer),
      messages: NO_MESSAGES,
      ...("status" in read.computer ? {} : { agentLabelOf }),
    })),
    sessions,
    filter: { profileName: null, search: "", sessionsOnly: hasFilters },
    nowMs,
    locale,
  });
  // The map makes its scene again for each new snapshot, so an equal one keeps the old object.
  const [shown, setShown] = useState(next);
  const steady = replaceEqualDeep(shown, next);
  if (steady !== shown) setShown(steady);
  return steady;
}
