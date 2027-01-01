import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_actions";
import { sessionWindowInstanceKey } from "@/systems/os/lib/session-window-identity";
import { use, useEffect, useRef, type RefObject } from "react";
import { useNavigate } from "@tanstack/react-router";
import { useSelector } from "@xstate/store-react";
import { toast } from "@compozy/ui";
import {
  AUTO_COMPUTER_ID,
  isAutoComputerId,
  isRemoteComputerId,
  LOCAL_COMPUTER_ID,
  normalizeComputerId,
  type ComputerId,
} from "@/lib/computer-scope";
import { createClientId } from "@/lib/client-id";
import { useWorktreeScopeId } from "@/hooks/use-window-scope";
import type { AgentPayload } from "@/systems/agent";
import { computerPlacementRequest, type ComputerPlacementInput } from "@/systems/computers";
import { OsShellContext, type OsShellHandle } from "@/systems/os";
import type { TerminalQuote } from "@/systems/terminal/parts";
import { ownerDataScope, windowBindingValue, type DestinationKind } from "@/systems/workspace";

import type { CreatedSessionPayload } from "../adapters/session-api";
import { sessionCreateBinding } from "../lib/session-create-binding";
import { activateCreatedSessionWorkspace } from "../lib/session-create-navigation";
import { writeLastSessionProject } from "../lib/session-create-target";
import {
  claimPendingTerminalQuoteForCreate,
  restorePendingTerminalQuoteAfterFailedCreate,
  stageChosenSessionTerminalQuote,
} from "../lib/session-terminal-quote";
import { sessionRowKeyFor } from "../lib/session-row-ref";
import { sessionStore } from "../stores/session-store";
import type { SessionCreateStore, SessionCreateError } from "../stores/session-create-store";
import type { CreateSessionParams } from "../types";
import { useCreateSession } from "./use-session-actions";
import type { SessionEnvironmentModel } from "./use-session-environment";
import type { SessionCreateTarget } from "./use-session-create-target";
import { resolveSessionWindowOrder, sessionSidebarStore } from "./use-session-sidebar-state";
import type { SessionWindowComputerScope } from "../lib/session-sidebar-scope";

interface UseSessionCreateSubmitOptions {
  agents: readonly AgentPayload[];
  binding: ReturnType<typeof sessionCreateBinding>;
  computerId?: ComputerId;
  /** What the Auto preview asked. The create sends the same fields. */
  placementInput: ComputerPlacementInput;
  environment: SessionEnvironmentModel;
  environmentWorkspaceId: string;
  runtimeWorkspaceId: string | null;
  /** The workspace the shell acts in; a session created elsewhere switches to its own. */
  actingWorkspaceId: string | null;
  scope: DestinationKind;
  store: SessionCreateStore;
  /** The inline picks: the profile that owns the session and the All-projects target. */
  target: Pick<SessionCreateTarget, "projectAxis" | "projectValue" | "profileAxis" | "profile">;
}

/** How a created session lands: in place under All projects, else today's switch. */
interface SessionLanding {
  computerId: ComputerId;
  scope: DestinationKind;
  currentWorkspaceId: string | null;
  /** The All-projects picker value to remember; `null` outside All projects. */
  allProjectsTarget: string | null;
  /** Active window computer scope; offers "Show in list" if created outside it (`R17`). */
  windowComputerScope?: SessionWindowComputerScope;
  onShowInList?: () => void;
}

type SessionCreateFlow = ReturnType<SessionCreateStore["getSnapshot"]>["context"];

type ValidatedSessionCreate =
  | { ok: false; message: SessionCreateError }
  | {
      ok: true;
      agentName: string;
      pendingPrompt: string | null;
      request: CreateSessionParams;
    };

