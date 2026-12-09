import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { use, useEffect, useRef } from "react";
import { useSelector } from "@xstate/store-react";
import { toast } from "@compozy/ui";

import { isReasoningEffort, type RuntimeSpeed } from "@/lib/api-contract";

import type { SessionPromptRuntimeSnapshot } from "../contexts/session-prompt-runtime-context-value";
import {
  SessionPromptRuntimeCapabilitiesContext,
  SessionPromptRuntimePersistenceContext,
} from "../contexts/session-prompt-runtime-context-value";
import type { SessionPromptRuntimeStore } from "../stores/session-prompt-runtime-store";
import type { SessionRuntimeSelection, SessionRuntimePayload } from "../types";
import { useRuntimeApplyNotice } from "./use-runtime-apply-notice";
import { useSetSessionRuntime } from "./use-session-runtime-selection";
import {
  AgentIdentityScopeContext,
  normalizeRuntimeSpeed,
  resolveAgentRuntimeValue,
  useAgents,
  type AgentPayload,
} from "@/systems/agent";
import {
  providerNeedsAuth,
  restrictReasoningEfforts,
  type RuntimeCatalogProvider,
  useRuntimeModelCatalog,
} from "@/systems/model-catalog";
import { isProviderEnabled, type ProviderSummary, useProviders } from "@/systems/providers";
import {
  normalizeRuntimeACPSelections,
  type RuntimeProviderOption,
  type RuntimeSelectorValue,
  type RuntimeModelOption,
} from "@/systems/runtime";
import { USER_SCOPE_SELECTOR, useWorkspace, workspaceProviderToOption } from "@/systems/workspace";

/** Convert the requested selection to picker intent without inventing optional ACP values. */
function runtimeValueFromSelection(
  selection: SessionRuntimeSelection | undefined
): RuntimeSelectorValue {
  const acpOptions = normalizeRuntimeACPSelections(selection?.acp_options);
  return {
    provider: selection?.provider?.trim() ?? "",
    model: selection?.model?.trim() ?? "",
    reasoning_effort: selection?.reasoning_effort ?? "",
    ...(acpOptions ? { acp_options: acpOptions } : {}),
  };
}

/** Use normal speed when the requested selection omits speed. */
function runtimeSpeedFromSelection(selection: SessionRuntimeSelection | undefined): RuntimeSpeed {
  return selection?.speed ?? "normal";
}

/** Freeze only valid explicit selector fields for the prompt submission boundary. */
function snapshotFromSelection(
  value: RuntimeSelectorValue,
  speed: RuntimeSpeed
): SessionPromptRuntimeSnapshot | null {
  const provider = value.provider.trim();
  if (provider.length === 0) return null;

  const model = value.model.trim();
  return {
    provider,
    ...(model.length > 0 ? { model } : {}),
    ...(isReasoningEffort(value.reasoning_effort)
      ? { reasoning_effort: value.reasoning_effort }
      : {}),
    ...(speed === "fast" ? { speed } : {}),
    ...(value.acp_options ? { acp_options: value.acp_options } : {}),
  };
}

/** Map a global provider registry entry to the shared runtime-selector contract. */
function globalProviderToOption(provider: ProviderSummary): RuntimeProviderOption {
  return {
    id: provider.name,
    name: provider.display_name?.trim() || provider.name,
    ...(provider.runtime_strategy ? { runtime_strategy: provider.runtime_strategy } : {}),
    ...(provider.runtime_live_apply ? { runtime_live_apply: provider.runtime_live_apply } : {}),
  };
}

/**
 * Overlay the global provider inventory's auth and enabled state onto the
 * selectable provider options. The source list (workspace config or the global
 * registry for User scope) is not profile-scoped, so the inventory marks a
 * profile-disabled provider there; a session still bound to a provider the
 * source list dropped gets it back, marked disabled. The picker shows a disabled
 * provider only as the current value and refuses new picks.
 */
