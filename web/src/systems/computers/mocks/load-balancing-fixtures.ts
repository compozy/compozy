import type { ComputerId } from "@/lib/computer-scope";

import type { HostLimitsResponse, HostResourcesResponse } from "../types";

const GB = 1_000_000_000;

function resources(
  agents: HostResourcesResponse["agents"],
  overrides: Partial<HostResourcesResponse> = {}
): HostResourcesResponse {
  return {
    agents,
    cpu_count: 12,
    cpu_util: 0.18,
    mem_total: 36 * GB,
    mem_available: 19 * GB,
    disk_available: 240 * GB,
    on_battery: false,
    sampled_at: "2026-11-22T20:44:40Z",
    ...overrides,
  };
}

/** An older daemon does not send `agents`. */
function olderResources(): HostResourcesResponse {
  const sample: Partial<HostResourcesResponse> = resources({
    occupied: 0,
    limit: 0,
    limit_source: "calculated",
  });
  delete sample.agents;
  return sample as HostResourcesResponse;
}

/** Samples for `LOCAL_COMPUTER` and `COMPUTERS_PRO`, one for each state of Load balancing. */
export const HOST_RESOURCES: ReadonlyMap<ComputerId, HostResourcesResponse> = new Map([
  ["local", resources({ occupied: 3, limit: 8, limit_source: "calculated" })],
  ["cmp_1c9d0a2b", resources({ occupied: 6, limit: 6, limit_source: "configured" })],
  [
    "cmp_7f3k2q9x",
    resources(
      { occupied: 1, limit: 5, limit_source: "max_concurrent_agents" },
      { on_battery: true, disk_available: 4 * GB }
    ),
  ],
  ["cmp_9r5k3n7q", olderResources()],
  // The offline computer must not show this old sample.
  ["cmp_4b2m9x1p", resources({ occupied: 2, limit: 4, limit_source: "calculated" })],
]);

export const HOST_LIMITS: ReadonlyMap<ComputerId, HostLimitsResponse> = new Map([
  [
    "local",
    {
      configured: 0,
      calculated: 8,
      max_concurrent_agents: 20,
      effective: 8,
      limit_source: "calculated",
    },
  ],
  [
    "cmp_1c9d0a2b",
    {
      configured: 6,
      calculated: 16,
      max_concurrent_agents: 20,
      effective: 6,
      limit_source: "configured",
    },
  ],
  [
    "cmp_7f3k2q9x",
    {
      configured: 0,
      calculated: 12,
      max_concurrent_agents: 5,
      effective: 5,
      limit_source: "max_concurrent_agents",
    },
  ],
]);
