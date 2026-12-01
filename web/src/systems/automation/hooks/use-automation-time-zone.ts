import type { ComputerId } from "@/lib/computer-scope";
import { type SettingsAutomationSection, useSettingsAutomation } from "@/systems/settings";

/**
 * The effective schedule zone of an Automation settings section: the `automation.timezone`
 * override, else the zone it inherits (`defaults.timezone`, else UTC), else the host zone a
 * daemon without `inherited_timezone` reports.
 */
export function automationTimeZoneOf(
  section: Pick<SettingsAutomationSection, "config" | "runtime"> | undefined
): string | undefined {
  return (
    section?.config?.timezone?.trim() ||
    section?.runtime?.inherited_timezone?.trim() ||
    section?.runtime?.host_timezone?.trim() ||
    undefined
  );
}

/**
 * The effective automation time zone for a computer (`_uiux.md` U4); undefined until settings
 * load, which sentence grammar renders as UTC.
 */
export function useAutomationTimeZone(computerId?: ComputerId): string | undefined {
  return automationTimeZoneOf(useSettingsAutomation(computerId).data);
}