function withProviderInventory(
  baseOptions: RuntimeProviderOption[],
  globalProviders: ProviderSummary[] | undefined,
  selectedProvider: string
): RuntimeProviderOption[] {
  const inventory = new Map((globalProviders ?? []).map(provider => [provider.name, provider]));
  const options: RuntimeProviderOption[] = baseOptions.map(option => {
    const summary = inventory.get(option.id);
    return {
      ...option,
      needs_auth: summary
        ? providerNeedsAuth(summary.auth_status?.state)
        : (option.needs_auth ?? false),
      ...(summary && !isProviderEnabled(summary) ? { disabled: true } : {}),
    };
  });
  const selected = selectedProvider.trim();
  if (selected.length === 0 || options.some(option => option.id === selected)) return options;
  const disabled = inventory.get(selected);
  if (!disabled || isProviderEnabled(disabled)) return options;
  return [...options, { ...globalProviderToOption(disabled), disabled: true }];
}

/**
 * Reads server-owned runtime availability from Query and keeps prompt intent in
 * the injected interaction store. A prompt snapshots that intent only at its
 * dispatch boundary, so catalog refetches never overwrite a user choice.
 */
export function useSessionPromptRuntime(store: SessionPromptRuntimeStore) {
  const computerId = useCurrentComputerId();
  const runtimeCapabilities = use(SessionPromptRuntimeCapabilitiesContext);
  const owner = use(AgentIdentityScopeContext);
  const persistDraft = use(SessionPromptRuntimePersistenceContext);
  const input = useSelector(store, snapshot => snapshot.context.input);
  const selectedValue = useSelector(store, snapshot => snapshot.context.selectedValue);
  const selectedSpeed = useSelector(store, snapshot => snapshot.context.selectedSpeed);
  const runtimeSelection = useSetSessionRuntime(input.workspaceId, computerId);
  const runtimeSelectionController = useRef<AbortController | null>(null);
  const queuedSelection = useRef<{ value: RuntimeSelectorValue; speed: RuntimeSpeed } | null>(null);
  const { applyNotice, setApplyTarget } = useRuntimeApplyNotice();
  // User-scope sessions have no registered workspace detail: the backend guard
  // rejects GET /api/workspaces/@user (user_scope_unsupported) and workspace
  // detail is project-only in the frontend. Their provider options come from the
  // global registry; session-scoped routes (runtime save, agents) still use @user.
  const isUserScope = input.workspaceId === "" || input.workspaceId === USER_SCOPE_SELECTOR;
  const workspace = useWorkspace(input.workspaceId, {
    enabled: input.canPrompt && !isUserScope,
    computerId,
  });
  const globalProviders = useProviders({ computerId });
  const agents = useAgents(input.workspaceId, {
    enabled: input.canPrompt,
    computerId,
    profile: owner.profile ?? undefined,
  });
  const agent = agents.data?.find(candidate => candidate.name === input.agentName);
  const baseline = input.requestedRuntime ?? input.effectiveRuntime;
  const { defaultValue, defaultSpeed } = promptRuntimeDefaults(agent, baseline);
  const value = selectedValue ?? defaultValue;
  const speed = selectedSpeed ?? defaultSpeed;

  useEffect(() => {
    // Synchronize server input changes into the external store used by prompt snapshots.
    const defaults = promptRuntimeDefaults(agent, baseline);
    store.trigger.defaultRuntimeResolved({
      speed: defaults.defaultSpeed,
      value: defaults.defaultValue,
    });
  }, [agent, baseline, store]);
  useEffect(
    () => () => {
      runtimeSelectionController.current?.abort();
      runtimeSelectionController.current = null;
      queuedSelection.current = null;
    },
    []
  );
  const baseProviderOptions = isUserScope
    ? (globalProviders.data?.providers ?? []).map(globalProviderToOption)
    : (workspace.data?.providers ?? []).map(workspaceProviderToOption);
  const providers = withProviderInventory(
    baseProviderOptions,
    globalProviders.data?.providers,
    value.provider
  );
  const catalogProviders: RuntimeCatalogProvider[] = providers.flatMap(provider =>
    provider.disabled ? [] : [{ id: provider.id, needsAuth: provider.needs_auth }]
  );
  const workspaceError = isUserScope ? null : workspace.error;
  const workspaceLoading = !isUserScope && workspace.isLoading;
  const availabilityError = workspaceError
    ? describeWorkspaceProvidersError(workspaceError)
    : globalProviders.error
      ? describeGlobalProvidersError(globalProviders.error)
      : null;
  const catalog = useRuntimeModelCatalog(catalogProviders, {
    computerId,
    enabled:
      input.canPrompt &&
      !globalProviders.isLoading &&
      availabilityError === null &&
      catalogProviders.length > 0,
  });
  const canSelectRuntime =
    input.canPrompt &&
    !runtimeSelection.isPending &&
    !workspaceLoading &&
    !globalProviders.isLoading &&
    availabilityError === null &&
    providers.length > 0;

  const persistRuntimeSelection = (nextValue: RuntimeSelectorValue, nextSpeed: RuntimeSpeed) => {
    if (persistDraft) {
      const runtime = snapshotFromSelection(nextValue, nextSpeed);
      if (runtime) persistDraft(runtime);
      return;
    }
    if (runtimeSelectionController.current) {
      queuedSelection.current = { value: nextValue, speed: nextSpeed };
      return;
    }

    const runtime = snapshotFromSelection(nextValue, nextSpeed);
    if (!runtime) {
      store.trigger.runtimePersistenceFailed({
        sessionId: input.sessionId,
        workspaceId: input.workspaceId,
      });
      return;
    }

    setApplyTarget(null);
    const controller = new AbortController();
    runtimeSelectionController.current = controller;
    runtimeSelection.mutate(
      {
        id: input.sessionId,
        request: {
          expected_revision: store.getSnapshot().context.input.selectionRevision,
          runtime,
        },
        signal: controller.signal,
      },
      {
        onSuccess: session => {
          if (controller.signal.aborted) return;
          const liveApply = providers.find(
            provider => provider.id === session.runtime.selected?.provider
          )?.runtime_live_apply;
          setApplyTarget(queuedSelection.current ? null : { saved: session, liveApply });
          store.trigger.runtimePersisted({
            revision: session.runtime.selection_revision,
            runtime: session.runtime.selected ?? undefined,
            sessionId: input.sessionId,
            workspaceId: input.workspaceId,
          });
          const queued = queuedSelection.current;
          if (queued) {
            store.trigger.runtimeSelected({ value: queued.value });
            store.trigger.speedSelected({ speed: queued.speed });
          }
        },
        onError: error => {
          if (controller.signal.aborted) return;
          store.trigger.runtimePersistenceFailed({
            sessionId: input.sessionId,
            workspaceId: input.workspaceId,
          });
          toast.error(
            error instanceof Error && error.message.trim().length > 0
              ? error.message
              : "Couldn't save the session runtime."
          );
        },
        onSettled: () => {
          if (runtimeSelectionController.current === controller) {
            runtimeSelectionController.current = null;
            const queued = queuedSelection.current;
            queuedSelection.current = null;
            if (queued && !controller.signal.aborted) {
              persistRuntimeSelection(queued.value, queued.speed);
            }
          }
        },
      }
    );
  };

  return {
    applyNotice,
    availabilityError,
    canSelectRuntime,
    catalog: {
      error: catalog.error,
      loaded: catalog.loaded,
      loading: catalog.loading,
      models: sessionModelCapabilities(catalog.models, runtimeCapabilities),
      providers,
      refresh: catalog.refresh,
      refreshError: catalog.refreshError,
      providerIssues: catalog.providerIssues,
      refreshing: catalog.refreshing,
      stale: catalog.stale,
    },
    getRuntimeSnapshot: () => snapshotFromSelection(value, speed),
    onRetryProviders: () => {
      if (!isUserScope) void workspace.refetch();
      void globalProviders.refetch();
    },
    onRuntimeChange: (next: RuntimeSelectorValue, normalizedSpeed?: RuntimeSpeed) => {
      const nextSpeed = normalizedSpeed ?? speed;
      store.trigger.runtimeSelected({ value: next });
      if (normalizedSpeed && normalizedSpeed !== speed) {
        store.trigger.speedSelected({ speed: normalizedSpeed });
      }
      persistRuntimeSelection(next, nextSpeed);
    },
    onSpeedChange: (next: RuntimeSpeed) => {
      store.trigger.speedSelected({ speed: next });
      persistRuntimeSelection(value, next);
    },
    speed,
    value,
  };
}

