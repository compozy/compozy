import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { useState, type ComponentProps } from "react";
import { WorkspaceManagement } from "@/systems/workspace";
import { AGENT_PERMISSION_LEVELS } from "@/systems/agent";

import { useSettingsGeneralPage } from "@/systems/settings/hooks/use-settings-general-page";
import {
  parsePositiveDurationMilliseconds,
  SettingActionRow,
  SettingRow,
  SettingValue,
  SettingsAdvancedFold,
  SettingsApplyRecordsPanel,
  SettingsChoiceGroup,
  SettingsGroup,
  SettingsPageFrame,
  SettingsPageState,
  SettingsSaveBar,
  combineSettingsSaveSources,
  useSettingsSaveBarState,
  useSettingsSessionDefaults,
  useSettingsTopbar,
} from "@/systems/settings";
import { DEFAULT_SESSION_BUSY_INPUT_MODE, type SessionBusyInputMode } from "@/systems/session";
import { ToolApprovalGrantsSection } from "@/systems/tool-approvals";
import {
  Button,
  NativeSelect,
  NativeSelectOption,
  PillGroup,
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
  Spinner,
  type PillGroupItem,
} from "@compozy/ui";

import {
  EditorCommandSection,
  MemoryReportRow,
  RedactionSection,
  TimezoneSection,
} from "./-general-daemon-sections";
import { SessionDefaultsGroup } from "./-general-session-defaults";
import { generalUpdateNeedsAttention } from "./-general-update-attention";
import { GeneralUpdateSection } from "./-general-update-section";
import { VoiceDictationSection } from "./-general-voice-section";

const PERMISSION_OPTIONS = AGENT_PERMISSION_LEVELS.map(level => ({
  value: level.value,
  name: level.label,
  description: level.description,
  icon: level.icon,
}));

/**
 * Follow-up behavior mirrors `session.busy_input.default_mode` — daemon-owned,
 * so the composer, the CLI, and native tools resolve the same default (ADR-002).
 */
const FOLLOW_UP_OPTIONS: ReadonlyArray<PillGroupItem<SessionBusyInputMode>> = [
  {
    value: "steer",
    get label() {
      return m.web_routes_steer_immediately();
    },
    testId: "settings-page-general-follow-up-steer",
  },
  {
    value: "queue",
    get label() {
      return m.web_routes_queue_until_the_turn_ends();
    },
    testId: "settings-page-general-follow-up-queue",
  },
];

function followUpModeFromConfig(config: {
  busy_input?: { default_mode: string } | null;
}): SessionBusyInputMode {
  return config.busy_input?.default_mode === "queue" ? "queue" : DEFAULT_SESSION_BUSY_INPUT_MODE;
}

/** `session.supervision.idle_release_after` default, shown when the daemon omits the value. */
const DEFAULT_IDLE_RELEASE_AFTER = "30m";

function parseDurationSeconds(raw: string): number {
  return (parsePositiveDurationMilliseconds(raw.trim()) ?? 0) / 1000;
}

function formatDurationSeconds(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) return "0s";
  return `${Math.floor(seconds)}s`;
}

const IDLE_RELEASE_PRESETS: ReadonlyArray<{ seconds: number; label: string }> = [
  {
    seconds: 0,
    get label() {
      return m.web_routes_never();
    },
  },
  {
    seconds: 15 * 60,
    get label() {
      return m.web_routes_15_minutes();
    },
  },
  {
    seconds: 30 * 60,
    get label() {
      return m.web_routes_30_minutes();
    },
  },
  {
    seconds: 60 * 60,
    get label() {
      return m.web_routes_1_hour();
    },
  },
  {
    seconds: 4 * 60 * 60,
    get label() {
      return m.web_routes_4_hours();
    },
  },
  {
    seconds: 24 * 60 * 60,
    get label() {
      return m.web_routes_1_day();
    },
  },
];

const CUSTOM_DURATION = "custom";

/** Duration in plain words for a value that matches no preset ("90 minutes"). */
function describeSeconds(seconds: number, locale: Locale): string {
  const [amount, unit]: [number, string] =
    seconds % 3600 === 0
      ? [seconds / 3600, "hour"]
      : seconds % 60 === 0
        ? [seconds / 60, "minute"]
        : [seconds, "second"];
  return new Intl.NumberFormat(locale, {
    style: "unit",
    unit,
    unitDisplay: "long",
    useGrouping: false,
  }).format(amount);
}

