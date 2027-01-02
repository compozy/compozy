import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/** S9: notes the person can read, find, add and remove, with how full memory is and history. */
import { Plus, SearchX } from "@compozy/ui/icons";
import type { AgentAvatarState } from "@compozy/ui";

import {
  Button,
  Empty,
  PillGroup,
  SearchInput,
  Switch,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  toast,
} from "@compozy/ui";

import type { MemoryEditorModel } from "../../hooks/use-memory-editor";
import { agentEditorMark } from "../../lib/agent-editor-mark";
import { describeChanges } from "../../lib/agent-frontmatter";
import {
  isMemoryRule,
  memoryBudgetLine,
  sameMemoryNote,
  type MemoryFilter,
  type MemoryNote,
} from "../../lib/agent-memory-notes";
import type { AgentPayload } from "../../types";
import { AgentMark } from "../agent-mark";
import { ConflictCard } from "./conflict-card";
import { EditorLoadError, EditorLoading } from "./editor-states";
import { EditorHead } from "./editor-head";
import { ChangesCard } from "./memory-changes";
import { FullnessCard, HistoryCard } from "./memory-side";
import { NoteBoard, NoteCard, NoteComposer, NotePiles, NoteSheet } from "./memory-note-card";
import { RawFile } from "./raw-file";
import { EditorCard } from "./rich-controls";
import { UnsavedDock } from "./unsaved-dock";

const FILTERS = (locale: Locale): readonly { value: MemoryFilter; label: string }[] => [
  {
    value: "all",
    get label() {
      return m.agent_editors_all({}, { locale });
    },
  },
  {
    value: "learned",
    get label() {
      return m.agent_editors_learned({}, { locale });
    },
  },
  {
    value: "yours",
    get label() {
      return m.agent_editors_yours({}, { locale });
    },
  },
  {
    value: "rules",
    get label() {
      return m.agent_editors_rules({}, { locale });
    },
  },
];

/** The note keeps the words of the chip that the person chose. */
const STARTERS = (locale: Locale): readonly string[] => [
  m.agent_editors_suggestion_short({}, { locale }),
  m.agent_editors_suggestion_ask_first({}, { locale }),
  m.agent_editors_suggestion_portuguese({}, { locale }),
];

function noteLines(notes: readonly MemoryNote[]) {
  return notes.map(note => note.text).join("\n");
}

function Lines({ lines }: { lines: readonly string[] }) {
  return (
    <>
      {lines.map(line => (
        <p key={line}>{line}</p>
      ))}
    </>
  );
}

export interface AgentMemoryViewProps {
  scopeLabel?: (scope: string) => string;
  agent: AgentPayload;
  state: AgentAvatarState;
  model: MemoryEditorModel;
}

type MemoryPartProps = Pick<AgentMemoryViewProps, "agent" | "model">;

function MemoryConflict({ label, model }: { label: string; model: MemoryEditorModel }) {
  const locale = useLocale();

  const { document, notes, saved } = model;
  const { conflict, raw, baseline } = document;
  if (!conflict) return null;
  const theirNotes = conflict.form.notes;
  const myChanges = describeChanges(noteLines(saved), noteLines(notes), undefined, locale);
  return (
    <ConflictCard
      agentLabel={label}
      mine={
        <Lines
          lines={
            raw === null ? myChanges : [m.agent_editors_your_edits_to_the_file({}, { locale })]
          }
        />
      }
      onKeepMine={() => void document.save()}
      onUseTheirs={() => {
        document.chooseTheirs();
        toast.message(m.agent_editors_using_label_s_version({ label }, { locale }));
      }}
      theirs={
        <Lines
          lines={describeChanges(
            noteLines(baseline.form.notes),
            noteLines(theirNotes),
            undefined,
            locale
          )}
        />
      }
      title={
        theirNotes.length > baseline.form.notes.length
          ? m.agent_editors_label_added_a_note_while_you_were_editing({ label }, { locale })
          : m.agent_editors_label_changed_its_notes_while_you_were_editing({ label }, { locale })
      }
    />
  );
}

function MemoryStarters({ agent, label, model }: MemoryPartProps & { label: string }) {
  const locale = useLocale();

  return (
    <EditorCard className="py-12">
      <Empty
        description={m.agent_editors_notes_show_up_here_as_it_works_you({}, { locale })}
        fill={false}
        icon={<AgentMark {...agentEditorMark(agent)} quietIdle size={40} />}
        nextSteps={STARTERS(locale).map(starter => (
          <Button
            key={starter}
            disabled={model.locked}
            onClick={() => model.startAdding(starter)}
            size="sm"
            type="button"
            variant="secondary"
          >
            {starter}
          </Button>
        ))}
        title={m.agent_editors_label_hasnt_learned_anything_yet({ label }, { locale })}
      />
    </EditorCard>
  );
}

