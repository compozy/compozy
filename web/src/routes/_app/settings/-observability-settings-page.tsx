import type { Locale } from "@compozy/i18n";
import { settings_forms_days } from "@compozy/i18n/messages/settings_forms";
import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { useState, type Dispatch, type SetStateAction } from "react";

import { inlineMessage } from "@/lib/inline-message";
import { isSingular } from "@/lib/plural";
import { useSettingsObservabilityPage } from "@/systems/settings/hooks/use-settings-observability-page";
import {
  SettingsAdvancedFold,
  SettingsByteField,
  SettingsFieldRow,
  SettingsGroup,
  SettingsHeroGauge,
  SettingsPageFrame,
  SettingsPageState,
  SettingsProvChip,
  SettingsSaveBar,
  SettingsRuntimeUnavailable,
  useSettingsSaveBarState,
  useSettingsTopbar,
  type SettingsObservabilitySection,
} from "@/systems/settings";
import { Switch } from "@compozy/ui";

type ObservabilityConfig = SettingsObservabilitySection["config"];
type ObservabilityRuntime = SettingsObservabilitySection["runtime"];

import { ObservabilityNumberField as NumberField } from "./-observability-fields";
import { formatBytes } from "./-observability-format";
import { ObservabilityDiagnosticsSection } from "./-observability-support-bundle-section";

export function ObservabilitySettingsPage() {
  const locale = useLocale();

  const page = useSettingsObservabilityPage();
  useSettingsTopbar();
  const [resetRevision, setResetRevision] = useState(0);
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

  if (page.isLoading) {
    return <SettingsPageState slug="observability" state="loading" />;
  }

  if (page.error || !page.envelope || !page.draft) {
    return (
      <SettingsPageState
        error={page.error}
        onRetry={page.handleRetry}
        slug="observability"
        state="error"
      />
    );
  }

  const { envelope, draft, setDraft, restart } = page;
  const runtime = envelope.runtime;
  const logTail = envelope.log_tail;

  return (
    <SettingsPageFrame
      meta={runtimeMeta(runtime, locale)}
      restart={restart}
      saveBar={
        <SettingsSaveBar
          slug="observability"
          state={saveBarState}
          onSave={page.handleSave}
          onReset={() => {
            setValidationErrors({});
            setResetRevision(revision => revision + 1);
            page.handleReset();
          }}
          onReload={() => {
            setValidationErrors({});
            setResetRevision(revision => revision + 1);
            page.handleReloadLatest();
          }}
          onReapply={page.handleReapply}
        />
      }
      slug="observability"
    >
      <StorageGauge runtime={runtime} cap={draft.max_global_bytes} />
      <CaptureSection
        draft={draft}
        setDraft={setDraft}
        validationErrors={validationErrors}
        setValidationError={setValidationError}
      />
      <ObservabilityDiagnosticsSection logTail={logTail} />
      <SettingsAdvancedFold
        data-testid="settings-page-observability-advanced"
        label={m.web_routes_advanced_storage_limits({}, { locale })}
        padded
      >
        <StorageLimitsSection
          key={resetRevision}
          draft={draft}
          setDraft={setDraft}
          error={validationErrors.storage ?? undefined}
          onValidityChange={setValidationError("storage")}
        />
      </SettingsAdvancedFold>
    </SettingsPageFrame>
  );
}

function runtimeMeta(runtime: ObservabilityRuntime, locale: Locale) {
  if (!runtime.available) {
    return [
      {
        key: "runtime",
        content: <span>{m.web_routes_compozyos_isnt_reachable({}, { locale })}</span>,
      },
    ];
  }
  return [
    {
      key: "sessions",
      content: (
        <span>
          {inlineMessage(
            count =>
              isSingular(runtime.active_sessions, locale)
                ? m.web_routes_active_sessions_one({ count }, { locale })
                : m.web_routes_active_sessions_other({ count }, { locale }),
            <span className="font-medium text-muted-foreground">{runtime.active_sessions}</span>
          )}
        </span>
      ),
    },
  ];
}

