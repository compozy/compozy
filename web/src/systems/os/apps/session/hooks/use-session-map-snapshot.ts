import { useLocale } from "@compozy/i18n/react";
import { replaceEqualDeep } from "@tanstack/react-query";
import { useState } from "react";

import {
  buildFleetSnapshot,
  type FleetComputerRead,
  type FleetFilter,
  type FleetMachine,
  type FleetSnapshot,
} from "@/systems/fleet";
import { useSessionAgentLabelOf, type SessionListFacet } from "@/systems/session";
import type { AllComputersSessionCatalog, ComputerSessionCatalog } from "@/systems/session/catalog";

import { useSessionMapMessages } from "./use-session-map-messages";

/** The machine of a computer. Only this computer needs its account ID here. */
function machineOf(computer: ComputerSessionCatalog["computer"]): FleetMachine {
  const { deviceKind, model } = computer;
  const id = "accountId" in computer ? computer.accountId : undefined;
  return { id, device_kind: deviceKind, model };
}

type WindowFilters = Pick<AllComputersSessionCatalog, "filters" | "search" | "labelState">;

/**
 * The filters of the window for an agent that has no session to show. Its profile and its focused
 * project are already in the reads of the computer.
 */
function agentFilterOf({ filters, search, labelState }: WindowFilters): FleetFilter {
  const on = (facet: SessionListFacet | null) =>
    facet && facet.values.length > 0 ? facet : undefined;
  const type = on(filters.type);
  // Such an agent has only one type. A label and a model belong to a session.
  const hasType = !type || type.values.includes("always_on") === (type.match === "is");
  return {
    profileName: null,
    search,
    sessionsOnly: labelState.hasFilters || !hasType || on(filters.model) !== undefined,
    projects: on(filters.project),
    agents: on(filters.agent),
  };
}

/** The picture that the map draws. The builder reads the creator from the row itself. */
export function useSessionMapSnapshot({
  computers,
  sessions,
  ...windowFilters
}: Pick<
  AllComputersSessionCatalog,
  "computers" | "sessions" | keyof WindowFilters
>): FleetSnapshot {
  const locale = useLocale();
  const { byComputer: messages, nowMs } = useSessionMapMessages(computers);
  // The names of the agents of this computer. The rows of another computer use other agents.
  const agentLabelOf = useSessionAgentLabelOf();
  const next = buildFleetSnapshot({
    status: computers.length === 0 ? "loading" : "ready",
    computers: computers.map((read): FleetComputerRead => ({
      ...read,
      machine: machineOf(read.computer),
      messages: messages.get(read.computer.id) ?? [],
      ...("status" in read.computer ? {} : { agentLabelOf }),
    })),
    sessions,
    filter: agentFilterOf(windowFilters),
    nowMs,
    locale,
  });
  // The map makes its scene again for each new snapshot, so an equal one keeps the old object.
  const [shown, setShown] = useState(next);
  const steady = replaceEqualDeep(shown, next);
  if (steady !== shown) setShown(steady);
  return steady;
}
