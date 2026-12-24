import * as m from "@compozy/i18n/messages/swarm_conversation";
import { useLocale } from "@compozy/i18n/react";
import { cn, TalkKindIcon } from "@compozy/ui";
import type { ReactNode } from "react";

import { observeEdgeFade } from "../../../lib/edge-fade";
import type { ConversationKind, ConversationView } from "../../../lib/team-run/conversation";
import { kindPlural } from "./kind-look";

interface ViewButtonProps {
  active: boolean;
  label?: string;
  onClick: () => void;
  children: ReactNode;
}

function ViewButton({ active, label, onClick, children }: ViewButtonProps) {
  return (
    <button
      aria-label={label}
      aria-pressed={active}
      className={cn(
        "inline-flex h-7 shrink-0 items-center gap-1.5 rounded-sm px-2 text-meta font-medium tabular-nums outline-none transition-colors duration-fast ease-out hover:bg-surface-2 focus-visible:shadow-focus-inset",
        active ? "bg-surface-2 text-fg-strong" : "text-muted-foreground"
      )}
      onClick={onClick}
      title={label}
      type="button"
    >
      {children}
    </button>
  );
}

export interface ViewFilterProps {
  kinds: readonly ConversationKind[];
  selected: ConversationView;
  /** Messages that the current filter found. */
  total: number;
  onSelect: (view: ConversationView) => void;
}

/** Two depths of the chat, then each kind. A kind shows its word when it is active or has room. */
export function ViewFilter({ kinds, selected, total, onSelect }: ViewFilterProps) {
  const locale = useLocale();
  return (
    <div
      aria-label={m.swarm_conversation_messages_to_show({}, { locale })}
      className="-ml-2 min-w-0 flex-1 overflow-x-auto [scrollbar-width:none]"
      ref={observeEdgeFade}
      role="group"
    >
      <div className="flex w-max items-center gap-0.5">
        <ViewButton active={selected === "highlights"} onClick={() => onSelect("highlights")}>
          {m.swarm_conversation_highlights({}, { locale })}
        </ViewButton>
        <ViewButton active={selected === "all"} onClick={() => onSelect("all")}>
          {m.swarm_conversation_all({}, { locale })}
        </ViewButton>
        <span aria-hidden="true" className="mx-1.5 h-4 w-px shrink-0 bg-line" />
        {kinds.map(kind => {
          const active = selected === kind;
          const word = kindPlural(kind, locale);
          return (
            <ViewButton active={active} key={kind} label={word} onClick={() => onSelect(kind)}>
              <span aria-hidden="true" className="contents">
                <TalkKindIcon kind={kind} />
                <span className={active ? undefined : "hidden @min-[72rem]/team-panel:inline"}>
                  {word}
                </span>
                {active ? total.toLocaleString(locale) : null}
              </span>
            </ViewButton>
          );
        })}
      </div>
    </div>
  );
}