function MemoryNotes({ agent, model, scopeLabel }: Omit<AgentMemoryViewProps, "state">) {
  const locale = useLocale();

  const { filter, controls } = model;
  const { archived } = controls;
  const search = archived ? controls.archiveSearch : model.search;
  if (archived && controls.archiveError)
    return (
      <EditorLoadError
        title={m.agent_editors_couldnt_load_this_page({}, { locale })}
        onRetry={controls.archiveRetry}
      />
    );
  if (archived && controls.archiveLoading)
    return <EditorLoading label={m.agent_editors_loading_memory({}, { locale })} />;
  if (archived && controls.archiveEmpty)
    return <Empty fill={false} title={m.agent_editors_memory_archive_empty({}, { locale })} />;
  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        <SearchInput
          aria-label={m.agent_editors_search_notes({}, { locale })}
          containerClassName="min-w-0 flex-1 basis-40"
          onChange={archived ? controls.setArchiveSearch : model.setSearch}
          placeholder={m.agent_editors_search_notes({}, { locale })}
          value={search}
        />
        {!archived ? (
          <PillGroup items={FILTERS(locale)} onChange={model.setFilter} value={filter} />
        ) : null}
      </div>
      <MemoryNoteResults agent={agent} model={model} scopeLabel={scopeLabel} search={search} />
    </>
  );
}

function MemoryNoteResults({
  agent,
  model,
  scopeLabel,
  search,
}: Omit<AgentMemoryViewProps, "state"> & { search: string }) {
  const locale = useLocale();
  const { saved, filter, today, controls } = model;
  const { archived } = controls;
  const shown = archived ? controls.archiveNotes : model.shown;
  return shown.length > 0 ? (
    <NoteBoard>
      <NotePiles
        notes={shown}
        render={note => (
          <NoteCard
            agent={agent}
            key={note.entry ? `${note.id}:${note.entry.entry_digest}` : note.id}
            model={model}
            note={note}
            onEdit={text => model.update(note.id, text)}
            onKind={() => model.setKind(note.id, isMemoryRule(note) ? "note" : "rule")}
            onRemove={() => model.remove(note.id)}
            pending={
              !archived && !saved.some(other => other.id === note.id && sameMemoryNote(other, note))
            }
            scopeLabel={scopeLabel}
            today={today}
          />
        )}
      />
    </NoteBoard>
  ) : (
    <Empty
      description={
        archived ? undefined : m.agent_editors_try_another_word_or_show_all_notes({}, { locale })
      }
      fill={false}
      icon={SearchX}
      size="compact"
      title={
        !archived && filter === "learned" && !search && model.learned === 0
          ? m.agent_editors_memory_no_learned({}, { locale })
          : m.agent_editors_no_notes_match({}, { locale })
      }
    />
  );
}

function MemoryMain({ agent, model, scopeLabel }: Omit<AgentMemoryViewProps, "state">) {
  const locale = useLocale();

  const { document, notes, adding, seed, budget } = model;
  const label = agent.label || agent.name;
  return (
    <div className="flex min-w-0 flex-col gap-4">
      {adding ? (
        <NoteBoard>
          <NoteSheet>
            <NoteComposer
              action={m.agent_editors_add_note({}, { locale })}
              chooseKind
              initial={seed}
              onCancel={model.cancelAdding}
              onDone={model.add}
            />
          </NoteSheet>
        </NoteBoard>
      ) : null}
      {notes.length > 0 ? (
        <MemoryNotes agent={agent} model={model} scopeLabel={scopeLabel} />
      ) : adding ? null : (
        <MemoryStarters agent={agent} label={label} model={model} />
      )}
      <RawFile
        defaultOpen={Boolean(document.problem)}
        error={document.problem}
        note={memoryBudgetLine(budget)}
        onChange={document.setRaw}
        readOnly={model.locked}
        value={document.source}
      />
    </div>
  );
}

