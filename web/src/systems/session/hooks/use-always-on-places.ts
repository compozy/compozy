import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { GLOBAL_SCOPE, type AgentPlaceOption } from "@/systems/agent";
import { useActiveWorkspace } from "@/systems/workspace";

import {
  prefillSessionProject,
  readLastSessionProject,
  sessionProjectOptions,
} from "../lib/session-create-target";

/**
 * Where an always-on agent can live when the list spans several places: Global and
 * every project, preselected like New session (the remembered focus, then the
 * last project used from All projects, then the first project).
 */
export function useAlwaysOnPlaces(): {
  places: AgentPlaceOption[];
  preselected: string;
  /** The first project read is in flight: the places and the preselection aren't final yet. */
  pending: boolean;
  /** Present when the first project read failed: only Global is listed until a retry loads them. */
  retry?: () => void;
} {
  const locale = useLocale();

  const active = useActiveWorkspace();
  const options = sessionProjectOptions(active.projectWorkspaces, locale);
  const focusedBinding = active.focus.kind === "project" ? active.focus.workspaceId : null;
  return {
    places: options.map(option => ({
      id: option.value,
      name: option.value === GLOBAL_SCOPE ? m.session_actions_global({}, { locale }) : option.label,
    })),
    preselected: prefillSessionProject(options, {
      focusedBinding,
      lastUsed: readLastSessionProject(),
    }),
    pending: active.pending && !active.isError,
    // Only a failed first read: a failed refetch keeps the cached projects, like every other list.
    retry: active.pending && active.isError ? () => void active.refetch() : undefined,
  };
}
