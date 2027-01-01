import { useProfileReadScope } from "@/systems/profiles";
import {
  dataScopeForFocus,
  useActiveWorkspace,
  workspaceSelectorForScope,
} from "@/systems/workspace";

import type { FirstTaskScope } from "../types";

export interface FirstRunTarget {
  scope: FirstTaskScope;
  /** `null` for User: no project, so no task can read files. */
  projectName: string | null;
}

/**
 * Where a first task runs. A run belongs to one project, so All projects uses the focus that it
 * keeps. Returns `null` until the project list confirms the focus.
 */
export function useFirstRunTarget(): FirstRunTarget | null {
  const { destination } = useProfileReadScope();
  const { dataScope, focus, pending, rememberedWorkspace } = useActiveWorkspace();
  if (pending || dataScope === null || destination === "") return null;
  return {
    scope: { profile: destination, workspace: workspaceSelectorForScope(dataScopeForFocus(focus)) },
    projectName: rememberedWorkspace?.name ?? null,
  };
}