/** The right column: automatic notes, how full memory is, changes and history. */
function MemorySide({ agent, model, scopeLabel }: Omit<AgentMemoryViewProps, "state">) {
  const locale = useLocale();

  const { document, notes, percent, fullness, learned, revisions, controls } = model;
  return (
    <div className="@4xl/editor:sticky @4xl/editor:top-4 flex min-w-0 flex-col gap-4">
      {controls.places.length > 0 ? (
        <EditorCard className="gap-3">
          <h3 className="text-item-title font-medium text-fg">
            {m.agent_editors_memory_automatic({}, { locale })}
          </h3>
          {controls.places.map(place => {
            const label = scopeLabel?.(place.scope) ?? place.scope;
            return (
              <label
                key={place.id}
                className="flex items-center justify-between gap-3 text-small-body text-fg"
              >
                <span className="min-w-0 truncate">{label}</span>
                <Switch
                  aria-label={m.agent_editors_memory_automatic_scope({ scope: label }, { locale })}
                  checked={place.enabled}
                  disabled={model.locked || controls.changingAutomatic}
                  onCheckedChange={enabled => controls.changeAutomatic(place.id, enabled)}
                />
              </label>
            );
          })}
        </EditorCard>
      ) : null}
      <FullnessCard
        fullness={fullness}
        learned={learned}
        onShowYours={() => {
          controls.setArchived(false);
          model.setFilter("yours");
        }}
        percent={percent}
        yours={notes.length - learned}
      />
      <ChangesCard
        agentLabel={agent.label || agent.name}
        busy={model.locked || model.restoring || controls.savingEntry || document.saving}
        changes={model.changes}
        dirty={document.changes > 0}
      />
      {notes.length > 0 && revisions.length > 0 ? (
        <HistoryCard
          disabled={
            model.locked ||
            document.changes > 0 ||
            model.restoring ||
            controls.savingEntry ||
            model.changes.undoing !== null
          }
          onRestore={model.restore}
          revisions={revisions}
        />
      ) : null}
    </div>
  );
}

export function AgentMemoryView({ agent, state, model, scopeLabel }: AgentMemoryViewProps) {
  const locale = useLocale();

  const { document, adding, full, controls } = model;
  return (
    <div className="@container/editor flex min-w-0 flex-col gap-6 py-2">
      <EditorHead
        agent={agent}
        state={state}
        subtitle={m.agent_editors_what_it_remembers_wherever_it_works({}, { locale })}
        title={m.agent_editors_memory({}, { locale })}
      >
        <Button
          disabled={model.locked || full || adding || controls.archived || controls.savingEntry}
          onClick={() => model.startAdding()}
          type="button"
        >
          <Plus aria-hidden="true" />
          {m.agent_editors_add_a_note({}, { locale })}
        </Button>
      </EditorHead>
      <MemoryConflict label={agent.label || agent.name} model={model} />
      <div className="grid grid-cols-1 items-start gap-4 @4xl/editor:grid-cols-[minmax(0,1fr)_20rem] @4xl/editor:gap-5">
        <Tabs
          className="gap-4"
          value={controls.archived ? "archive" : "notes"}
          onValueChange={value => controls.setArchived(value === "archive")}
        >
          <TabsList aria-label={m.agent_editors_memory({}, { locale })}>
            <TabsTrigger value="notes">{m.agent_editors_memory_active({}, { locale })}</TabsTrigger>
            <TabsTrigger disabled={adding || controls.savingEntry} value="archive">
              {m.agent_editors_memory_archive({}, { locale })}
            </TabsTrigger>
          </TabsList>
          {!model.searchReady ? (
            <div
              role="status"
              className="flex flex-wrap items-center gap-2 text-small-body text-muted-foreground"
            >
              {m.agent_editors_memory_search_pending({}, { locale })}
              <Button type="button" variant="link" size="xs" onClick={controls.retrySearch}>
                {m.agent_editors_retry({}, { locale })}
              </Button>
            </div>
          ) : null}
          <TabsContent value="notes">
            <MemoryMain agent={agent} model={model} scopeLabel={scopeLabel} />
          </TabsContent>
          <TabsContent value="archive" className="flex min-w-0 flex-col gap-4">
            <MemoryNotes agent={agent} model={model} scopeLabel={scopeLabel} />
          </TabsContent>
        </Tabs>
        <MemorySide agent={agent} model={model} scopeLabel={scopeLabel} />
      </div>
      <UnsavedDock
        blocked={document.problem ? m.agent_editors_fix_the_file_first({}, { locale }) : undefined}
        count={document.changes}
        onDiscard={document.discard}
        onSave={() => void document.save()}
        saving={document.saving}
      />
    </div>
  );
}
