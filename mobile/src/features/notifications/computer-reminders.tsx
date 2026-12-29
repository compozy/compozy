import * as m from "@compozy/i18n/messages/mobile_notifications";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { View } from "react-native";

import { Button, Notice, Text, TextField } from "@/components/ui";
import type { ReminderSettingsApi } from "@/data/reminder-settings";
import { SettingsRow, SettingsRowSkeleton } from "@/features/settings/settings-row";
import { SettingsSwitch } from "@/features/settings/settings-switch";

import type { NotificationComputer } from "./notification-settings-view";
import { useComputerReminders } from "./use-computer-reminders";

interface Props {
  api: ReminderSettingsApi;
  computer: NotificationComputer;
}

export function ComputerReminders({ api, computer }: Props) {
  const locale = useLocale();
  const { connected } = computer;
  const { settings, status, unavailable, retryRead, toggle, toggleQuiet, saveHours } =
    useComputerReminders(api, computer.id, connected);
  if (status === "unsupported") return null;
  return (
    <View className="pb-3">
      {settings && (
        <>
          <SettingsRow
            label={m.mobile_notifications_reminders_label({}, { locale })}
            detail={m.mobile_notifications_reminders_shared({}, { locale })}
            last
            trailing={
              <SettingsSwitch
                label={m.mobile_notifications_reminders_for(
                  { computer: computer.name },
                  { locale }
                )}
                value={settings.delays.length > 0}
                disabled={unavailable}
                onChange={toggle}
              />
            }
          />
          <QuietHours
            key={computer.id + "-" + settings.quietHours}
            toggle={toggleQuiet}
            name={computer.name}
            hours={settings.quietHours}
            disabled={unavailable || settings.delays.length === 0}
            save={saveHours}
          />
        </>
      )}

      <ReminderFeedback
        settings={settings}
        status={status}
        connected={connected}
        retryRead={retryRead}
      />
    </View>
  );
}

function ReminderFeedback({
  settings,
  status,
  connected,
  retryRead,
}: Pick<ReturnType<typeof useComputerReminders>, "settings" | "status" | "retryRead"> & {
  connected: boolean;
}) {
  const locale = useLocale();
  const reason = !connected
    ? m.mobile_notifications_reminders_offline({}, { locale })
    : settings && !settings.pushEnabled
      ? m.mobile_notifications_reminders_push_off({}, { locale })
      : null;
  return (
    <>
      {reason && (
        <Text variant="meta" tone="muted" className="px-4">
          {reason}
        </Text>
      )}
      {!settings && connected && status === "loading" && <SettingsRowSkeleton last />}
      {connected && status === "failed" && (
        <View className="gap-2 px-4">
          <Notice
            tone="destructive"
            text={m.mobile_notifications_reminders_failed({}, { locale })}
          />
          <Button
            variant="secondary"
            size="sm"
            label={m.mobile_notifications_try_again({}, { locale })}
            onPress={retryRead}
          />
        </View>
      )}
    </>
  );
}

function timeInput(value: string) {
  const digits = value.replace(/\D/g, "").slice(0, 4);
  return digits.length > 2 ? digits.slice(0, 2) + ":" + digits.slice(2) : digits;
}

const clock = /^(?:[01]\d|2[0-3]):[0-5]\d$/;

function QuietHours({
  name,
  hours,
  disabled,
  save,
  toggle,
}: {
  name: string;
  hours: string;
  disabled: boolean;
  toggle: (enabled: boolean) => void;
  save: (range: string) => void;
}) {
  const locale = useLocale();
  const [from = "", to = ""] = hours.split("-");
  const [start, setStart] = useState(from);
  const [end, setEnd] = useState(to);
  const changed = start !== from || end !== to;
  const invalid = changed && (!clock.test(start) || !clock.test(end) || start === end);
  return (
    <>
      <SettingsRow
        label={m.mobile_notifications_reminders_quiet({}, { locale })}
        last
        trailing={
          <SettingsSwitch
            label={m.mobile_notifications_reminders_quiet_for({ computer: name }, { locale })}
            value={!!hours}
            disabled={disabled}
            onChange={toggle}
          />
        }
      />
      {!!hours && (
        <View className="gap-2 px-4 pb-2">
          <View className="flex-row gap-3">
            <View className="flex-1">
              <TextField
                label={m.mobile_notifications_reminders_start({}, { locale })}
                value={start}
                disabled={disabled}
                keyboardType="number-pad"
                selectTextOnFocus
                maxLength={5}
                onChangeText={value => setStart(timeInput(value))}
              />
            </View>
            <View className="flex-1">
              <TextField
                label={m.mobile_notifications_reminders_end({}, { locale })}
                value={end}
                disabled={disabled}
                keyboardType="number-pad"
                selectTextOnFocus
                maxLength={5}
                onChangeText={value => setEnd(timeInput(value))}
              />
            </View>
          </View>
          {invalid && (
            <Notice
              tone="destructive"
              text={m.mobile_notifications_reminders_invalid({}, { locale })}
            />
          )}
          {changed && (
            <Button
              size="sm"
              variant="secondary"
              disabled={disabled || invalid}
              label={m.mobile_notifications_reminders_save({}, { locale })}
              onPress={() => save(start + "-" + end)}
            />
          )}
        </View>
      )}
    </>
  );
}
