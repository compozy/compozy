import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SubagentComputerView, SubagentView } from "../components/subagents/types";
import { resolveSessionPeerComputer, type SessionPeerRegistry } from "./session-peer-computer";

function computerMark(
  computer: SubagentComputerView,
  registry: SessionPeerRegistry
): SubagentComputerView["mark"] {
  const known = resolveSessionPeerComputer({ computerId: computer.id }, registry, "");
  if (!known?.platform || !known.iconKind) return null;
  return { platform: known.platform, iconKind: known.iconKind };
}

/** The computer that made the placement. `null` when it is this computer, or is not known. */
function placedFrom(parentComputerId: ComputerId, { computers }: SessionPeerRegistry) {
  if (!isRemoteComputerId(parentComputerId)) return null;
  return computers.find(computer => computer.id === parentComputerId)?.name ?? null;
}

/**
 * Adds what the computer registry knows to the view of a subagent. The name stays the recorded
 * one, as in the state words.
 */
export function withSubagentComputers(
  subagent: SubagentView,
  parentComputerId: ComputerId,
  registry: SessionPeerRegistry
): SubagentView {
  const { computer, placement } = subagent;
  if (!computer && !placement) return subagent;
  return {
    ...subagent,
    ...(computer ? { computer: { ...computer, mark: computerMark(computer, registry) } } : {}),
    ...(placement ? { placed_from: placedFrom(parentComputerId, registry) } : {}),
  };
}
