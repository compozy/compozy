import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { Bot } from "@compozy/ui/icons";

import { CommandItem, CommandShortcut } from "@compozy/ui";

import { cn } from "@/lib/utils";

import type { PaletteAgentFallback } from "../lib/cmd-palette-sections";
import { paletteRowClass } from "../lib/palette-view-inset";

export interface OsPaletteFallbackRowProps {
  fallback: PaletteAgentFallback;
  pending: boolean;
  onSelect(query: string): void;
}

/** Agent delegation is a normal result row: a plain agent glyph, the query, and ↵. */
export function OsPaletteFallbackRow({ fallback, pending, onSelect }: OsPaletteFallbackRowProps) {
  const locale = useLocale();
  return (
    <CommandItem
      forceMount
      aria-busy={pending || undefined}
      className={cn(paletteRowClass, "mt-1.5 border-t border-line-soft")}
      data-palette-row={fallback.value}
      data-testid="os-palette-agent-fallback"
      value={fallback.value}
      onSelect={() => onSelect(fallback.query)}
    >
      <Bot aria-hidden="true" className="size-3.5 text-muted-foreground" />
      <span className="min-w-0 truncate leading-none text-fg">
        {m.shell_ask_agent({}, { locale })}{" "}
        <span className="text-fg-strong">&apos;{fallback.query}&apos;</span>
      </span>
      <CommandShortcut>{pending ? m.shell_starting({}, { locale }) : "↵"}</CommandShortcut>
    </CommandItem>
  );
}
