import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, CheckCircle2, RefreshCw, RotateCw } from "@compozy/ui/icons";

import type { ConfigApplyRecord, SettingsApplyResponse } from "@/systems/settings/types";
import {
  Alert,
  AlertDescription,
  Button,
  Empty,
  Pill,
  Section,
  Skeleton,
  SkeletonRegion,
  SkeletonText,
  Spinner,
  Time,
} from "@compozy/ui";
import type { PillTone } from "@compozy/ui";

interface SettingsApplyRecordsPanelProps {
  records: ConfigApplyRecord[];
  isLoading: boolean;
  isFetching?: boolean;
  error?: Error | null;
  reloadError?: string | null;
  reloadResult?: SettingsApplyResponse | null;
  isReloading: boolean;
  onRefresh: () => void;
  onReload: () => void;
}

const RECORD_LIST_CLASS = "@container/history divide-y divide-line border-y border-line";
const RECORD_ROW_CLASS =
  "grid min-w-0 gap-3 py-3 wrap-anywhere @xl/history:grid-cols-[minmax(0,1.1fr)_minmax(0,1fr)_minmax(0,1.4fr)]";
const SKELETON_RECORDS = ["first", "second", "third"] as const;

const STATUS_TONE: Record<ConfigApplyRecord["status"], PillTone> = {
  pending_apply: "info",
  applied: "success",
  blocked: "warning",
  failed: "destructive",
};

const NEXT_ACTION_LABEL = (locale: Locale): Record<ConfigApplyRecord["next_action"], string> => ({
  none: "none",
  get "restart-daemon"() {
    return m.settings_forms_restart_compozyos({}, { locale });
  },
  get "new-session"() {
    return m.settings_forms_new_session({}, { locale });
  },
  retry: "retry",
});

function shortHash(value: string): string {
  return value.length <= 12 ? value : value.slice(0, 12);
}

function normalizeLabel(value: string): string {
  return value.replace(/-/g, " ").replace(/_/g, " ");
}

function reloadResultMessage(result: SettingsApplyResponse, locale: Locale = getLocale()): string {
  if (result.skipped) {
    return result.skipped_reason ?? m.settings_forms_no_config_changes_detected({}, { locale });
  }
  if (result.next_action === "restart-daemon") {
    return m.settings_forms_apply_blocked_at_generation_active_generation_restart_compozyos(
      {
        active_generation: result.active_generation,
      },
      { locale }
    );
  }
  if (result.next_action === "new-session") {
    return m.settings_forms_active_generation_active_generation_is_ready_for_new(
      {
        active_generation: result.active_generation,
      },
      { locale }
    );
  }
  if (result.next_action === "retry") {
    return m.settings_forms_reload_failed_fix_the_diagnostics_and_retry({}, { locale });
  }
  return m.settings_forms_active_generation_active_generation_applied(
    {
      active_generation: result.active_generation,
    },
    { locale }
  );
}

function latestDiagnostic(record: ConfigApplyRecord): string | null {
  const diagnostic = record.diagnostics?.[0];
  if (!diagnostic) return null;
  return `${diagnostic.title}: ${diagnostic.message}`;
}

/** One apply record in skeleton form: the status, hashes and timing columns of the real row. */
function ApplyRecordRowSkeleton() {
  const locale = useLocale();

  return (
    <div aria-hidden="true" className={RECORD_ROW_CLASS}>
      <div className="flex min-w-0 flex-col gap-2">
        <span className="eyebrow text-muted-foreground">
          {m.settings_forms_status({}, { locale })}
        </span>
        <Skeleton className="h-pill-sm w-36 rounded-pill" />
        <SkeletonText className="w-40 text-small-body" />
      </div>
      <div className="flex min-w-0 flex-col gap-2">
        <span className="eyebrow text-muted-foreground">
          {m.settings_forms_hashes({}, { locale })}
        </span>
        <div className="grid min-w-0 gap-1 font-mono text-mono-id text-muted-foreground">
          <SkeletonText className="w-36" />
          <SkeletonText className="w-36" />
        </div>
      </div>
      <div className="flex min-w-0 flex-col gap-2">
        <SkeletonText className="w-48 text-small-body" />
        <SkeletonText className="w-full text-small-body leading-relaxed" />
      </div>
    </div>
  );
}

