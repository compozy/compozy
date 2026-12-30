import type { components } from "@compozy/client";

import { jsonRequest, type ComputerCalls } from "./computer-calls";
import type { KeyValueStore } from "./key-value-store";

type Reply = components["schemas"]["SettingsAlwaysOnResponse"];
type Update = components["schemas"]["UpdateSettingsAlwaysOnRequest"];

export interface ReminderSettings {
  pushEnabled: boolean;
  delays: string[];
  quietHours: string;
  revision?: string;
}

export type ReminderChange = { reminder_delays: string[] } | { quiet_hours: string };

export interface ReminderSettingsApi {
  cached(id: string): ReminderSettings | null;
  read(id: string): Promise<ReminderSettings>;
  update(id: string, change: ReminderChange, revision?: string): Promise<ReminderSettings>;
  remember(id: string, settings: ReminderSettings): void;
}

const path = "/api/settings/always-on";

function settings({ config, revision }: Reply): ReminderSettings {
  return {
    pushEnabled: config.push_enabled,
    delays: config.reminder_delays ?? [],
    quietHours: config.quiet_hours,
    revision,
  };
}

// Only the reminder fields belong in the encrypted account cache.
export function createReminderSettings(
  calls: Pick<ComputerCalls, "read">,
  storage: KeyValueStore
): ReminderSettingsApi {
  const key = (id: string) => "notifications.reminders." + id;
  const read = async (id: string) => settings(await calls.read<Reply>(id, path));
  return {
    cached(id) {
      const value = storage.getString(key(id));
      if (!value) return null;
      try {
        const saved: ReminderSettings = JSON.parse(value);
        if (
          typeof saved.pushEnabled === "boolean" &&
          typeof saved.quietHours === "string" &&
          Array.isArray(saved.delays) &&
          saved.delays.every(delay => typeof delay === "string") &&
          (saved.revision === undefined || typeof saved.revision === "string")
        )
          return saved;
      } catch {
        storage.remove(key(id));
      }
      return null;
    },
    remember: (id, value) => storage.set(key(id), JSON.stringify(value)),
    read,
    async update(id, change, revision) {
      const body: Update = { config: change, expected_revision: revision };
      await calls.read<components["schemas"]["SettingsApplyResponse"]>(
        id,
        path,
        jsonRequest("PATCH", body)
      );
      return read(id);
    },
  };
}
