import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { hasActivePrompt } from "../lib/session-running";
import { sessionScopedDetailOptions } from "../lib/query-options";

import type { RuntimeSpeed } from "@/lib/api-contract";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { type AgentPayload, useAgents } from "@/systems/agent";
import type { RuntimeSelectorValue } from "@/systems/runtime";
import { USER_SCOPE_SELECTOR } from "@/systems/workspace";

import {
  resolveSessionContinueRuntime,
  sessionContinueRequest,
  SESSION_CONTINUE_DEFAULT_ROUTE,
  type SessionContinueRuntimeOverride,
} from "../lib/session-continue-runtime";
import { sessionDeriveRouteOptions } from "../lib/session-derive-view";
import type { SessionPayload } from "../types";
import { useSessionContinueRuntimeOptions } from "./use-session-continue-runtime-options";
import {
  landDerivedSession,
  sessionDeriveFailureText,
  type SessionDerivePlacementHandlers,
  useSessionContinue,
  useSessionDeriveAbort,
  useSessionDeriveIdempotencyKey,
  useSessionDerivePreview,
} from "./use-session-derive";
import { useSessionDeriveCommittedChild } from "./use-session-derive-committed-child";

export { SESSION_CONTINUE_DEFAULT_ROUTE } from "../lib/session-continue-runtime";

/** Superset's rule: the first agent that is not the source's, else the source's own. */
export function defaultContinueAgentName(
  agents: readonly AgentPayload[],
  sourceAgentName: string
): string {
  const source = sourceAgentName.trim();
  return agents.find(agent => agent.name !== source)?.name ?? source;
}

function continueScope(source: SessionPayload, workspaceId: string) {
  const { computerId } = source;
  const remote = isRemoteComputerId(computerId);
  const userScope = workspaceId === "" || workspaceId === USER_SCOPE_SELECTOR;
  return {
    scope: { computerId, profile: remote || userScope ? source.profile_name : undefined },
    replaceSource: !remote || source.supports_source_replacement === true,
  };
}

export interface UseSessionContinueDialogInput {
  source: SessionPayload;
  workspaceId: string;
  open: boolean;
  onClose: () => void;
  placement: SessionDerivePlacementHandlers;
}

function useContinueSourceTurn(
  source: SessionPayload,
  open: boolean,
  replaceSource: boolean,
  preview: ReturnType<typeof useSessionDerivePreview>
) {
  // The measurement only informs Continue; when it failed or timed out the request still goes.
  // The host keeps the original source snapshot. Follow only the source that the preview reported as busy.
  const busyPreview = replaceSource && preview.preview?.source_turn_in_progress === true;
  const liveSource = useQuery({
    ...sessionScopedDetailOptions(
      source.id,
      { profile: source.profile_name },
      {
        enabled: open && busyPreview,
        computerId: source.computerId,
      }
    ),
    staleTime: 0,
    select: hasActivePrompt,
  });
  // Wait for a fresh read. If that read fails, the daemon still checks the turn on submit.
  const waitingForTurn =
    busyPreview &&
    (!liveSource.isFetchedAfterMount || (!liveSource.isError && liveSource.data === true));
  return {
    waitingForTurn,
    previewView:
      busyPreview && !waitingForTurn && "turnInProgress" in preview.view
        ? { ...preview.view, turnInProgress: false }
        : preview.view,
  };
}

/**
 * Continue-dialog state: agent (defaulted), an explicit runtime XOR a declared
 * route, an optional first message, the measured
 * preview, and the submit. Nothing is created until Continue.
 */