type GeneralPageModel = ReturnType<typeof useSettingsGeneralPage>;
type GeneralEnvelope = NonNullable<GeneralPageModel["envelope"]>;
type GeneralRuntime = GeneralEnvelope["runtime"];

/** The frame's meta strip: live session/agent counts, or the one fact that the runtime is unreachable. */
function generalSettingsMeta(runtime: GeneralRuntime, locale: Locale) {
  if (!runtime.available) {
    return [{ key: "runtime", content: <span>{m.web_routes_compozyos_isnt_reachable()}</span> }];
  }
  return [
    {
      key: "sessions",
      content: (
        <span>
          <span className="font-medium text-muted-foreground">
            {runtime.active_sessions.toLocaleString(locale)}
          </span>{" "}
          {m.web_routes_active_sessions()}
        </span>
      ),
    },
    {
      key: "agents",
      content: (
        <span>
          <span className="font-medium text-muted-foreground">
            {runtime.active_agents.toLocaleString(locale)}
          </span>
          {m.web_routes_agents_working()}
        </span>
      ),
    },
  ];
}

/** Where CompozyOS listens — the local socket and HTTP address, from live runtime facts when available. */
function listenAddresses(envelope: GeneralEnvelope) {
  const runtime = envelope.runtime;
  const live = runtime.available ? runtime : null;
  return {
    socket: live?.socket ?? envelope.config.daemon.socket,
    http:
      live?.http_host && live.http_port
        ? `${live.http_host}:${live.http_port}`
        : `${envelope.config.http.host}:${envelope.config.http.port}`,
  };
}

/**
 * The operator layer: settings-file reload and history, where CompozyOS
 * listens, memory-usage logging, and update internals.
 */
function GeneralAdvancedSection({
  draft,
  envelope,
  onOpenApplyRecords,
  page,
  setDraft,
}: {
  draft: GeneralEnvelope["config"];
  envelope: GeneralEnvelope;
  onOpenApplyRecords: () => void;
  page: GeneralPageModel;
  setDraft: GeneralPageModel["setDraft"];
}) {
  const locale = useLocale();

  const applyRecordCount = page.applyRecords.data?.entries?.length ?? 0;
  const updateRuntime = page.update.data?.runtime;
  const addresses = listenAddresses(envelope);
  return (
    <SettingsAdvancedFold data-testid="settings-page-general-advanced">
      <SettingRow
        data-testid="settings-page-general-reload"
        description={m.web_routes_re_read_the_settings_file_without_restarting_compozyos(
          {},
          { locale }
        )}
        label={m.web_routes_reload_settings_file({}, { locale })}
        control={
          <Button
            data-testid="settings-page-general-reload-button"
            disabled={page.isReloading}
            onClick={page.handleReload}
            size="sm"
            type="button"
            variant="neutral"
          >
            {page.isReloading ? <Spinner className="size-3.5" /> : null}
            {m.web_routes_reload({}, { locale })}
          </Button>
        }
      />
      <SettingActionRow
        data-testid="settings-page-general-apply-records"
        description={
          applyRecordCount > 0
            ? (applyRecordCount === 1
                ? m.web_routes_saved_change_one
                : m.web_routes_saved_change_many)(
                { count: applyRecordCount.toLocaleString(locale) },
                { locale }
              )
            : undefined
        }
        label={m.web_routes_settings_file_changes({}, { locale })}
        onClick={onOpenApplyRecords}
      />
      <SettingRow
        description={m.web_routes_project_settings_can_override_this_file({}, { locale })}
        label={m.web_routes_settings_file({}, { locale })}
        control={<SettingValue mono>{envelope.config_paths?.global_config ?? "—"}</SettingValue>}
      />
      <SettingRow
        data-testid="settings-page-general-socket"
        label={m.web_routes_local_socket({}, { locale })}
        control={<SettingValue mono>{addresses.socket}</SettingValue>}
      />
      <SettingRow
        data-testid="settings-page-general-http-address"
        label={m.web_routes_local_address({}, { locale })}
        control={<SettingValue mono>{addresses.http}</SettingValue>}
      />
      <MemoryReportRow draft={draft} setDraft={setDraft} />
      {updateRuntime ? (
        <SettingRow
          data-testid="settings-page-general-update-detail"
          label={m.web_routes_update_detail({}, { locale })}
          control={
            <SettingValue mono>
              {updateRuntime.latest_version ?? "—"} · {updateRuntime.install_method || "—"}
            </SettingValue>
          }
        />
      ) : null}
    </SettingsAdvancedFold>
  );
}

