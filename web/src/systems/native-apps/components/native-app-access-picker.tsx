import * as m from "@compozy/i18n/messages/desktop_apps";
import { useLocale } from "@compozy/i18n/react";
import { PillGroup } from "@compozy/ui";

import type { NativeAppAccess } from "../types";

export interface NativeAppAccessPickerProps {
  app: string;
  value: NativeAppAccess;
  disabled?: boolean;
  onChange: (access: NativeAppAccess) => void;
}

export function NativeAppAccessPicker({
  app,
  value,
  disabled = false,
  onChange,
}: NativeAppAccessPickerProps) {
  const locale = useLocale();
  return (
    <PillGroup
      aria-label={m.desktop_apps_access({ app }, { locale })}
      items={[
        { value: "read", label: m.desktop_apps_access_read({}, { locale }), disabled },
        { value: "control", label: m.desktop_apps_access_control({}, { locale }), disabled },
      ]}
      onChange={onChange}
      size="sm"
      value={value}
    />
  );
}
