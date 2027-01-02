import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { Switch } from "@compozy/ui";
import type { Dispatch, SetStateAction } from "react";

import {
  durationOptions,
  secondsDuration,
  SettingRow,
  SettingsDurationSelect,
  type SettingsGeneralSection,
} from "@/systems/settings";

type GeneralConfig = SettingsGeneralSection["config"];

const MINUTE = 60;
/** The daemon accepts 1 minute to 24 hours. */
const MIN_WAITS = [
  MINUTE,
  5 * MINUTE,
  15 * MINUTE,
  30 * MINUTE,
  60 * MINUTE,
  240 * MINUTE,
  1440 * MINUTE,
];

/** What a session does when its provider reaches a usage limit. An older daemon sends no value. */
export function ProviderFallbackRows({
  draft,
  setDraft,
  disabled,
}: {
  draft: GeneralConfig;
  setDraft: Dispatch<SetStateAction<GeneralConfig | null>>;
  disabled: boolean;
}) {
  const locale = useLocale();
  const { provider_fallback_on_limit: enabled, provider_fallback_min_wait: minWait } = draft;
  if (enabled === undefined || minWait === undefined) return null;
  const change = (next: Partial<GeneralConfig>) =>
    setDraft(current => ({ ...(current ?? draft), ...next }));
  return (
    <>
      <SettingRow
        data-testid="settings-page-general-limit-switch"
        description={m.web_routes_limit_switch_hint({}, { locale })}
        label={m.web_routes_limit_switch({}, { locale })}
        control={
          <Switch
            checked={enabled}
            disabled={disabled}
            onCheckedChange={checked => change({ provider_fallback_on_limit: checked })}
          />
        }
      />
      {enabled ? (
        <SettingRow
          data-testid="settings-page-general-limit-wait"
          description={m.web_routes_limit_wait_hint({}, { locale })}
          label={m.web_routes_limit_wait({}, { locale })}
          control={
            <SettingsDurationSelect
              disabled={disabled}
              onChange={seconds => change({ provider_fallback_min_wait: secondsDuration(seconds) })}
              options={durationOptions(MIN_WAITS, locale)}
              value={minWait}
            />
          }
        />
      ) : null}
    </>
  );
}
