import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/** One note as a sheet of paper on the board, its inline editor, and the composer for a new one. */
import { CalendarClock, UserRound } from "@compozy/ui/icons";
import { useState, type CSSProperties, type ReactNode } from "react";

import {
  Button,
  ConfirmDialog,
  DateTimePicker,
  FieldHeader,
  HelpTip,
  MarkdownEditor,
  Pill,
  PillGroup,
  cn,
} from "@compozy/ui";

import {
  formatMemoryDate,
  isLearnedNote,
  isMemoryRule,
  localDate,
  memoryNoteExpired,
  type MemoryKind,
  type MemoryNote,
} from "../../lib/agent-memory-notes";
import { agentEditorMark } from "../../lib/agent-editor-mark";
import { agentScopeLabel } from "../../lib/agent-instance";
import type { AgentPayload } from "../../types";
import type { MemoryEditorModel } from "../../hooks/use-memory-editor";
import { MemorySourceLink, NoteActions } from "./memory-entry-actions";
import { AgentMark } from "../agent-mark";
import { InlineCodeText } from "../inline-code-text";

const MAX_NOTE = 1000;

const KINDS = (locale: Locale): readonly { value: MemoryKind; label: string }[] => [
  {
    value: "note",
    get label() {
      return m.agent_editors_note({}, { locale });
    },
  },
  {
    value: "rule",
    get label() {
      return m.agent_editors_rule({}, { locale });
    },
  },
];

function Source({
  agent,
  note,
  today,
  scopeLabel,
}: {
  agent: AgentPayload;
  note: MemoryNote;
  today: string;
  scopeLabel: (scope: string) => string;
}) {
  const locale = useLocale();

  return (
    <span className="flex min-w-0 flex-1 items-center gap-1.5 text-eyebrow text-muted-foreground">
      {isLearnedNote(note) ? (
        <AgentMark {...agentEditorMark(agent)} quietIdle size={18} />
      ) : (
        <UserRound aria-hidden="true" className="size-3.5 shrink-0" />
      )}
      <span className="min-w-0 truncate">
        {note.entry?.learned ? (
          <Pill tone="info" size="xs">
            {m.agent_editors_learned({}, { locale })}
          </Pill>
        ) : isLearnedNote(note) && note.learnedIn ? (
          m.agent_editors_learned_in_scope_label(
            { scope_label: String(scopeLabel(note.learnedIn)) },
            { locale }
          )
        ) : (
          m.agent_editors_you_wrote_this({}, { locale })
        )}
        {note.date ? ` · ${formatMemoryDate(note.date, today)}` : ""}
      </span>
    </span>
  );
}

function Forgets({ note, today }: { note: MemoryNote; today: string }) {
  const locale = useLocale();

  if (!note.until) return null;
  const date = formatMemoryDate(note.until, today);
  return (
    <span className="flex items-center gap-1.5 text-eyebrow text-muted-foreground">
      <CalendarClock aria-hidden="true" className="size-3 shrink-0" />
      {memoryNoteExpired(note, today)
        ? m.agent_editors_stopped_using_this_on_date({ date }, { locale })
        : m.agent_editors_forgets_this_on_date({ date }, { locale })}
    </span>
  );
}

/** Note text with inline `code`. */
function NoteText({ text, expired }: { text: string; expired?: boolean }) {
  return (
    <p className={cn("text-body leading-relaxed", expired ? "text-subtle" : "text-fg")}>
      <InlineCodeText text={text} />
    </p>
  );
}

