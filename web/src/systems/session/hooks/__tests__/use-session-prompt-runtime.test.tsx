import { primaryAgentFixture } from "@/systems/agent/mocks";
import { ComputerScopeContext } from "@/lib/computer-scope-context";
// Suite: Session prompt runtime availability
// Invariants: Keep requested intent across provider observations; enable only workspace models with authenticated providers.
// Boundary IN: Session runtime hook plus its real TanStack Query projections and model-catalog mapper.
// Boundary OUT: HTTP adapters and rendered selector behavior, owned by adapter and RuntimeSelector suites.

import { toast } from "@compozy/ui";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { setupServer } from "msw/node";
import { createElement, type ReactNode } from "react";
import type { SessionPayload } from "../../types";
import { SessionPromptRuntimeProvider } from "../../contexts/session-prompt-runtime-context";
import { useSessionPromptRuntimeContext } from "../use-session-prompt-runtime-context";
import { getSessionPromptRuntimeSnapshot } from "../use-session-prompt-runtime";
import { beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

const runtimeSelectionMutation = vi.hoisted(() => ({
  isPending: false,
  mutate: vi.fn(),
}));

vi.mock("../use-session-runtime-selection", () => ({
  useSetSessionRuntime: () => runtimeSelectionMutation,
}));

import { agentKeys, type AgentPayload } from "@/systems/agent";
import {
  modelCatalogKeys,
  type AllModelsListResponse,
  type ProviderModelPayload,
} from "@/systems/model-catalog";
import {
  providerKeys,
  type ProviderAuthStatus,
  type ProviderListResponse,
  type ProviderSummary,
} from "@/systems/providers";
import { primarySessionFixture } from "@/systems/session/mocks";
import {
  type WorkspaceDetailPayload,
  USER_SCOPE_SELECTOR,
  workspaceKeys,
} from "@/systems/workspace";
import { workspaceDetailFixture } from "@/systems/workspace/mocks";

import {
  sessionPromptRuntimeInput,
  sessionPromptRuntimeStoreLogic,
} from "../../stores/session-prompt-runtime-store";
import { useSessionPromptRuntime } from "../use-session-prompt-runtime";

function model(providerId: string, modelId: string): ProviderModelPayload {
  return {
    availability_state: "available_live",
    available: true,
    curated: true,
    deprecated: false,
    featured: false,
    hidden: false,
    model_id: modelId,
    provider_id: providerId,
    sources: [],
    stale: false,
  } as ProviderModelPayload;
}

function provider(
  name: string,
  authState: NonNullable<ProviderAuthStatus>["state"]
): ProviderSummary {
  return {
    enabled: true,
    auth_status: {
      env_policy: "inherit",
      home_policy: "operator",
      login: {
        configured: false,
        presence: "unknown",
      },
      mode: "native_cli",
      state: authState,
    },
    default: name === "codex",
    display_name: name,
    name,
    reviewer_mode: "",
  };
}

function createHarness() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const wrapper = ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client: queryClient }, children);
  return { queryClient, wrapper };
}

