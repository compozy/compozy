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

const NEXT_ACTION_LABEL: Record<ConfigApplyRecord["next_action"], string> = {
  none: "none",
  "restart-daemon": "restart CompozyOS",
  "new-session": "new session",
  retry: "retry",
};

function shortHash(value: string): string {
  return value.length <= 12 ? value : value.slice(0, 12);
}

function normalizeLabel(value: string): string {
  return value.replace(/-/g, " ").replace(/_/g, " ");
}

function reloadResultMessage(result: SettingsApplyResponse): string {
  if (result.skipped) {
    return result.skipped_reason ?? "No config changes detected";
  }
  if (result.next_action === "restart-daemon") {
    return `Apply blocked at generation ${result.active_generation}. Restart CompozyOS to make the desired config active.`;
  }
  if (result.next_action === "new-session") {
    return `Active generation ${result.active_generation} is ready for new sessions.`;
  }
  if (result.next_action === "retry") {
    return "Reload failed. Fix the diagnostics and retry.";
  }
  return `Active generation ${result.active_generation} applied.`;
}

function latestDiagnostic(record: ConfigApplyRecord): string | null {
  const diagnostic = record.diagnostics?.[0];
  if (!diagnostic) return null;
  return `${diagnostic.title}: ${diagnostic.message}`;
}

/** One apply record in skeleton form: the status, hashes and timing columns of the real row. */
function ApplyRecordRowSkeleton() {
  return (
    <div aria-hidden="true" className={RECORD_ROW_CLASS}>
      <div className="flex min-w-0 flex-col gap-2">
        <span className="eyebrow text-muted-foreground">Status</span>
        <Skeleton className="h-pill-sm w-36 rounded-pill" />
        <SkeletonText className="w-40 text-small-body" />
      </div>
      <div className="flex min-w-0 flex-col gap-2">
        <span className="eyebrow text-muted-foreground">Hashes</span>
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
  return (
    <Section
      divided
      label="Settings file changes"
      note="Changes you've made to the settings file and whether they're in effect."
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
            Refresh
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
            Reload settings file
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
              {reloadResultMessage(reloadResult)}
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
          <SkeletonRegion className={RECORD_LIST_CLASS} label="Loading apply records">
            {SKELETON_RECORDS.map(row => (
              <ApplyRecordRowSkeleton key={row} />
            ))}
          </SkeletonRegion>
        ) : records.length === 0 ? (
          <Empty
            title="No changes yet"
            description="Saved settings and reloads of the settings file show up here."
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
                  <span className="eyebrow text-muted-foreground">Status</span>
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
                      generation{" "}
                      <span className="font-mono text-mono-id font-medium text-fg tabular-nums">
                        {record.generation}
                      </span>
                    </span>
                    <span>actor {record.actor}</span>
                  </div>
                </div>
                <div className="flex min-w-0 flex-col gap-2">
                  <span className="eyebrow text-muted-foreground">Hashes</span>
                  <div className="grid min-w-0 gap-1 font-mono text-mono-id text-muted-foreground">
                    <span className="min-w-0 wrap-anywhere">
                      desired {shortHash(record.desired_config_hash)}
                    </span>
                    <span className="min-w-0 wrap-anywhere">
                      active {shortHash(record.active_config_hash)}
                    </span>
                  </div>
                </div>
                <div className="flex min-w-0 flex-col gap-2">
                  <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1 text-small-body text-muted-foreground">
                    <span>
                      updated{" "}
                      {record.updated_at ? <Time iso={record.updated_at} mode="absolute" /> : "--"}
                    </span>
                    <span>next {NEXT_ACTION_LABEL[record.next_action]}</span>
                  </div>
                  <p className="text-small-body leading-relaxed text-muted-foreground">
                    {latestDiagnostic(record) ?? "No diagnostics"}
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
