import * as m from "@compozy/i18n/messages/mobile_notifications";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useMemo, useRef, useState } from "react";
import { View } from "react-native";

import { Button, Notice, Text, TextField } from "@/components/ui";
import type { ReminderChange, ReminderSettingsApi } from "@/data/reminder-settings";
import { SettingsRow, SettingsRowSkeleton } from "@/features/settings/settings-row";
import { SettingsSwitch } from "@/features/settings/settings-switch";

import type { NotificationComputer } from "./notification-settings-view";

interface Props {
  api: ReminderSettingsApi;
  computer: NotificationComputer;
  disabled: boolean;
}

export function ComputerReminders({ api, computer, disabled }: Props) {
  const locale = useLocale();
  const { id, connected } = computer;
  const [settings, setSettings] = useState(() => api.cached(id));
  const [retry, setRetry] = useState(0);
  const request = useMemo(() => ({ api, id, connected, retry }), [api, id, connected, retry]);
  const [response, setResponse] = useState<{
    request: typeof request;
    status: "ready" | "failed" | "saving";
  } | null>(null);
  const status = response?.request === request ? response.status : "loading";
  const pending = useRef({ generation: 0 });
  // Keep a custom schedule when the operator turns reminders off and on in this view.
  const delays = useRef(["15m", "4h"]);
  useEffect(() => {
    if (!request.connected) return;
    const pendingRequest = pending.current;
    const current = ++pendingRequest.generation;
    void request.api.read(request.id).then(
      value => {
        if (current !== pendingRequest.generation) return;
        if (value.delays.length) delays.current = value.delays;
        request.api.remember(request.id, value);
        setSettings(value);
        setResponse({ request, status: "ready" });
      },
      () => {
        if (current === pendingRequest.generation) setResponse({ request, status: "failed" });
      }
    );
    return () => {
      pendingRequest.generation++;
    };
  }, [request]);

  const unavailable = disabled || !connected || !settings?.pushEnabled || status !== "ready";
  async function change(patch: ReminderChange) {
    if (unavailable || !settings) return;
    const pendingRequest = pending.current;
    const current = ++pendingRequest.generation;
    setResponse({ request, status: "saving" });
    try {
      const saved = await api.update(id, patch, settings.revision);
      if (current !== pendingRequest.generation) return;
      api.remember(id, saved);
      setSettings(saved);
      setResponse({ request, status: "ready" });
    } catch {
      if (current === pendingRequest.generation) setResponse({ request, status: "failed" });
    }
  }
  const reason = !connected
    ? m.mobile_notifications_reminders_offline({}, { locale })
    : settings && !settings.pushEnabled
      ? m.mobile_notifications_reminders_push_off({}, { locale })
      : null;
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
                onChange={enabled =>
                  void change({ reminder_delays: enabled ? delays.current : [] })
                }
              />
            }
          />
          <QuietHours
            key={settings.quietHours + "-" + status + "-" + connected}
            name={computer.name}
            hours={settings.quietHours}
            disabled={unavailable || settings.delays.length === 0}
            save={quiet_hours => void change({ quiet_hours })}
          />
        </>
      )}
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
            onPress={() => setRetry(value => value + 1)}
          />
        </View>
      )}
    </View>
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
}: {
  name: string;
  hours: string;
  disabled: boolean;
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
            onChange={enabled => save(enabled ? "22:00-08:00" : "")}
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
