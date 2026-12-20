import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/shell_commands";
import { useState } from "react";

import { useAgentCreateDialog, useAgents } from "@/systems/agent";
import { useSessionCatalogStreams, useSessionCreateDialogController } from "@/systems/session";

import {
  publishAttentionEdge,
  publishMCPAuthGrantRejection,
  publishOperatorNotification,
} from "../lib/attention-edge-bus";
import {
  useActiveWorkspace,
  useUserHomeDir,
  useWorkspace,
  useWorktreeCatalogStream,
  useWorktrees,
} from "@/systems/workspace";

/**
 * Desktop-shell view model: the surviving responsibilities of the deleted
 * `use-app-layout` — workspace resolution, session-catalog stream mounts, and
 * the session/agent create dialog wiring (sidebar state is gone with the
 * sidebar).
 */
export function useDesktopShellModel(
  {
    workspaces,
    registeredWorkspaces,
    hasWorkspaces,
    activeWorkspace,
    activeWorkspaceId,
    runtimeWorkspace,
    runtimeWorkspaceId,
    desktopWorkspace,
    desktopWorkspaceId,
    breadthMode,
    focus,
    dataScope,
    pending,
    chip,
    rememberedWorkspace,
    setActiveWorkspaceId,
    focusDestination,
    enableAllProjects,
    toggleAllProjects,
    isLoading: areWorkspacesLoading,
    isError: workspacesError,
  }: ReturnType<typeof useActiveWorkspace>,
  {
    continuityStreamsEnabled = true,
  }: {
    continuityStreamsEnabled?: boolean;
  } = {}
) {
  const locale = useLocale();

  const { data: agents } = useAgents(runtimeWorkspaceId, {
    enabled: runtimeWorkspaceId !== null,
  });
  const projectWorkspaceDetail = useWorkspace(activeWorkspaceId ?? "", {
    enabled: activeWorkspaceId !== null,
  });
  const workspaceAgents = runtimeWorkspaceId === null ? undefined : agents;
  const [isWorkspaceSetupOpen, setWorkspaceSetupOpen] = useState(false);
  const [worktreeCreateWorkspaceId, setWorktreeCreateWorkspaceId] = useState<string | null>(null);
  // Attention edges leave the stream through the module-level bus so the
  // notifier can subscribe without ever reopening this connection.
  const sessionCatalogStreamStatus = useSessionCatalogStreams({
    enabled: continuityStreamsEnabled,
    onAttentionEdge: publishAttentionEdge,
    onOperatorNotification: publishOperatorNotification,
    onMCPAuthGrantRejected: publishMCPAuthGrantRejection,
  });

  // One catalog subscription per shell; the query stays the snapshot authority
  // and this only reconciles workspace-qualified invalidations into it.
  // WebSockets do not consume the HTTP connection budget. Window visibility
  // and authority handshakes must not tear down this catalog subscription.
  const worktreeCatalogStreamStatus = useWorktreeCatalogStream(workspaces, {
    enabled: hasWorkspaces,
  });
  const activeWorktrees = useWorktrees(activeWorkspaceId, { enabled: activeWorkspaceId !== null });
  const userHomeDir = useUserHomeDir();
  const sessionCreate = useSessionCreateDialogController();
  const agentCreate = useAgentCreateDialog({
    activeWorkspace,
    workspaceProviders: projectWorkspaceDetail.data?.providers ?? [],
    workspaceProvidersLoading: activeWorkspaceId !== null && projectWorkspaceDetail.isLoading,
    workspaceProvidersError: projectWorkspaceDetail.error
      ? describeWorkspaceProviderError(projectWorkspaceDetail.error, locale)
      : null,
  });

  return {
    workspaces,
    registeredWorkspaces,
    hasWorkspaces,
    activeWorkspace,
    activeWorkspaceId,
    runtimeWorkspace,
    runtimeWorkspaceId,
    desktopWorkspace,
    desktopWorkspaceId,
    breadthMode,
    focus,
    dataScope,
    pending,
    chip,
    rememberedWorkspace,
    workspaceAgents,
    workspaceProfileHints: projectWorkspaceDetail.data?.profile_hints ?? [],
    setActiveWorkspaceId,
    focusDestination,
    enableAllProjects,
    toggleAllProjects,
    areWorkspacesLoading,
    workspacesError,
    sessionCatalogStreamStatus,
    isWorkspaceSetupOpen,
    setWorkspaceSetupOpen,
    openWorkspaceSetup: () => setWorkspaceSetupOpen(true),
    sessionCreate,
    agentCreate,
    userHomeDir,
    worktreeCatalogStreamStatus,
    worktreeListing: activeWorktrees.data,
    worktreeCreateWorkspaceId,
    setWorktreeCreateWorkspaceId,
    openWorktreeCreate: (workspaceId: string) => setWorktreeCreateWorkspaceId(workspaceId),
  };
}

export type DesktopShellModel = ReturnType<typeof useDesktopShellModel>;

function describeWorkspaceProviderError(error: unknown, locale: Locale = getLocale()): string {
  if (error instanceof Error && error.message.trim().length > 0) {
    return error.message;
  }
  return m.shell_commands_couldnt_load_this_projects_agent_providers({}, { locale });
}
