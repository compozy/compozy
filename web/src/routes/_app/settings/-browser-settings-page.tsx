import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/web_routes";
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from "@tanstack/react-query";
import { Button, Empty, ListingRowSkeleton, Switch, Pill, Progress, Spinner } from "@compozy/ui";
import {
  AppWindow,
  CircleCheck,
  Cpu,
  Download,
  FolderOpen,
  RefreshCw,
  TriangleAlert,
  Users,
} from "@compozy/ui/icons";
import type { OperationResponse } from "@/lib/api-contract";
import { isAutoComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useProfileReadScope } from "@/systems/profiles";
import {
  SettingRow,
  SettingsGroup,
  SettingsPageFrame,
  SettingsPageState,
  SettingsSaveBar,
  useSettingsTopbar,
} from "@/systems/settings";
import { BrowserSettingLabel } from "./-browser-setting-label";
import {
  browserSettingsApi,
  BrowserSettingsError,
  type BrowserSettingsApi,
  type BrowserScope,
} from "./-browser-settings-api";
import { BrowserPreferences, JournalPreferences } from "./-browser-preferences";
import { useBrowserPreferences } from "./-browser/hooks/use-browser-preferences";
import { BrowserProfiles } from "./-browser-profiles";
import { BrowserOriginPolicies } from "./-browser-origin-policies";

export function BrowserSettingsPage() {
  const locale = useLocale();

  useSettingsTopbar();
  const computerId = useCurrentComputerId();
  const { destination } = useProfileReadScope();
  if (isAutoComputerId(computerId))
    return (
      <SettingsPageFrame slug="browser">
        <Empty
          icon={AppWindow}
          title={m.web_routes_select_a_computer_to_manage_browser_label({}, { locale })}
        />
      </SettingsPageFrame>
    );
  const scope = { computerId, profile: destination };
  return <BrowserSettingsContent key={JSON.stringify(scope)} scope={scope} />;
}

function BrowserSettingsContent({ scope }: { scope: BrowserScope }) {
  const locale = useLocale();

  const api = browserSettingsApi(scope, locale);
  const preferences = useBrowserPreferences(scope.computerId);
  const profiles = useQuery(api.profiles);
  const policy = useQuery(api.policies);
  const denied = [profiles.error, policy.error, preferences.query.error].some(
    error => error instanceof BrowserSettingsError && error.status === 403
  );
  if (policy.isPending || (profiles.isPending && preferences.query.isPending))
    return <SettingsPageState state="loading" slug="browser" />;
  return (
    <SettingsPageFrame
      slug="browser"
      description={
        denied
          ? m.web_routes_only_operators_can_change_browser_settings({}, { locale })
          : m.web_routes_manage_browser_for_workspace({ profile: scope.profile }, { locale })
      }
      saveBar={!denied && <SettingsSaveBar slug="browser" {...preferences.saveBar} />}
    >
      {!denied &&
        (preferences.fields ? (
          <BrowserPreferences {...preferences.fields} />
        ) : (
          <SettingRow
            label={m.web_routes_browser_preferences({}, { locale })}
            description={
              preferences.query.isPending
                ? m.web_routes_loading_preferences({}, { locale })
                : m.web_routes_this_computer_did_not_provide_browser_preferences({}, { locale })
            }
            error={preferences.query.error?.message}
            control={
              <div>
                <Button
                  size="sm"
                  disabled={preferences.query.isFetching}
                  onClick={() => void preferences.query.refetch()}
                >
                  {m.web_routes_retry({}, { locale })}
                </Button>
              </div>
            }
          />
        ))}
      <ProfileSettings
        api={api}
        scope={scope}
        profiles={profiles}
        preferences={preferences}
        denied={denied}
      />
      {!denied && <BrowserOriginPolicies policies={policy} api={api} scope={scope} />}
      {!denied && preferences.fields && <JournalPreferences {...preferences.fields} />}
      <BrowserEngine api={api} viewer={denied} />
    </SettingsPageFrame>
  );
}

function BrowserEngine({ api, viewer }: { api: BrowserSettingsApi; viewer: boolean }) {
  const locale = useLocale();

  const client = useQueryClient();
  const install = useMutation({
    mutationFn: () => api.install(),
    onSuccess: result => {
      client.setQueryData(api.engine.queryKey, result);
    },
    onSettled: () => client.invalidateQueries({ queryKey: api.engine.queryKey }),
  });
  const query = useQuery({
    ...api.engine,
    refetchInterval: query =>
      install.isPending || query.state.data?.engine.state === "installing" ? 1500 : false,
  });
  const engine = query.data?.engine;
  const installing = install.isPending || engine?.state === "installing";
  const status = engineStatus(installing, query.isPending, engine);
  return (
    <SettingsGroup
      title={
        <BrowserSettingLabel icon={Cpu}>{m.web_routes_engine({}, { locale })}</BrowserSettingLabel>
      }
      action={<EngineBadge status={status} />}
    >
      <SettingRow
        label={
          <BrowserSettingLabel icon={AppWindow}>
            {/* i18n-keep: Chromium is the browser engine name. */ "Chromium"}
          </BrowserSettingLabel>
        }
        description={
          engine?.version
            ? m.web_routes_pinned_version_version({ version: engine.version }, { locale })
            : undefined
        }
        error={install.error?.message ?? query.error?.message}
        control={
          !viewer && (
            <div>
              <EngineAction
                status={status}
                checkOnly={query.isError || installing}
                fetching={query.isFetching}
                onCheck={() => void query.refetch()}
                onInstall={() => install.mutate()}
              />
            </div>
          )
        }
      />
      {installing && <EngineProgress engine={engine} />}
      <EngineSetup engine={engine} error={install.error} />
      <SettingRow
        label={
          <BrowserSettingLabel icon={FolderOpen}>
            {m.web_routes_executable_path({}, { locale })}
          </BrowserSettingLabel>
        }
        description={m.web_routes_compozyos_controls_this_path_for_every_workspace({}, { locale })}
        control={
          <code className="text-meta wrap-anywhere">
            {engine?.executable_path || m.web_routes_managed_by_compozyos({}, { locale })}
          </code>
        }
      />
    </SettingsGroup>
  );
}

