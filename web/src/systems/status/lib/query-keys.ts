import { computerQueryKey, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

export const statusKeys = {
  all: computerQueryKey(LOCAL_COMPUTER_ID, "status"),
  identity: (computerId: ComputerId = LOCAL_COMPUTER_ID) =>
    [...computerQueryKey(computerId, "status"), "identity"] as const,
  current: (computerId: ComputerId = LOCAL_COMPUTER_ID) =>
    [...computerQueryKey(computerId, "status"), "current"] as const,
};
