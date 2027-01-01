import { computerQueryKey, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import type { ComputerPlacementRequest } from "../types";

export const computerRegistryKeys = {
  all: ["computers"] as const,
  list: () => [...computerRegistryKeys.all, "list"] as const,
  detail: (id: string) => [...computerRegistryKeys.all, "detail", id] as const,
  available: () => [...computerRegistryKeys.all, "available"] as const,
  sshHosts: () => [...computerRegistryKeys.all, "ssh-hosts"] as const,
  remoteStatus: () => [...computerRegistryKeys.all, "remote", "status"] as const,
  remoteDevices: () => [...computerRegistryKeys.all, "remote", "devices"] as const,
  hostedBrowserPeers: () => [...computerRegistryKeys.all, "hosted", "peers"] as const,
  placements: () => [...computerRegistryKeys.all, "placement"] as const,
  placement: (request: ComputerPlacementRequest, profile: string) =>
    [...computerRegistryKeys.placements(), profile, request] as const,
  addProject: () => [...computerRegistryKeys.all, "add-project"] as const,
  hostResources: (computerId: ComputerId) => computerQueryKey(computerId, "host-resources"),
  hostLimits: (computerId: ComputerId) => computerQueryKey(computerId, "host-limits"),
  activeLocalSessionsCount: () => computerQueryKey(LOCAL_COMPUTER_ID, "sessions", "active-count"),
};
