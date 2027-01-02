import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { toast } from "@compozy/ui";

import {
  AgentMemoryChangeError,
  undoAgentMemoryChange,
  type AgentMemoryScope,
} from "../adapters/agent-memory-changes-api";
import { agentMemoryChangesOptions, memoryUndoReason } from "../lib/agent-memory-changes";
import { agentKeys } from "../lib/query-keys";

/** The recorded changes of one memory, and the undo of one of them. */
export function useMemoryChanges(name: string, { workspace, profile }: AgentMemoryScope) {
  const locale = useLocale();
  const client = useQueryClient();
  const changes = useQuery(agentMemoryChangesOptions(name, { workspace, profile }));
  const memoryKey = agentKeys.memory(name, workspace, profile);
  const undo = useMutation({
    mutationFn: (id: string) => undoAgentMemoryChange(name, { workspace, profile }, id),
    onSuccess: document => {
      client.setQueryData(memoryKey, document);
      toast.message(m.agent_editors_memory_undo_done({}, { locale }));
    },
    onError: error =>
      toast.error(m.agent_editors_memory_undo_failed({}, { locale }), {
        description:
          (error instanceof AgentMemoryChangeError
            ? memoryUndoReason(error.code, locale)
            : undefined) ?? error.message,
      }),
    // A refusal also rereads the list, so the row shows the reason in place of the button.
    onSettled: () => client.invalidateQueries({ queryKey: memoryKey }),
  });
  return {
    items: changes.data ?? [],
    loading: changes.isPending,
    failed: changes.isError,
    retry: () => void changes.refetch(),
    undoing: undo.isPending ? undo.variables : null,
    undo: (id: string, onSettled: () => void) => undo.mutate(id, { onSettled }),
  };
}

export type MemoryChangesModel = ReturnType<typeof useMemoryChanges>;
