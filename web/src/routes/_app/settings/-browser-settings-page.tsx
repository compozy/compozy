import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  Button,
  Empty,
  ListingRowSkeleton,
  Switch,
  Select,
  SelectTrigger,
  SelectValue,
  SelectContent,
  SelectItem,
  Pill,
  Progress,
  Spinner,
} from "@compozy/ui";
import {
  AppWindow,
  CircleCheck,
  Cpu,
  Download,
  FolderOpen,
  RefreshCw,
  TriangleAlert,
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
import { useActiveWorkspace } from "@/systems/workspace";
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
  useSettingsTopbar();
  const computerId = useCurrentComputerId();
  const workspace = useActiveWorkspace();
  const { destination } = useProfileReadScope();
  const [choice, setChoice] = useState("");
  if (isAutoComputerId(computerId))
    return (
      <SettingsPageFrame slug="browser">
        <Empty icon={AppWindow} title="Select a computer to manage Browser" />
      </SettingsPageFrame>
    );
  if (workspace.isError)
    return (
      <SettingsPageState
        state="error"
        slug="browser"
        error={workspace.error}
        onRetry={() => void workspace.refetch()}
      />
    );
  if (workspace.pending) return <SettingsPageState state="loading" slug="browser" />;
  const all = workspace.dataScope?.kind === "all";
  const project = all
    ? workspace.workspaces.find(item => item.id === choice)
    : workspace.activeWorkspace;
  const scope = { computerId, profile: destination, workspaceId: project?.id ?? "@user" };
  const label = project?.name ?? "User";
  return (
    <BrowserSettingsContent
      key={JSON.stringify(scope)}
      scope={scope}
      workspaceName={label}
      workspacePicker={
        all && (
          <SettingRow
            label="Workspace"
            control={
              <Select
                value={scope.workspaceId}
                onValueChange={next => next !== null && setChoice(next)}
              >
                <SelectTrigger aria-label="Workspace">
                  <SelectValue>
                    {workspace.workspaces.find(item => item.id === scope.workspaceId)?.name ??
                      "User"}
                  </SelectValue>
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="@user">User</SelectItem>
                  {workspace.workspaces.map(item => (
                    <SelectItem key={item.id} value={item.id}>
                      {item.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            }
          />
        )
      }
    />
  );
}

function BrowserSettingsContent({
  scope,
  workspaceName,
  workspacePicker,
}: {
  scope: BrowserScope;
  workspaceName: string;
  workspacePicker: React.ReactNode;
}) {
  const api = browserSettingsApi(scope);
  const preferences = useBrowserPreferences(scope.computerId);
  const profiles = useSettingsProfiles(api);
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
          ? "Only operators can change browser settings."
          : "Manage Browser for " + workspaceName + "."
      }
      saveBar={!denied && <SettingsSaveBar slug="browser" {...preferences.saveBar} />}
    >
      {workspacePicker}
      {!denied &&
        (preferences.fields ? (
          <BrowserPreferences {...preferences.fields} />
        ) : (
          <SettingRow
            label="Browser preferences"
            description={
              preferences.query.isPending
                ? "Loading preferences…"
                : "This computer did not provide browser preferences."
            }
            error={preferences.query.error?.message}
            control={
              <div>
                <Button
                  size="sm"
                  disabled={preferences.query.isFetching}
                  onClick={() => void preferences.query.refetch()}
                >
                  Retry
                </Button>
              </div>
            }
          />
        ))}
      <ProfileSettings
        api={api}
        scope={scope}
        workspaceName={workspaceName}
        profiles={profiles}
        preferences={preferences}
        denied={denied}
      />{" "}
      {!denied && (
        <BrowserOriginPolicies
          policies={policy}
          api={api}
          scope={scope}
          workspaceName={workspaceName}
        />
      )}
      {!denied && preferences.fields && <JournalPreferences {...preferences.fields} />}
      <BrowserEngine api={api} viewer={denied} />
    </SettingsPageFrame>
  );
}

function BrowserEngine({ api, viewer }: { api: BrowserSettingsApi; viewer: boolean }) {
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
      title={<BrowserSettingLabel icon={Cpu}>Engine</BrowserSettingLabel>}
      action={<EngineBadge status={status} />}
    >
      <SettingRow
        label={<BrowserSettingLabel icon={AppWindow}>Chromium</BrowserSettingLabel>}
        description={engine?.version ? "Pinned version " + engine.version : undefined}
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
        label={<BrowserSettingLabel icon={FolderOpen}>Executable path</BrowserSettingLabel>}
        description="CompozyOS controls this path for every workspace."
        control={
          <code className="text-meta wrap-anywhere">
            {engine?.executable_path || "Managed by CompozyOS"}
          </code>
        }
      />
    </SettingsGroup>
  );
}

type Engine = OperationResponse<"browserStatus", 200>["engine"];

function engineStatus(installing: boolean, checking: boolean, engine: Engine | undefined) {
  if (installing) return "Installing";
  if (checking) return "Checking";
  return engine?.state === "installed" ? "Installed" : "Setup required";
}

type EngineStatus = ReturnType<typeof engineStatus>;

function EngineBadge({ status }: { status: EngineStatus }) {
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
      {status}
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
  if (checkOnly) {
    return (
      <Button variant="secondary" size="sm" disabled={fetching} onClick={onCheck}>
        <RefreshCw /> Check status
      </Button>
    );
  }
  const ready = status === "Installed";
  return (
    <Button variant="secondary" size="sm" disabled={status === "Checking"} onClick={onInstall}>
      {ready ? <RefreshCw /> : <Download />}
      {ready ? "Verify installation" : "Install"}
    </Button>
  );
}

function EngineProgress({ engine }: { engine: Engine | undefined }) {
  const progress =
    engine && engine.bytes_total > 0
      ? Math.min(100, (100 * engine.bytes_downloaded) / engine.bytes_total)
      : null;
  return (
    <div className="px-4 pb-3">
      <Progress aria-label="Installing Chromium" value={progress} />
    </div>
  );
}

function EngineSetup({ engine, error }: { engine: Engine | undefined; error: Error | null }) {
  const setup =
    error instanceof BrowserSettingsError && error.code === "browser_host_setup_required";
  if (!setup && !engine?.remediation_command && engine?.state !== "failed") return null;
  return (
    <p className="px-4 pb-3 text-form-hint text-muted-foreground">
      On the computer that runs CompozyOS, run{" "}
      <code>{engine?.remediation_command || "compozy browser setup"}</code>.
    </p>
  );
}

function ProfileSettings({
  api,
  scope,
  workspaceName,
  profiles,
  preferences,
  denied,
}: {
  api: BrowserSettingsApi;
  scope: BrowserScope;
  workspaceName: string;
  profiles: ReturnType<typeof useSettingsProfiles>;
  preferences: ReturnType<typeof useBrowserPreferences>;
  denied: boolean;
}) {
  return (
    <>
      {" "}
      {profiles.isPending ? (
        <ListingRowSkeleton count={3} />
      ) : profiles.isError ? (
        <SettingRow
          label="Browser profiles"
          error={profiles.error.message}
          control={
            <div>
              <Button size="sm" onClick={() => void profiles.refetch()}>
                Retry
              </Button>
            </div>
          }
        />
      ) : (
        <BrowserProfiles
          api={api}
          scope={scope}
          workspaceName={workspaceName}
          profiles={profiles.data.profiles}
          viewer={denied}
          importDisabled={preferences.cookieImportEnabled === false}
          cookiePreference={
            !denied &&
            preferences.fields && (
              <SettingRow
                label="Enable cookie import"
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
      )}
    </>
  );
}

function useSettingsProfiles(api: BrowserSettingsApi) {
  return useQuery(api.profiles);
}
