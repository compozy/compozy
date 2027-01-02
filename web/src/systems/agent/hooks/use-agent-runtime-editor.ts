import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { useNavigate } from "@tanstack/react-router";

import type { AgentSettingsFallbackRoute } from "../lib/agent-settings-draft";
import type { AgentPayload } from "../types";
import { describeError, useAgentRuntimeSave } from "./use-agent-runtime-save";
import { useAgentWindowScope } from "./use-agent-window-scope";
import { type RuntimeCatalogProvider, useRuntimeModelCatalog } from "@/systems/model-catalog";
import { type RuntimeSpeed } from "@/lib/api-contract";
import type {
  RuntimeModelOption,
  RuntimeProviderOption,
  RuntimeSelectorValue,
} from "@/systems/runtime";
import { settingsProviderToOption, useSettingsProviders } from "@/systems/settings";
import { useWorkspace, workspaceProviderToOption } from "@/systems/workspace";

export interface UseAgentRuntimeEditorOptions {
  agent: AgentPayload | undefined;
}

export interface UseAgentRuntimeEditorResult {
  value: RuntimeSelectorValue;
  speed: RuntimeSpeed;
  /** The agent sets its own provider, model, Reasoning, Fast or options instead of the default. */
  overridden: boolean;
  onChange: (next: RuntimeSelectorValue, normalizedSpeed?: RuntimeSpeed) => void;
  onSpeedChange: (next: RuntimeSpeed) => void;
  /** Drops the agent's own runtime so it follows the default again. */
  onUseDefault: () => void;
  /** The ordered models for the time when the agent's model is at its limit. */
  reserve: {
    routes: AgentSettingsFallbackRoute[];
    /** The configuration file sets the list, so this page cannot change it. */
    fixedByConfig: boolean;
    onChange: (routes: AgentSettingsFallbackRoute[]) => void;
  };
  providerOptions: RuntimeProviderOption[];
  providersLoading: boolean;
  providerSourceError: string | null;
  onRetryProviderSource: () => void;
  runtimeModels: RuntimeModelOption[];
  modelCatalogLoading: boolean;
  modelCatalogRefreshing: boolean;
  modelCatalogError: string | null;
  onRefreshCatalog: () => void;
  onOpenProviderSettings: () => void;
  /** A return to the default or a conflict reread is running or failed; picks wait for it. */
  isPending: boolean;
  error: string | null;
  conflictMessage: string | null;
  /** Retries a failed conflict reread; null when nothing needs it. */
  onReload: (() => void) | null;
  onDismissError: () => void;
}

function useAgentRuntimeProviders(agent: AgentPayload | undefined, workspaceId: string | null) {
  const locale = useLocale();

  const settingsProviders = useSettingsProviders();
  const workspaceDetail = useWorkspace(workspaceId ?? "", {
    enabled: workspaceId !== null,
  });
  const useWorkspaceProviders = agent?.origin === "workspace";
  const globalProviders = settingsProviders.data?.providers.map(settingsProviderToOption) ?? [];
  const workspaceProviders = (workspaceDetail.data?.providers ?? []).map(workspaceProviderToOption);
  const providerOptions = useWorkspaceProviders ? workspaceProviders : globalProviders;
  const providersLoading = useWorkspaceProviders
    ? workspaceId !== null && workspaceDetail.isLoading
    : settingsProviders.isLoading;
  const providerSourceError = useWorkspaceProviders
    ? workspaceDetail.error
      ? describeError(
          m.agent_couldnt_load_workspace_providers({}, { locale }),
          workspaceDetail.error
        )
      : null
    : settingsProviders.error
      ? describeError(m.agent_couldnt_load_providers({}, { locale }), settingsProviders.error)
      : null;

  return {
    providerOptions,
    providersLoading,
    providerSourceError,
    onRetryProviderSource: () => {
      if (useWorkspaceProviders) {
        void workspaceDetail.refetch();
        return;
      }
      void settingsProviders.refetch();
    },
  };
}

/** Immediate Provider · Model · Reasoning editing for the agent's Model row. */
export function useAgentRuntimeEditor({
  agent,
}: UseAgentRuntimeEditorOptions): UseAgentRuntimeEditorResult {
  const navigate = useNavigate();
  const { projectId } = useAgentWindowScope();
  const runtime = useAgentRuntimeSave(agent);
  const providers = useAgentRuntimeProviders(agent, projectId);
  const catalogProviders: RuntimeCatalogProvider[] = providers.providerOptions.map(option => ({
    id: option.id,
    needsAuth: option.needs_auth,
  }));
  const catalog = useRuntimeModelCatalog(catalogProviders, { enabled: Boolean(agent) });

  return {
    ...runtime,
    ...providers,
    runtimeModels: catalog.models as RuntimeModelOption[],
    modelCatalogLoading: catalog.loading,
    modelCatalogRefreshing: catalog.refreshing,
    modelCatalogError: catalog.error,
    onRefreshCatalog: () => {
      void catalog.refresh();
    },
    onOpenProviderSettings: () => {
      void navigate({ to: "/settings/providers" });
    },
  };
}
