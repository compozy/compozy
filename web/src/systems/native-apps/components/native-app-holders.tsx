import * as m from "@compozy/i18n/messages/desktop_apps";
import { useLocale } from "@compozy/i18n/react";
import { Button, Empty } from "@compozy/ui";
import { AppWindow, Plus } from "@compozy/ui/icons";

import { SettingsGroup } from "@/systems/settings";

import type { NativeAppsPageView } from "../hooks/use-native-apps-page";
import { holderKey, holderOf } from "../lib/holders";
import type { NativeAppHolder } from "../types";
import { NativeAppHolderBlock } from "./native-app-holder-block";
import { NativeAppStoppedLine } from "./native-app-stopped-line";

export interface NativeAppHoldersProps {
  view: NativeAppsPageView;
  onAdd: (holder: NativeAppHolder | null) => void;
}

/** The permitted apps, one block for each agent in a project. */
export function NativeAppHolders({ view, onAdd }: NativeAppHoldersProps) {
  const locale = useLocale();
  const { profile, holders, active, stopped, stoppedWithoutBlock } = view;
  const { enabled } = view.toggle;
  const canAdd = enabled && view.apps.length > 0;
  const empty = holders.length === 0;
  const activeKey = active ? holderKey(holderOf(active)) : null;
  const add = (
    <Button
      disabled={!canAdd}
      onClick={() => onAdd(null)}
      size="sm"
      type="button"
      variant={empty ? "primary" : "secondary"}
    >
      <Plus aria-hidden="true" />
      {m.desktop_apps_add({}, { locale })}
    </Button>
  );
  const stoppedLines = stoppedWithoutBlock.map(run => (
    <NativeAppStoppedLine
      className="rounded-lg bg-card shadow-card"
      key={run.session_id}
      profile={profile}
      run={run}
    />
  ));

  if (empty) {
    return (
      <div className="flex flex-col gap-3">
        {stoppedLines}
        <SettingsGroup title={m.desktop_apps_grants({}, { locale })}>
          <Empty
            action={add}
            className="py-10"
            description={
              enabled
                ? m.desktop_apps_empty_hint({}, { locale })
                : m.desktop_apps_empty_off_hint({}, { locale })
            }
            fill={false}
            icon={AppWindow}
            title={m.desktop_apps_empty({}, { locale })}
            titleAs="h3"
          />
        </SettingsGroup>
      </div>
    );
  }
  return (
    <SettingsGroup
      action={add}
      bare
      description={
        enabled
          ? m.desktop_apps_grants_hint({}, { locale })
          : m.desktop_apps_grants_off_hint({}, { locale })
      }
      title={m.desktop_apps_grants({}, { locale })}
    >
      <div className="flex flex-col gap-3">
        {stoppedLines}
        {holders.map(holder => (
          <NativeAppHolderBlock
            activity={holder.key === activeKey ? active : null}
            canAdd={canAdd}
            enabled={enabled}
            holder={holder}
            key={holder.key}
            onAdd={onAdd}
            profile={profile}
            stopped={stopped.filter(run => holderKey(holderOf(run)) === holder.key)}
          />
        ))}
      </div>
    </SettingsGroup>
  );
}