export function useSessionCreateSubmit({
  agents,
  binding,
  computerId = LOCAL_COMPUTER_ID,
  placementInput,
  environment,
  environmentWorkspaceId,
  runtimeWorkspaceId,
  actingWorkspaceId,
  scope,
  store,
  target,
}: UseSessionCreateSubmitOptions): () => void {
  const navigate = useNavigate();
  const shell = use(OsShellContext);
  const fallbackScopeId = useWorktreeScopeId();
  const createSession = useCreateSession();
  const scopedComputerId = normalizeComputerId(computerId);
  const isAuto = isAutoComputerId(scopedComputerId);
  const isRemote = isRemoteComputerId(scopedComputerId);
  const flow = useSelector(store, snapshot => snapshot.context);
  const pendingSubmit = flow.pendingSubmit;
  const worktreeId = environment.worktreeId;
  const createSessionAsync = createSession.mutateAsync;
  const profile =
    target.profileAxis || (isRemote && target.profile.trim() !== "") ? target.profile : undefined;
  const autoCreateKey = useRef<{ request: string; key: string } | null>(null);
  const allProjectsTarget = target.projectAxis ? target.projectValue : null;

  useEffect(() => {
    if (!pendingSubmit) return;
    if (environment.status === "creating" || environment.status === "pending") return;
    if (environment.status !== "ready" || !worktreeId) {
      restorePendingTerminalQuoteAfterFailedCreate(pendingSubmit.terminalQuote);
      store.trigger.environmentSettled({});
      return;
    }
    const { agentName, pendingPrompt, request, terminalQuote, workspaceId } = pendingSubmit;
    const windowScope = landingWindowScope(shell, fallbackScopeId);
    store.trigger.submissionRequested({
      agentName,
      workspaceId,
      execute: () =>
        executeCreatedSession(
          createSessionAsync({
            ...request,
            ...(isRemote ? { computerId: scopedComputerId } : {}),
            worktree: worktreeId,
            ...(profile ? { profile } : {}),
          }),
          pendingPrompt,
          terminalQuote,
          scopedComputerId
        ),
      navigate: session =>
        openCreatedSession(
          session,
          {
            computerId: scopedComputerId,
            scope,
            currentWorkspaceId: actingWorkspaceId,
            allProjectsTarget,
            ...windowScope,
          },
          navigate,
          shell
        ),
    });
  }, [
    allProjectsTarget,
    createSessionAsync,
    environment.status,
    fallbackScopeId,
    isRemote,
    navigate,
    pendingSubmit,
    profile,
    actingWorkspaceId,
    scope,
    scopedComputerId,
    shell,
    store,
    worktreeId,
  ]);

  return () => {
    if (flow.operation.status !== "idle" || pendingSubmit !== null) return;
    const validated = validateSessionCreate(flow, binding, agents);
    if (!validated.ok) {
      store.trigger.validationFailed({ message: validated.message });
      return;
    }
    const ownsProject = !isRemoteComputerId(placementInput.projectComputerId);
    if (scope === "project" && !isRemote && (!isAuto || ownsProject)) {
      const readiness = environment.ensureReady();
      if (readiness === "blocked") {
        store.trigger.validationFailed({
          message: { code: "environment" },
        });
        return;
      }
      if (readiness === "materializing") {
        store.trigger.environmentAwaited({
          agentName: validated.agentName,
          pendingPrompt: validated.pendingPrompt,
          previousEnvironment: (flow.draft.environment.kind === "new"
            ? flow.draft.environment.previous
            : undefined) ?? { kind: "root" },
          request: validated.request,
          terminalQuote: claimPendingTerminalQuoteForCreate(),
          workspaceId: runtimeWorkspaceId ?? environmentWorkspaceId,
        });
        return;
      }
    }
    const terminalQuote = claimPendingTerminalQuoteForCreate();
    const windowScope = landingWindowScope(shell, fallbackScopeId);
    const requestPayload = isAuto
      ? autoCreateRequest(validated.request, placementInput, autoCreateKey)
      : { ...validated.request, ...(profile ? { profile } : {}) };
    const destinationWorktreeId = isRemote
      ? flow.fixedComputer && runtimeWorkspaceId === flow.target.project
        ? flow.target.remoteWorktreeId
        : undefined
      : worktreeId;
    store.trigger.submissionRequested({
      agentName: validated.agentName,
      workspaceId: runtimeWorkspaceId ?? "",
      execute: () =>
        executeCreatedSession(
          createSessionAsync({
            ...requestPayload,
            ...(isRemote ? { computerId: scopedComputerId } : {}),
            ...(scope === "project" && !isAuto && destinationWorktreeId
              ? { worktree: destinationWorktreeId }
              : {}),
          }),
          validated.pendingPrompt,
          terminalQuote,
          scopedComputerId
        ),
      navigate: session => {
        autoCreateKey.current = null;
        return openCreatedSession(
          session,
          {
            computerId: isAuto ? LOCAL_COMPUTER_ID : scopedComputerId,
            scope,
            currentWorkspaceId: actingWorkspaceId,
            allProjectsTarget,
            ...windowScope,
          },
          navigate,
          shell
        );
      },
    });
  };
}

/**
 * The create of an Auto session: the fields of the preview, and a key. The daemon returns the same
 * session for the same key, so a repeat after a lost answer does not start a second one. A changed
 * request gets a new key.
 */
