import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import type { RunOnTarget } from "../components/run-on-picker";
import {
  type ComputerFixture,
  type ComputerLoadFixture,
  type LoadBalancingWeight,
  type LocalComputerFixture,
} from "../lib/remote-computers-types";
import type { HostResourcesResponse } from "../types";

/** Resource samples older than 15 s count as unsampled (Business Rule 16, US-015.EC-1). */
export const MAX_RESOURCE_SAMPLE_AGE_MS = 15_000;

export const UNSAMPLED_LOCAL_LOAD: ComputerLoadFixture = {
  cpuCount: 0,
  cpuUtil: 0,
  memTotalBytes: 0,
  memAvailableBytes: 0,
  sampledAt: "",
  sampledAgoLabel: "",
  stale: true,
};

export function normalizeLoadBalancingWeight(weight: number): LoadBalancingWeight {
  if (weight >= 100) return 100;
  if (weight >= 50) return 50;
  if (weight >= 25) return 25;
  return 0;
}

function formatSampleAgeLabel(ageMs: number, locale: Locale = getLocale()): string {
  const seconds = Math.max(0, Math.floor(ageMs / 1000));
  if (seconds < 2) return m.computers_just_now({}, { locale });
  if (seconds < 60) return m.computers_seconds_ago({ seconds }, { locale });
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return m.computers_minutes_ago({ minutes }, { locale });
  return m.computers_placement_hours_ago({ value: String(Math.floor(minutes / 60)) }, { locale });
}

/**
 * Projects a live `/api/host/resources` sample into `ComputerLoadFixture`.
 * Returns `null` when CPU or memory readings are missing or invalid so the UI renders "Unsampled".
 */
export function toHostLoadView(
  sample: HostResourcesResponse | null | undefined,
  nowMs = Date.now(),
  locale: Locale = getLocale()
): ComputerLoadFixture | null {
  if (!sample) return null;
  if (
    sample.cpu_count <= 0 ||
    sample.cpu_util == null ||
    sample.mem_total == null ||
    sample.mem_available == null ||
    sample.mem_total <= 0 ||
    Number.isNaN(sample.cpu_util) ||
    sample.cpu_util < 0 ||
    sample.cpu_util > 1 ||
    sample.mem_available > sample.mem_total
  ) {
    return null;
  }
  const parsed = Date.parse(sample.sampled_at);
  if (Number.isNaN(parsed)) return null;
  const ageMs = Math.max(0, nowMs - parsed);
  return {
    cpuCount: sample.cpu_count,
    cpuUtil: sample.cpu_util,
    memTotalBytes: sample.mem_total,
    memAvailableBytes: sample.mem_available,
    sampledAt: sample.sampled_at,
    sampledAgoLabel: formatSampleAgeLabel(ageMs, locale),
    stale: ageMs > MAX_RESOURCE_SAMPLE_AGE_MS,
  };
}

function isSelectableRemoteComputer(computer: ComputerFixture): boolean {
  return computer.enabled && computer.status !== "needs_pro" && computer.status !== "incompatible";
}

function isConnectedRemoteComputer(computer: ComputerFixture): boolean {
  return (
    computer.enabled && (computer.status === "connected" || computer.status === "needs_attention")
  );
}

/**
 * Resolves the effective Run on target for the session create dialog (`_uiux.md` U4, US-014, US-015).
 *
 * - Keeps `"auto"` only while load balancing is on and allowed.
 * - Never leaves `"local"` active when `localRunAgents` is false and a selectable remote exists.
 * - Falls back cleanly when a previously picked remote is removed, disabled, or becomes blocked.
 */
export function resolveEffectiveRunOnTarget(input: {
  requested: RunOnTarget;
  local: Pick<LocalComputerFixture, "localRunAgents">;
  computers: readonly ComputerFixture[];
  loadBalancingEnabled: boolean;
  allowAuto: boolean;
}): RunOnTarget {
  const { requested, local, computers, loadBalancingEnabled, allowAuto } = input;
  const canUseAuto = allowAuto && loadBalancingEnabled;

  if (requested === "auto" && canUseAuto) {
    return "auto";
  }

  if (requested !== "local" && requested !== "auto") {
    const match = computers.find(item => item.id === requested);
    if (match && isSelectableRemoteComputer(match)) {
      return match.id;
    }
  }

  if (requested === "local" && local.localRunAgents) {
    return "local";
  }

  const firstConnected = computers.find(isConnectedRemoteComputer);
  if (firstConnected) return firstConnected.id;

  if (canUseAuto) return "auto";

  if (local.localRunAgents) return "local";

  const firstSelectable = computers.find(isSelectableRemoteComputer);
  return firstSelectable ? firstSelectable.id : "local";
}