/** Idle-agent release delay as presets; a value that matches none stays selectable as-is. */
function IdleReleaseSelect({
  disabled,
  onChange,
  value,
  ...association
}: Pick<
  ComponentProps<typeof NativeSelect>,
  "id" | "aria-labelledby" | "aria-describedby" | "aria-invalid"
> & {
  disabled: boolean;
  onChange: (seconds: number) => void;
  value: string;
}) {
  const locale = useLocale();

  const seconds = parseDurationSeconds(value);
  const preset = IDLE_RELEASE_PRESETS.find(option => option.seconds === seconds);
  return (
    <NativeSelect
      {...association}
      aria-label={m.web_routes_pause_idle_agents_after({}, { locale })}
      data-testid="settings-page-general-idle-release-input"
      disabled={disabled}
      onChange={event => {
        const next = event.target.value;
        if (next !== CUSTOM_DURATION) onChange(Number(next));
      }}
      size="sm"
      value={preset ? String(preset.seconds) : CUSTOM_DURATION}
    >
      {IDLE_RELEASE_PRESETS.map(option => (
        <NativeSelectOption key={option.seconds} value={String(option.seconds)}>
          {option.label}
        </NativeSelectOption>
      ))}
      {preset ? null : (
        <NativeSelectOption value={CUSTOM_DURATION}>
          {describeSeconds(seconds, locale)}
        </NativeSelectOption>
      )}
    </NativeSelect>
  );
}

function GeneralApplyRecordsSheet({
  onOpenChange,
  open,
  page,
}: {
  onOpenChange: (open: boolean) => void;
  open: boolean;
  page: GeneralPageModel;
}) {
  const locale = useLocale();

  const error = page.applyRecords.error;
  return (
    <Sheet onOpenChange={onOpenChange} open={open}>
      <SheetContent
        className="w-[min(var(--width-settings-sheet),calc(100vw-var(--spacing-settings-sheet-viewport-gutter)))] sm:max-w-none"
        data-testid="settings-page-general-apply-records-sheet"
        side="right"
      >
        <SheetHeader>
          <SheetTitle>{m.web_routes_settings_file_changes({}, { locale })}</SheetTitle>
        </SheetHeader>
        <div className="min-h-0 flex-1 overflow-y-auto px-4 py-4">
          <SettingsApplyRecordsPanel
            records={page.applyRecords.data?.entries ?? []}
            isLoading={page.applyRecords.isLoading}
            isFetching={page.applyRecords.isFetching}
            error={error instanceof Error ? error : null}
            reloadError={page.reloadError}
            reloadResult={page.reloadResult}
            isReloading={page.isReloading}
            onRefresh={() => void page.applyRecords.refetch()}
            onReload={page.handleReload}
          />
        </div>
      </SheetContent>
    </Sheet>
  );
}

