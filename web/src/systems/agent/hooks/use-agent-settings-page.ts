import { useLocale } from "@compozy/i18n/react";
import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { useSelector } from "@xstate/store-react";
import { useNavigate } from "@tanstack/react-router";

import { useStoreBinding } from "@/hooks/use-store-binding";

import {
  createAgentSettingsEditorLogic,
  idleAgentSettingsEditor,
  isAgentSettingsEditorDirty,
  shouldAdoptAgentSettingsSource,
  type AgentSettingsEditorState,
} from "../stores/agent-settings-editor-store";
import { validateAgentSettingsDraft, type AgentSettingsDraft } from "../lib/agent-settings-draft";
import {
  isDuplicateDraftStore,
  retainedDraftKey,
  retainedEditorDraft,
} from "../lib/retained-editor-drafts";
import { type RetainedDraftPolicy, useRetainedEditorDraft } from "./use-retained-editor-draft";
import type { AgentSettingsSection } from "../lib/agent-settings-search";
import { useAgent, useUpdateAgent } from "./use-agents";
import { useAgentDeleteFlow } from "./use-agent-delete-flow";
import { useUnsavedGuard } from "./use-unsaved-guard";
import { type RuntimeCatalogProvider, useRuntimeModelCatalog } from "@/systems/model-catalog";
import type { RuntimeModelOption } from "@/systems/runtime";
import { settingsProviderToOption, useSettingsProviders } from "@/systems/settings";
import { useWorkspace, workspaceProviderToOption } from "@/systems/workspace";
import { useAgentWindowScope } from "./use-agent-window-scope";

import { useProfileReadScope } from "@/systems/profiles";

const SETTINGS_DRAFT_POLICY: RetainedDraftPolicy<AgentSettingsEditorState> = {
  isDirty: isAgentSettingsEditorDirty,
  isBusy: context => context.phase === "saving" || context.phase === "reloading",
  idle: idleAgentSettingsEditor,
};

export interface UseAgentSettingsPageOptions {
  name: string;
  section: AgentSettingsSection;
}

export function useAgentSettingsPage({ name, section }: UseAgentSettingsPageOptions) {
  const locale = useLocale();

  const navigate = useNavigate();
  const { destination } = useProfileReadScope();
  // The window's scope: a bound agent window edits that project's (or User's) agent.
  const {
    workspace,
    projectId: runtimeWorkspaceId,
    projectName,
    bindingSearch,
  } = useAgentWindowScope();
  const agentQuery = useAgent(name, workspace);
  const updateAgent = useUpdateAgent();

  const resourceKey = JSON.stringify([destination, runtimeWorkspaceId, name]);
  const draftKey = retainedDraftKey("agent-settings", resourceKey);
  // Edits kept from an editor of this agent that went away unsaved come back as unsaved (#1653);
  // a store replaced under the same key (a reload, following the server) does not resume them.
  const create = (retained?: AgentSettingsEditorState) =>
    createAgentSettingsEditorLogic().createStore({
      resourceKey,
      agent: agentQuery.data,
      retained,
    });
  const resume = () => create(retainedEditorDraft<AgentSettingsEditorState>(draftKey));
  const { replace, store } = useStoreBinding(
    resourceKey,
    resume,
    (previous, previousKey) =>
      previousKey === resourceKey && !isDuplicateDraftStore(previous) ? create() : resume(),
    (current, nextResourceKey) =>
      current.key !== nextResourceKey ||
      shouldAdoptAgentSettingsSource(current.store.getSnapshot().context, agentQuery.data)
  );
  const { forget } = useRetainedEditorDraft(draftKey, store, SETTINGS_DRAFT_POLICY, replace);
  const editor = useSelector(store, snapshot => snapshot.context);

  const {
    draft,
    dirty,
    validation,
    canSave,
    saveBlocked,
    saveBlockedCaption,
    permissionsBlocked,
    error,
  } = describeEditor(editor, locale);

  const guard = useUnsavedGuard({
    dirty,
    entityName: name,
    onDiscard: () => {
      store.trigger.discardRequested();
      forget();
    },
    resourceKey,
    revision: editor,
  });
  const deleteFlow = useAgentDeleteFlow({
    agent: agentQuery.data,
    workspaceId: runtimeWorkspaceId,
  });

  const { providerOptions, providersLoading } = useAgentSettingsProviders(
    agentQuery.data?.origin,
    runtimeWorkspaceId
  );

  const catalogProviders: RuntimeCatalogProvider[] = providerOptions.map(option => ({
    id: option.id,
    needsAuth: option.needs_auth,
  }));
  const catalog = useRuntimeModelCatalog(catalogProviders, { enabled: Boolean(agentQuery.data) });

  return {
    destination,
    runtimeWorkspaceId,
    agent: agentQuery.data,
    agentLoading: agentQuery.isLoading,
    agentError: (agentQuery.error as Error | null) ?? null,
    draft,
    setDraft: (next: AgentSettingsDraft) => store.trigger.draftReplaced({ draft: next }),
    patchDraft: (patch: Partial<AgentSettingsDraft>) => store.trigger.draftPatched({ patch }),
    dirty,
    validation,
    canSave,
    saveBlocked,
    saveBlockedCaption,
    permissionsBlocked,
    onOpenPermissions: () =>
      void navigate({
        to: "/agents/$name/$page",
        params: { name, page: "permissions" },
        search: bindingSearch,
      }),
    section,
    setSection: (next: AgentSettingsSection) => {
      void navigate({
        to: "/agents/$name/settings",
        params: { name },
        search: { section: next, ...bindingSearch },
        replace: true,
      });
    },
    onSave: () =>
      store.trigger.saveRequested({
        locale,
        name,
        save: input => updateAgent.mutateAsync({ ...input, profile: destination }),
        workspaceId: runtimeWorkspaceId,
      }),
    onDiscard: () => store.trigger.discardRequested(),
    onReloadAndRetry: () =>
      store.trigger.reloadRequested({
        locale,
        reload: async () => (await agentQuery.refetch()).data,
      }),
    onBackToDetail: () =>
      void navigate({ to: "/agents/$name", params: { name }, search: bindingSearch }),
    onOpenProviderSettings: () => void navigate({ to: "/settings/providers" }),
    phase: editor.phase,
    error,
    providerOptions,
    providersLoading,
    runtimeModels: catalog.models as RuntimeModelOption[],
    modelCatalogLoading: catalog.loading,
    modelCatalogRefreshing: catalog.refreshing,
    modelCatalogError: catalog.error,
    onRefreshCatalog: catalog.refresh,
    workspaceName: projectName,
    deleteFlow,
    unsavedGuardDialog: guard.confirmDialog,
  };
}