function SettingsApplyRecordsPanel({
  records,
  isLoading,
  isFetching = false,
  error,
  reloadError,
  reloadResult,
  isReloading,
  onRefresh,
  onReload,
}: SettingsApplyRecordsPanelProps) {
  const locale = useLocale();

  return (
    <Section
      divided
      label={m.settings_forms_settings_file_changes({}, { locale })}
      note={m.settings_forms_changes_youve_made_to_the_settings_file_and({}, { locale })}
      count={isLoading ? undefined : records.length}
      right={
        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="secondary"
            size="sm"
            onClick={onRefresh}
            disabled={isFetching}
            data-testid="settings-apply-records-refresh"
          >
            {isFetching ? <Spinner className="size-3.5" /> : <RefreshCw />}
            {m.settings_forms_refresh({}, { locale })}
          </Button>
          <Button
            type="button"
            variant="default"
            size="sm"
            onClick={onReload}
            disabled={isReloading}
            data-testid="settings-apply-records-reload"
          >
            {isReloading ? <Spinner className="size-3.5" /> : <RotateCw />}
            {m.settings_forms_reload_settings_file({}, { locale })}
          </Button>
        </div>
      }
      data-testid="settings-apply-records-panel"
    >
      <div className="flex flex-col gap-3">
        {reloadError ? (
          <Alert variant="destructive" data-testid="settings-apply-records-reload-error">
            <AlertCircle className="mt-0.5 size-3 shrink-0" />
            <AlertDescription className="text-form-hint wrap-anywhere">
              {reloadError}
            </AlertDescription>
          </Alert>
        ) : reloadResult ? (
          <Alert
            variant={reloadResult.next_action === "restart-daemon" ? "warning" : "success"}
            data-testid="settings-apply-records-reload-result"
          >
            <CheckCircle2 className="mt-0.5 size-3 shrink-0" />
            <AlertDescription className="text-form-hint wrap-anywhere">
              {reloadResultMessage(reloadResult, locale)}
            </AlertDescription>
          </Alert>
        ) : null}

        {error ? (
          <Alert variant="destructive" data-testid="settings-apply-records-error">
            <AlertCircle className="mt-0.5 size-3 shrink-0" />
            <AlertDescription className="text-form-hint wrap-anywhere">
              {error.message}
            </AlertDescription>
          </Alert>
        ) : null}

        {isLoading ? (
          <SkeletonRegion
            className={RECORD_LIST_CLASS}
            label={m.settings_forms_loading_apply_records({}, { locale })}
          >
            {SKELETON_RECORDS.map(row => (
              <ApplyRecordRowSkeleton key={row} />
            ))}
          </SkeletonRegion>
        ) : records.length === 0 ? (
          <Empty
            title={m.settings_forms_no_changes_yet({}, { locale })}
            description={m.settings_forms_saved_settings_and_reloads_of_the_settings_file(
              {},
              { locale }
            )}
            data-testid="settings-apply-records-empty"
          />
        ) : (
          <div className={RECORD_LIST_CLASS} data-testid="settings-apply-records-list">
            {records.map(record => (
              <div
                key={record.id}
                className={RECORD_ROW_CLASS}
                data-testid="settings-apply-records-row"
              >
                <div className="flex min-w-0 flex-col gap-2">
                  <span className="eyebrow text-muted-foreground">
                    {m.settings_forms_status({}, { locale })}
                  </span>
                  <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                    <Pill form="plain" tone={STATUS_TONE[record.status]}>
                      <Pill.Dot />
                      {normalizeLabel(record.status)}
                    </Pill>
                    <Pill mono tone="neutral" size="xs">
                      {record.lifecycle}
                    </Pill>
                  </div>
                  <div className="flex min-w-0 flex-wrap gap-x-4 gap-y-1 text-small-body text-muted-foreground">
                    <span>
                      {m.settings_forms_generation({}, { locale })}{" "}
                      <span className="font-mono text-mono-id font-medium text-fg tabular-nums">
                        {record.generation}
                      </span>
                    </span>
                    <span>
                      {m.settings_forms_actor({}, { locale })}
                      {record.actor}
                    </span>
                  </div>
                </div>
                <div className="flex min-w-0 flex-col gap-2">
                  <span className="eyebrow text-muted-foreground">
                    {m.settings_forms_hashes({}, { locale })}
                  </span>
                  <div className="grid min-w-0 gap-1 font-mono text-mono-id text-muted-foreground">
                    <span className="min-w-0 wrap-anywhere">
                      {m.settings_forms_desired({}, { locale })}
                      {shortHash(record.desired_config_hash)}
                    </span>
                    <span className="min-w-0 wrap-anywhere">
                      {m.settings_forms_active({}, { locale })}
                      {shortHash(record.active_config_hash)}
                    </span>
                  </div>
                </div>
                <div className="flex min-w-0 flex-col gap-2">
                  <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1 text-small-body text-muted-foreground">
                    <span>
                      {m.settings_forms_updated({}, { locale })}{" "}
                      {record.updated_at ? <Time iso={record.updated_at} mode="absolute" /> : "--"}
                    </span>
                    <span>
                      {m.settings_forms_next({}, { locale })}
                      {NEXT_ACTION_LABEL(locale)[record.next_action]}
                    </span>
                  </div>
                  <p className="text-small-body leading-relaxed text-muted-foreground">
                    {latestDiagnostic(record) ?? m.settings_forms_no_diagnostics({}, { locale })}
                  </p>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </Section>
  );
}

export { SettingsApplyRecordsPanel };
export type { SettingsApplyRecordsPanelProps };
