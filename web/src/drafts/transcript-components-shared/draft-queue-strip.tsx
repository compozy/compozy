/**
 * Faithful draft stand-in for production `SessionQueueStrip`
 * (`web/src/systems/session/components/session-queue-strip.tsx`).
 *
 * Production `SessionQueueStrip` imports `useSessionLabel` → `@tanstack/react-query` (rejected by
 * the prototype network guard), so this stand-in mirrors the exact sunken inset panel, header,
 * row numbering, preview truncation, and Steer / Edit / Remove controls from `@compozy/ui`.
 */
import { CornerDownRight, ListPlus, Pencil, Trash2 } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Textarea, cn } from "@compozy/ui";

export interface DraftQueuedPrompt {
  id: string;
  position: number;
  text: string;
}

export interface DraftSessionQueueStripProps {
  prompts: readonly DraftQueuedPrompt[];
  onSteer: (prompt: DraftQueuedPrompt) => void;
  onRemove: (id: string) => void;
  onEdit?: (id: string, nextText: string) => void;
  onClear?: () => void;
  className?: string;
}

export function DraftSessionQueueStrip({
  prompts,
  onSteer,
  onRemove,
  onEdit,
  onClear,
  className,
}: DraftSessionQueueStripProps) {
  const [editing, setEditing] = useState<{ id: string; text: string } | null>(null);

  if (prompts.length === 0) return null;

  return (
    <div
      className={cn("flex flex-col overflow-hidden rounded-lg bg-sunken pb-1", className)}
      data-testid="composer-queued-prompts"
    >
      <div
        className="flex h-8 items-center gap-2 pr-1.5 pl-3.5 text-eyebrow text-subtle"
        data-testid="composer-queue-header"
      >
        <span className="font-mono text-muted-foreground tabular-nums">{prompts.length}</span>
        queued
        <span className="flex-1" />
        {onClear && !editing ? (
          <Button
            className="text-muted-foreground hover:text-fg"
            onClick={onClear}
            size="xs"
            type="button"
            variant="ghost"
          >
            Clear all
          </Button>
        ) : null}
      </div>
      <div className="flex max-h-33 flex-col overflow-y-auto">
        {prompts.map(prompt =>
          editing?.id === prompt.id ? (
            <div
              className="flex min-w-0 flex-col gap-1.5 py-2 pr-2 pl-3.5"
              data-editing="true"
              key={prompt.id}
            >
              <div className="flex items-center gap-2">
                <span className="min-w-3.5 shrink-0 font-mono text-mono-id text-faint tabular-nums">
                  #{prompt.position}
                </span>
                <ListPlus aria-hidden="true" className="size-3 shrink-0 text-faint" />
                <span className="text-micro text-subtle">Editing</span>
              </div>
              <Textarea
                aria-label="Queued message"
                autoFocus
                className="resize-none px-2.5 py-1.5 leading-normal"
                onChange={event => setEditing({ id: prompt.id, text: event.target.value })}
                rows={2}
                value={editing.text}
              />
              <div className="flex items-center justify-end gap-1.5">
                <Button onClick={() => setEditing(null)} size="xs" type="button" variant="ghost">
                  Cancel
                </Button>
                <Button
                  disabled={editing.text.trim().length === 0}
                  onClick={() => {
                    onEdit?.(prompt.id, editing.text.trim());
                    setEditing(null);
                  }}
                  size="xs"
                  type="button"
                >
                  Save
                </Button>
              </div>
            </div>
          ) : (
            <div
              className="flex min-h-8 min-w-0 items-center gap-2 py-transcript-meta-gap pr-transcript-inline-gap pl-3.5"
              data-testid="composer-queued-prompt-row"
              key={prompt.id}
            >
              <span className="min-w-3.5 shrink-0 font-mono text-mono-id text-faint tabular-nums">
                #{prompt.position}
              </span>
              <ListPlus aria-hidden="true" className="size-3 shrink-0 text-faint" />
              <span
                className="min-w-0 flex-1 truncate text-transcript-body text-muted-foreground"
                title={prompt.text}
              >
                {prompt.text}
              </span>
              {!editing ? (
                <div className="flex shrink-0 items-center gap-px">
                  <Button
                    className="text-muted-foreground hover:text-fg"
                    onClick={() => onSteer(prompt)}
                    size="sm"
                    type="button"
                    variant="ghost"
                  >
                    <CornerDownRight aria-hidden="true" className="size-3" />
                    Steer
                  </Button>
                  {onEdit ? (
                    <Button
                      aria-label="Edit queued message"
                      className="text-faint hover:text-fg"
                      onClick={() => setEditing({ id: prompt.id, text: prompt.text })}
                      size="icon-xs"
                      type="button"
                      variant="ghost"
                    >
                      <Pencil aria-hidden="true" className="size-3" />
                    </Button>
                  ) : null}
                  <Button
                    aria-label="Remove from queue"
                    className="text-faint hover:text-fg"
                    onClick={() => onRemove(prompt.id)}
                    size="icon-xs"
                    type="button"
                    variant="ghost"
                  >
                    <Trash2 aria-hidden="true" className="size-3" />
                  </Button>
                </div>
              ) : null}
            </div>
          )
        )}
      </div>
    </div>
  );
}