function StorageGauge({ runtime, cap }: { runtime: ObservabilityRuntime; cap: number }) {
  const locale = useLocale();
  if (!runtime.available) {
    return (
      <SettingsRuntimeUnavailable
        slug="observability"
        description={m.web_routes_session_and_storage_numbers_couldnt_be_read({}, { locale })}
      />
    );
  }
  const totalStorage = runtime.global_db_size_bytes + runtime.session_db_size_bytes;
  const capPercent = cap > 0 ? Math.min(100, Math.round((totalStorage / cap) * 100)) : 0;
  return (
    <SettingsHeroGauge
      data-testid="settings-page-observability-hero"
      usage={m.web_routes_format_bytes_of_format_bytes_1(
        {
          format_bytes: String(formatBytes(totalStorage)),
          format_bytes_1: String(formatBytes(cap)),
        },
        { locale }
      )}
      percent={capPercent}
      tone={capPercent >= 95 ? "destructive" : capPercent >= 80 ? "warning" : "success"}
      pill={
        cap > 0 && totalStorage > cap
          ? m.web_routes_over_the_limit({}, { locale })
          : capPercent >= 80
            ? m.web_routes_filling_up({}, { locale })
            : m.web_routes_healthy({}, { locale })
      }
      legend={m.web_routes_app_data_format_bytes_sessions_format_bytes_1(
        {
          format_bytes: String(formatBytes(runtime.global_db_size_bytes)),
          format_bytes_1: String(formatBytes(runtime.session_db_size_bytes)),
          format_bytes_2: String(formatBytes(Math.max(0, cap - totalStorage))),
        },
        { locale }
      )}
    />
  );
}

interface DraftSectionProps {
  draft: ObservabilityConfig;
  setDraft: Dispatch<SetStateAction<ObservabilityConfig | null>>;
}

function CaptureSection({
  draft,
  setDraft,
  validationErrors,
  setValidationError,
}: DraftSectionProps & {
  validationErrors: Record<string, string | null>;
  setValidationError: (key: string) => (message: string | null) => void;
}) {
  const locale = useLocale();

  return (
    <SettingsGroup title={m.web_routes_capture({}, { locale })}>
      <SettingsFieldRow
        data-testid="settings-page-observability-enabled"
        label={m.web_routes_record_activity({}, { locale })}
        description={m.web_routes_logs_agent_messages_tool_calls_and_token_use({}, { locale })}
        help={
          <span className="inline-flex flex-wrap items-center gap-1.5">
            {m.web_routes_conversations_are_always_saved_off_also_stops({}, { locale })}
            <SettingsProvChip>observability.enabled</SettingsProvChip>
          </span>
        }
        control={
          <Switch
            data-testid="settings-page-observability-enabled-switch"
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
        data-testid="settings-page-observability-retention"
        label={m.web_routes_keep_records_for({}, { locale })}
        description={m.web_routes_deletes_older_activity_while_recording_is_on({}, { locale })}
        error={validationErrors.retentionDays ?? undefined}
        control={
          <NumberField
            label={m.web_routes_keep_records_for({}, { locale })}
            testId="settings-page-observability-retention-days"
            value={draft.retention_days}
            errorMessage={validationErrors.retentionDays ?? undefined}
            suffix={settings_forms_days({}, { locale })}
            hideLabel
            onValidityChange={setValidationError("retentionDays")}
            onChange={value =>
              setDraft(prev => {
                const current = prev ?? draft;
                return { ...current, retention_days: value };
              })
            }
          />
        }
      />
    </SettingsGroup>
  );
}

function StorageLimitsSection({
  draft,
  setDraft,
  error,
  onValidityChange,
}: DraftSectionProps & { error?: string; onValidityChange: (message: string | null) => void }) {
  const locale = useLocale();

  return (
    <SettingsGroup title={m.web_routes_storage_limits({}, { locale })}>
      <SettingsFieldRow
        data-testid="settings-page-observability-max-global"
        error={error}
        label={m.web_routes_storage_limit({}, { locale })}
        description={m.web_routes_a_warning_level_only_nothing_is_deleted({}, { locale })}
        help={
          <span className="inline-flex flex-wrap items-center gap-1.5">
            {m.web_routes_this_page_shows_a_warning_from_80_percent({}, { locale })}
            <SettingsProvChip>observability.max_global_bytes</SettingsProvChip>
          </span>
        }
        control={
          <SettingsByteField
            data-testid="settings-page-observability-max-global-bytes"
            onValidityChange={onValidityChange}
            label={m.web_routes_storage_limit({}, { locale })}
            value={draft.max_global_bytes}
            onChange={value =>
              setDraft(prev => {
                const current = prev ?? draft;
                return { ...current, max_global_bytes: value };
              })
            }
          />
        }
      />
    </SettingsGroup>
  );
}
