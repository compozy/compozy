import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { ComputerPayload, ComputerTagProps, LocalComputerPayload } from "@/systems/computers";
import { computerIconKind, normalizeComputerPlatform } from "@/systems/computers/lib/computer-view";

/** The computer that the daemon recorded with a message, a creator or a terminal opener. */
export interface SessionPeerAddress {
  /** The account ID of the computer; absent for a device that has no computer address. */
  computerId?: string | null;
  /** The computer name, or the device name when there is no computer ID. */
  computerName?: string | null;
}

/** The other computer of a session, as this app knows it. */
export interface SessionPeerComputer extends Pick<ComputerTagProps, "platform" | "iconKind"> {
  /** The scope that reads and opens its sessions; `null` when this app cannot reach the computer. */
  id: ComputerId | null;
  /** `null` when neither the record nor the registry has a name. */
  name: string | null;
  /** The record has a computer address. A device has only a name, and nobody can reply to it. */
  addressed: boolean;
}

export interface SessionPeerRegistry {
  computers: readonly ComputerPayload[];
  local: LocalComputerPayload | undefined;
}

function computerMark(
  computer: Pick<LocalComputerPayload, "platform" | "device_kind">
): Pick<SessionPeerComputer, "platform" | "iconKind"> {
  if (!computer.platform && !computer.device_kind) return {};
  const platform = normalizeComputerPlatform(computer.platform);
  return {
    platform,
    iconKind: computerIconKind({ platform, device_kind: computer.device_kind }),
  };
}

/**
 * Finds the computer of a record. `null` means the computer that the surface already shows, so
 * the session reads as before. A computer that is not known here keeps its recorded name.
 */
export function resolveSessionPeerComputer(
  address: SessionPeerAddress | null | undefined,
  { computers, local }: SessionPeerRegistry,
  currentComputerId: ComputerId
): SessionPeerComputer | null {
  const computerId = address?.computerId?.trim() ?? "";
  const recordedName = address?.computerName?.trim() || null;
  if (computerId === "") {
    return recordedName === null ? null : { id: null, name: recordedName, addressed: false };
  }
  if (computerId === currentComputerId) return null;
  if (local?.id === computerId) {
    if (currentComputerId === LOCAL_COMPUTER_ID) return null;
    return {
      id: LOCAL_COMPUTER_ID,
      name: local.name?.trim() || recordedName,
      addressed: true,
      ...computerMark(local),
    };
  }
  const known = computers.find(computer => computer.id === computerId);
  if (!known) return { id: null, name: recordedName, addressed: true };
  return {
    // A computer that is turned off here has a name, but no session of it opens.
    id: known.enabled ? known.id : null,
    name: known.name.trim() || recordedName,
    addressed: true,
    ...computerMark(known),
  };
}
