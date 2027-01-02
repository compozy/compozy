import * as m from "@compozy/i18n/messages/desktop_apps";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { Plus } from "@compozy/ui/icons";

import { useNativeAppGrant } from "../hooks/use-native-app-grant";
import { nativeAppName } from "../lib/app-name";
import { grantAccess } from "../lib/holders";
import { refusalReason } from "../lib/refusals";
import type { InstalledNativeApp, NativeAppGrant, NativeAppHolder } from "../types";
import { NativeAppAccessPicker } from "./native-app-access-picker";
import { NativeAppGlyph } from "./native-app-glyph";

const ROW = "flex min-h-11 items-center gap-2.5 py-1.5";

export interface NativeAppPickerRowProps {
  profile: string;
  holder: NativeAppHolder;
  app: InstalledNativeApp;
  grant?: NativeAppGrant;
}

export function NativeAppPickerRow({ profile, holder, app, grant }: NativeAppPickerRowProps) {
  const locale = useLocale();
  const change = useNativeAppGrant(profile, holder, app.app_id);
  const name = nativeAppName(app);
  const access = change.pendingAccess ?? (grant ? grantAccess(grant) : undefined);
  return (
    <li className={ROW} tabIndex={-1}>
      <NativeAppGlyph />
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="text-body font-medium wrap-anywhere text-fg">{name}</span>
        {change.error ? (
          <span className="text-form-hint text-pretty text-destructive" role="alert">
            {change.error}
          </span>
        ) : null}
      </span>
      {access ? (
        <NativeAppAccessPicker app={name} onChange={change.allow} value={access} />
      ) : (
        <Button
          aria-label={m.desktop_apps_add_named({ app: name }, { locale })}
          onClick={event => {
            // The picker replaces this button, so the focus moves to the row first.
            event.currentTarget.closest("li")?.focus();
            change.allow("read");
          }}
          size="xs"
          type="button"
          variant="ghost"
        >
          <Plus aria-hidden="true" />
          {m.desktop_apps_add_one({}, { locale })}
        </Button>
      )}
    </li>
  );
}

export function RefusedNativeAppRow({ app }: { app: InstalledNativeApp }) {
  const locale = useLocale();
  return (
    <li className={ROW}>
      <NativeAppGlyph muted />
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="text-body wrap-anywhere text-muted-foreground">{nativeAppName(app)}</span>
        <span className="text-form-label text-pretty text-subtle">
          {refusalReason(app.refusal ?? "", locale)}
        </span>
      </span>
    </li>
  );
}