function autoCreateRequest(
  request: CreateSessionParams,
  placementInput: ComputerPlacementInput,
  lastCreate: RefObject<{ request: string; key: string } | null>
): CreateSessionParams & { profile?: string } {
  const body = {
    ...request,
    // The placement fields own the folder. A folder of this computer does not go with a remote project.
    folder_id: undefined,
    ...computerPlacementRequest(placementInput),
    computer: AUTO_COMPUTER_ID,
    ...(placementInput.profile ? { profile: placementInput.profile } : {}),
  };
  const serialized = JSON.stringify(body);
  if (lastCreate.current?.request !== serialized) {
    lastCreate.current = { request: serialized, key: createClientId() };
  }
  return { ...body, idempotency_key: lastCreate.current.key };
}

function landingWindowScope(
  shell: OsShellHandle | null,
  fallbackScopeId: string
): Pick<SessionLanding, "windowComputerScope" | "onShowInList"> {
  const scopeId = shell?.manager.getState().focusedId ?? fallbackScopeId;
  const { byScope } = sessionSidebarStore.getSnapshot().context;
  const { computerScope } = resolveSessionWindowOrder(byScope, scopeId);
  return {
    windowComputerScope: computerScope,
    onShowInList: () =>
      sessionSidebarStore.trigger.computerScopeChanged({ scopeId, computerScope: "all" }),
  };
}

function validateSessionCreate(
  flow: SessionCreateFlow,
  binding: ReturnType<typeof sessionCreateBinding>,
  agents: readonly AgentPayload[]
): ValidatedSessionCreate {
  if (!binding)
    return {
      ok: false,
      message: { code: "destination" },
    };
  const agentName = flow.draft.agentName.trim();
  if (agentName.length === 0 || !agents.some(agent => agent.name === agentName)) {
    return {
      ok: false,
      message: { code: "agent" },
    };
  }
  const sessionName = flow.draft.sessionName.trim();
  const folderId = flow.draft.folderId.trim();
  return {
    ok: true,
    agentName,
    pendingPrompt: flow.pendingPrompt,
    request: {
      agent_name: agentName,
      ...binding,
      ...(sessionName ? { name: sessionName } : {}),
      ...(folderId ? { folder_id: folderId } : {}),
    },
  };
}

async function openCreatedSession(
  session: CreatedSessionPayload,
  landing: SessionLanding,
  navigate: ReturnType<typeof useNavigate>,
  shell: OsShellHandle | null
): Promise<void> {
  // Named before the workspace switch: the route reconciliation that lands it — after the
  // target workspace hydrates — prefers the operator's existing Session window (#825).
  const actualComputerId = normalizeComputerId(session.computer_id ?? landing.computerId);
  shell?.coordinator.noteCreatedSession(sessionWindowInstanceKey(session.id, actualComputerId));
  if (
    landing.windowComputerScope &&
    landing.windowComputerScope !== "all" &&
    landing.windowComputerScope !== actualComputerId &&
    landing.onShowInList
  ) {
    const showInList = landing.onShowInList;
    toast.message(
      m.session_actions_session_started_outside_this_computer_scope({}, { locale: getLocale() }),
      {
        action: {
          label: m.session_actions_show_in_list({}, { locale: getLocale() }),
          onClick: showInList,
        },
      }
    );
  }
  if (isRemoteComputerId(actualComputerId)) {
    await navigate({
      to: "/agents/$name/sessions/$id",
      params: { name: session.agent_name, id: session.id },
      search: {
        computer: actualComputerId,
        ...(session.workspace_id
          ? { workspace: windowBindingValue(ownerDataScope(session.workspace_id)) }
          : {}),
      },
    });
    return;
  }
  if (landing.allProjectsTarget !== null) {
    // All projects stays on: the session opens in place, bound to its own scope.
    writeLastSessionProject(landing.allProjectsTarget);
    await navigate({
      to: "/agents/$name/sessions/$id",
      params: { name: session.agent_name, id: session.id },
      search: { workspace: windowBindingValue(ownerDataScope(session.workspace_id)) },
    });
    return;
  }
  activateCreatedSessionWorkspace(session, landing.currentWorkspaceId, {
    skip: landing.scope === "user",
  });
  await navigate({
    to: "/agents/$name/sessions/$id",
    params: { name: session.agent_name, id: session.id },
  });
}

async function executeCreatedSession(
  create: Promise<CreatedSessionPayload>,
  pendingPrompt: string | null,
  quote: TerminalQuote | null,
  computerId: ComputerId
): Promise<CreatedSessionPayload> {
  try {
    const session = await create;
    const sessionKey = sessionRowKeyFor({
      id: session.id,
      computerId: session.computer_id ?? computerId,
    });
    if (quote) stageChosenSessionTerminalQuote(sessionKey, quote);
    if (pendingPrompt?.trim()) {
      sessionStore.trigger.firstPromptQueued({
        sessionId: sessionKey,
        text: pendingPrompt,
      });
    }
    return session;
  } catch (error) {
    restorePendingTerminalQuoteAfterFailedCreate(quote);
    throw error;
  }
}
