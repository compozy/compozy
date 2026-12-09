/**
 * Pure stand-in for the composer `/` slash-command menu (`_uiux.md` §S13).
 * Production `SessionComposerCommandMenu` binds open state to the Lexical editor; this
 * stand-in reuses the real `TRIGGER_MENU_*` class contracts and supports pointer + keyboard
 * navigation (ArrowUp, ArrowDown, Home, End, Enter).
 */
import { Eraser, MessagesSquare, Minimize2, type LucideIcon } from "@compozy/ui/icons";
import { useRef, useState, type KeyboardEvent } from "react";

import { Pill, cn } from "@compozy/ui";

import {
  TRIGGER_MENU_ITEMS_CLASS,
  TRIGGER_MENU_POPOVER_CLASS,
  TRIGGER_MENU_ROW_GEOMETRY,
  TRIGGER_MENU_ROW_ICON_WELL,
  TRIGGER_MENU_ROW_LABEL,
} from "@/components/assistant-ui/session-composer-trigger-menu-classes";

export interface SlashCommandOption {
  token: string;
  description: string;
  section: string;
  origin?: string;
  icon: LucideIcon;
}

const BUILTIN_SLASH_COMMANDS: readonly SlashCommandOption[] = [
  {
    token: "/side",
    description: "Ask a side question while this session keeps working",
    section: "Session",
    icon: MessagesSquare,
  },
  {
    token: "/compact",
    description: "Compact conversation context",
    section: "Session",
    icon: Minimize2,
  },
  {
    token: "/clear",
    description: "Clear the visible transcript",
    section: "Session",
    icon: Eraser,
  },
];

export function ComposerSlashCommandStandIn({
  extensionCommands = [],
  selectedToken,
  onSelect,
}: {
  extensionCommands?: readonly SlashCommandOption[];
  selectedToken?: string;
  onSelect?: (token: string) => void;
}) {
  const commands = [...extensionCommands, ...BUILTIN_SLASH_COMMANDS];
  const [activeToken, setActiveToken] = useState(selectedToken ?? commands[0]?.token ?? "/side");
  const optionRefs = useRef<Record<string, HTMLButtonElement | null>>({});
  const sections = Array.from(new Set(commands.map(cmd => cmd.section)));

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const idx = commands.findIndex(cmd => cmd.token === activeToken);
    if (commands.length === 0) return;

    let nextIdx: number | null = null;
    if (event.key === "ArrowDown") nextIdx = (idx + 1) % commands.length;
    else if (event.key === "ArrowUp") nextIdx = (idx - 1 + commands.length) % commands.length;
    else if (event.key === "Home") nextIdx = 0;
    else if (event.key === "End") nextIdx = commands.length - 1;
    else if (event.key === "Enter" && idx >= 0) {
      event.preventDefault();
      onSelect?.(commands[idx]!.token);
      return;
    }

    if (nextIdx !== null) {
      event.preventDefault();
      const target = commands[nextIdx]!;
      setActiveToken(target.token);
      optionRefs.current[target.token]?.focus();
    }
  };

  return (
    <div
      aria-label="Session commands"
      className={cn(TRIGGER_MENU_POPOVER_CLASS, "static mb-0")}
      data-testid="host-slash-command-menu"
      onKeyDown={handleKeyDown}
      role="listbox"
    >
      <div className={TRIGGER_MENU_ITEMS_CLASS}>
        {sections.map((section, sectionIdx) => (
          <div key={section}>
            {sectionIdx > 0 ? (
              <div className="-mx-1 my-1 h-px bg-line" role="presentation" />
            ) : null}
            <div
              className="eyebrow px-2 pt-2 pb-1 text-muted-foreground"
              role="presentation"
            >
              {section}
            </div>
            {commands
              .filter(cmd => cmd.section === section)
              .map(cmd => {
                const IconComp = cmd.icon;
                const highlighted = activeToken === cmd.token;
                return (
                  <button
                    aria-selected={highlighted}
                    className={cn(
                      TRIGGER_MENU_ROW_GEOMETRY,
                      "group/trigger-row cursor-pointer text-left text-fg outline-none select-none",
                      "transition-colors duration-fast ease-out hover:bg-surface-2 focus-visible:shadow-focus-ring",
                      highlighted && "bg-surface-2"
                    )}
                    data-command-token={cmd.token}
                    data-highlighted={highlighted ? "" : undefined}
                    data-testid={`host-slash-item-${cmd.token.slice(1)}`}
                    key={cmd.token}
                    onClick={() => {
                      setActiveToken(cmd.token);
                      onSelect?.(cmd.token);
                    }}
                    onFocus={() => setActiveToken(cmd.token)}
                    onMouseEnter={() => setActiveToken(cmd.token)}
                    ref={node => {
                      optionRefs.current[cmd.token] = node;
                    }}
                    role="option"
                    type="button"
                  >
                    <span
                      className={cn(
                        TRIGGER_MENU_ROW_ICON_WELL,
                        highlighted ? "text-fg" : "text-muted-foreground"
                      )}
                    >
                      <IconComp aria-hidden="true" className="size-3.5" />
                    </span>
                    <span className={TRIGGER_MENU_ROW_LABEL}>
                      <span className="shrink-0 font-mono font-medium">{cmd.token}</span>
                      <span className="truncate text-transcript-caption text-subtle">
                        {cmd.description}
                      </span>
                    </span>
                    {cmd.origin ? (
                      <span className="ml-auto flex shrink-0 items-center gap-1.5">
                        <Pill className="max-w-28 truncate" mono size="xs">
                          {cmd.origin}
                        </Pill>
                      </span>
                    ) : null}
                  </button>
                );
              })}
          </div>
        ))}
      </div>
    </div>
  );
}
