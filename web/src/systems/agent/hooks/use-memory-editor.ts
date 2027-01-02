import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { toast } from "@compozy/ui";

import { useProfileReadScope } from "@/systems/profiles";

import {
  composeMemoryFile,
  countMemoryChanges,
  localDate,
  memoryFullness,
  memoryNoteMatches,
  memoryPercent,
  isLearnedNote,
  memoryDocumentFile,
  withMemoryKind,
  type MemoryFile,
  type MemoryFilter,
  type MemoryKind,
  type MemoryNote,
} from "../lib/agent-memory-notes";
import { agentMemoryOptions } from "../lib/query-options";
import type { AgentMemoryDocument, AgentPayload } from "../types";
import {
  useAgentMemoryHistory,
  usePutAgentMemory,
  useRollbackAgentMemory,
  useValidateAgentMemory,
} from "./use-agent-memory";
import { useEditorDocument } from "./use-editor-document";
import { useMemoryChanges } from "./use-memory-changes";
import { useMemoryControls } from "./use-memory-controls";
import { useMinuteClock } from "./use-minute-clock";

function snapshotOf(document: AgentMemoryDocument) {
  return {
    digest: document.digest,
    source: document.content,
    form: memoryDocumentFile(document),
    block: null,
  };
}

function countChanges(a: MemoryFile, b: MemoryFile) {
  return countMemoryChanges(a.notes, b.notes);
}

/** MEMORY.md as notes: one guarded save, search and filter here, history on the server. */
export function useMemoryEditor(
  agent: AgentPayload,
  workspace: string | null,
  payload: AgentMemoryDocument,
  locked = false
) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const { destination } = useProfileReadScope();
  const controls = useMemoryControls(agent, workspace, destination);
  const changes = useMemoryChanges(agent.name, { workspace, profile: destination });
  const put = usePutAgentMemory();
  const validate = useValidateAgentMemory();
  const rollback = useRollbackAgentMemory();
  const history = useAgentMemoryHistory(agent.name, workspace);
  const scope = { name: agent.name, cacheWorkspace: workspace, profile: destination };

  const document = useEditorDocument({
    resourceKey: JSON.stringify([workspace, agent.name, "memory", destination]),
    snapshot: snapshotOf(payload),
    compose: composeMemoryFile,
    countChanges,
    savedCopy: m.agent_editors_saved_it_takes_effect_from_the_next_session({}, { locale }),
    validate: async content => {
      const result = await validate.mutateAsync({ ...scope, params: { content } });
      return result.valid
        ? undefined
        : (result.diagnostics[0] ?? m.agent_editors_fix_the_file_to_save({}, { locale }));
    },
    write: async (content, expected_digest) =>
      snapshotOf(await put.mutateAsync({ ...scope, params: { content, expected_digest } })),
    reread: async () =>
      snapshotOf(
        await queryClient.fetchQuery({
          ...agentMemoryOptions(agent.name, workspace, destination),
          staleTime: 0,
        })
      ),
  });

  const [adding, setAdding] = useState(false);
  const [seed, setSeed] = useState("");
  const [search, setSearch] = useState("");
  const [filter, setFilter] = useState<MemoryFilter>("all");
  const today = localDate(useMinuteClock());

  const { form } = document;
  const notes = form.notes;
  const setNotes = (next: readonly MemoryNote[]) => document.setForm({ ...form, notes: next });
  const learned = notes.filter(isLearnedNote).length;
  const percent = memoryPercent(payload.budget);
  const fullness = memoryFullness(percent, learned);
  const newestFirst = [...(history.data?.revisions ?? [])].reverse();

  return {
    /** The notes stay readable, and no control changes them. */
    locked,
    document,
    controls,
    changes,
    searchReady: payload.search_ready !== false,
    budget: payload.budget,
    today,
    notes,
    saved: document.baseline.form.notes,
    adding,
    seed,
    search,
    filter,
    percent,
    fullness,
    full: fullness === "full",
    learned,
    shown: notes.filter(note => memoryNoteMatches(note, filter, search)),
    revisions: newestFirst.map((revision, index) => ({
      id: revision.id,
      name: m.agent_editors_version_value(
        { value: String(newestFirst.length - index) },
        { locale }
      ),
    })),
    restoring: rollback.isPending,
    setSearch,
    setFilter,
    startAdding: (text = "") => {
      setSeed(text);
      setAdding(true);
    },
    cancelAdding: () => setAdding(false),
    add: (text: string, until?: string, kind: MemoryKind = "note") => {
      const note: MemoryNote = {
        id: crypto.randomUUID(),
        text,
        gap: 0,
        ...(kind === "rule" ? { kind } : until ? { date: today, until } : {}),
      };
      setNotes([note, ...notes]);
      setAdding(false);
      setSeed("");
      setFilter("all");
      setSearch("");
    },
    update: (id: string, text: string) =>
      setNotes(notes.map(note => (note.id === id ? { ...note, text, line: undefined } : note))),
    setKind: (id: string, kind: MemoryKind) =>
      setNotes(notes.map(note => (note.id === id ? withMemoryKind(note, kind) : note))),
    remove: (id: string) => setNotes(notes.filter(note => note.id !== id)),
    restore: (revision: string) =>
      rollback.mutate(
        { ...scope, params: { revision } },
        {
          onSuccess: () => toast.message(m.agent_editors_back_to_that_version({}, { locale })),
          onError: error =>
            toast.error(m.agent_editors_failed_restore({ file: "MEMORY.md" }, { locale }), {
              description: error.message,
            }),
        }
      ),
  };
}

export type MemoryEditorModel = ReturnType<typeof useMemoryEditor>;
