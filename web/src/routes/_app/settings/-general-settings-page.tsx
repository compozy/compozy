import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { inlineMessage } from "@/lib/inline-message";
import { isSingular } from "@/lib/plural";
import { WorkspaceManagement } from "@/systems/workspace";
import { agentPermissionLevels } from "@/systems/agent";

import { RestartReportSection } from "@/systems/settings/components/restart-report-section";
import { useSettingsGeneralPage } from "@/systems/settings/hooks/use-settings-general-page";
import {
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
import type { RestartReportTarget } from "@/systems/settings/lib/restart-notice-target";
import { DEFAULT_SESSION_BUSY_INPUT_MODE, type SessionBusyInputMode } from "@/systems/session";
import { ToolApprovalGrantsSection } from "@/systems/tool-approvals";
import {
  Button,
  PillGroup,
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
  Spinner,
  type PillGroupItem,
} from "@compozy/ui";

import {
  ComputerBehaviorRows,
  EditorCommandSection,
  MemoryReportRow,
  RedactionSection,
  TimezoneSection,
} from "./-general-daemon-sections";
import { ProjectApprovals } from "./-project-approvals";
import { SessionDefaultsGroup } from "./-general-session-defaults";
import { generalUpdateNeedsAttention } from "./-general-update-attention";
import { GeneralUpdateSection } from "./-general-update-section";
import { IdleReleaseSelect } from "./-idle-release-select";
import { VoiceDictationSection } from "./-general-voice-section";

const permissionOptions = (locale: Locale) =>
  agentPermissionLevels(locale).map(level => ({
    value: level.value,
    name: level.label,
    description: level.description,
    icon: level.icon,
  }));

/**
 * Follow-up behavior mirrors `session.busy_input.default_mode` — daemon-owned,
 * so the composer, the CLI, and native tools resolve the same default (ADR-002).
 */
const FOLLOW_UP_OPTIONS = (locale: Locale): ReadonlyArray<PillGroupItem<SessionBusyInputMode>> => [
  {
    value: "steer",
    get label() {
      return m.web_routes_steer_immediately({}, { locale });
    },
    testId: "settings-page-general-follow-up-steer",
  },
  {
    value: "queue",
    get label() {
      return m.web_routes_queue_until_the_turn_ends({}, { locale });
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

function formatDurationSeconds(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) return "0s";
  return `${Math.floor(seconds)}s`;
}

type GeneralPageModel = ReturnType<typeof useSettingsGeneralPage>;
type GeneralEnvelope = NonNullable<GeneralPageModel["envelope"]>;
type GeneralRuntime = GeneralEnvelope["runtime"];

/** The frame's meta strip: live session/agent counts, or the one fact that the runtime is unreachable. */
function generalSettingsMeta(runtime: GeneralRuntime, locale: Locale) {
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
            <span className="font-medium text-muted-foreground">
              {runtime.active_sessions.toLocaleString(locale)}
            </span>
          )}
        </span>
      ),
    },
    {
      key: "agents",
      content: (
        <span>
          {inlineMessage(
            count =>
              isSingular(runtime.active_agents, locale)
                ? m.web_routes_agents_working_one({ count }, { locale })
                : m.web_routes_agents_working_other({ count }, { locale }),
            <span className="font-medium text-muted-foreground">
              {runtime.active_agents.toLocaleString(locale)}
            </span>
          )}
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
      <ComputerBehaviorRows draft={draft} setDraft={setDraft} />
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

export interface GeneralSettingsPageProps {
  /** The restart that a notice opened the page on. */
  restartTarget?: RestartReportTarget;
}

export function GeneralSettingsPage({ restartTarget }: GeneralSettingsPageProps) {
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
    <>
      <GeneralUpdateSection
        actions={page.updateActions}
        data={update.data}
        error={update.error}
        isError={update.isError}
        isLoading={update.isLoading}
      />
      <RestartReportSection target={restartTarget} />
    </>
  );
  // Updates lead the machine settings only when there is something to act on.
  const updatesFirst = generalUpdateNeedsAttention(update, locale);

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
      <ProjectApprovals />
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
          options={permissionOptions(locale)}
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
              items={FOLLOW_UP_OPTIONS(locale).map(item => ({ ...item, disabled: page.isSaving }))}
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
