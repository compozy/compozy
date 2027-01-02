import * as m from "@compozy/i18n/messages/desktop_apps";
import { useLocale } from "@compozy/i18n/react";
import { Button, Pill } from "@compozy/ui";
import { X } from "@compozy/ui/icons";

import { SettingRow } from "@/systems/settings";

import { useNativeAppGrant } from "../hooks/use-native-app-grant";
import { nativeAppName } from "../lib/app-name";
import { grantAccess } from "../lib/holders";
import { refusalReason } from "../lib/refusals";
import type { NativeAppActivity, NativeAppGrant, NativeAppHolder } from "../types";
import { NativeAppAccessPicker } from "./native-app-access-picker";
import { NativeAppGlyph } from "./native-app-glyph";

export interface NativeAppGrantRowProps {
  profile: string;
  holder: NativeAppHolder;
  grant: NativeAppGrant;
  enabled: boolean;
  /** Set while this agent uses this app. */
  activity: NativeAppActivity | null;
}

function GrantLabel({ name, activity }: { name: string; activity: NativeAppActivity | null }) {
  const locale = useLocale();
  return (
    <span className="flex items-center gap-2.5">
      <NativeAppGlyph />
      <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
        <span className="min-w-0 wrap-anywhere">{name}</span>
        {activity ? (
          <Pill form="plain" tone={activity.waiting ? "neutral" : "info"}>
            <Pill.Dot />
            {activity.waiting
              ? m.desktop_apps_waits({}, { locale })
              : m.desktop_apps_in_use({}, { locale })}
          </Pill>
        ) : null}
      </span>
    </span>
  );
}

/** One permitted app. A permission that CompozyOS now refuses keeps its reason and Remove. */
export function NativeAppGrantRow({
  profile,
  holder,
  grant,
  enabled,
  activity,
}: NativeAppGrantRowProps) {
  const locale = useLocale();
  const change = useNativeAppGrant(profile, holder, grant.app_id);
  const name = nativeAppName(grant);
  return (
    <SettingRow
      className="flex-nowrap py-2 pe-2.5"
      control={
        <div className="flex shrink-0 items-center gap-1.5">
          {grant.refusal ? null : (
            <NativeAppAccessPicker
              app={name}
              disabled={!enabled}
              onChange={change.allow}
              value={change.pendingAccess ?? grantAccess(grant)}
            />
          )}
          <Button
            aria-label={m.desktop_apps_remove({ app: name }, { locale })}
            onClick={event => {
              // The row goes away, so the focus moves to the block of the agent first.
              event.currentTarget.closest("section")?.focus();
              change.remove();
            }}
            size="icon-sm"
            type="button"
            variant="ghost"
          >
            <X aria-hidden="true" />
          </Button>
        </div>
      }
      data-testid={`desktop-apps-grant-${grant.app_id}`}
      description={grant.refusal ? refusalReason(grant.refusal, locale) : undefined}
      error={change.error}
      label={<GrantLabel activity={activity} name={name} />}
    />
  );
}
