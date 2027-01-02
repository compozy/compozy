import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { Switch } from "@compozy/ui";
import type { Dispatch, SetStateAction } from "react";

import {
  durationOptions,
  secondsDuration,
  SettingRow,
  SettingsDurationSelect,
  SettingsGroup,
  SettingsNumberInput,
  type SettingsAutomationSection,
} from "@/systems/settings";

type AutomationConfig = SettingsAutomationSection["config"];

interface CheckSettingsProps {
  draft: AutomationConfig;
  setDraft: Dispatch<SetStateAction<AutomationConfig | null>>;
}

/** The daemon accepts 1 second to 5 minutes. */
const TIMEOUTS = [5, 10, 30, 60, 120, 300];
/** The daemon accepts 10 seconds to 24 hours. */
const INTERVALS = [10, 30, 60, 300, 900, 3600, 86_400];
const MAX_AT_ONCE = 32;
const MAX_FAILURES = 20;

/** The switch for the "Check first" step of all automations. An older daemon sends no value. */
export function AutomationCheckSwitch({ draft, setDraft }: CheckSettingsProps) {
  const locale = useLocale();
  if (draft.prechecks_enabled === undefined) return null;
  return (
    <SettingRow
      data-testid="settings-page-automation-checks-enabled"
      description={m.web_routes_checks_enabled_hint({}, { locale })}
      label={m.web_routes_checks_enabled({}, { locale })}
      control={
        <Switch
          checked={draft.prechecks_enabled}
          onCheckedChange={checked =>
            setDraft(current => ({ ...(current ?? draft), prechecks_enabled: checked }))
          }
        />
      }
    />
  );
}

/** The limits of the "Check first" step. */
export function AutomationCheckLimits({
  draft,
  setDraft,
  resetRevision,
  validationErrors,
  setValidationError,
}: CheckSettingsProps & {
  resetRevision: number;
  validationErrors: Record<string, string | null>;
  setValidationError: (key: string) => (message: string | null) => void;
}) {
  const locale = useLocale();
  const {
    prechecks_timeout: timeout,
    prechecks_max_concurrent: atOnce,
    prechecks_min_interval: interval,
    prechecks_failure_threshold: failures,
  } = draft;
  if (
    timeout === undefined ||
    atOnce === undefined ||
    interval === undefined ||
    failures === undefined
  ) {
    return null;
  }
  const change = (next: Partial<AutomationConfig>) =>
    setDraft(current => ({ ...(current ?? draft), ...next }));
  return (
    <SettingsGroup title={m.web_routes_checks_limits({}, { locale })}>
      <SettingRow
        data-testid="settings-page-automation-checks-timeout"
        description={m.web_routes_checks_timeout_hint({}, { locale })}
        label={m.web_routes_checks_timeout({}, { locale })}
        control={
          <SettingsDurationSelect
            onChange={seconds => change({ prechecks_timeout: secondsDuration(seconds) })}
            options={durationOptions(TIMEOUTS, locale)}
            value={timeout}
          />
        }
      />
      <SettingRow
        data-testid="settings-page-automation-checks-interval"
        description={m.web_routes_checks_interval_hint({}, { locale })}
        label={m.web_routes_checks_interval({}, { locale })}
        control={
          <SettingsDurationSelect
            onChange={seconds => change({ prechecks_min_interval: secondsDuration(seconds) })}
            options={durationOptions(INTERVALS, locale)}
            value={interval}
          />
        }
      />
      <SettingRow
        data-testid="settings-page-automation-checks-failures"
        description={m.web_routes_checks_failures_hint({}, { locale })}
        error={validationErrors.prechecksFailureThreshold ?? undefined}
        label={m.web_routes_checks_failures({}, { locale })}
        control={
          <SettingsNumberInput
            className="w-24"
            max={MAX_FAILURES}
            min={1}
            onValidityChange={setValidationError("prechecksFailureThreshold")}
            onValueChange={value => change({ prechecks_failure_threshold: value })}
            resetRevision={resetRevision}
            value={failures}
          />
        }
      />
      <SettingRow
        data-testid="settings-page-automation-checks-at-once"
        description={m.web_routes_checks_at_once_hint({}, { locale })}
        error={validationErrors.prechecksMaxConcurrent ?? undefined}
        label={m.web_routes_checks_at_once({}, { locale })}
        control={
          <SettingsNumberInput
            className="w-24"
            max={MAX_AT_ONCE}
            min={1}
            onValidityChange={setValidationError("prechecksMaxConcurrent")}
            onValueChange={value => change({ prechecks_max_concurrent: value })}
            resetRevision={resetRevision}
            value={atOnce}
          />
        }
      />
    </SettingsGroup>
  );
}