/** Resolve agent defaults only until a session has binding intent of its own. */
function promptRuntimeDefaults(
  agent: AgentPayload | undefined,
  selection: SessionRuntimeSelection | undefined
) {
  const fallback = runtimeValueFromSelection(selection);
  return {
    defaultValue: fallback.provider.length > 0 ? fallback : resolveAgentRuntimeValue(agent),
    defaultSpeed: selection
      ? runtimeSpeedFromSelection(selection)
      : normalizeRuntimeSpeed(agent?.effective_runtime?.speed ?? agent?.speed) || "normal",
  };
}

/** Overlay acknowledged options only on their effective model, respecting provider policy, the model's advertised effort ceiling, and matrices. */
function sessionModelCapabilities(
  models: RuntimeModelOption[],
  runtime: SessionRuntimePayload | undefined
): RuntimeModelOption[] {
  const options = runtime?.acp_caps?.config_options;
  const effective = runtime?.effective;
  if (!options || !effective?.model) return models;
  const reasoning = options.find(
    option =>
      option.kind === "select" &&
      (option.category === "thought_level" ||
        option.id === "effort" ||
        option.id === "reasoning_effort")
  );
  // ACP config_options is a complete snapshot: removing thought_level revokes stale levels.
  const acpEfforts: string[] = [];
  for (const value of reasoning?.values ?? []) {
    if (value.value !== "default" && isReasoningEffort(value.value)) acpEfforts.push(value.value);
  }
  return models.map<RuntimeModelOption>(model => {
    // Catalog eligibility enforces the provider apply strategy and explicit matrices.
    // Live options belong only to the effective model, never pending prompt intent.
    if (
      model.provider !== effective.provider ||
      model.id !== effective.model ||
      model.reasoning_apply === "none" ||
      (model.reasoning_apply !== "acp_option" && model.efforts.length === 0) ||
      model.configurations
    )
      return model;
    // The model's advertised levels cap the live list: ACP can narrow (or, when
    // the catalog is silent, introduce) levels but never advertise one the model
    // does not honor.
    const efforts = restrictReasoningEfforts(model.efforts, acpEfforts);
    const current = reasoning?.current_value_id ?? "";
    return {
      ...model,
      efforts,
      default_effort: isReasoningEffort(current) && efforts.includes(current) ? current : "",
      reasoning_source: "acp",
      reasoning_known: true,
    };
  });
}

/** Read the latest selected intent, falling back to server defaults, at dispatch time. */
export function getSessionPromptRuntimeSnapshot(
  store: SessionPromptRuntimeStore
): SessionPromptRuntimeSnapshot | null {
  const context = store.getSnapshot().context;
  const value = context.selectedValue ?? context.defaultValue;
  const speed = context.selectedSpeed ?? context.defaultSpeed;
  return snapshotFromSelection(value, speed);
}

function describeWorkspaceProvidersError(error: unknown): string {
  if (error instanceof Error && error.message.trim().length > 0) return error.message;
  return "Couldn't load workspace providers. Retry to choose a runtime.";
}

function describeGlobalProvidersError(error: unknown): string {
  if (error instanceof Error && error.message.trim().length > 0) return error.message;
  return "Couldn't load provider authentication. Retry to choose a runtime.";
}
