import { useEffect, useMemo, useRef, useState } from "react";
import type { ReminderChange, ReminderSettingsApi } from "@/data/reminder-settings";

function useReminderRequest(
  api: ReminderSettingsApi,
  id: string,
  connected: boolean,
  disabled: boolean
) {
  const [settings, setSettings] = useState(() => api.cached(id));
  const [retry, setRetry] = useState(0);
  const request = useMemo(() => ({ api, id, connected, retry }), [api, id, connected, retry]);
  const [response, setResponse] = useState<{
    request: typeof request;
    status: "ready" | "failed" | "saving";
  } | null>(null);
  const status = response?.request === request ? response.status : ("loading" as const);

  const unavailable = disabled || !connected || !settings?.pushEnabled || status !== "ready";
  return {
    request,
    status,
    setResponse,
    settings,
    setSettings,
    unavailable,
    retryRead: () => setRetry(value => value + 1),
  };
}

export function useComputerReminders(
  api: ReminderSettingsApi,
  id: string,
  connected: boolean,
  disabled: boolean
) {
  const { request, status, setResponse, settings, setSettings, unavailable, retryRead } =
    useReminderRequest(api, id, connected, disabled);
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
  }, [request, setResponse, setSettings]);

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

  return {
    settings,
    status,
    unavailable,
    retryRead,
    toggle: (enabled: boolean) => void change({ reminder_delays: enabled ? delays.current : [] }),
    saveHours: (quiet_hours: string) => void change({ quiet_hours }),
  };
}
