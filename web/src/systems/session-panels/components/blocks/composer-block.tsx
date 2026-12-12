import {
  Button,
  cn,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Spinner,
  Textarea,
} from "@compozy/ui";
import { ArrowUp, AtSign } from "@compozy/ui/icons";

import type { PanelBlock } from "../../types";
import { PanelActionNote } from "./panel-action-button";
import { usePanelComposer } from "../../hooks/use-panel-composer";

function MentionMenu({
  mentions,
  disabled,
  onPick,
}: {
  mentions: readonly string[];
  disabled: boolean;
  onPick: (name: string) => void;
}) {
  if (mentions.length === 0) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            aria-label="Insert mention"
            disabled={disabled}
            size="icon-xs"
            type="button"
            variant="quiet"
          />
        }
      >
        <AtSign aria-hidden="true" className="size-3.5" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start">
        {mentions.map(name => (
          <DropdownMenuItem key={name} onClick={() => onPick(name)}>
            {name}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function MentionSuggestions({
  suggestions,
  onPick,
}: {
  suggestions: readonly string[];
  onPick: (name: string) => void;
}) {
  if (suggestions.length === 0) return null;
  return (
    <div aria-label="Mention suggestions" className="flex flex-wrap gap-1" role="group">
      {suggestions.map(name => (
        <Button key={name} onClick={() => onPick(name)} size="xs" type="button" variant="quiet">
          @{name}
        </Button>
      ))}
    </div>
  );
}

/**
 * `composer`: one text field that runs its bound action with the text as `submit.field`.
 * Enter sends; Shift+Enter adds a line. The text stays until the action succeeds.
 */
export function ComposerBlock({ block }: { block: PanelBlock }) {
  const composer = usePanelComposer(block);
  const { disabled, sending } = composer;
  const placeholder = block.placeholder ?? "Write a message";
  return (
    <div className="flex min-w-0 flex-col gap-1 wrap-anywhere" data-slot="panel-composer-block">
      <div
        className={cn(
          "flex items-end gap-2 rounded-lg border border-line bg-canvas-soft px-2.5 py-1.5 focus-within:border-line-focus has-[textarea:focus-visible]:shadow-focus-ring",
          disabled && "opacity-60"
        )}
      >
        <MentionMenu
          disabled={disabled}
          mentions={composer.mentions}
          onPick={composer.insertMention}
        />
        <Textarea
          aria-label={placeholder}
          className="max-h-24 min-h-6 min-w-0 flex-1 resize-none border-0 bg-transparent p-0 py-0.5 shadow-none focus-visible:shadow-none"
          disabled={disabled}
          onChange={event => composer.setDraft(event.target.value)}
          onKeyDown={composer.onKeyDown}
          placeholder={placeholder}
          rows={1}
          value={composer.draft}
        />
        <Button
          aria-busy={sending || undefined}
          aria-label="Send"
          disabled={disabled || sending || !composer.canSend}
          onClick={() => void composer.send()}
          size="icon-xs"
          type="button"
          variant="primary"
        >
          {sending ? (
            <Spinner aria-hidden="true" className="size-3.5" />
          ) : (
            <ArrowUp aria-hidden="true" className="size-3.5" />
          )}
        </Button>
      </div>
      <MentionSuggestions onPick={composer.insertMention} suggestions={composer.suggestions} />
      {block.hint ? <p className="m-0 text-micro text-muted-foreground">{block.hint}</p> : null}
      {composer.notes.length ? (
        <p className="m-0 text-micro text-muted-foreground" role="status">
          {composer.notes.join(" · ")}
        </p>
      ) : null}
      {block.submit ? <PanelActionNote actionId={block.submit.action.id} /> : null}
    </div>
  );
}
