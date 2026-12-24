import * as m from "@compozy/i18n/messages/swarm_conversation";
import { useLocale } from "@compozy/i18n/react";
import { cn } from "@compozy/ui";
import { MessagesSquare, UserRound } from "@compozy/ui/icons";
import { useState, type KeyboardEvent, type ReactNode } from "react";

import { observeEdgeFade } from "../../../lib/edge-fade";
import { isOperator } from "../../../lib/team-run/activity-people";
import { readerText } from "../../../lib/team-run/conversation-talk";
import { MemberMark } from "../parts/member-mark";

const EVERYONE = "";

/** The selected tab can be outside the row, for example after a filter that another control set. */
function showTab(tab: HTMLButtonElement | null) {
  tab?.scrollIntoView({ block: "nearest", inline: "nearest" });
}

interface MemberTabProps {
  name: string;
  active: boolean;
  /** The one tab that the Tab key reaches. */
  stop: boolean;
  onFocus: () => void;
  onClick: () => void;
  children: ReactNode;
}

function MemberTab({ name, active, stop, onFocus, onClick, children }: MemberTabProps) {
  return (
    <button
      aria-pressed={active}
      className={cn(
        "inline-flex h-8 shrink-0 items-center gap-1.5 rounded-md px-2.5 text-small-body whitespace-nowrap outline-none transition-colors duration-fast ease-out focus-visible:shadow-focus-inset",
        active ? "bg-surface-2 text-fg-strong" : "text-muted-foreground hover:text-fg"
      )}
      data-member={name}
      onClick={onClick}
      onFocus={onFocus}
      ref={active ? showTab : undefined}
      tabIndex={stop ? 0 : -1}
      type="button"
    >
      {children}
    </button>
  );
}

function neighborOf(event: KeyboardEvent<HTMLElement>): HTMLButtonElement | undefined {
  const items = [...event.currentTarget.querySelectorAll("button")];
  const index = items.findIndex(item => item === event.target);
  const next: Partial<Record<string, number>> = {
    ArrowLeft: Math.max(0, index - 1),
    ArrowRight: Math.min(items.length - 1, index + 1),
    Home: 0,
    End: items.length - 1,
  };
  const target = next[event.key];
  return index < 0 || target === undefined ? undefined : items[target];
}

export interface MemberTabsProps {
  names: readonly string[];
  selected: string | null;
  /** Messages of the selected member. */
  total?: number;
  onSelect: (name: string | null) => void;
}

/** The faces that take part. Press one to read only its messages. Arrows move between them. */
export function MemberTabs({ names, selected, total, onSelect }: MemberTabsProps) {
  const locale = useLocale();
  const [stop, setStop] = useState(selected ?? EVERYONE);
  return (
    <div
      aria-label={m.swarm_conversation_by_member({}, { locale })}
      className="min-w-0 flex-1 overflow-x-auto [scrollbar-width:none]"
      onKeyDown={event => {
        const next = neighborOf(event);
        if (!next) return;
        event.preventDefault();
        next.focus();
        next.scrollIntoView({ block: "nearest", inline: "nearest" });
      }}
      ref={observeEdgeFade}
      role="toolbar"
    >
      <div className="flex w-max gap-0.5">
        <MemberTab
          active={selected === null}
          name={EVERYONE}
          onClick={() => onSelect(null)}
          onFocus={() => setStop(EVERYONE)}
          stop={stop === EVERYONE}
        >
          <MessagesSquare aria-hidden="true" className="size-4" />
          {m.swarm_conversation_everyone({}, { locale })}
        </MemberTab>
        {names.map(name => (
          <MemberTab
            active={selected === name}
            key={name}
            name={name}
            onClick={() => onSelect(selected === name ? null : name)}
            onFocus={() => setStop(name)}
            stop={stop === name}
          >
            {isOperator(name) ? (
              <UserRound aria-hidden="true" className="size-4" />
            ) : (
              <MemberMark name={name} size={18} />
            )}
            {readerText(name, locale)}
            {selected === name && total !== undefined ? (
              <span className="text-subtle tabular-nums">{total.toLocaleString(locale)}</span>
            ) : null}
          </MemberTab>
        ))}
      </div>
    </div>
  );
}
