import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import { Button, ConfirmDialog } from "@compozy/ui";
import { Gavel, NotebookPen, Pencil, Trash2 } from "@compozy/ui/icons";

import type { MemoryEditorModel } from "../../hooks/use-memory-editor";
import type { AgentMemoryEntry } from "../../types";

/** The hover actions of one card: switch kind, edit, remove. */
export function NoteActions({
  rule,
  direct,
  archived,
  disabled,
  onEdit,
  onKind,
  onRemove,
}: {
  rule: boolean;
  direct: boolean;
  archived: boolean;
  disabled: boolean;
  onEdit: () => void;
  onKind: () => void;
  onRemove: () => void;
}) {
  const locale = useLocale();

  const name = rule ? "rule" : "note";
  const kindLabel = rule
    ? m.agent_editors_make_it_a_note({}, { locale })
    : m.agent_editors_make_it_a_rule({}, { locale });
  return (
    <div
      className="absolute top-2 right-2 flex gap-0.5 rounded-sm opacity-0 transition-opacity duration-base group-hover/note:opacity-100 group-focus-within/note:opacity-100 motion-reduce:transition-none [@media(hover:none)]:opacity-100"
      style={{ backgroundColor: "var(--note-paper)" }}
    >
      {!archived ? (
        <Button
          aria-label={kindLabel}
          onClick={onKind}
          size="icon-xs"
          title={kindLabel}
          type="button"
          variant="quiet"
        >
          {rule ? <NotebookPen aria-hidden="true" /> : <Gavel aria-hidden="true" />}
        </Button>
      ) : null}
      <Button
        disabled={disabled}
        aria-label={m.agent_editors_edit_name({ name }, { locale })}
        onClick={onEdit}
        size="icon-xs"
        type="button"
        variant="quiet"
      >
        <Pencil aria-hidden="true" />
      </Button>
      <Button
        disabled={disabled}
        aria-label={
          direct
            ? m.agent_editors_delete({}, { locale })
            : m.agent_editors_remove_name({ name }, { locale })
        }
        onClick={onRemove}
        size="icon-xs"
        type="button"
        variant="quiet"
      >
        <Trash2 aria-hidden="true" />
      </Button>
    </div>
  );
}

export function NoteDeleteDialog({
  entry,
  text,
  controls,
  onOpenChange,
}: {
  entry: AgentMemoryEntry;
  text: string;
  controls: MemoryEditorModel["controls"];
  onOpenChange: (open: boolean) => void;
}) {
  const locale = useLocale();
  return (
    <ConfirmDialog
      open
      onOpenChange={onOpenChange}
      title={m.agent_editors_memory_delete_title({}, { locale })}
      description={entry.learned ? m.agent_editors_memory_delete_hint({}, { locale }) : text}
      confirmLabel={m.agent_editors_delete({}, { locale })}
      cancelLabel={m.agent_editors_cancel({}, { locale })}
      isPending={controls.savingEntry}
      onConfirm={async () => {
        if (await controls.saveEntry(entry.entry_digest, null)) onOpenChange(false);
      }}
    />
  );
}