export function NoteComposer({
  initial = "",
  initialKind = "note",
  chooseKind = false,
  saving = false,
  keepDate = false,
  action,
  onCancel,
  onDone,
}: {
  initial?: string;
  initialKind?: MemoryKind;
  /** Offer Note or Rule; an entry being edited keeps its kind. */
  chooseKind?: boolean;
  saving?: boolean;
  keepDate?: boolean;
  action: string;
  onCancel: () => void;
  onDone: (text: string, until?: string, kind?: MemoryKind) => void;
}) {
  const locale = useLocale();

  const [text, setText] = useState(initial);
  const [kind, setKind] = useState<MemoryKind>(initialKind);
  const rule = kind === "rule";
  const [until, setUntil] = useState<Date | null>(null);
  const over = text.length > MAX_NOTE;
  const ready = !saving && text.trim() !== "" && !over;
  const done = () => onDone(text.trim(), !rule && until ? localDate(until) : undefined, kind);
  return (
    <div className="flex flex-col gap-3">
      {chooseKind ? (
        <FieldHeader>
          <PillGroup
            aria-label={m.agent_editors_kind({}, { locale })}
            items={KINDS(locale)}
            onChange={setKind}
            size="sm"
            value={kind}
          />
          <HelpTip label={m.agent_editors_about_rules({}, { locale })}>
            {m.agent_editors_the_agent_follows_rules_on_every_turn_always({}, { locale })}
          </HelpTip>
        </FieldHeader>
      ) : null}
      <MarkdownEditor
        aria-label={
          rule ? m.agent_editors_rule({}, { locale }) : m.agent_editors_note({}, { locale })
        }
        aria-invalid={over}
        autoFocus
        onSubmit={() => (ready ? done() : undefined)}
        onValueChange={setText}
        placeholder={
          rule
            ? m.agent_editors_something_it_must_always_do({}, { locale })
            : m.agent_editors_something_it_should_always_remember({}, { locale })
        }
        value={text}
      />
      <div className="flex flex-wrap items-center gap-2">
        {rule || keepDate ? null : (
          <div className="w-44">
            <DateTimePicker
              clearLabel={m.agent_editors_keep_it_forever({}, { locale })}
              onValueChange={setUntil}
              placeholder={m.agent_editors_forget_on_a_date({}, { locale })}
              value={until}
            />
          </div>
        )}
        <span
          className={cn(
            "ml-auto text-eyebrow tabular-nums",
            over ? "font-medium text-destructive" : "text-subtle"
          )}
        >
          {text.length.toLocaleString(locale)} / {(1000).toLocaleString(locale)}
        </span>
        <Button onClick={onCancel} size="sm" type="button" variant="ghost">
          {m.agent_editors_cancel({}, { locale })}
        </Button>
        <Button disabled={!ready} onClick={done} size="sm" type="button">
          {chooseKind && rule ? m.agent_editors_add_rule({}, { locale }) : action}
        </Button>
      </div>
    </div>
  );
}

const TILTS = [-1.1, 0.7, -0.5, 1, -0.8, 0.4];

/** A note keeps the same tilt through every render, whatever else is on the board. */
function tiltOf(id: string) {
  const sum = [...id].reduce((total, char) => total + char.charCodeAt(0), 0);
  return TILTS[sum % TILTS.length] ?? 0;
}

/** Yours and learned read as two pads of paper; the same pair the memory meter names. */
function paper(note: Pick<MemoryNote, "learnedIn" | "entry">, tilt: number) {
  return {
    "--note-paper":
      (note.entry?.learned ?? note.learnedIn)
        ? "color-mix(in srgb, var(--color-fg) 7%, var(--color-card))"
        : "color-mix(in srgb, var(--color-info) 20%, var(--color-card))",
    "--note-tilt": `${tilt}deg`,
    backgroundColor: "var(--note-paper)",
  } as CSSProperties;
}

/** The sheet itself: a strip of tape at the top and one corner lifting off the board. */
export function NoteSheet({
  note = {},
  tilt = 0,
  faded = false,
  className,
  children,
}: {
  note?: Pick<MemoryNote, "learnedIn" | "entry">;
  tilt?: number;
  faded?: boolean;
  className?: string;
  children: ReactNode;
}) {
  return (
    <div
      className={cn(
        "group/note relative flex min-h-40 flex-col gap-3 rounded-xs p-4 pt-5 shadow-card",
        "[rotate:var(--note-tilt)] transition-[rotate,box-shadow] duration-base hover:z-10 hover:[rotate:0deg] hover:shadow-overlay focus-within:z-10 focus-within:[rotate:0deg] focus-within:shadow-overlay motion-reduce:transition-none",
        faded && "opacity-75 hover:opacity-100 focus-within:opacity-100",
        className
      )}
      style={paper(note, tilt)}
    >
      <span
        aria-hidden="true"
        className="absolute -top-2 left-1/2 h-4 w-16 -translate-x-1/2 -rotate-2 bg-viz-bar opacity-50"
      />
      {children}
      <span
        aria-hidden="true"
        className="absolute right-0 bottom-0 size-4"
        style={{
          background:
            "linear-gradient(135deg, color-mix(in srgb, var(--note-paper) 86%, var(--color-fg)) 50%, var(--color-sunken) 50%)",
        }}
      />
    </div>
  );
}

/** What a card says about itself beside its source: a rule, or not saved yet. */
function NoteMarks({ rule, pending }: { rule: boolean; pending: boolean }) {
  const locale = useLocale();

  return (
    <>
      {rule ? (
        <span className="inline-flex items-center gap-1">
          <Pill size="xs" tone="info">
            {m.agent_editors_rule({}, { locale })}
          </Pill>
          <HelpTip label={m.agent_editors_about_protected_rules({}, { locale })}>
            {m.agent_editors_the_agent_follows_rules_on_every_turn_always({}, { locale })}
          </HelpTip>
        </span>
      ) : null}
      {pending ? (
        <Pill form="plain" size="xs">
          {m.agent_editors_not_saved_yet({}, { locale })}
        </Pill>
      ) : null}
    </>
  );
}

