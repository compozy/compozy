import { useQuery } from "@tanstack/react-query";
import * as m from "@compozy/i18n/messages/desktop_apps";
import { useLocale } from "@compozy/i18n/react";

import { useAgentIdentityView } from "@/systems/agent";
import { workspacesListOptions } from "@/systems/workspace";

import type { NativeAppHolder } from "../types";

/** The face of an agent and the name of its project. Every block shares the same two reads. */
export function useHolderName(profile: string, { agentName, workspaceId }: NativeAppHolder) {
  const locale = useLocale();
  const agent = useAgentIdentityView(agentName, { workspace: workspaceId, profile });
  const projects = useQuery(workspacesListOptions());
  if (!workspaceId) return { agent, project: m.desktop_apps_user_scope({}, { locale }) };
  const project = projects.data?.find(item => item.id === workspaceId)?.name;
  return { agent, project: project ?? workspaceId };
}
