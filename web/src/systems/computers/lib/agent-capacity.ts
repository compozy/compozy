import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";

import type { HostLimitsResponse, HostResourcesResponse } from "../types";

/** The daemon keeps Auto away from a computer with less free disk space than this. */
const LOW_DISK_BYTES = 10_000_000_000;

export const MAX_AUTOMATIC_LIMIT = 100;

export interface AgentSlots {
  occupied: number;
  limit: number;
}

export interface ComputerCapacityView {
  /** Agents in a turn and the limit. `null` when the count is not known. */
  agents: AgentSlots | null;
  /** The computer answers, but its version does not report agents. */
  updateRequired: boolean;
  onBattery: boolean;
  lowDisk: boolean;
}

/** Projects one `/api/host/resources` sample. An older daemon sends it without `agents`. */
export function toComputerCapacityView(
  sample: HostResourcesResponse | null | undefined
): ComputerCapacityView {
  const agents: HostResourcesResponse["agents"] | undefined = sample?.agents;
  return {
    agents: agents ? { occupied: agents.occupied, limit: agents.limit } : null,
    updateRequired: Boolean(sample) && !agents,
    onBattery: sample?.on_battery === true,
    lowDisk: sample?.disk_available != null && sample.disk_available < LOW_DISK_BYTES,
  };
}

/** "3 of 8 agents", or a dash when the count is not known. */
export function agentSlotsText(agents: AgentSlots | null, locale: Locale): string {
  if (!agents) return "–";
  return m.computers_agents_of_limit(
    {
      occupied: agents.occupied.toLocaleString(locale),
      limit: agents.limit.toLocaleString(locale),
    },
    { locale }
  );
}

/** Explains a limit that `limits.max_concurrent_agents` makes lower than the automatic limit. */
export function loweredLimitText(
  limits: Pick<HostLimitsResponse, "effective" | "limit_source">,
  locale: Locale
): string | null {
  if (limits.limit_source !== "max_concurrent_agents") return null;
  return m.computers_limit_lowered_by_max_agents(
    { limit: limits.effective.toLocaleString(locale), setting: "limits.max_concurrent_agents" },
    { locale }
  );
}

/** Reads the text of the limit field. An empty field asks for the calculated limit, which is 0. */
export function parseAutomaticLimit(text: string): number | null {
  const value = text.trim();
  if (value === "") return 0;
  if (!/^\d{1,3}$/.test(value)) return null;
  const limit = Number(value);
  return limit <= MAX_AUTOMATIC_LIMIT ? limit : null;
}
