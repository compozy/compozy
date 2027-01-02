import { queryOptions } from "@tanstack/react-query";

import {
  fetchAgentMemoryChanges,
  type AgentMemoryScope,
} from "../adapters/agent-memory-changes-api";
import { agentKeys } from "./query-keys";

export function agentMemoryChangesOptions(name: string, scope: AgentMemoryScope) {
  return queryOptions({
    queryKey: agentKeys.memoryChanges(name, scope.workspace, scope.profile),
    queryFn: ({ signal }) => fetchAgentMemoryChanges(name, scope, signal),
    staleTime: 30_000,
  });
}