describe("useSessionPromptRuntime", () => {
  beforeEach(() => {
    runtimeSelectionMutation.isPending = false;
    runtimeSelectionMutation.mutate.mockReset();
  });

  it("Should retain binding intent after provider revocation and refetch without a selected runtime", async () => {
    const { queryClient } = createHarness();
    const requested = {
      provider: "claude",
      model: "claude-opus-5-5",
      reasoning_effort: "max" as const,
      speed: "fast" as const,
    };
    let session: SessionPayload = {
      ...primarySessionFixture,
      runtime: {
        ...primarySessionFixture.runtime,
        selected: undefined,
        requested,
        effective: requested,
        selection_revision: 0,
      },
    };
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>
        <SessionPromptRuntimeProvider session={session} canPrompt={false}>
          {children}
        </SessionPromptRuntimeProvider>
      </QueryClientProvider>
    );
    const { result, rerender } = renderHook(
      () => {
        const store = useSessionPromptRuntimeContext();
        return { runtime: useSessionPromptRuntime(store), store };
      },
      { wrapper }
    );
    expect(result.current.runtime.getRuntimeSnapshot()).toEqual(requested);
    session = {
      ...session,
      runtime: {
        ...session.runtime,
        effective: { ...requested, reasoning_effort: "high", speed: "normal" },
      },
    };
    rerender();
    await waitFor(() => expect(result.current.runtime.value.reasoning_effort).toBe("max"));
    expect(result.current.runtime.speed).toBe("fast");
    expect(getSessionPromptRuntimeSnapshot(result.current.store)).toEqual(requested);
    expect(session.runtime.effective?.speed).toBe("normal");
    expect(runtimeSelectionMutation.mutate).not.toHaveBeenCalled();
  });

  it("Should keep the person's model as the prompt intent while a reserve model answers", () => {
    const { queryClient } = createHarness();
    const selected = {
      provider: "claude",
      model: "claude-opus-5-5",
      reasoning_effort: "max" as const,
    };
    const reserve = { provider: "codex", model: "gpt-6" };
    // The daemon reports the selected model in `requested` during the episode.
    const session: SessionPayload = {
      ...primarySessionFixture,
      limit_fallback: {
        from: { provider: selected.provider, model: selected.model },
        to: reserve,
        reason: "provider_limit",
      },
      runtime: {
        ...primarySessionFixture.runtime,
        selected: undefined,
        requested: selected,
        effective: reserve,
        selection_revision: 4,
      },
    };
    const { result } = renderHook(
      () => {
        const store = useSessionPromptRuntimeContext();
        return { runtime: useSessionPromptRuntime(store), store };
      },
      {
        wrapper: ({ children }: { children: ReactNode }) => (
          <QueryClientProvider client={queryClient}>
            <SessionPromptRuntimeProvider session={session} canPrompt={false}>
              {children}
            </SessionPromptRuntimeProvider>
          </QueryClientProvider>
        ),
      }
    );
    expect(getSessionPromptRuntimeSnapshot(result.current.store)).toEqual(selected);
    expect(result.current.runtime.getRuntimeSnapshot()).toEqual(selected);
  });

  it("Reads the owning computer's runtime data when both computers use the same IDs", async () => {
    const workspaceId = workspaceDetailFixture.workspace.id;
    const agentName = "general";
    const session: SessionPayload = {
      ...primarySessionFixture,
      workspace_id: workspaceId,
      agent_name: agentName,
      runtime: {
        status: "ready",
        transition: "initial_bind",
        selection_revision: 0,
      },
    };
    const { queryClient } = createHarness();
    const remote = "cmp_runtime";
    for (const [computerId, label] of [
      ["local", "Local"],
      [remote, "Remote"],
    ] as const) {
      queryClient.setQueryData<WorkspaceDetailPayload>(
        workspaceKeys.forComputer(computerId).detail(workspaceId),
        {
          ...workspaceDetailFixture,
          providers: [
            {
              display_name: `${label} provider`,
              harness: "acp",
              name: "codex",
              runtime_provider: "codex",
            },
          ],
        }
      );
      queryClient.setQueryData<AgentPayload[]>(
        agentKeys.forComputer(computerId).list(workspaceId),
        [
          {
            ...primaryAgentFixture,
            name: agentName,
            model: `${label.toLowerCase()}-default`,
            provider: "codex",
            effective_runtime: undefined,
          },
        ]
      );
      queryClient.setQueryData<ProviderListResponse>(providerKeys.forComputer(computerId).lists(), {
        providers: [
          provider("codex", computerId === remote ? "authenticated" : "missing_credential"),
        ],
      });
      queryClient.setQueryData<AllModelsListResponse>(
        modelCatalogKeys.forComputer(computerId).allModels("all", undefined, undefined, true),
        { models: [{ ...model("codex", "gpt-shared"), display_name: `${label} model` }] }
      );
      queryClient.setQueryData(modelCatalogKeys.forComputer(computerId).sourceStatus, {
        sources: [],
      });
    }
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>
        <ComputerScopeContext value={remote}>
          <SessionPromptRuntimeProvider canPrompt session={session}>
            {children}
          </SessionPromptRuntimeProvider>
        </ComputerScopeContext>
      </QueryClientProvider>
    );
    const { result } = renderHook(() => useSessionPromptRuntime(useSessionPromptRuntimeContext()), {
      wrapper,
    });

    await waitFor(() => expect(result.current.catalog.models).toHaveLength(1));
    expect(result.current.canSelectRuntime).toBe(true);
    expect(result.current.catalog.providers).toEqual([
      expect.objectContaining({ name: "Remote provider", needs_auth: false }),
    ]);
    expect(result.current.catalog.models[0]?.name).toBe("Remote model");
    expect(result.current.value.model).toBe("remote-default");
  });

  it("Should combine workspace scope with global provider authentication", async () => {
    const workspaceId = workspaceDetailFixture.workspace.id;
    const workspace: WorkspaceDetailPayload = {
      ...workspaceDetailFixture,
      agents: [],
      providers: [
        {
          display_name: "Codex",
          harness: "acp",
          name: "codex",
          runtime_provider: "codex",
        },
        {
          display_name: "OpenRouter",
          harness: "pi_acp",
          name: "openrouter",
          runtime_provider: "openrouter",
        },
      ],
    };
    const globalProviders: ProviderListResponse = {
      providers: [
        provider("codex", "authenticated"),
        provider("openrouter", "missing_credential"),
        provider("claude", "authenticated"),
      ],
    };
    const catalog: AllModelsListResponse = {
      models: [
        model("codex", "gpt-5.6-sol"),
        model("openrouter", "llama-4"),
        model("claude", "claude-fable-5"),
      ],
    };
    const session = {
      ...primarySessionFixture,
      agent_name: "general",
      runtime: {
        status: "ready" as const,
        transition: "initial_bind" as const,
        effective: { provider: "codex" },
        selected: undefined,
        selection_revision: 0,
      },
      workspace_id: workspaceId,
    };
    const { queryClient, wrapper } = createHarness();
    queryClient.setQueryData(workspaceKeys.detail(workspaceId), workspace);
    queryClient.setQueryData<AgentPayload[]>(agentKeys.list(workspaceId), []);
    queryClient.setQueryData(providerKeys.lists(), globalProviders);
    queryClient.setQueryData(
      modelCatalogKeys.allModels("all", undefined, undefined, true),
      catalog
    );
    const store = sessionPromptRuntimeStoreLogic.createStore(
      sessionPromptRuntimeInput({
        agentName: session.agent_name,
        canPrompt: true,
        effectiveRuntime: session.runtime.effective,
        selectedRuntime: session.runtime.selected,
        selectionRevision: session.runtime.selection_revision,
        sessionId: session.id,
        workspaceId: session.workspace_id,
      })
    );

    const { result, rerender, unmount } = renderHook(() => useSessionPromptRuntime(store), {
      wrapper,
    });

    await waitFor(() => expect(result.current.canSelectRuntime).toBe(true));
    expect(result.current.catalog.providers.map(entry => entry.id)).toEqual([
      "codex",
      "openrouter",
    ]);
    expect(
      result.current.catalog.providers.find(entry => entry.id === "openrouter")?.needs_auth
    ).toBe(true);
    expect(result.current.catalog.models.find(entry => entry.provider === "codex")?.disabled).toBe(
      false
    );
    expect(
      result.current.catalog.models.find(entry => entry.provider === "openrouter")
    ).toMatchObject({
      disabled: true,
      disabled_reason: "Sign in",
    });
    expect(result.current.catalog.models.some(entry => entry.provider === "claude")).toBe(false);

    act(() => {
      result.current.onRuntimeChange({
        provider: "claude",
        model: "claude-fable-5",
        reasoning_effort: "max",
      });
    });
    expect(runtimeSelectionMutation.mutate).toHaveBeenCalledWith(
      {
        id: session.id,
        request: {
          expected_revision: 0,
          runtime: {
            provider: "claude",
            model: "claude-fable-5",
            reasoning_effort: "max",
          },
        },
        signal: expect.any(AbortSignal),
      },
      expect.objectContaining({
        onError: expect.any(Function),
        onSettled: expect.any(Function),
        onSuccess: expect.any(Function),
      })
    );
    const signal = runtimeSelectionMutation.mutate.mock.calls[0]?.[0].signal as AbortSignal;
    expect(signal.aborted).toBe(false);
    // Keep runtime controls enabled while the previous save is still in flight so
    // immediate follow-up changes (e.g. reasoning effort) queue instead of dropping.
    runtimeSelectionMutation.isPending = true;
    rerender();
    expect(result.current.canSelectRuntime).toBe(true);
    act(() => {
      result.current.onRuntimeChange({
        provider: "codex",
        model: "gpt-6-astra",
        reasoning_effort: "ultra",
      });
    });
    expect(runtimeSelectionMutation.mutate).toHaveBeenCalledTimes(1);
    expect(signal.aborted).toBe(false);
    const callbacks = runtimeSelectionMutation.mutate.mock.calls[0]![1];
    act(() => {
      runtimeSelectionMutation.isPending = false;
      callbacks.onSuccess({
        runtime: {
          selection_revision: 1,
          selected: { provider: "claude", model: "claude-fable-5", reasoning_effort: "max" },
        },
      });
      callbacks.onSettled();
    });
    expect(runtimeSelectionMutation.mutate).toHaveBeenCalledTimes(2);
    expect(runtimeSelectionMutation.mutate.mock.calls[1]![0].request).toMatchObject({
      expected_revision: 1,
      runtime: { provider: "codex", model: "gpt-6-astra", reasoning_effort: "ultra" },
    });
    expect(result.current.value.reasoning_effort).toBe("ultra");
    const pendingSignal = runtimeSelectionMutation.mutate.mock.calls[1]![0].signal as AbortSignal;
    unmount();
    expect(pendingSignal.aborted).toBe(true);
  });

  it("Should keep a queued runtime and speed selection active when a preceding save fails, and roll back if the queued save fails", async () => {
    const toastError = vi.spyOn(toast, "error").mockImplementation(() => "");
    onTestFinished(() => toastError.mockRestore());

    const workspaceId = workspaceDetailFixture.workspace.id;
    const confirmedRuntime = {
      provider: "codex",
      model: "gpt-5.6-sol",
      reasoning_effort: "low" as const,
      speed: "normal" as const,
    };
    const { queryClient, wrapper } = createHarness();
    queryClient.setQueryData(workspaceKeys.detail(workspaceId), {
      ...workspaceDetailFixture,
      agents: [],
      providers: [
        { display_name: "Codex", harness: "acp", name: "codex", runtime_provider: "codex" },
        { display_name: "Claude", harness: "acp", name: "claude", runtime_provider: "claude" },
      ],
    } satisfies WorkspaceDetailPayload);
    queryClient.setQueryData<AgentPayload[]>(agentKeys.list(workspaceId), []);
    queryClient.setQueryData(providerKeys.lists(), {
      providers: [provider("codex", "authenticated"), provider("claude", "authenticated")],
    } satisfies ProviderListResponse);
    queryClient.setQueryData(modelCatalogKeys.allModels("all", undefined, undefined, true), {
      models: [
        model("codex", "gpt-5.6-sol"),
        model("codex", "gpt-6-astra"),
        model("claude", "claude-fable-5"),
      ],
    } satisfies AllModelsListResponse);

    const store = sessionPromptRuntimeStoreLogic.createStore(
      sessionPromptRuntimeInput({
        agentName: "general",
        canPrompt: true,
        effectiveRuntime: confirmedRuntime,
        selectedRuntime: confirmedRuntime,
        selectionRevision: 2,
        sessionId: primarySessionFixture.id,
        workspaceId,
      })
    );

    const { result, rerender } = renderHook(() => useSessionPromptRuntime(store), { wrapper });
    await waitFor(() => expect(result.current.canSelectRuntime).toBe(true));

    // Save A starts in flight.
    act(() => {
      result.current.onRuntimeChange({
        provider: "claude",
        model: "claude-fable-5",
        reasoning_effort: "high",
      });
    });
    expect(runtimeSelectionMutation.mutate).toHaveBeenCalledTimes(1);

    // While save A is pending, user queues selection B with a speed change.
    runtimeSelectionMutation.isPending = true;
    rerender();
    expect(result.current.canSelectRuntime).toBe(true);
    act(() => {
      result.current.onRuntimeChange(
        {
          provider: "codex",
          model: "gpt-6-astra",
          reasoning_effort: "max",
        },
        "fast"
      );
    });
    expect(runtimeSelectionMutation.mutate).toHaveBeenCalledTimes(1);

    // Save A fails: B must remain active in the store and prompt snapshot while B saves.
    const firstCallbacks = runtimeSelectionMutation.mutate.mock.calls[0]![1];
    act(() => {
      firstCallbacks.onError(new Error("Save A failed"));
      firstCallbacks.onSettled();
    });

    expect(toastError).toHaveBeenCalledWith("Save A failed");
    expect(runtimeSelectionMutation.mutate).toHaveBeenCalledTimes(2);
    expect(runtimeSelectionMutation.mutate.mock.calls[1]![0].request).toMatchObject({
      expected_revision: 2,
      runtime: {
        provider: "codex",
        model: "gpt-6-astra",
        reasoning_effort: "max",
        speed: "fast",
      },
    });
    expect(result.current.value).toEqual({
      provider: "codex",
      model: "gpt-6-astra",
      reasoning_effort: "max",
    });
    expect(result.current.speed).toBe("fast");
    expect(result.current.getRuntimeSnapshot()).toEqual({
      provider: "codex",
      model: "gpt-6-astra",
      reasoning_effort: "max",
      speed: "fast",
    });
    expect(getSessionPromptRuntimeSnapshot(store)).toEqual({
      provider: "codex",
      model: "gpt-6-astra",
      reasoning_effort: "max",
      speed: "fast",
    });

    // If queued save B itself fails, the store rolls back to the last confirmed selection.
    const secondCallbacks = runtimeSelectionMutation.mutate.mock.calls[1]![1];
    act(() => {
      runtimeSelectionMutation.isPending = false;
      secondCallbacks.onError(new Error("Save B failed"));
      secondCallbacks.onSettled();
    });

    expect(toastError).toHaveBeenCalledWith("Save B failed");
    expect(runtimeSelectionMutation.mutate).toHaveBeenCalledTimes(2);
    expect(result.current.value).toEqual({
      provider: "codex",
      model: "gpt-5.6-sol",
      reasoning_effort: "low",
    });
    expect(result.current.speed).toBe("normal");
    expect(result.current.getRuntimeSnapshot()).toEqual({
      provider: "codex",
      model: "gpt-5.6-sol",
      reasoning_effort: "low",
    });
  });

  it("Should report when a saved change reaches the running agent from the provider capability", async () => {
    const workspaceId = workspaceDetailFixture.workspace.id;
    const workspace: WorkspaceDetailPayload = {
      ...workspaceDetailFixture,
      agents: [],
      providers: [
        { name: "claude", runtime_provider: "claude", runtime_live_apply: "next_step" },
        { name: "codex", runtime_provider: "codex", runtime_live_apply: "next_turn" },
      ],
    };
    const { queryClient, wrapper } = createHarness();
    queryClient.setQueryData(workspaceKeys.detail(workspaceId), workspace);
    queryClient.setQueryData<AgentPayload[]>(agentKeys.list(workspaceId), []);
    queryClient.setQueryData(providerKeys.lists(), {
      providers: [provider("claude", "authenticated"), provider("codex", "authenticated")],
    } satisfies ProviderListResponse);
    queryClient.setQueryData(modelCatalogKeys.allModels("all", undefined, undefined, true), {
      models: [model("claude", "claude-opus-5-5"), model("codex", "gpt-6-astra")],
    } satisfies AllModelsListResponse);
    const store = sessionPromptRuntimeStoreLogic.createStore(
      sessionPromptRuntimeInput({
        agentName: "general",
        canPrompt: true,
        effectiveRuntime: {
          provider: "claude",
          model: "claude-opus-5-5",
          reasoning_effort: "xhigh",
        },
        selectedRuntime: undefined,
        selectionRevision: 0,
        sessionId: primarySessionFixture.id,
        workspaceId,
      })
    );
    const { result } = renderHook(() => useSessionPromptRuntime(store), { wrapper });
    await waitFor(() => expect(result.current.canSelectRuntime).toBe(true));

    const persist = (
      selection: { provider: string; model: string; reasoning_effort: "medium" },
      badge: SessionPayload["badge"]
    ) => {
      act(() => result.current.onRuntimeChange(selection));
      const callbacks = runtimeSelectionMutation.mutate.mock.lastCall![1];
      act(() => {
        callbacks.onSuccess({
          badge,
          runtime: {
            selection_revision: runtimeSelectionMutation.mutate.mock.calls.length,
            selected: selection,
            effective: selection,
          },
        });
        callbacks.onSettled();
      });
    };

    persist(
      { provider: "claude", model: "claude-opus-5-5", reasoning_effort: "medium" },
      "running"
    );
    expect(result.current.applyNotice).toEqual({
      text: "Applies at the agent's next step.",
      tone: "neutral",
    });
    persist({ provider: "codex", model: "gpt-6-astra", reasoning_effort: "medium" }, "running");
    expect(result.current.applyNotice?.text).toBe("Applies from the next message.");
    persist({ provider: "claude", model: "claude-opus-5-5", reasoning_effort: "medium" }, "idle");
    expect(result.current.applyNotice).toBeNull();
  });

  it("Should inherit the agent speed before the first runtime bind", async () => {
    const workspaceId = workspaceDetailFixture.workspace.id;
    const workspace: WorkspaceDetailPayload = {
      ...workspaceDetailFixture,
      providers: [
        {
          display_name: "Cursor",
          harness: "acp",
          name: "cursor",
          runtime_provider: "cursor",
        },
      ],
    };
    const session = {
      ...primarySessionFixture,
      agent_name: "qa-runtime-agent",
      runtime: {
        status: "unbound" as const,
        selection_revision: 0,
      },
      workspace_id: workspaceId,
    };
    const agent = {
      name: session.agent_name,
      provider: "cursor",
      model: "grok-4.5",
      reasoning_effort: "high",
      speed: "fast",
    } as AgentPayload;
    const { queryClient, wrapper } = createHarness();
    queryClient.setQueryData(workspaceKeys.detail(workspaceId), workspace);
    queryClient.setQueryData<AgentPayload[]>(agentKeys.list(workspaceId), [agent]);
    queryClient.setQueryData(providerKeys.lists(), {
      providers: [provider("cursor", "authenticated")],
    } satisfies ProviderListResponse);
    queryClient.setQueryData(modelCatalogKeys.allModels("all", undefined, undefined, true), {
      models: [model("cursor", "grok-4.5")],
    } satisfies AllModelsListResponse);
    const store = sessionPromptRuntimeStoreLogic.createStore(
      sessionPromptRuntimeInput({
        agentName: session.agent_name,
        canPrompt: true,
        effectiveRuntime: undefined,
        selectedRuntime: undefined,
        selectionRevision: session.runtime.selection_revision,
        sessionId: session.id,
        workspaceId: session.workspace_id,
      })
    );

    const { result } = renderHook(() => useSessionPromptRuntime(store), { wrapper });

    await waitFor(() => expect(result.current.speed).toBe("fast"));
    expect(result.current.getRuntimeSnapshot()).toEqual({
      provider: "cursor",
      model: "grok-4.5",
      reasoning_effort: "high",
      speed: "fast",
    });
  });

  it("Should mark profile-disabled providers and keep the session's own as the current value", async () => {
    const workspaceId = workspaceDetailFixture.workspace.id;
    const { queryClient, wrapper } = createHarness();
    queryClient.setQueryData(workspaceKeys.detail(workspaceId), {
      ...workspaceDetailFixture,
      providers: [
        { display_name: "Codex", harness: "acp", name: "codex", runtime_provider: "codex" },
        { display_name: "Gemini", harness: "acp", name: "gemini", runtime_provider: "gemini" },
      ],
    } satisfies WorkspaceDetailPayload);
    queryClient.setQueryData<AgentPayload[]>(agentKeys.list(workspaceId), []);
    queryClient.setQueryData(providerKeys.lists(), {
      providers: [
        provider("codex", "authenticated"),
        { ...provider("claude", "authenticated"), display_name: "Claude", enabled: false },
        { ...provider("gemini", "authenticated"), enabled: false },
      ],
    } satisfies ProviderListResponse);
    queryClient.setQueryData(modelCatalogKeys.allModels("all", undefined, undefined, true), {
      models: [model("codex", "gpt-6.1-sol"), model("claude", "claude-fable-5")],
    } satisfies AllModelsListResponse);
    const store = sessionPromptRuntimeStoreLogic.createStore(
      sessionPromptRuntimeInput({
        agentName: "general",
        canPrompt: true,
        effectiveRuntime: { provider: "claude", model: "claude-fable-5" },
        selectedRuntime: { provider: "claude", model: "claude-fable-5", speed: "normal" },
        selectionRevision: 1,
        sessionId: primarySessionFixture.id,
        workspaceId,
      })
    );

    const { result } = renderHook(() => useSessionPromptRuntime(store), { wrapper });

    await waitFor(() => expect(result.current.canSelectRuntime).toBe(true));
    expect(result.current.value).toMatchObject({ provider: "claude", model: "claude-fable-5" });
    // The workspace list is not profile-scoped: gemini stays there but the inventory disables it.
    expect(result.current.catalog.providers).toEqual([
      expect.objectContaining({ id: "codex" }),
      expect.objectContaining({ id: "gemini", disabled: true }),
      expect.objectContaining({ id: "claude", name: "Claude", disabled: true }),
    ]);
    expect(result.current.catalog.providers[0]?.disabled).toBeUndefined();
    expect(result.current.catalog.models.some(entry => entry.provider === "claude")).toBe(false);

    act(() => {
      result.current.onRuntimeChange({
        provider: "codex",
        model: "gpt-6.1-sol",
        reasoning_effort: "",
      });
    });
    expect(result.current.catalog.providers.map(entry => entry.id)).toEqual(["codex", "gemini"]);
  });

  // A continued or forked session is unbound with the runtime its dialog chose as its
  // selection; the composer and its first prompt must use it, not the agent default.
  it("Should prefer an unbound session's selected runtime over the agent default", async () => {
    const workspaceId = workspaceDetailFixture.workspace.id;
    const { queryClient, wrapper } = createHarness();
    queryClient.setQueryData(workspaceKeys.detail(workspaceId), {
      ...workspaceDetailFixture,
      providers: [
        { display_name: "Codex", harness: "acp", name: "codex", runtime_provider: "codex" },
        { display_name: "Claude", harness: "acp", name: "claude", runtime_provider: "claude" },
      ],
    } satisfies WorkspaceDetailPayload);
    queryClient.setQueryData<AgentPayload[]>(agentKeys.list(workspaceId), [
      { name: "general", provider: "codex", model: "gpt-6.1-sol" } as AgentPayload,
    ]);
    queryClient.setQueryData(providerKeys.lists(), {
      providers: [provider("codex", "authenticated"), provider("claude", "authenticated")],
    } satisfies ProviderListResponse);
    queryClient.setQueryData(modelCatalogKeys.allModels("all", undefined, undefined, true), {
      models: [model("codex", "gpt-6.1-sol"), model("claude", "claude-fable-5")],
    } satisfies AllModelsListResponse);
    const store = sessionPromptRuntimeStoreLogic.createStore(
      sessionPromptRuntimeInput({
        agentName: "general",
        canPrompt: true,
        effectiveRuntime: undefined,
        selectedRuntime: { provider: "claude", model: "claude-fable-5", speed: "normal" },
        selectionRevision: 1,
        sessionId: primarySessionFixture.id,
        workspaceId,
      })
    );

    const { result } = renderHook(() => useSessionPromptRuntime(store), { wrapper });

    await waitFor(() => expect(result.current.catalog.loaded).toBe(true));
    expect(result.current.value).toMatchObject({ provider: "claude", model: "claude-fable-5" });
    expect(getSessionPromptRuntimeSnapshot(store)).toEqual({
      provider: "claude",
      model: "claude-fable-5",
    });
  });
});

