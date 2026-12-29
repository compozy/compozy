import { AlwaysOnSettings } from "@/systems/settings/components/always-on-settings";
import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import {
  Alert,
  AlertDescription,
  Button,
  NativeSelect,
  NativeSelectOption,
  Switch,
} from "@compozy/ui";

import {
  AttentionSystemStateChip,
  SettingsGroup,
  SettingsPageFrame,
  SettingsPageState,
  SettingRow,
  attentionSystemStateNote,
  useSettingsAttentionPage,
  useSettingsTopbar,
} from "@/systems/settings";
import { useActiveWorkspace } from "@/systems/workspace";

function MutedWorkspaces({
  page,
  workspaces,
}: {
  page: ReturnType<typeof useSettingsAttentionPage>;
  workspaces: ReadonlyArray<{ id: string; name: string }>;
}) {
  const locale = useLocale();

  const muted = page.config?.muted_workspaces ?? [];
  const mutedIds = new Set(muted);
  const available = workspaces.filter(workspace => !mutedIds.has(workspace.id));
  return (
    <SettingsGroup title={m.web_routes_muted_projects({}, { locale })}>
      <SettingRow
        label={m.web_routes_mute_a_project({}, { locale })}
        description={m.web_routes_you_wont_be_alerted_they_still_appear_in({}, { locale })}
        control={
          <NativeSelect
            aria-label={m.web_routes_mute_a_project({}, { locale })}
            data-testid="settings-attention-mute-picker"
            size="sm"
            value=""
            disabled={page.isSaving || available.length === 0}
            onChange={event => page.muteWorkspace(event.target.value)}
          >
            <NativeSelectOption value="">
              {m.web_routes_choose_a_project({}, { locale })}
            </NativeSelectOption>
            {available.map(workspace => (
              <NativeSelectOption key={workspace.id} value={workspace.id}>
                {workspace.name}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        }
      />
      {muted.length === 0 ? (
        <p className="px-4 py-3 text-form-label text-subtle">
          {m.web_routes_no_muted_projects({}, { locale })}
        </p>
      ) : (
        muted.map(workspaceId => (
          <SettingRow
            key={workspaceId}
            label={workspaces.find(entry => entry.id === workspaceId)?.name ?? workspaceId}
            control={
              <Button
                variant="ghost"
                size="sm"
                disabled={page.isSaving}
                data-testid={`settings-attention-unmute-${workspaceId}`}
                onClick={() => page.unmuteWorkspace(workspaceId)}
              >
                {m.web_routes_unmute({}, { locale })}
              </Button>
            }
          />
        ))
      )}
    </SettingsGroup>
  );
}

export function AttentionSettingsPage() {
  const locale = useLocale();

  const page = useSettingsAttentionPage();
  useSettingsTopbar();
  const { workspaces } = useActiveWorkspace();

  if (page.isLoading) {
    return <SettingsPageState slug="attention" state="loading" />;
  }

  if (page.error || page.config === null) {
    return (
      <SettingsPageState
        error={page.error}
        onRetry={page.handleRetry}
        slug="attention"
        state="error"
      />
    );
  }

  return (
    <SettingsPageFrame
      description={m.web_routes_changes_apply_immediately({}, { locale })}
      restart={page.restart}
      slug="attention"
    >
      {page.saveError ? (
        <Alert data-testid="settings-attention-save-error" role="alert" variant="destructive">
          <AlertDescription>{page.saveError}</AlertDescription>
        </Alert>
      ) : null}
      <SettingsGroup title={m.web_routes_delivery({}, { locale })}>
        <SettingRow
          label={m.web_routes_pop_up_alerts({}, { locale })}
          control={
            <Switch
              checked={page.config.toasts}
              disabled={page.isSaving}
              aria-label={m.web_routes_pop_up_alerts({}, { locale })}
              data-testid="settings-attention-toasts"
              onCheckedChange={page.setToasts}
            />
          }
        />
        <SettingRow
          label={m.web_routes_sound({}, { locale })}
          control={
            <Switch
              checked={page.config.sound}
              disabled={page.isSaving}
              aria-label={m.web_routes_sound({}, { locale })}
              data-testid="settings-attention-sound"
              onCheckedChange={page.setSound}
            />
          }
        />
        <SettingRow
          label={m.web_routes_system_notifications({}, { locale })}
          description={attentionSystemStateNote(page.systemState, locale)}
          control={
            <span className="flex items-center gap-2">
              <AttentionSystemStateChip state={page.systemState} />
              <Switch
                checked={page.config.system && page.systemState === "granted"}
                disabled={page.isSaving || page.systemState === "unsupported"}
                aria-label={m.web_routes_system_notifications({}, { locale })}
                data-testid="settings-attention-system"
                onCheckedChange={page.setSystem}
              />
            </span>
          }
        />
      </SettingsGroup>
      <MutedWorkspaces page={page} workspaces={workspaces} />
      <AlwaysOnSettings panel="notifications" />
    </SettingsPageFrame>
  );
}