export function useSessionContinueDialog({
  source,
  workspaceId,
  open,
  onClose,
  placement: handlers,
}: UseSessionContinueDialogInput) {
  const locale = useLocale();

  const { scope, replaceSource } = continueScope(source, workspaceId);
  const agentsQuery = useAgents(workspaceId, { enabled: open, ...scope });
  const agents = (agentsQuery.data ?? []).filter(agent => agent.kind !== "always_on");
  const [chosenAgent, setChosenAgent] = useState<string | null>(null);
  const [runtime, setRuntime] = useState<SessionContinueRuntimeOverride | null>(null);
  const [route, setRoute] = useState(SESSION_CONTINUE_DEFAULT_ROUTE);
  const [message, setMessage] = useState("");
  const placement = "this-window";
  const [submitError, setSubmitError] = useState<string | null>(null);
  const [runtimeValidationRequested, setRuntimeValidationRequested] = useState(false);
  const idempotencyKey = useSessionDeriveIdempotencyKey();
  const preview = useSessionDerivePreview(workspaceId, source.id, { enabled: open, ...scope });
  const mutation = useSessionContinue();
  const abort = useSessionDeriveAbort();
  const committedChild = useSessionDeriveCommittedChild({
    workspaceId,
    computerId: scope.computerId,
    placement,
    handlers,
    onClose,
  });

  const agentName = chosenAgent ?? defaultContinueAgentName(agents, source.agent_name);
  const agent = agents.find(candidate => candidate.name === agentName);
  const routes = sessionDeriveRouteOptions(agent?.fallback_chain, locale);
  const selectedRoute = routes.some(option => option.route === route)
    ? route
    : SESSION_CONTINUE_DEFAULT_ROUTE;
  const runtimeOptions = useSessionContinueRuntimeOptions(workspaceId, open, scope);
  const selection = resolveSessionContinueRuntime(
    {
      agent,
      override: runtime,
      models: runtimeOptions.models,
      providers: runtimeOptions.providers,
      route: selectedRoute,
    },
    locale
  );
  const isSubmitting = mutation.isPending;
  const { waitingForTurn, previewView } = useContinueSourceTurn(
    source,
    open,
    replaceSource,
    preview
  );
  const canSubmit = !isSubmitting && !waitingForTurn && preview.settled && agent !== undefined;

  const selectAgent = (next: string) => {
    setChosenAgent(next);
    // Runtime and route are scoped to the agent; a new agent starts from its defaults.
    setRuntime(null);
    setRoute(SESSION_CONTINUE_DEFAULT_ROUTE);
    setSubmitError(null);
    setRuntimeValidationRequested(false);
  };

  const submit = () => {
    if (!canSubmit) return;
    if (selection.error) {
      setRuntimeValidationRequested(true);
      return;
    }
    const request = sessionContinueRequest(
      { agentName, replaceSource, idempotencyKey, message, route: selectedRoute },
      selection.request
    );
    setSubmitError(null);
    setRuntimeValidationRequested(false);
    mutation.mutate(
      { workspaceId, sourceId: source.id, request, signal: abort.next(), ...scope },
      {
        onSuccess: result => {
          if (result.derived.child_deleted || !result.session) {
            setSubmitError(
              m.session_actions_the_session_this_request_already_created_was_deleted({}, { locale })
            );
            return;
          }
          onClose();
          landDerivedSession(result, placement, handlers);
        },
        onError: error => {
          committedChild.noteFailure(error);
          setSubmitError(sessionDeriveFailureText(error, locale));
        },
      }
    );
  };

  return {
    agents,
    replaceSource,
    agentsLoading: agentsQuery.isLoading,
    agentsError: agentsQuery.error?.message ?? null,
    agentName,
    selectAgent,
    runtimeSelectorValue: selection.value,
    runtimeSpeed: selection.speed,
    runtimeOptions,
    onRuntimeChange: (value: RuntimeSelectorValue, speed?: RuntimeSpeed) =>
      setRuntime({ value, speed: speed ?? selection.speed }),
    onRuntimeSpeedChange: (speed: RuntimeSpeed) => setRuntime({ value: selection.value, speed }),
    routes,
    route: selectedRoute,
    onRouteChange: setRoute,
    message,
    onMessageChange: setMessage,
    previewView,
    waitingForTurn,
    retryPreview: preview.retry,
    submitError: (runtimeValidationRequested ? selection.error : null) ?? submitError,
    isSubmitting,
    canSubmit,
    submit,
    /** Stops waiting on a running submit; the dialog then closes like any cancel. */
    cancel: () => {
      abort.cancel();
      mutation.reset();
    },
    committedChild,
  };
}

export type SessionContinueDialogModel = ReturnType<typeof useSessionContinueDialog>;
