import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { useAgents } from "@/systems/agent";
import type { WorkspaceSetupCollection, WorkspaceSetupDefaultsModel } from "@/systems/workspace";

/** Loads the agent catalog that seed the workspace setup dialog. */
export function useWorkspaceSetupDefaults(enabled = true): WorkspaceSetupDefaultsModel {
  const locale = useLocale();
  const agentsQuery = useAgents(undefined, { enabled });

  return {
    agents: workspaceSetupCollection(
      agentsQuery.data,
      agentsQuery.isLoading,
      agentsQuery.error,
      m.shell_commands_could_not_load_agents({}, { locale })
    ),
  };
}

function workspaceSetupCollection<T>(
  entries: T[] | undefined,
  isLoading: boolean,
  error: unknown,
  fallbackMessage: string
): WorkspaceSetupCollection<T> {
  if (isLoading) return { state: "loading" };
  if (error) {
    return {
      state: "error",
      message:
        error instanceof Error && error.message.trim() !== "" ? error.message : fallbackMessage,
    };
  }
  return { state: "ready", entries: entries ?? [] };
}
