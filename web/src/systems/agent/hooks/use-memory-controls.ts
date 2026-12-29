import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { createStoreLogic } from "@xstate/store";
import { useSelector } from "@xstate/store-react";
import { useStoreBinding } from "@/hooks/use-store-binding";
import { useState } from "react";

import { toast } from "@compozy/ui";
import { resolveSessionOwner } from "@/systems/session";

import { changeMemoryEntry, setAutomaticMemory } from "../adapters/agent-memory-api";
import { memoryDocumentFile, memoryNoteMatches } from "../lib/agent-memory-notes";
import { agentKeys } from "../lib/query-keys";
import { agentMemoryArchiveOptions } from "../lib/query-options";
import type { AgentPayload } from "../types";
import { invalidateAgentInstances, useAgentDefinitionInstances } from "./use-agent-instances";

const missingSources = createStoreLogic({
  context: () => ({ sessions: new Set<string>() }),
  on: {
    unavailable: (context, { sessionId }: { sessionId: string }) => ({
      sessions: new Set(context.sessions).add(sessionId),
    }),
  },
});

export function useMemoryControls(agent: AgentPayload, workspace: string | null, profile: string) {
  const navigate = useNavigate();
  const client = useQueryClient();
  const places = useAgentDefinitionInstances(agent);
  const [archived, setArchived] = useState(false);
  const [archiveSearch, setArchiveSearch] = useState("");
  const archive = useQuery({
    ...agentMemoryArchiveOptions(agent.name, workspace, profile),
    enabled: archived,
  });
  const archivedNotes = archive.data ? memoryDocumentFile(archive.data).notes : [];
  const automatic = useMutation({
    mutationFn: ({ id, enabled }: { id: string; enabled: boolean }) =>
      setAutomaticMemory(id, profile, enabled),
    onSuccess: () => invalidateAgentInstances(client),
    onError: error => toast.error(error.message),
  });
  const entry = useMutation({
    mutationFn: ({ digest, text }: { digest: string; text: string | null }) =>
      changeMemoryEntry(agent.name, workspace, profile, digest, text),
    // An expiry sweep can move an entry between the two files during an edit.
    onSettled: () =>
      client.invalidateQueries({ queryKey: agentKeys.memory(agent.name, workspace, profile) }),
    onError: error => toast.error(error.message),
  });
  const { store } = useStoreBinding(
    JSON.stringify(agentKeys.memory(agent.name, workspace, profile)),
    () => missingSources.createStore()
  );
  const missingSessions = useSelector(store, state => state.context.sessions);
  const source = useMutation({
    mutationFn: (sessionId: string) => resolveSessionOwner(client, sessionId),
    onError: error => toast.error(error.message),
  });
  const openSource = (sessionId: string, turnId: string) => {
    source.mutate(sessionId, {
      onSuccess: owner => {
        if (!owner) {
          store.trigger.unavailable({ sessionId });
          return;
        }
        void navigate({
          to: "/agents/$name/sessions/$id",
          params: { name: agent.name, id: sessionId },
          search: { turn: turnId },
        });
      },
    });
  };
  return {
    archived,
    setArchived,
    archiveSearch,
    setArchiveSearch,
    archiveLoading: archive.isPending,
    archiveError: archive.isError,
    archiveRetry: () => void archive.refetch(),
    archiveEmpty: archivedNotes.length === 0,
    archiveNotes: archivedNotes.filter(note => memoryNoteMatches(note, "all", archiveSearch)),
    places: places.flatMap(place =>
      typeof place.auto_memory_enabled === "boolean"
        ? [
            {
              id: place.id,
              scope: place.workspace_id || "@user",
              enabled: place.auto_memory_enabled,
            },
          ]
        : []
    ),
    changeAutomatic: (id: string, enabled: boolean) => automatic.mutate({ id, enabled }),
    changingAutomatic: automatic.isPending,
    savingEntry: entry.isPending,
    saveEntry: async (digest: string, text: string | null) => {
      try {
        await entry.mutateAsync({ digest, text });
        return true;
      } catch {
        return false;
      }
    },
    openSource,
    missingSessions,
    sourcePending: source.isPending,
    retrySearch: () =>
      void client.invalidateQueries({ queryKey: agentKeys.memory(agent.name, workspace, profile) }),
  };
}
