import { AlwaysOnAgentSettings } from "@/systems/settings/components/always-on-settings";
import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, Zap } from "@compozy/ui/icons";
import { useState, type Dispatch, type SetStateAction } from "react";
import { Link } from "@tanstack/react-router";

import { useSettingsAutomationPage } from "@/systems/settings/hooks/use-settings-automation-page";
import { TimezonePicker } from "@/systems/settings/components/timezone-picker";
import {
  SettingLinkRow,
  SettingsAdvancedFold,
  SettingsFieldRow,
  SettingsGroup,
  SettingsHeroBoard,
  SettingsNumberInput,
  SettingsPageFrame,
  SettingsPageState,
  SettingsProvChip,
  SettingsSaveBar,
  useSettingsSaveBarState,
  useSettingsTopbar,
  type SettingsAutomationSection,
} from "@/systems/settings";
import { Alert, AlertDescription, AlertTitle, Eyebrow, Input, Switch, Time } from "@compozy/ui";

import { AutomationCheckLimits, AutomationCheckSwitch } from "./-automation-check-settings";

type AutomationConfig = SettingsAutomationSection["config"];
type AutomationRuntime = SettingsAutomationSection["runtime"];

export function AutomationSettingsPage() {
  const locale = useLocale();

  const page = useSettingsAutomationPage();
  useSettingsTopbar();
  const [validationErrors, setValidationErrors] = useState<Record<string, string | null>>({});
  const setValidationError = (key: string) => (message: string | null) => {
    setValidationErrors(current =>
      current[key] === message ? current : { ...current, [key]: message }
    );
  };
  const isInvalid = Object.values(validationErrors).some(message => message !== null);
  const saveBarState = useSettingsSaveBarState({
    isDirty: page.isDirty,
    isInvalid,
    isSaving: page.isSaving,
    isConflict: page.isSaveConflict,
    error: page.saveError,
    warnings: page.warnings,
    lastAppliedLabel: page.lastAppliedLabel,
  });
  const runtime = page.envelope?.runtime;

  if (page.isLoading) {
    return <SettingsPageState slug="automation" state="loading" />;
  }

  if (page.error || !page.envelope || !page.draft) {
    return (
      <SettingsPageState
        error={page.error}
        onRetry={page.handleRetry}
        slug="automation"
        state="error"
      />
    );
  }

  if (!runtime) {
    return null;
  }
  const { draft, setDraft, restart } = page;

  const handleReset = () => {
    setValidationErrors({});
    page.handleReset();
  };
  const handleReloadLatest = () => {
    setValidationErrors({});
    page.handleReloadLatest();
  };

  return (
    <SettingsPageFrame
      restart={restart}
      saveBar={
        <SettingsSaveBar
          slug="automation"
          state={saveBarState}
          onSave={page.handleSave}
          onReset={handleReset}
          onReload={handleReloadLatest}
          onReapply={page.handleReapply}
        />
      }
      slug="automation"
    >
      {!runtime.available ? <AutomationRuntimeUnavailable runtime={runtime} /> : null}
      <AutomationHero runtime={runtime} />
      <EngineSection
        draft={draft}
        setDraft={setDraft}
        hostTimezone={runtime.host_timezone}
        inheritedTimezone={runtime.inherited_timezone ?? "UTC"}
      />
      <ManageSection runtime={runtime} />
      <SettingsAdvancedFold
        data-testid="settings-page-automation-advanced"
        label={m.web_routes_advanced_limits({}, { locale })}
        padded
      >
        <LimitsSection
          draft={draft}
          resetRevision={page.resetRevision}
          setDraft={setDraft}
          validationErrors={validationErrors}
          setValidationError={setValidationError}
        />
        <AutomationCheckLimits
          draft={draft}
          resetRevision={page.resetRevision}
          setDraft={setDraft}
          validationErrors={validationErrors}
          setValidationError={setValidationError}
        />
      </SettingsAdvancedFold>
      <AlwaysOnAgentSettings />
    </SettingsPageFrame>
  );
}

function AutomationRuntimeUnavailable({ runtime }: { runtime: AutomationRuntime }) {
  const locale = useLocale();

  const unavailableParts = [
    !runtime.running ? m.web_routes_engine_stopped({}, { locale }) : null,
    !runtime.scheduler_running ? m.web_routes_scheduler_stopped({}, { locale }) : null,
  ].filter((part): part is string => part !== null);
  const detail = unavailableParts.length > 0 ? unavailableParts.join(" · ") : undefined;

  return (
    <Alert
      data-testid="settings-page-automation-runtime-unavailable"
      role="alert"
      title={detail}
      variant="warning"
    >
      <AlertCircle aria-hidden="true" />
      <AlertTitle>{m.web_routes_automation_is_off({}, { locale })}</AlertTitle>
      <AlertDescription>
        {m.web_routes_turn_on_run_automation_and_restart_compozyos_your({}, { locale })}
      </AlertDescription>
    </Alert>
  );
}