describe("SessionPromptRuntimeProvider hydration", () => {
  // Invariant: config_option_update changes only the effective model's capabilities,
  // while pending and queued prompt intent remains owned by the interaction store.
  it.each(["acp_option", "none"])(
    "Should follow model-specific thought levels under %s without replacing pending intent",
    async reasoningApply => {
      const workspaceId = workspaceDetailFixture.workspace.id;
      const { queryClient } = createHarness();
      queryClient.setQueryData(workspaceKeys.detail(workspaceId), {
        ...workspaceDetailFixture,
        agents: [],
        providers: [
          { name: "claude", display_name: "Claude", harness: "acp", runtime_provider: "claude" },
        ],
      } satisfies WorkspaceDetailPayload);
      queryClient.setQueryData<AgentPayload[]>(agentKeys.list(workspaceId), []);
      queryClient.setQueryData(providerKeys.lists(), {
        providers: [provider("claude", "authenticated")],
      });
      queryClient.setQueryData(modelCatalogKeys.allModels("all", undefined, undefined, true), {
        models: ["claude-fable-5-1", "claude-fable-5"].map(id => ({
          ...model("claude", id),
          supports_reasoning: true,
          reasoning_apply: reasoningApply,
          reasoning_efforts: id === "claude-fable-5-1" ? [] : ["low", "high"],
        })),
      } satisfies AllModelsListResponse);
      let session: SessionPayload = {
        ...primarySessionFixture,
        workspace_id: workspaceId,
        runtime: {
          ...primarySessionFixture.runtime,
          effective: { provider: "claude", model: "claude-fable-5-1", reasoning_effort: "high" },
          selected: { provider: "claude", model: "claude-fable-5", reasoning_effort: "low" },
          acp_caps: {
            prompt_audio: false,
            prompt_image: false,
            prompt_embedded_context: false,
            supports_fork_session: false,
            supports_load_session: true,
            supports_resume_session: false,
            config_options: [
              {
                id: "deliberation",
                category: "thought_level",
                kind: "select",
                current_value_id: "high",
                values: [{ value: "default" }, { value: "high" }, { value: "future-effort" }],
              },
            ],
          },
        },
      };
      const wrapper = ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>
          <SessionPromptRuntimeProvider session={session} canPrompt>
            {children}
          </SessionPromptRuntimeProvider>
        </QueryClientProvider>
      );
      const { result, rerender } = renderHook(
        () => useSessionPromptRuntime(useSessionPromptRuntimeContext()),
        { wrapper }
      );
      await waitFor(() => expect(result.current.catalog.models).toHaveLength(2));
      expect(
        result.current.catalog.models.find(row => row.id === "claude-fable-5-1")?.efforts
      ).toEqual(reasoningApply === "acp_option" ? ["high", "future-effort"] : []);
      expect(
        result.current.catalog.models.find(row => row.id === "claude-fable-5")?.efforts
      ).toEqual(["low", "high"]);
      expect(result.current.getRuntimeSnapshot()).toEqual({
        provider: "claude",
        model: "claude-fable-5",
        reasoning_effort: "low",
      });
      session = {
        ...session,
        runtime: {
          ...session.runtime,
          acp_caps: {
            ...session.runtime.acp_caps!,
            config_options: [
              { id: "mode", category: "mode", kind: "select", values: [{ value: "default" }] },
            ],
          },
        },
      };
      rerender();
      expect(
        result.current.catalog.models.find(row => row.id === "claude-fable-5-1")?.efforts
      ).toEqual([]);
      expect(result.current.getRuntimeSnapshot()).toEqual({
        provider: "claude",
        model: "claude-fable-5",
        reasoning_effort: "low",
      });
    }
  );

  it("Should cap live thought levels at the effective model's advertised efforts", async () => {
    const workspaceId = workspaceDetailFixture.workspace.id;
    const { queryClient } = createHarness();
    queryClient.setQueryData(workspaceKeys.detail(workspaceId), {
      ...workspaceDetailFixture,
      agents: [],
      providers: [
        { name: "claude", display_name: "Claude", harness: "acp", runtime_provider: "claude" },
      ],
    } satisfies WorkspaceDetailPayload);
    queryClient.setQueryData<AgentPayload[]>(agentKeys.list(workspaceId), []);
    queryClient.setQueryData(providerKeys.lists(), {
      providers: [provider("claude", "authenticated")],
    });
    queryClient.setQueryData(modelCatalogKeys.allModels("all", undefined, undefined, true), {
      models: [
        {
          ...model("claude", "claude-fable-5-1"),
          supports_reasoning: true,
          reasoning_apply: "acp_option",
          reasoning_efforts: ["low", "high", "max"],
        },
        {
          ...model("claude", "claude-fable-5"),
          supports_reasoning: true,
          reasoning_apply: "acp_option",
          reasoning_efforts: ["low", "high"],
        },
      ],
    } satisfies AllModelsListResponse);
    const session: SessionPayload = {
      ...primarySessionFixture,
      workspace_id: workspaceId,
      runtime: {
        ...primarySessionFixture.runtime,
        effective: { provider: "claude", model: "claude-fable-5-1", reasoning_effort: "medium" },
        selected: { provider: "claude", model: "claude-fable-5", reasoning_effort: "low" },
        acp_caps: {
          prompt_audio: false,
          prompt_image: false,
          prompt_embedded_context: false,
          supports_fork_session: false,
          supports_load_session: true,
          supports_resume_session: false,
          config_options: [
            {
              id: "reasoning_effort",
              category: "thought_level",
              kind: "select",
              current_value_id: "medium",
              values: [
                { value: "default" },
                { value: "low" },
                { value: "medium" },
                { value: "high" },
                { value: "max" },
                { value: "future-effort" },
              ],
            },
          ],
        },
      },
    };
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>
        <SessionPromptRuntimeProvider session={session} canPrompt>
          {children}
        </SessionPromptRuntimeProvider>
      </QueryClientProvider>
    );
    const { result } = renderHook(() => useSessionPromptRuntime(useSessionPromptRuntimeContext()), {
      wrapper,
    });

    await waitFor(() => expect(result.current.catalog.models).toHaveLength(2));
    const effective = result.current.catalog.models.find(row => row.id === "claude-fable-5-1");
    // The live ACP list advertises more levels than the model honors; only the
    // model's own levels may reach the slider.
    expect(effective?.efforts).toEqual(["low", "high", "max"]);
    // "medium" is ACP's current value but not a model level → provider default.
    expect(effective?.default_effort).toBe("");
    expect(effective?.reasoning_source).toBe("acp");
    // Non-effective rows keep their own catalog capabilities untouched.
    expect(result.current.catalog.models.find(row => row.id === "claude-fable-5")?.efforts).toEqual(
      ["low", "high"]
    );
  });

  it("Should preserve selected ACP options when mounting and refetching a session", () => {
    const selected = {
      provider: "cursor",
      model: "grok-4.6",
      acp_options: [{ id: "thinking", bool_value: true }],
    };
    let session = {
      ...primarySessionFixture,
      runtime: { ...primarySessionFixture.runtime, selected, selection_revision: 1 },
    };
    const wrapper = ({ children }: { children: ReactNode }) => (
      <SessionPromptRuntimeProvider session={session} canPrompt>
        {children}
      </SessionPromptRuntimeProvider>
    );
    const { result, rerender } = renderHook(() => useSessionPromptRuntimeContext(), { wrapper });
    expect(getSessionPromptRuntimeSnapshot(result.current)?.acp_options).toEqual(
      selected.acp_options
    );
    session = {
      ...session,
      runtime: {
        ...session.runtime,
        selection_revision: 2,
        selected: { ...selected, acp_options: [{ id: "thinking", bool_value: false }] },
      },
    };
    rerender();
    expect(getSessionPromptRuntimeSnapshot(result.current)?.acp_options).toEqual([
      { id: "thinking", bool_value: false },
    ]);
  });

  it("Maps a User-scope session with an empty workspace_id to the @user runtime scope", () => {
    // #2178: a User-scope session reports workspace_id empty; the runtime store
    // must carry the reserved @user selector so the picker is enabled and the
    // save goes through /api/workspaces/@user/sessions/:id/runtime (the same
    // route the CLI uses via sessionWorkspaceRef).
    const userSession: SessionPayload = {
      ...primarySessionFixture,
      scope: "user",
      workspace_id: "",
    };
    const wrapper = ({ children }: { children: ReactNode }) => (
      <SessionPromptRuntimeProvider session={userSession} canPrompt>
        {children}
      </SessionPromptRuntimeProvider>
    );
    const { result } = renderHook(() => useSessionPromptRuntimeContext(), { wrapper });

    const input = result.current.getSnapshot().context.input;
    expect(input.workspaceId).toBe(USER_SCOPE_SELECTOR);
    expect(input.canPrompt).toBe(true);
    expect(input.sessionId).toBe(userSession.id);
  });

  it("Keeps a project session's workspace id unchanged in the runtime store", () => {
    const projectSession: SessionPayload = {
      ...primarySessionFixture,
      scope: "workspace",
      workspace_id: "ws_project_42",
    };
    const wrapper = ({ children }: { children: ReactNode }) => (
      <SessionPromptRuntimeProvider session={projectSession} canPrompt>
        {children}
      </SessionPromptRuntimeProvider>
    );
    const { result } = renderHook(() => useSessionPromptRuntimeContext(), { wrapper });

    const input = result.current.getSnapshot().context.input;
    expect(input.workspaceId).toBe("ws_project_42");
    expect(input.canPrompt).toBe(true);
  });

  it.each(["default", "studio"])(
    "Should save User-scope runtime choices for profile %s",
    async profileName => {
      const { queryClient } = createHarness();
      const profile = profileName === "default" ? undefined : profileName;
      const userSession: SessionPayload = {
        ...primarySessionFixture,
        profile_name: profileName,
        scope: "user",
        workspace_id: "",
      };
      queryClient.setQueryData<AgentPayload[]>(agentKeys.list(USER_SCOPE_SELECTOR, profile), []);
      if (profile) {
        queryClient.setQueryData(providerKeys.lists(), {
          providers: [provider("opencode", "authenticated")],
        } satisfies ProviderListResponse);
      }
      queryClient.setQueryData(providerKeys.lists(profile), {
        providers: [
          { ...provider("claude", "authenticated"), runtime_live_apply: "next_step" },
          provider("codex", "authenticated"),
        ],
      } satisfies ProviderListResponse);
      const catalogKeys = modelCatalogKeys.forComputer(undefined, profile);
      queryClient.setQueryData(catalogKeys.sourceStatus, { sources: [] });
      queryClient.setQueryData(catalogKeys.allModels("all", undefined, undefined, true), {
        models: [model("claude", "claude-sonnet-5-5"), model("codex", "gpt-6-astra")],
      } satisfies AllModelsListResponse);
      const wrapper = ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>
          <SessionPromptRuntimeProvider session={userSession} canPrompt>
            {children}
          </SessionPromptRuntimeProvider>
        </QueryClientProvider>
      );
      const { result } = renderHook(
        () => {
          const store = useSessionPromptRuntimeContext();
          return { store, runtime: useSessionPromptRuntime(store) };
        },
        { wrapper }
      );

      await waitFor(() => expect(result.current.runtime.canSelectRuntime).toBe(true));
      expect(result.current.runtime.availabilityError).toBeNull();
      expect(result.current.runtime.catalog.providers.map(option => option.id)).toEqual([
        "claude",
        "codex",
      ]);
      expect(result.current.runtime.catalog.models.map(option => option.id)).toContain(
        "claude-sonnet-5-5"
      );

      act(() => {
        result.current.runtime.onRuntimeChange({
          provider: "claude",
          model: "claude-sonnet-5-5",
          reasoning_effort: "",
        });
      });
      expect(runtimeSelectionMutation.mutate).toHaveBeenCalledWith(
        expect.objectContaining({ id: userSession.id }),
        expect.objectContaining({ onSuccess: expect.any(Function) })
      );

      const callbacks = runtimeSelectionMutation.mutate.mock.lastCall![1];
      act(() => {
        const selected = { provider: "claude", model: "claude-sonnet-5-5" };
        callbacks.onSuccess({
          badge: "running",
          runtime: { selection_revision: 1, selected, effective: selected },
        });
        callbacks.onSettled();
      });
      expect(result.current.runtime.applyNotice).toEqual({
        text: "Applies at the agent's next step.",
        tone: "neutral",
      });
    }
  );

  it("Should recover User-scope provider availability without fetching workspace detail", async () => {
    const { queryClient, wrapper } = createHarness();
    const workspaceId = USER_SCOPE_SELECTOR;
    const workspaceError = new Error("User scope does not have workspace detail");
    const workspaceRequest = vi.fn(() => HttpResponse.json({}, { status: 400 }));
    const inventory = {
      providers: [provider("claude", "authenticated")],
    } satisfies ProviderListResponse;
    const server = setupServer(
      http.get("*/api/providers", () => HttpResponse.json({}, { status: 403 }), { once: true }),
      http.get("*/api/providers", () => HttpResponse.json(inventory)),
      http.get("*/api/workspaces/:workspaceId", workspaceRequest)
    );
    server.listen({ onUnhandledFrame: "error" });
    onTestFinished(() => server.close());

    await expect(
      queryClient.fetchQuery({
        queryKey: workspaceKeys.detail(workspaceId),
        queryFn: () => Promise.reject(workspaceError),
      })
    ).rejects.toThrow(workspaceError);
    queryClient.setQueryData<AgentPayload[]>(agentKeys.list(workspaceId), []);
    queryClient.setQueryData(modelCatalogKeys.sourceStatus, { sources: [] });
    queryClient.setQueryData(modelCatalogKeys.allModels("all", undefined, undefined, true), {
      models: [model("claude", "claude-sonnet-5-5")],
    } satisfies AllModelsListResponse);
    const store = sessionPromptRuntimeStoreLogic.createStore(
      sessionPromptRuntimeInput({
        agentName: "general",
        canPrompt: true,
        effectiveRuntime: undefined,
        selectedRuntime: undefined,
        selectionRevision: 0,
        sessionId: primarySessionFixture.id,
        workspaceId,
      })
    );
    const { result } = renderHook(() => useSessionPromptRuntime(store), { wrapper });

    await waitFor(() => expect(result.current.availabilityError).not.toBeNull());
    expect(result.current.availabilityError).not.toBe(workspaceError.message);
    expect(result.current.canSelectRuntime).toBe(false);
    act(() => result.current.onRetryProviders());

    await waitFor(() => expect(result.current.canSelectRuntime).toBe(true));
    expect(result.current.availabilityError).toBeNull();
    expect(workspaceRequest).not.toHaveBeenCalled();
  });
});
