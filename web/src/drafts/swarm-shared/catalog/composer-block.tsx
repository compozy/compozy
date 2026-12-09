/**
 * `composer` block renderer (`_dx.md` §Block catalog (v1)).
 * Compact inline feed composer with `@` mention menu, keyboard navigation, and Enter send.
 */
import { ArrowUp, AtSign } from "@compozy/ui/icons";
import { useState, type KeyboardEvent } from "react";

import { Button, cn } from "@compozy/ui";

export interface ComposerBlockProps {
  placeholder: string;
  mentions: readonly string[];
  disabled?: boolean;
  disabledNote?: string;
  onSubmit: (text: string) => void;
}

export function ComposerBlock({
  placeholder,
  mentions,
  disabled = false,
  disabledNote,
  onSubmit,
}: ComposerBlockProps) {
  const [draft, setDraft] = useState("");
  const [menuOpen, setMenuOpen] = useState(false);

  const send = () => {
    const trimmed = draft.trim();
    if (!trimmed || disabled) return;
    onSubmit(trimmed);
    setDraft("");
    setMenuOpen(false);
  };

  const insertMention = (name: string) => {
    setDraft(prev => {
      const cleaned = prev.endsWith("@") ? prev.slice(0, -1) : prev;
      const prefix = cleaned.length > 0 && !cleaned.endsWith(" ") ? `${cleaned} ` : cleaned;
      return `${prefix}@${name} `;
    });
    setMenuOpen(false);
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      send();
    } else if (event.key === "Escape" && menuOpen) {
      event.preventDefault();
      setMenuOpen(false);
    }
  };

  return (
    <div
      className="relative flex flex-col gap-1 border-t border-line bg-canvas px-3 py-2"
      data-slot="catalog-composer-block"
    >
      {menuOpen && mentions.length > 0 ? (
        <div
          aria-label="Mention suggestions"
          className="absolute right-3 bottom-full left-3 z-20 mb-1.5 flex max-h-40 flex-col gap-0.5 overflow-y-auto rounded-lg border border-line bg-popover p-1 shadow-pop"
          role="listbox"
        >
          {mentions.map(name => (
            <button
              aria-selected={false}
              className="flex items-center gap-2 rounded-sm px-2.5 py-1.5 text-left text-meta text-fg outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring"
              key={name}
              onClick={() => insertMention(name)}
              role="option"
              type="button"
            >
              <AtSign aria-hidden="true" className="size-3 text-subtle" />
              <span className="truncate font-medium">{name}</span>
            </button>
          ))}
        </div>
      ) : null}

      <div
        className={cn(
          "flex items-end gap-2 rounded-lg border border-line bg-canvas-soft px-2.5 py-1.5 focus-within:border-line-focus",
          disabled && "opacity-60"
        )}
      >
        <Button
          aria-expanded={menuOpen}
          aria-label="Insert mention"
          disabled={disabled || mentions.length === 0}
          onClick={() => setMenuOpen(prev => !prev)}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <AtSign aria-hidden="true" className="size-3.5" />
        </Button>

        <textarea
          aria-label={placeholder}
          className="max-h-24 min-h-6 flex-1 resize-none bg-transparent py-0.5 text-small-body text-fg outline-none placeholder:text-subtle"
          disabled={disabled}
          onChange={event => {
            const val = event.target.value;
            setDraft(val);
            if (val.endsWith("@") && mentions.length > 0) setMenuOpen(true);
          }}
          onKeyDown={handleKeyDown}
          placeholder={placeholder}
          rows={1}
          value={draft}
        />

        <Button
          aria-label="Send note"
          className="size-6 rounded-pill"
          disabled={disabled || draft.trim().length === 0}
          onClick={send}
          size="icon-xs"
          type="button"
          variant="primary"
        >
          <ArrowUp aria-hidden="true" className="size-3.5" />
        </Button>
      </div>

      {disabledNote ? <p className="m-0 text-micro text-subtle">{disabledNote}</p> : null}
    </div>
  );
}
