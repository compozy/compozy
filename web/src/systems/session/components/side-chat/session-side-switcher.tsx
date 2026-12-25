import { type Locale } from "@compozy/i18n";
import * as sideMessages from "@compozy/i18n/messages/composer_states";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Command,
  CommandEmpty,
  CommandInput,
  CommandItem,
  CommandList,
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@compozy/ui";
import { ChevronDown, FilePenLine, Plus } from "@compozy/ui/icons";
import { useRef, useState } from "react";

import { sideChatTitle } from "../../lib/session-side";
import type { SessionSideHeaderModel } from "./session-side-header-model";
import { SessionSideSignalMark } from "./session-side-signal-mark";

/** More conversations than this get a filter field (`_uiux.md` S1). */
const SEARCH_THRESHOLD = 6;

function currentTitle(model: SessionSideHeaderModel, locale: Locale): string {
  const { current } = model;
  if (current?.kind === "side") return sideChatTitle(current.side, locale);
  if (current?.kind === "draft") return current.draft.title;
  return sideMessages.composer_states_side_toggle({}, { locale });
}

function SwitcherTrigger({ model }: { model: SessionSideHeaderModel }) {
  const locale = useLocale();

  const { current, readOnly } = model;
  const title = currentTitle(model, locale);
  const side = current?.kind === "side" ? current.side : null;
  return (
    <PopoverTrigger
      render={
        <Button
          aria-keyshortcuts={side && !readOnly ? "F2" : undefined}
          aria-label={`${sideMessages.composer_states_side_switcher_label({}, { locale })} · ${title}`}
          className="min-w-0 max-w-full shrink gap-2 px-1.5 text-fg-strong data-[popup-open]:bg-selected"
          data-testid="side-chat-switcher"
          onDoubleClick={() => {
            if (side && !readOnly) model.onRenameStart(side.id);
          }}
          onKeyDown={event => {
            if (event.key !== "F2" || !side || readOnly) return;
            event.preventDefault();
            model.onRenameStart(side.id);
          }}
          size="sm"
          type="button"
          variant="quiet"
        />
      }
    >
      {side ? (
        <SessionSideSignalMark
          activeVisible
          seenRevision={model.seenReplyRevisionById[side.id] ?? 0}
          side={side}
        />
      ) : null}
      <span className="min-w-0 truncate text-body font-medium text-fg-strong" title={title}>
        {title}
      </span>
      {current?.kind === "draft" ? (
        <span className="shrink-0 text-micro font-normal text-subtle">
          {sideMessages.composer_states_draft({}, { locale })}
        </span>
      ) : null}
      <ChevronDown aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
    </PopoverTrigger>
  );
}

function SwitcherList({ model, close }: { model: SessionSideHeaderModel; close: () => void }) {
  const locale = useLocale();

  const { current } = model;
  return (
    <CommandList className="max-h-80 min-h-0">
      <CommandEmpty>
        {sideMessages.composer_states_side_switcher_empty({}, { locale })}
      </CommandEmpty>
      {model.drafts.map(draft => (
        <CommandItem
          className="min-h-10 gap-2.5"
          data-checked={current?.kind === "draft" && current.draft.id === draft.id}
          data-testid={`side-chat-switcher-draft-${draft.id}`}
          key={draft.id}
          keywords={[
            draft.title,
            draft.agentName,
            sideMessages.composer_states_draft({}, { locale }),
          ]}
          onSelect={() => {
            model.onSelectDraft(draft.id);
            close();
          }}
          value={draft.id}
        >
          <FilePenLine aria-hidden="true" className="size-3.5 text-subtle" />
          <span className="min-w-0 flex-1 truncate">{draft.title}</span>
          <span className="shrink-0 text-micro text-subtle">
            {sideMessages.composer_states_draft({}, { locale })} · {draft.agentName}
          </span>
        </CommandItem>
      ))}
      {model.sides.map(side => {
        const selected = current?.kind === "side" && current.side.id === side.id;
        return (
          <CommandItem
            className="min-h-10 gap-2.5"
            data-checked={selected}
            data-testid={`side-chat-switcher-item-${side.id}`}
            key={side.id}
            keywords={[sideChatTitle(side, locale), side.agent_name]}
            onSelect={() => {
              model.onSelectSide(side.id);
              close();
            }}
            value={side.id}
          >
            <span className="grid size-3.5 shrink-0 place-items-center">
              <SessionSideSignalMark
                activeVisible={selected}
                seenRevision={model.seenReplyRevisionById[side.id] ?? 0}
                side={side}
              />
            </span>
            <span className="min-w-0 flex-1 truncate" title={sideChatTitle(side, locale)}>
              {sideChatTitle(side, locale)}
            </span>
            <span className="shrink-0 text-micro text-subtle">{side.agent_name}</span>
          </CommandItem>
        );
      })}
    </CommandList>
  );
}

/**
 * The single-row header's conversation switcher (`_uiux.md` S1, approved proto): the trigger
 * shows the side chat or draft on screen with its mark; the popover lists every draft and open
 * side chat with live marks and agents, a filter past six, and "New side chat" at the bottom.
 */
export function SessionSideSwitcher({ model }: { model: SessionSideHeaderModel }) {
  const locale = useLocale();

  const [open, setOpen] = useState(false);
  const commandRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const showSearch = model.sides.length + model.drafts.length > SEARCH_THRESHOLD;
  const { current } = model;
  const selected = current?.kind === "side" ? current.side.id : current?.draft.id;
  return (
    <Popover onOpenChange={setOpen} open={open}>
      <SwitcherTrigger model={model} />
      <PopoverContent
        align="start"
        aria-label={sideMessages.composer_states_side_switcher_label({}, { locale })}
        className="max-h-(--available-height) w-96 max-w-[calc(100vw-2rem)] gap-0 overflow-hidden p-0"
        data-testid="side-chat-switcher-popover"
        initialFocus={showSearch ? inputRef : commandRef}
      >
        <Command
          className="min-h-0"
          defaultValue={selected}
          label={sideMessages.composer_states_side_switcher_label({}, { locale })}
          loop
          ref={commandRef}
        >
          {showSearch ? (
            <CommandInput
              aria-label={sideMessages.composer_states_side_switcher_filter({}, { locale })}
              placeholder={sideMessages.composer_states_side_switcher_filter({}, { locale })}
              ref={inputRef}
              variant="quiet"
            />
          ) : null}
          <SwitcherList close={() => setOpen(false)} model={model} />
        </Command>
        {model.readOnly ? null : (
          <div className="shrink-0 border-t border-line-soft p-1.5">
            <Button
              className="w-full justify-start"
              data-testid="side-chat-switcher-new"
              onClick={() => {
                setOpen(false);
                model.onNew();
              }}
              size="sm"
              type="button"
              variant="ghost"
            >
              <Plus aria-hidden="true" data-icon="inline-start" />
              {sideMessages.composer_states_new_side_chat({}, { locale })}
            </Button>
          </div>
        )}
      </PopoverContent>
    </Popover>
  );
}
