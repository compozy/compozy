import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { useQueryClient } from "@tanstack/react-query";
import { useSelector, useStore } from "@xstate/store-react";

import { hasAgentRuntimeOverride, resolveAgentRuntimeValue } from "../lib/agent-effective-runtime";
import { agentReserveFixedByConfig, agentReserveRoutes } from "../lib/agent-reserve-models";
import {
  buildSettingsDraftFromAgent,
  buildUpdateAgentParams,
  type AgentSettingsDraft,
  type AgentSettingsFallbackRoute,
} from "../lib/agent-settings-draft";
import { agentKeys } from "../lib/query-keys";
import {
  agentRuntimeSaveLogic,
  runtimeSaveBlocked,
  type RuntimeIntended,
  type RuntimeSaveIO,
  type RuntimeSaveNotice,
  describeError,
} from "../stores/agent-runtime-save-store";
import type { AgentPayload } from "../types";
import { useAgentWindowScope } from "./use-agent-window-scope";
import { useUpdateAgent } from "./use-agents";
import { type RuntimeSpeed } from "@/lib/api-contract";
import type { RuntimeSelectorValue } from "@/systems/runtime";
import { useProfileReadScope } from "@/systems/profiles";

export { describeError };

const DEFAULT_RUNTIME: Partial<AgentSettingsDraft> = {
  provider: "",
  model: "",
  reasoningEffort: "",
  speed: "",
  acpOptions: [],
};

/** What the row shows: the latest choice while it saves, else server truth. */
function runtimeView(agent: AgentPayload | undefined, pending: RuntimeIntended | null) {
  const value: RuntimeSelectorValue = pending?.value ?? resolveAgentRuntimeValue(agent);
  const speed: RuntimeSpeed =
    pending?.speed ?? agent?.effective_runtime?.speed ?? agent?.speed ?? "normal";
  // A pending pick overrides; a pending return to the default keeps the saved state until it lands.
  if (pending?.value) return { value, speed, overridden: true };
  const overridden = agent ? hasAgentRuntimeOverride(buildSettingsDraftFromAgent(agent)) : false;
  return { value, speed, overridden };
}

/**
 * Immediate saves for the agent's runtime. The save flow lives in `agentRuntimeSaveLogic`; this
 * hook supplies its I/O (the digest-guarded update and the conflict reread) and the view.
 */
export function useAgentRuntimeSave(agent: AgentPayload | undefined) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const { destination } = useProfileReadScope();
  // The window's scope: saves go to its project, the cache write to the key `useAgent` reads.
  const { workspace: cacheWorkspace, projectId: workspaceId } = useAgentWindowScope();
  const updateAgent = useUpdateAgent();
  const store = useStore(agentRuntimeSaveLogic);
  // Every save, queued choice and message belongs to one agent in one scope.
  const key = JSON.stringify([destination, cacheWorkspace, agent?.name ?? ""]);
  const entry = useSelector(store, snapshot => snapshot.context.entries[key]);
  const { value, speed, overridden } = runtimeView(agent, entry?.intended ?? null);
  const feedback = entry?.feedback ?? null;

  const io = (name: string): RuntimeSaveIO => {
    const detailKey = agentKeys.detail(name, cacheWorkspace, destination);
    return {
      save: (base, patch) => {
        const params = buildUpdateAgentParams(
          { ...buildSettingsDraftFromAgent(base), ...patch },
          workspaceId,
          locale
        );
        if (!params)
          return Promise.reject(
            new Error(m.agent_this_agents_setup_needs_fixing_before_it_can({}, { locale }))
          );
        return updateAgent.mutateAsync({ name, params, cacheWorkspace, profile: destination });
      },
      // Refetch the exact view key only. Do not write the rejected choice into cache:
      // invalidate+refetch restores server truth under the same key useAgent reads.
      reread: async () => {
        await queryClient.invalidateQueries({ queryKey: detailKey });
        await queryClient.refetchQueries(
          { queryKey: detailKey, exact: true },
          { throwOnError: true }
        );
      },
    };
  };

  const choose = (
    intended: RuntimeIntended,
    patch: Partial<AgentSettingsDraft>,
    notice: RuntimeSaveNotice
  ) => {
    if (!agent) return;
    store.trigger.chosen({ owner: key, base: agent, intended, patch, notice, io: io(agent.name) });
  };

  const onChange = (next: RuntimeSelectorValue, normalizedSpeed?: RuntimeSpeed) =>
    choose(
      { value: next, speed: normalizedSpeed ?? speed },
      {
        provider: next.provider,
        model: next.model ?? "",
        reasoningEffort: next.reasoning_effort,
        acpOptions: next.acp_options ?? [],
        ...(normalizedSpeed ? { speed: normalizedSpeed } : {}),
      },
      "model"
    );

  const onReload = () => {
    if (agent) store.trigger.rereadRequested({ owner: key, io: io(agent.name) });
  };

  return {
    value,
    speed,
    overridden,
    onChange,
    onSpeedChange: (next: RuntimeSpeed) =>
      choose({ value, speed: next }, { speed: next }, next === "fast" ? "fastOn" : "fastOff"),
    // The server resolves the default's speed, so the current one stays until the reread.
    onUseDefault: () => choose({ value: null, speed }, DEFAULT_RUNTIME, "default"),
    reserve: {
      routes: entry?.intended?.reserve ?? agentReserveRoutes(agent),
      fixedByConfig: agentReserveFixedByConfig(agent),
      onChange: (routes: AgentSettingsFallbackRoute[]) =>
        choose({ reserve: routes }, { fallbackChain: routes }, "reserve"),
    },
    /** A return to the default or a conflict reread is running or failed; picks wait for it. */
    isPending: runtimeSaveBlocked(entry),
    error:
      feedback?.reread === "failed"
        ? m.agent_couldnt_load_this_agents_latest_version({}, { locale })
        : feedback?.failure
          ? describeError(m.agent_couldnt_update_the_model({}, { locale }), feedback.failure.cause)
          : null,
    conflictMessage: feedback?.conflict
      ? m.agent_this_agent_changed_somewhere_else_change_again({}, { locale })
      : null,
    /** Retries a failed conflict reread; null when nothing needs it. */
    onReload: feedback?.reread === "failed" ? onReload : null,
    onDismissError: () => store.trigger.dismissed({ owner: key }),
  };
}
