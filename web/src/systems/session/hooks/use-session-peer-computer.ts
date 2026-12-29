import type { ComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useComputers } from "@/systems/computers";

import {
  resolveSessionPeerComputer,
  type SessionPeerAddress,
  type SessionPeerComputer,
} from "../lib/session-peer-computer";

/**
 * The computer of the other session, or `null` when it is on the computer that this surface shows.
 * Only an address reads the computer registry, so a local message starts no request.
 */
export function useSessionPeerComputer(
  address: SessionPeerAddress | null | undefined,
  explicitComputerId?: ComputerId
): SessionPeerComputer | null {
  const currentComputerId = useCurrentComputerId(explicitComputerId);
  const { computers, local } = useComputers({ enabled: Boolean(address?.computerId) });
  return resolveSessionPeerComputer(address, { computers, local }, currentComputerId);
}
