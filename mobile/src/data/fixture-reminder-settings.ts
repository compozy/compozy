import type { ReminderSettings, ReminderSettingsApi } from "./reminder-settings";

export function createFixtureReminderSettings(
  defaults: ReminderSettings = {
    pushEnabled: true,
    delays: ["15m", "4h"],
    quietHours: "22:00-08:00",
  }
): ReminderSettingsApi {
  const values = new Map<string, ReminderSettings>();
  const cached = (id: string) => values.get(id) ?? defaults;
  const read = async (id: string) => cached(id);
  let revision = 0;
  return {
    cached,
    remember: (id, value) => values.set(id, value),
    read,
    async update(id, change) {
      const current = cached(id);
      const value =
        "quiet_hours" in change
          ? { ...current, quietHours: change.quiet_hours }
          : { ...current, delays: change.reminder_delays };
      values.set(id, { ...value, revision: "fixture-" + ++revision });
      return read(id);
    },
  };
}