type Engine = OperationResponse<"browserStatus", 200>["engine"];

function engineStatus(
  installing: boolean,
  checking: boolean,
  engine: Engine | undefined
): "Installing" | "Checking" | "Installed" | "Setup required" {
  if (installing) return "Installing";
  if (checking) return "Checking";
  return engine?.state === "installed" ? "Installed" : "Setup required";
}

type EngineStatus = ReturnType<typeof engineStatus>;

function EngineBadge({ status }: { status: EngineStatus }) {
  const locale = useLocale();

  const pending = status === "Installing" || status === "Checking";
  const ready = status === "Installed";
  return (
    <Pill size="xs" tone={pending || ready ? "neutral" : "warning"}>
      {pending ? (
        <Spinner className="size-3" />
      ) : ready ? (
        <CircleCheck aria-hidden className="size-3" />
      ) : (
        <TriangleAlert aria-hidden className="size-3" />
      )}
      {
        {
          Installing: m.web_routes_installing({}, { locale }),
          Checking: m.web_routes_checking({}, { locale }),
          Installed: m.web_routes_installed({}, { locale }),
          "Setup required": m.web_routes_setup_required({}, { locale }),
        }[status]
      }
    </Pill>
  );
}

function EngineAction({
  status,
  checkOnly,
  fetching,
  onCheck,
  onInstall,
}: {
  status: EngineStatus;
  checkOnly: boolean;
  fetching: boolean;
  onCheck: () => void;
  onInstall: () => void;
}) {
  const locale = useLocale();

  if (checkOnly) {
    return (
      <Button variant="secondary" size="sm" disabled={fetching} onClick={onCheck}>
        <RefreshCw /> {m.web_routes_check_status_label({}, { locale })}
      </Button>
    );
  }
  const ready = status === "Installed";
  return (
    <Button variant="secondary" size="sm" disabled={status === "Checking"} onClick={onInstall}>
      {ready ? <RefreshCw /> : <Download />}
      {ready
        ? m.web_routes_verify_installation({}, { locale })
        : m.web_routes_install({}, { locale })}
    </Button>
  );
}

function EngineProgress({ engine }: { engine: Engine | undefined }) {
  const locale = useLocale();

  const progress =
    engine && engine.bytes_total > 0
      ? Math.min(100, (100 * engine.bytes_downloaded) / engine.bytes_total)
      : null;
  return (
    <div className="px-4 pb-3">
      <Progress aria-label={m.web_routes_installing_chromium({}, { locale })} value={progress} />
    </div>
  );
}

function EngineSetup({ engine, error }: { engine: Engine | undefined; error: Error | null }) {
  const locale = useLocale();

  const setup =
    error instanceof BrowserSettingsError && error.code === "browser_host_setup_required";
  if (!setup && !engine?.remediation_command && engine?.state !== "failed") return null;
  return (
    <p className="px-4 pb-3 text-form-hint text-muted-foreground">
      {m.web_routes_on_the_computer_that_runs_compozyos_run({}, { locale })}{" "}
      <code>{engine?.remediation_command || "compozy browser setup"}</code>.
    </p>
  );
}

function ProfileSettings({
  api,
  scope,
  profiles,
  preferences,
  denied,
}: {
  api: BrowserSettingsApi;
  scope: BrowserScope;
  profiles: UseQueryResult<OperationResponse<"browserProfiles", 200>>;
  preferences: ReturnType<typeof useBrowserPreferences>;
  denied: boolean;
}) {
  const locale = useLocale();

  if (profiles.isPending || profiles.isError) {
    return (
      <SettingsGroup
        title={
          <BrowserSettingLabel icon={Users}>
            {m.web_routes_profiles_and_sign_ins({}, { locale })}
          </BrowserSettingLabel>
        }
      >
        {profiles.isError ? (
          <SettingRow
            label={m.web_routes_profiles_could_not_load({}, { locale })}
            error={profiles.error.message}
            control={
              <Button size="sm" onClick={() => void profiles.refetch()}>
                {m.web_routes_retry({}, { locale })}
              </Button>
            }
          />
        ) : (
          <ListingRowSkeleton count={3} />
        )}
      </SettingsGroup>
    );
  }
  return (
    <BrowserProfiles
      api={api}
      scope={scope}
      profiles={profiles.data.profiles}
      viewer={denied}
      importDisabled={preferences.cookieImportEnabled === false}
      cookiePreference={
        !denied &&
        preferences.fields && (
          <SettingRow
            label={m.web_routes_enable_cookie_import({}, { locale })}
            control={
              <Switch
                disabled={preferences.fields.disabled}
                checked={preferences.fields.value.cookie_import_enabled}
                onCheckedChange={cookie_import_enabled =>
                  preferences.fields?.update({ cookie_import_enabled })
                }
              />
            }
          />
        )
      }
    />
  );
}
