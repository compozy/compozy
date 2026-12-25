import type { ComputerId } from "@/lib/computer-scope";
import { type SettingsAutomationSection, useSettingsAutomation } from "@/systems/settings";

/**
 * The effective schedule zone of an Automation settings section: `config.timezone`, which the
 * daemon reports resolved, else the zone an unset override inherits, else the host zone.
 */
export function automationTimeZoneOf(
  section: Pick<SettingsAutomationSection, "config" | "runtime"> | undefined
): string | undefined {
  const zone = section?.config?.timezone?.trim() || section?.runtime?.inherited_timezone?.trim();
  // Earlier releases stored `Local`, which is the zone of the daemon host.
  const named = zone === "Local" ? undefined : zone;
  return named || section?.runtime?.host_timezone?.trim() || undefined;
}

/**
 * The effective automation time zone for a computer (`_uiux.md` U4); undefined until settings
 * load, which sentence grammar renders as UTC.
 */
export function useAutomationTimeZone(computerId?: ComputerId): string | undefined {
  return automationTimeZoneOf(useSettingsAutomation(computerId).data);
}