export function GeneralSettingsPage() {
  const locale = useLocale();

  const page = useSettingsGeneralPage();
  const sessionDefaults = useSettingsSessionDefaults();
  useSettingsTopbar();
  const [applyRecordsOpen, setApplyRecordsOpen] = useState(false);
  // One save bar for machine settings (user scope) and the profile's session defaults.
  const save = combineSettingsSaveSources([page, sessionDefaults.persona]);
  const saveBarState = useSettingsSaveBarState({
    isDirty: save.isDirty,
    isInvalid: false,
    isSaving: save.isSaving,
    isConflict: save.isConflict,
    error: save.error,
    warnings: save.warnings,
    lastAppliedLabel: page.lastAppliedLabel,
  });

  if (page.isLoading || sessionDefaults.isLoading) {
    return <SettingsPageState slug="general" state="loading" />;
  }

  const loadError = page.error ?? sessionDefaults.error;
  if (loadError || !page.envelope || !page.draft || sessionDefaults.persona.draft === null) {
    return (
      <SettingsPageState
        error={loadError}
        onRetry={() => {
          page.handleRetry();
          sessionDefaults.retry();
        }}
        slug="general"
        state="error"
      />
    );
  }

  const { envelope, draft, setDraft, restart, update } = page;
  const updateSection = (
    <GeneralUpdateSection
      actions={page.updateActions}
      data={update.data}
      error={update.error}
      isError={update.isError}
      isLoading={update.isLoading}
    />
  );
  // Updates lead the machine settings only when there is something to act on.
  const updatesFirst = generalUpdateNeedsAttention(update);

  return (
    <SettingsPageFrame
      description={m.web_routes_changes_here_apply_to_new_sessions_on_this({}, { locale })}
      meta={generalSettingsMeta(envelope.runtime, locale)}
      restart={restart}
      saveBar={
        <SettingsSaveBar
          slug="general"
          state={saveBarState}
          onSave={save.onSave}
          onReset={save.onReset}
          onReload={save.onReload}
          onReapply={save.onReapply}
        />
      }
      slug="general"
    >
      <SessionDefaultsGroup
        disabled={save.isSaving}
        persona={sessionDefaults.persona}
        runtime={sessionDefaults.runtime}
      />

      {updatesFirst ? updateSection : null}

      <SettingsGroup
        data-testid="settings-page-general-permissions"
        title={m.web_routes_permissions({}, { locale })}
      >
        <SettingsChoiceGroup
          ariaLabel={m.web_routes_permission_mode({}, { locale })}
          data-testid="settings-page-general-permissions-group"
          layout="stack"
          onChange={mode =>
            setDraft(prev => {
              const current = prev ?? draft;
              return { ...current, permissions: { mode } };
            })
          }
          options={PERMISSION_OPTIONS}
          value={draft.permissions.mode}
        />
      </SettingsGroup>

      <SettingsGroup title={m.web_routes_projects({}, { locale })}>
        <WorkspaceManagement />
      </SettingsGroup>

      <ToolApprovalGrantsSection />

      <SettingsGroup title={m.web_routes_sessions({}, { locale })}>
        <SettingRow
          data-testid="settings-page-general-follow-up"
          label={m.web_routes_follow_up_behavior({}, { locale })}
          control={
            <PillGroup
              aria-label={m.web_routes_follow_up_behavior({}, { locale })}
              data-testid="settings-page-general-follow-up-group"
              items={FOLLOW_UP_OPTIONS.map(item => ({ ...item, disabled: page.isSaving }))}
              onChange={mode =>
                setDraft(prev => {
                  const current = prev ?? draft;
                  return { ...current, busy_input: { default_mode: mode } };
                })
              }
              size="sm"
              value={followUpModeFromConfig(draft)}
            />
          }
        />
        <SettingRow
          data-testid="settings-page-general-idle-release"
          description={m.web_routes_your_next_message_resumes_the_paused_agent({}, { locale })}
          help={m.web_routes_pausing_frees_memory_while_the_session_stays_open({}, { locale })}
          label={m.web_routes_pause_idle_agents_after({}, { locale })}
          control={
            <IdleReleaseSelect
              disabled={page.isSaving}
              onChange={value =>
                setDraft(prev => {
                  const current = prev ?? draft;
                  return { ...current, idle_release_after: formatDurationSeconds(value) };
                })
              }
              value={draft.idle_release_after ?? DEFAULT_IDLE_RELEASE_AFTER}
            />
          }
        />
      </SettingsGroup>

      <VoiceDictationSection disabled={page.isSaving} draft={draft} setDraft={setDraft} />

      <TimezoneSection draft={draft} setDraft={setDraft} runtime={envelope.runtime} />

      <RedactionSection draft={draft} setDraft={setDraft} />

      <EditorCommandSection draft={draft} setDraft={setDraft} saveError={page.saveError} />

      {updatesFirst ? null : updateSection}

      <GeneralAdvancedSection
        draft={draft}
        envelope={envelope}
        onOpenApplyRecords={() => setApplyRecordsOpen(true)}
        page={page}
        setDraft={setDraft}
      />

      <GeneralApplyRecordsSheet
        onOpenChange={setApplyRecordsOpen}
        open={applyRecordsOpen}
        page={page}
      />
    </SettingsPageFrame>
  );
}
