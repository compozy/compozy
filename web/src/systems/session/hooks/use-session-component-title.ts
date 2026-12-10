import { useQuery } from "@tanstack/react-query";

import { sessionComponentLibraryOptions } from "../lib/session-component-query-options";
import { useSessionComponentScope } from "./use-session-component-scope";

/**
 * The manifest title of an extension component in this session's library, for example
 * "Linear issue"; `undefined` while the library loads or for an unknown component.
 */
export function useSessionComponentTitle(componentId: string | undefined): string | undefined {
  const scope = useSessionComponentScope();
  const library = useQuery(
    sessionComponentLibraryOptions(scope.workspaceId, scope.sessionId, scope.profile, {
      enabled: componentId !== undefined && scope.ready,
      computerId: scope.computerId,
    })
  );
  if (componentId === undefined) return undefined;
  return library.data?.components.find(component => component.id === componentId)?.title;
}