export function NoteCard({
  agent,
  model,
  note,
  today,
  pending,
  scopeLabel,
  onEdit,
  onKind,
  onRemove,
}: {
  agent: AgentPayload;
  note: MemoryNote;
  today: string;
  model: MemoryEditorModel;
  /** Notes keep the id they were learned under; the page shows its name. */
  scopeLabel?: (scope: string) => string;
  /** Added or changed here and not saved yet. */
  pending: boolean;
  onEdit: (text: string) => void;
  /** Switches the entry between note and rule. */
  onKind: () => void;
  onRemove: () => void;
}) {
  const locale = useLocale();

  const [editing, setEditing] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const { controls, document } = model;
  const direct = Boolean(note.entry?.learned || controls.archived);
  const disabled =
    direct && (!note.entry || controls.savingEntry || document.changes > 0 || document.saving);
  const expired = memoryNoteExpired(note, today);
  const rule = isMemoryRule(note);
  return (
    <li>
      <NoteSheet faded={expired && !editing} note={note} tilt={editing ? 0 : tiltOf(note.id)}>
        {editing ? (
          <NoteComposer
            action={
              direct ? m.agent_editors_save({}, { locale }) : m.agent_editors_done({}, { locale })
            }
            keepDate={direct}
            saving={disabled}
            initial={note.text}
            initialKind={rule ? "rule" : "note"}
            onCancel={() => setEditing(false)}
            onDone={text => {
              if (direct && note.entry) {
                void controls.saveEntry(note.entry.entry_digest, text).then(saved => {
                  if (saved) setEditing(false);
                });
                return;
              }
              onEdit(text);
              setEditing(false);
            }}
          />
        ) : (
          <>
            <NoteText expired={expired} text={note.text} />
            <div className="mt-auto flex flex-col gap-1.5 pt-1">
              {note.entry?.learned ? (
                <MemorySourceLink name={agent.name} entry={note.entry} controls={controls} />
              ) : null}
              <Forgets note={note} today={today} />
              <div className="flex min-h-6 items-center gap-1 pr-3">
                <Source
                  agent={agent}
                  note={note}
                  scopeLabel={scopeLabel ?? (scope => agentScopeLabel(scope, locale))}
                  today={today}
                />
                <NoteMarks pending={pending} rule={rule} />
              </div>
            </div>
            <NoteActions
              onEdit={() => setEditing(true)}
              onKind={onKind}
              archived={controls.archived}
              direct={direct}
              disabled={disabled}
              onRemove={direct ? () => setDeleting(true) : onRemove}
              rule={rule}
            />
          </>
        )}
      </NoteSheet>
      {deleting && note.entry ? (
        <ConfirmDialog
          open
          onOpenChange={setDeleting}
          title={m.agent_editors_memory_delete_title({}, { locale })}
          description={
            note.entry.learned ? m.agent_editors_memory_delete_hint({}, { locale }) : note.text
          }
          confirmLabel={m.agent_editors_delete({}, { locale })}
          cancelLabel={m.agent_editors_cancel({}, { locale })}
          isPending={controls.savingEntry}
          onConfirm={async () => {
            if (note.entry && (await controls.saveEntry(note.entry.entry_digest, null)))
              setDeleting(false);
          }}
        />
      ) : null}
    </li>
  );
}

/** Splits notes into two even piles, so a long note never leaves a hole beside it. */
function piles(notes: readonly MemoryNote[]) {
  const left: MemoryNote[] = [];
  const right: MemoryNote[] = [];
  let leftWeight = 0;
  let rightWeight = 0;
  for (const note of notes) {
    const weight = note.text.length + 90;
    if (leftWeight <= rightWeight) {
      left.push(note);
      leftWeight += weight;
    } else {
      right.push(note);
      rightWeight += weight;
    }
  }
  return [left, right];
}

const BOARD_DOTS: CSSProperties = {
  backgroundImage: "radial-gradient(var(--color-line) 1px, transparent 1px)",
  backgroundSize: "16px 16px",
};

/** The surface notes are stuck to. */
export function NoteBoard({ children }: { children: ReactNode }) {
  return (
    <div className="@container rounded-lg bg-sunken p-5 shadow-card" style={BOARD_DOTS}>
      {children}
    </div>
  );
}

export function NotePiles({
  notes,
  render,
}: {
  notes: readonly MemoryNote[];
  render: (note: MemoryNote) => ReactNode;
}) {
  return (
    <div className="grid grid-cols-1 items-start gap-5 @lg:grid-cols-2">
      {piles(notes).map(pile => (
        <ul className="flex min-w-0 flex-col gap-5" key={pile[0]?.id ?? "empty"}>
          {pile.map(render)}
        </ul>
      ))}
    </div>
  );
}
