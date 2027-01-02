import * as m from "@compozy/i18n/messages/desktop_apps";
import { useLocale } from "@compozy/i18n/react";

import type { NativeAppPickerView } from "../hooks/use-native-app-picker";
import { holderKey, holderOf } from "../lib/holders";
import type { NativeAppGrant } from "../types";
import { NativeAppPickerRow, RefusedNativeAppRow } from "./native-app-picker-row";

export interface NativeAppPickerListProps {
  profile: string;
  picker: NativeAppPickerView;
  grants: readonly NativeAppGrant[];
  /** False when the desktop app stopped its list while the dialog is open. */
  installed: boolean;
}

export function NativeAppPickerList({
  profile,
  picker,
  grants,
  installed,
}: NativeAppPickerListProps) {
  const locale = useLocale();
  const { holder, available, refused } = picker;
  if (!installed || available.length + refused.length === 0) {
    return (
      <p className="py-8 text-center text-small-body wrap-anywhere text-muted-foreground">
        {installed
          ? m.desktop_apps_search_empty({ query: picker.query.trim() }, { locale })
          : m.desktop_apps_apps_unavailable({}, { locale })}
      </p>
    );
  }
  const key = holder ? holderKey(holder) : "";
  const own = new Map(
    grants.flatMap(grant =>
      holderKey(holderOf(grant)) === key ? [[grant.app_id, grant] as const] : []
    )
  );
  const refusedTitle = m.desktop_apps_refused({}, { locale });
  return (
    <>
      {holder && available.length > 0 ? (
        <ul>
          {available.map(app => (
            <NativeAppPickerRow
              app={app}
              grant={own.get(app.app_id)}
              holder={holder}
              // Another agent has its own state for the same app.
              key={`${key}:${app.app_id}`}
              profile={profile}
            />
          ))}
        </ul>
      ) : null}
      {refused.length > 0 ? (
        <section aria-label={refusedTitle}>
          <h3 className="pt-2 pb-1 text-form-label font-medium text-muted-foreground">
            {refusedTitle}
          </h3>
          <ul>
            {refused.map(app => (
              <RefusedNativeAppRow app={app} key={app.app_id} />
            ))}
          </ul>
        </section>
      ) : null}
    </>
  );
}
