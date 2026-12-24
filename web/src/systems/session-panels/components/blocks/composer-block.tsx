import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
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
import { use } from "react";

import { PanelDraftPlaceContext } from "../../contexts/panel-drafts-context";
import { composerDraftKey } from "../../stores/panel-drafts-store";
import type { PanelBlock } from "../../types";
import { PanelMemberAvatar } from "./panel-member-avatar";
import { PanelActionNote } from "./panel-action-button";
import { usePanelComposer } from "../../hooks/use-panel-composer";
import { usePanelDrafts } from "../../hooks/use-panel-draft";

function MentionMenu({
  mentions,
  disabled,
  onPick,
}: {
  mentions: readonly string[];
  disabled: boolean;
  onPick: (name: string) => void;
}) {
  const locale = useLocale();

  if (mentions.length === 0) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            aria-label={m.panels_insert_mention({}, { locale })}
            disabled={disabled}
            size="icon-sm"
            type="button"
            variant="quiet"
          />
        }
      >
        <AtSign aria-hidden="true" className="size-3.5" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="max-h-64 overflow-y-auto">
        {mentions.map(name => (
          <DropdownMenuItem key={name} onClick={() => onPick(name)}>
            <span aria-hidden="true">
              <PanelMemberAvatar name={name} size={18} />
            </span>{" "}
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
  const locale = useLocale();

  if (suggestions.length === 0) return null;
  return (
    <div
      aria-label={m.panels_mention_suggestions({}, { locale })}
      className="flex flex-wrap gap-1"
      role="group"
    >
      {suggestions.map(name => (
        <Button key={name} onClick={() => onPick(name)} size="xs" type="button" variant="quiet">
          <span aria-hidden="true">
            <PanelMemberAvatar name={name} size={16} />
          </span>{" "}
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
  const locale = useLocale();

  const drafts = usePanelDrafts();
  const place = use(PanelDraftPlaceContext);
  const composer = usePanelComposer(block, {
    drafts,
    key: composerDraftKey(place, block.id, block.submit?.action.id),
    start: block.text ?? "",
  });
  const { disabled, sending } = composer;
  const placeholder = block.placeholder ?? m.panels_write_a_message({}, { locale });
  return (
    <div className="flex min-w-0 flex-col gap-1 wrap-anywhere" data-slot="panel-composer-block">
      <div
        className={cn(
          "flex items-end gap-2 rounded-lg border border-line bg-canvas-soft p-2 focus-within:border-line-focus focus-within:shadow-focus-ring",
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
          className="max-h-24 min-h-7 min-w-0 flex-1 resize-none border-0 bg-transparent p-0 py-1 shadow-none focus-visible:shadow-none"
          disabled={disabled}
          onChange={event => composer.setDraft(event.target.value)}
          onKeyDown={composer.onKeyDown}
          placeholder={placeholder}
          rows={1}
          value={composer.draft}
        />
        <Button
          aria-busy={sending || undefined}
          aria-label={m.panels_send({}, { locale })}
          disabled={disabled || sending || !composer.canSend}
          onClick={() => void composer.send()}
          size="icon-sm"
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
