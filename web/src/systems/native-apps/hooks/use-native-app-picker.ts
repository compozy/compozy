import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { foldSearchText, searchTextIncludes } from "@compozy/ui";

import { agentsListOptions } from "@/systems/agent";
import { useSelectedWorkspaceId, workspacesListOptions } from "@/systems/workspace";

import { nativeAppName } from "../lib/app-name";
import type { InstalledNativeApp, NativeAppHolder } from "../types";

/** One agent of one project, and the installed apps that match the search. */
export function useNativeAppPicker(
  profile: string,
  initial: NativeAppHolder | null,
  apps: readonly InstalledNativeApp[]
) {
  const selectedWorkspace = useSelectedWorkspaceId();
  const [choice, setChoice] = useState<NativeAppHolder>(
    initial ?? { agentName: "", workspaceId: selectedWorkspace ?? "" }
  );
  const [query, setQuery] = useState("");

  const projects = useQuery(workspacesListOptions()).data ?? [];
  const workspaceId = projects.some(item => item.id === choice.workspaceId)
    ? choice.workspaceId
    : "";
  const agentsQuery = useQuery(agentsListOptions(workspaceId || null, profile));
  const agents = agentsQuery.data ?? [];
  const agent = agents.find(item => item.name === choice.agentName) ?? agents[0];
  const holder: NativeAppHolder | null = agent ? { agentName: agent.name, workspaceId } : null;

  const wanted = foldSearchText(query.trim());
  const found = apps.filter(app => searchTextIncludes(nativeAppName(app), wanted));

  return {
    projects,
    workspaceId,
    agents,
    agentsState: agentsQuery.isLoading
      ? ("loading" as const)
      : agentsQuery.error && !agentsQuery.data
        ? ("failed" as const)
        : agents.length === 0
          ? ("none" as const)
          : ("ready" as const),
    retryAgents: () => void agentsQuery.refetch(),
    holder,
    query,
    setQuery,
    /** The same agent name can exist in the next project, so the choice stays. */
    chooseProject: (id: string) => setChoice(current => ({ ...current, workspaceId: id })),
    chooseAgent: (name: string) => setChoice({ agentName: name, workspaceId }),
    available: found.filter(app => !app.refusal),
    refused: found.filter(app => app.refusal),
  };
}

export type NativeAppPickerView = ReturnType<typeof useNativeAppPicker>;
