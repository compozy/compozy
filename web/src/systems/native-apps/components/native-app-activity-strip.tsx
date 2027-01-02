import * as m from "@compozy/i18n/messages/desktop_apps";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { Square } from "@compozy/ui/icons";

import { AgentMark } from "@/systems/agent";

import { useNativeAppActivity, type NativeAppActivityView } from "../hooks/use-native-app-activity";
import { useStopNativeApps } from "../hooks/use-stop-native-apps";

/** Who uses a desktop app now. The shell mounts it one time, above each window and session. */
export function NativeAppActivityHost() {
  const locale = useLocale();
  const activity = useNativeAppActivity();
  const stop = useStopNativeApps();
  const shown = stop.isPending ? null : activity;
  return (
    <>
      {/* It names only the agent and the app, so each short wait is not one more announcement. */}
      <p className="sr-only" role="status">
        {shown
          ? m.desktop_apps_strip_active({ agent: shown.agent.label, app: shown.app }, { locale })
          : null}
      </p>
      {shown ? (
        <NativeAppActivityStrip
          activity={shown}
          onStop={() => stop.mutate({ label: shown.agent.label, sessionId: shown.sessionId })}
        />
      ) : null}
    </>
  );
}

export function NativeAppActivityStrip({
  activity,
  onStop,
}: {
  activity: NativeAppActivityView;
  onStop: () => void;
}) {
  const locale = useLocale();
  const { agent, app, waiting } = activity;
  return (
    <div className="pointer-events-none fixed inset-x-0 top-1.5 z-sheet flex justify-center px-3 max-md:top-15">
      <div
        aria-label={m.desktop_apps_strip({}, { locale })}
        className="pointer-events-auto flex max-w-full items-center gap-2.5 rounded-full bg-popover py-1 ps-2 pe-1 text-small-body shadow-pop [app-region:no-drag]"
        data-testid="desktop-apps-strip"
        role="group"
      >
        <AgentMark
          appearance={agent.appearance}
          className="shrink-0"
          label={agent.label}
          quietIdle
          size={22}
        />
        <p className="min-w-0 wrap-anywhere text-pretty text-fg">
          {waiting
            ? m.desktop_apps_strip_waits({ agent: agent.label }, { locale })
            : m.desktop_apps_strip_active({ agent: agent.label, app }, { locale })}
        </p>
        <Button
          aria-label={m.desktop_apps_stop_agent({ agent: agent.label }, { locale })}
          className="shrink-0"
          onClick={onStop}
          size="sm"
          type="button"
          variant="secondary"
        >
          <Square aria-hidden="true" className="size-3 fill-current" />
          {m.desktop_apps_stop({}, { locale })}
        </Button>
      </div>
    </div>
  );
}
