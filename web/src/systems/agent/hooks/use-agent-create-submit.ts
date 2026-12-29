import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { PROFILE_IDENTITY_SWATCHES, useProfileReadScope } from "@/systems/profiles";
import type { RuntimeProviderOption } from "@/systems/runtime";

import type {
  AgentCreateDialogStore,
  AgentCreateFlow,
  AgentCreateOutcome,
} from "./agent-create-dialog-logic";
import { errorMessage } from "./agent-create-dialog-logic";
import { useCreateAgent, useDuplicateAgent } from "./use-agents";
import { useCreateAgentInstance } from "./use-agent-instances";
import {
  AGENT_PLACE_LATER,
  agentCreateAppearance,
  buildCreateAgentParams,
  buildDuplicateAgentParams,
  validateAgentCreateDraft,
  type AgentCreateDialogDraft,
} from "../lib/agent-create-draft";
import type { AgentInstanceCapacity } from "../lib/agent-instance";
import type { LooksInUse } from "../lib/agent-look-model";
import type { AgentPayload } from "../types";

interface AgentCreateSubmitArgs {
  activeWorkspaceId: string | undefined;
  dialogStore: AgentCreateDialogStore;
  draft: AgentCreateDialogDraft;
  flow: AgentCreateFlow;
  instanceCapacity: AgentInstanceCapacity;
  /** The other agents, so the first head is the one that the screen shows. */
  looksInUse: LooksInUse;
  providerOptions: RuntimeProviderOption[];
  providersError: string | null;
  providersLoading: boolean;
}

/** Sends the draft: create or duplicate, then the first instance when an always-on agent can start. */
export function useAgentCreateSubmit({
  activeWorkspaceId,
  dialogStore,
  draft: storedDraft,
  flow,
  instanceCapacity,
  looksInUse,
  providerOptions,
  providersError,
  providersLoading,
}: AgentCreateSubmitArgs) {
  const locale = useLocale();

  const draft = { ...storedDraft, appearance: agentCreateAppearance(storedDraft, looksInUse) };
  const { destination } = useProfileReadScope();
  const { mutateAsync: createAgent } = useCreateAgent();
  const { mutateAsync: duplicateAgent } = useDuplicateAgent();
  const { mutateAsync: createInstance } = useCreateAgentInstance();

  const validationContext = {
    hasActiveWorkspace: Boolean(activeWorkspaceId),
    providerOptions,
    providersError,
    providersLoading,
  };

  /** Starts the first instance, unless Decide later or a shown block says it can't start. */
  const startFirstInstance = async (
    agent: AgentPayload,
    definitionWorkspace?: string,
    profile?: string
  ): Promise<AgentCreateOutcome> => {
    const provider = providerOptions.find(option => option.id === draft.provider);
    const skipped =
      draft.kind !== "always_on" ||
      draft.place === AGENT_PLACE_LATER ||
      instanceCapacity.reached ||
      provider?.needs_auth === true;
    if (skipped) return { agent, landing: "agent", workspace: definitionWorkspace || "@user" };
    try {
      await createInstance({ agent: agent.name, workspace: draft.place, profile });
      return { agent, landing: "sessions", workspace: draft.place };
    } catch (cause) {
      return {
        agent,
        landing: "agent",
        workspace: definitionWorkspace || "@user",
        startError: errorMessage(cause, m.agent_this_agent_couldnt_start({}, { locale })),
      };
    }
  };

  const reject = (fallback: string) => {
    const { fields } = validateAgentCreateDraft(draft, validationContext, locale);
    dialogStore.trigger.submissionRejected({
      error: Object.values(fields).find(field => field && field.length > 0) ?? fallback,
    });
  };

  const submitDuplicate = (source: AgentPayload, sourceProfile?: string) => {
    const profile = sourceProfile ?? destination;
    const params = buildDuplicateAgentParams(
      source,
      draft,
      activeWorkspaceId,
      validationContext,
      locale,
      PROFILE_IDENTITY_SWATCHES.map(swatch => swatch.value)
    );
    if (!params)
      return reject(m.agent_fix_the_highlighted_fields_before_duplicating_an_agent({}, { locale }));
    dialogStore.trigger.submissionRequested({
      execute: async () =>
        startFirstInstance(
          await duplicateAgent({ sourceName: source.name, params, profile }),
          params.workspace,
          profile
        ),
      failureMessage: m.agent_failed_to_duplicate_agent({}, { locale }),
    });
  };

  const submitCreate = () => {
    const params = buildCreateAgentParams(
      draft,
      activeWorkspaceId,
      validationContext,
      PROFILE_IDENTITY_SWATCHES.map(swatch => swatch.value),
      locale
    );
    if (!params)
      return reject(m.agent_fix_the_highlighted_fields_before_creating_an_agent({}, { locale }));
    dialogStore.trigger.submissionRequested({
      execute: async () =>
        startFirstInstance(await createAgent({ params, profile: destination }), params.workspace),
      failureMessage: m.agent_failed_to_create_agent_9({}, { locale }),
    });
  };

  return () => {
    if (flow.status !== "editing" && flow.status !== "failed") return;
    if (flow.kind === "duplicate") submitDuplicate(flow.source, flow.profile);
    else submitCreate();
  };
}