function AutomationHero({ runtime }: { runtime: AutomationRuntime }) {
  const locale = useLocale();

  const running = runtime.running;
  const nextFire = runtime.next_fire;
  const lastSynced = runtime.last_synced_at;
  return (
    <SettingsHeroBoard
      data-testid="settings-page-automation-hero"
      state={
        running
          ? m.web_routes_automation_is_running({}, { locale })
          : m.web_routes_automation_is_stopped({}, { locale })
      }
      tone={running ? "success" : "neutral"}
      pulse={running}
      sub={
        nextFire || lastSynced ? (
          <span>
            {nextFire ? (
              <>
                {m.web_routes_next_run({}, { locale })}
                <Time iso={nextFire} mode="relative" />
              </>
            ) : null}
            {nextFire && lastSynced ? " · " : null}
            {lastSynced ? (
              <>
                {m.web_routes_synced({}, { locale })}
                <Time iso={lastSynced} mode="relative" />
              </>
            ) : null}
          </span>
        ) : undefined
      }
    />
  );
}

/** `7 automations, 6 on · 4 scheduled, 3 on events` — schedules are jobs, events are triggers. */
function automationsSummary(runtime: AutomationRuntime, locale: Locale): string {
  const total = runtime.job_total + runtime.trigger_total;
  const on = runtime.job_enabled + runtime.trigger_enabled;
  return m.web_routes_count_label_on_on_job_total_scheduled_trigger(
    {
      count_label: (total === 1 ? m.web_routes_automation_one : m.web_routes_automation_many)(
        { count: total.toLocaleString(locale) },
        { locale }
      ),
      on: on.toLocaleString(locale),
      job_total: runtime.job_total.toLocaleString(locale),
      trigger_total: runtime.trigger_total.toLocaleString(locale),
    },
    { locale }
  );
}

function ManageSection({ runtime }: { runtime: AutomationRuntime }) {
  const locale = useLocale();

  return (
    <SettingsGroup
      data-testid="settings-page-automation-operational-links"
      title={m.web_routes_manage({}, { locale })}
    >
      <SettingLinkRow
        data-testid="settings-page-automation-link-automations"
        description={automationsSummary(runtime, locale)}
        label={
          <>
            <Zap aria-hidden="true" className="size-3.5 text-muted-foreground" />
            {m.web_routes_automations({}, { locale })}
          </>
        }
        render={<Link to="/automations" />}
      />
    </SettingsGroup>
  );
}

interface DraftSectionProps {
  draft: AutomationConfig;
  setDraft: Dispatch<SetStateAction<AutomationConfig | null>>;
}

/** Why schedules use their zone: inherited from Settings › General, or an override that differs from the host. */
function scheduleZoneDescription(
  timezone: string,
  inheritedTimezone: string,
  hostTimezone?: string,
  locale: Locale = getLocale()
): string | undefined {
  if (!timezone) {
    return m.web_routes_schedules_use_your_compozyos_time_zone_inherited_timezone(
      {
        inherited_timezone: inheritedTimezone,
      },
      { locale }
    );
  }
  if (hostTimezone && timezone !== hostTimezone) {
    return m.web_routes_schedules_use_timezone_the_machine_running_compozyos_uses(
      {
        timezone,
        host_timezone: hostTimezone,
      },
      { locale }
    );
  }
  return undefined;
}

