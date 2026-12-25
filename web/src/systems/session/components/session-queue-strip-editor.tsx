import * as m from "@compozy/i18n/messages/composer";
import { useLocale } from "@compozy/i18n/react";
import { ListPlus } from "@compozy/ui/icons";
import { useLayoutEffect, useRef, type KeyboardEvent } from "react";

import { cn } from "@/lib/utils";
import { Button, isImeKey, Spinner, Textarea } from "@compozy/ui";

import { canEditQueuedPrompt, type QueuedPrompt } from "../lib/queued-prompt";
import { SessionQueuedHeld } from "./session-queued-held";

export interface SessionQueueEditingRowProps {
  prompt: QueuedPrompt;
  /** The annotation being edited — never the terminal-context envelope. */
  text: string;
  /** Another mutation suspends Save without locking this editor. */
  disabled: boolean;
  saving: boolean;
  onTextChange: (text: string) => void;
  onSave: () => void;
  onCancel: () => void;
}

/**
 * Edit happens in the row (S2 §07): the preview becomes a field, Save and
 * Cancel replace the verbs, and the durable entry stays exactly where it is
 * until the daemon accepts one atomic replacement. Escape cancels; the
 * platform modifier + Enter saves, so a multi-line edit keeps plain Enter.
 */
export function SessionQueueEditingRow({
  prompt,
  text,
  disabled,
  saving,
  onTextChange,
  onSave,
  onCancel,
}: SessionQueueEditingRowProps) {
  const locale = useLocale();

  const rowRef = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    rowRef.current?.scrollIntoView?.({ block: "nearest" });
  }, []);
  const canSave = !disabled && !saving && canEditQueuedPrompt(prompt) && text.trim().length > 0;
  const handleKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (isImeKey(event)) return;
    if (event.key === "Escape" && !saving) {
      event.preventDefault();
      onCancel();
      return;
    }
    if (event.key === "Enter" && (event.metaKey || event.ctrlKey)) {
      event.preventDefault();
      if (canSave) onSave();
    }
  };
  return (
    <div
      ref={rowRef}
      data-testid="composer-queued-prompt-row"
      data-status={prompt.status}
      data-editing="true"
      className={cn("flex min-w-0 flex-col gap-1.5 py-2 pr-2 pl-3.5")}
    >
      <div className="flex items-center gap-2">
        <span
          data-testid="composer-queued-position"
          className="min-w-3.5 shrink-0 font-mono text-mono-id text-faint tabular-nums"
        >
          #{prompt.position}
        </span>
        <ListPlus aria-hidden="true" className="size-3 shrink-0 text-faint" />
        {prompt.held ? (
          <SessionQueuedHeld reason={prompt.heldReason} />
        ) : (
          <span data-testid="composer-queued-state" className="text-micro text-subtle">
            {saving ? m.composer_saving({}, { locale }) : m.composer_editing({}, { locale })}
          </span>
        )}
      </div>
      <Textarea
        aria-label={m.composer_queued_message({}, { locale })}
        autoFocus
        data-testid="composer-queued-editor"
        disabled={saving}
        readOnly={prompt.held}
        onChange={event => onTextChange(event.target.value)}
        onKeyDown={handleKeyDown}
        rows={2}
        value={text}
        className="resize-none px-2.5 py-1.5 leading-normal"
      />
      <div className="flex flex-wrap items-center justify-end gap-1.5">
        <Button
          type="button"
          variant="ghost"
          size="xs"
          onClick={onCancel}
          disabled={saving}
          data-testid="composer-queued-edit-cancel"
        >
          {m.composer_cancel({}, { locale })}
        </Button>
        <Button
          type="button"
          size="xs"
          onClick={onSave}
          disabled={!canSave}
          aria-busy={saving ? "true" : undefined}
          data-testid="composer-queued-edit-save"
        >
          {saving ? <Spinner className="size-3" /> : null}
          {m.composer_save({}, { locale })}
        </Button>
      </div>
    </div>
  );
}
