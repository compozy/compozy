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

import { ObservabilityNumberField as NumberField } from "./-observability-fields";
import { formatBytes } from "./-observability-format";
import { ObservabilityDiagnosticsSection } from "./-observability-support-bundle-section";

export function ObservabilitySettingsPage() {
  const locale = useLocale();

  const page = useSettingsObservabilityPage();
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
  const totalStorage = runtime.global_db_size_bytes + runtime.session_db_size_bytes;
  const cap = draft.max_global_bytes;
  const capPercent = cap > 0 ? Math.min(100, Math.round((totalStorage / cap) * 100)) : 0;

  return (
    <SettingsPageFrame
      meta={
        runtime.available
          ? [
              {
                key: "sessions",
                content: (
                  <span>
                    {inlineMessage(
                      count =>
                        isSingular(runtime.active_sessions, locale)
                          ? m.web_routes_active_sessions_one({ count }, { locale })
                          : m.web_routes_active_sessions_other({ count }, { locale }),
                      <span className="font-medium text-muted-foreground">
                        {runtime.active_sessions}
                      </span>
                    )}
                  </span>
                ),
              },
            ]
          : [
              {
                key: "runtime",
                content: <span>{m.web_routes_compozyos_isnt_reachable({}, { locale })}</span>,
              },
            ]
      }
      restart={restart}
      saveBar={
        <SettingsSaveBar
          slug="observability"
          state={saveBarState}
          onSave={page.handleSave}
          onReset={() => {
            setValidationErrors({});
            page.handleReset();
          }}
          onReload={() => {
            setValidationErrors({});
            page.handleReloadLatest();
          }}
          onReapply={page.handleReapply}
        />
      }
      slug="observability"
    >
      {runtime.available ? (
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
            capPercent >= 80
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
      ) : (
        <SettingsRuntimeUnavailable
          slug="observability"
          description={m.web_routes_session_and_storage_numbers_couldnt_be_read({}, { locale })}
        />
      )}
      <CaptureSection
        draft={draft}
        setDraft={setDraft}
        validationErrors={validationErrors}
        setValidationError={setValidationError}
      />
      <TranscriptsSection draft={draft} setDraft={setDraft} />
      <ObservabilityDiagnosticsSection logTail={logTail} />
      <SettingsAdvancedFold
        data-testid="settings-page-observability-advanced"
        label={m.web_routes_advanced_storage_limits({}, { locale })}
        padded
      >
        <StorageLimitsSection draft={draft} setDraft={setDraft} />
      </SettingsAdvancedFold>
    </SettingsPageFrame>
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
        description={m.web_routes_saves_every_session_step_for_replay({}, { locale })}
        help={<code className="font-mono text-mono-id wrap-anywhere">observability.enabled</code>}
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
        description={m.web_routes_older_activity_is_deleted_automatically({}, { locale })}
        error={validationErrors.retentionDays ?? undefined}
        control={
          <NumberField
            label={m.web_routes_keep_records_for({}, { locale })}
            testId="settings-page-observability-retention-days"
            value={draft.retention_days}
            errorMessage={validationErrors.retentionDays ?? undefined}
            suffix="days"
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

function TranscriptsSection({ draft, setDraft }: DraftSectionProps) {
  const locale = useLocale();

  return (
    <SettingsGroup title={m.web_routes_transcripts({}, { locale })}>
      <SettingsFieldRow
        data-testid="settings-page-observability-transcripts-enabled"
        label={m.web_routes_save_full_transcripts({}, { locale })}
        description={m.web_routes_keep_every_prompt_and_reply_so_you_can({}, { locale })}
        control={
          <Switch
            data-testid="settings-page-observability-transcripts-enabled-switch"
            checked={draft.transcripts.enabled}
            onCheckedChange={checked =>
              setDraft(prev => {
                const current = prev ?? draft;
                return {
                  ...current,
                  transcripts: { ...current.transcripts, enabled: checked },
                };
              })
            }
          />
        }
      />
    </SettingsGroup>
  );
}

function StorageLimitsSection({ draft, setDraft }: DraftSectionProps) {
  const locale = useLocale();

  return (
    <SettingsGroup title={m.web_routes_storage_limits({}, { locale })}>
      <SettingsFieldRow
        data-testid="settings-page-observability-max-global"
        label={m.web_routes_storage_limit({}, { locale })}
        help={
          <span className="inline-flex flex-wrap items-center gap-1.5">
            {m.web_routes_suggested_size_limit_for_all_saved_activity({}, { locale })}
            <SettingsProvChip>observability.max_global_bytes</SettingsProvChip>
          </span>
        }
        control={
          <SettingsByteField
            data-testid="settings-page-observability-max-global-bytes"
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
      <SettingsFieldRow
        data-testid="settings-page-observability-segment"
        label={m.web_routes_transcript_segment_size({}, { locale })}
        help={
          <span className="inline-flex flex-wrap items-center gap-1.5">
            {m.web_routes_size_of_each_saved_transcript_piece({}, { locale })}
            <SettingsProvChip>observability.transcripts.segment_bytes</SettingsProvChip>
          </span>
        }
        control={
          <SettingsByteField
            data-testid="settings-page-observability-segment-bytes"
            label={m.web_routes_transcript_segment_size({}, { locale })}
            value={draft.transcripts.segment_bytes}
            onChange={value =>
              setDraft(prev => {
                const current = prev ?? draft;
                return {
                  ...current,
                  transcripts: { ...current.transcripts, segment_bytes: value },
                };
              })
            }
          />
        }
      />
      <SettingsFieldRow
        data-testid="settings-page-observability-max-per-session"
        label={m.web_routes_transcript_cap_per_session({}, { locale })}
        help={
          <span className="inline-flex flex-wrap items-center gap-1.5">
            {m.web_routes_largest_transcript_kept_for_one_session({}, { locale })}
            <SettingsProvChip>observability.transcripts.max_bytes_per_session</SettingsProvChip>
          </span>
        }
        control={
          <SettingsByteField
            data-testid="settings-page-observability-transcripts-max-bytes"
            label={m.web_routes_transcript_cap_per_session({}, { locale })}
            value={draft.transcripts.max_bytes_per_session}
            onChange={value =>
              setDraft(prev => {
                const current = prev ?? draft;
                return {
                  ...current,
                  transcripts: {
                    ...current.transcripts,
                    max_bytes_per_session: value,
                  },
                };
              })
            }
          />
        }
      />
    </SettingsGroup>
  );
}