function useAgentSettingsProviders(origin: string | undefined, runtimeWorkspaceId: string | null) {
  const settingsProviders = useSettingsProviders();
  const workspaceDetail = useWorkspace(runtimeWorkspaceId ?? "", {
    enabled: runtimeWorkspaceId !== null,
  });
  const useWorkspaceProviders = origin === "workspace";
  const globalProviders = settingsProviders.data?.providers.map(settingsProviderToOption) ?? [];
  const workspaceProviders = (workspaceDetail.data?.providers ?? []).map(workspaceProviderToOption);
  const providerOptions = useWorkspaceProviders ? workspaceProviders : globalProviders;
  const providersLoading = useWorkspaceProviders
    ? runtimeWorkspaceId !== null && workspaceDetail.isLoading
    : settingsProviders.isLoading;

  return { providerOptions, providersLoading };
}

function describeEditor(editor: AgentSettingsEditorState, locale: Locale = getLocale()) {
  const draft = editor.draft;
  const dirty = isAgentSettingsEditorDirty(editor);
  const validation = draft ? validateAgentSettingsDraft(draft, locale) : null;
  const canSave = Boolean(validation?.canSave);
  const mutationDenied = editor.phase === "denied";
  const error = "error" in editor ? editor.error : null;
  const saveBlocked = dirty && (!canSave || mutationDenied);
  const fieldErrorCount = validation ? Object.values(validation.fields).filter(Boolean).length : 0;
  // The level picker lives only on the Permissions page, so name it instead of a bare count.
  const permissionsBlocked = saveBlocked && Boolean(validation?.fields.permissions);
  const saveBlockedCaption = mutationDenied
    ? m.agent_editing_is_not_permitted_for_this_agent({}, { locale })
    : permissionsBlocked
      ? m.agent_pick_a_permission_level_on_the_permissions_page({}, { locale })
      : saveBlocked && fieldErrorCount > 0
        ? (fieldErrorCount === 1 ? m.agent_fix_fields_one : m.agent_fix_fields_many)(
            {
              count: fieldErrorCount.toLocaleString(locale),
            },
            { locale }
          )
        : undefined;
  return {
    draft,
    dirty,
    validation,
    canSave,
    saveBlocked,
    saveBlockedCaption,
    permissionsBlocked,
    error,
  };
}
