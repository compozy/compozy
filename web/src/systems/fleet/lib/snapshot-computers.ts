/** From the read of one computer to its place on the map. */
import type { ComputerFixture } from "@/systems/computers/types";

import type { ComputerDevice, FleetComputer, FleetComputerLink } from "../contract";
import type { FleetComputerRead } from "./snapshot-input";

const DEVICES: readonly ComputerDevice[] = [
  "macbook",
  "mac-studio",
  "mac-mini",
  "imac",
  "pc-laptop",
  "pc-tower",
  "server",
  "cloud",
];

function remoteLink(computer: ComputerFixture, isFirstRead: boolean): FleetComputerLink {
  if (!computer.enabled) return "disabled";
  switch (computer.status) {
    case "connected":
      return isFirstRead ? "connecting" : "online";
    case "connecting":
      return computer.lastConnectedAt ? "reconnecting" : "connecting";
    case "needs_attention":
      return "failed";
    case "offline":
    case "needs_pro":
    case "incompatible":
    case "disabled":
      return computer.status;
  }
}

/** `hasRows`: the catalog has something to show, also when its last read failed. */
export function fleetComputerOf(read: FleetComputerRead, hasRows: boolean): FleetComputer {
  const { computer, machine, catalog } = read;
  // An older computer reports no kind, and a newer one can report a kind without a drawing here.
  const device = DEVICES.find(kind => kind === machine?.device_kind);
  const place = {
    id: computer.id,
    name: "machineName" in computer ? (computer.machineName ?? computer.name) : computer.name,
    ...(device ? { device } : {}),
    platform: computer.platform,
    iconKind: computer.iconKind,
    model: machine?.model?.trim() ?? "",
  };
  const failed = catalog === "failed" ? { catalogFailed: true } : {};
  const more = read.finishedBeyondLimit ?? 0;
  const reads = { ...failed, ...(more > 0 ? { moreFinished: more } : {}) };
  if (!("status" in computer)) return { ...place, link: "online", ...reads, local: true };
  const link = remoteLink(computer, catalog === "loading" && !hasRows);
  if (link === "online") return { ...place, link, ...reads };
  const lastSeen = computer.lastConnectedAt ? computer.lastConnectedLabel : "";
  return { ...place, link, ...(lastSeen ? { lastSeen } : {}) };
}