function EngineSection({
  draft,
  setDraft,
  hostTimezone,
  inheritedTimezone,
}: DraftSectionProps & { hostTimezone?: string; inheritedTimezone: string }) {
  const locale = useLocale();

  // The daemon reports the effective zone; an inherited zone shows as no override.
  const override = draft.timezone_inherited ? "" : draft.timezone;
  return (
    <SettingsGroup title={m.web_routes_engine({}, { locale })}>
      <SettingsFieldRow
        data-testid="settings-page-automation-enabled"
        label={m.web_routes_run_automation({}, { locale })}
        control={
          <Switch
            data-testid="settings-page-automation-enabled-switch"
            checked={draft.enabled}
            onCheckedChange={checked =>
              setDraft(prev => {
                const current = prev ?? draft;
                return { ...current, enabled: checked };
              })
            }
          />
        }
      />
      <SettingsFieldRow
        data-testid="settings-page-automation-timezone"
        label={m.web_routes_schedule_time_zone({}, { locale })}
        help={m.web_routes_scheduled_automations_use_this_time_zone({}, { locale })}
        description={scheduleZoneDescription(override, inheritedTimezone, hostTimezone, locale)}
        className="flex-wrap"
        control={
          <TimezonePicker
            aria-label={m.web_routes_schedule_time_zone({}, { locale })}
            data-testid="settings-page-automation-timezone-picker"
            value={override}
            // Schedules that inherit the machine zone keep the inheritance, so the shortcut has no use.
            hostTimezone={
              !override && inheritedTimezone === hostTimezone ? undefined : hostTimezone
            }
            inheritedTimezone={inheritedTimezone}
            inheritLabel={m.web_routes_use_your_compozyos_time_zone_inherited_timezone(
              { inherited_timezone: inheritedTimezone },
              { locale }
            )}
            onChange={timezone =>
              setDraft(prev => {
                const current = prev ?? draft;
                // Picking the inherited zone while inheriting keeps inheriting, as the daemon does.
                const inherit =
                  !timezone || (current.timezone_inherited && timezone === inheritedTimezone);
                return inherit
                  ? { ...current, timezone: inheritedTimezone, timezone_inherited: true }
                  : { ...current, timezone, timezone_inherited: false };
              })
            }
          />
        }
      />
      <AutomationCheckSwitch draft={draft} setDraft={setDraft} />
    </SettingsGroup>
  );
}

function LimitsSection({
  draft,
  resetRevision,
  setDraft,
  validationErrors,
  setValidationError,
}: DraftSectionProps & {
  resetRevision: number;
  validationErrors: Record<string, string | null>;
  setValidationError: (key: string) => (message: string | null) => void;
}) {
  const locale = useLocale();

  return (
    <SettingsGroup title={m.web_routes_limits({}, { locale })}>
      <SettingsFieldRow
        data-testid="settings-page-automation-max-concurrent"
        label={m.web_routes_scheduled_automations_at_once({}, { locale })}
        help={
          <span className="inline-flex flex-wrap items-center gap-1.5">
            {m.web_routes_how_many_scheduled_automations_can_run_at_the({}, { locale })}
            <SettingsProvChip>automation.max_concurrent_jobs</SettingsProvChip>
          </span>
        }
        error={validationErrors.maxConcurrentJobs ?? undefined}
        control={
          <SettingsNumberInput
            min={0}
            className="w-24"
            data-testid="settings-page-automation-max-concurrent-input"
            resetRevision={resetRevision}
            value={draft.max_concurrent_jobs}
            onValidityChange={setValidationError("maxConcurrentJobs")}
            onValueChange={value =>
              setDraft(prev => {
                const current = prev ?? draft;
                return {
                  ...current,
                  max_concurrent_jobs: value,
                };
              })
            }
          />
        }
      />
      <SettingsFieldRow
        data-testid="settings-page-automation-fire-limit-max"
        label={m.web_routes_default_run_limit({}, { locale })}
        help={
          <span className="inline-flex flex-wrap items-center gap-1.5">
            {m.web_routes_how_often_a_new_automation_can_start_work({}, { locale })}
            <SettingsProvChip>automation.default_fire_limit</SettingsProvChip>
          </span>
        }
        error={validationErrors.defaultFireLimitMax ?? undefined}
        control={
          <div className="flex items-center gap-2">
            <SettingsNumberInput
              min={0}
              className="w-24"
              data-testid="settings-page-automation-fire-limit-max-input"
              resetRevision={resetRevision}
              value={draft.default_fire_limit.max}
              onValidityChange={setValidationError("defaultFireLimitMax")}
              onValueChange={value =>
                setDraft(prev => {
                  const current = prev ?? draft;
                  return {
                    ...current,
                    default_fire_limit: {
                      ...current.default_fire_limit,
                      max: value,
                    },
                  };
                })
              }
            />
            <Eyebrow className="text-muted-foreground">
              {m.web_routes_fires({}, { locale })}
            </Eyebrow>
            <span className="text-form-hint text-subtle">{m.web_routes_per({}, { locale })}</span>
            <Input
              className="w-24 font-mono"
              data-testid="settings-page-automation-fire-limit-window-input"
              value={draft.default_fire_limit.window ?? ""}
              placeholder="1m"
              onChange={event =>
                setDraft(prev => {
                  const current = prev ?? draft;
                  return {
                    ...current,
                    default_fire_limit: {
                      ...current.default_fire_limit,
                      window: event.target.value,
                    },
                  };
                })
              }
            />
          </div>
        }
      />
    </SettingsGroup>
  );
}
