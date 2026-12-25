import { useLocale } from "@compozy/i18n/react";
import { EmojiPicker, type Locale as EmojiLocale } from "frimousse";
import { useState } from "react";

import { IDENTITY_SURFACE_VALUE, identityColorsFor } from "@compozy/client-core/identity";
import type { SymbolPickerLabels } from "../../lib/symbol-palette";
import { cn } from "../../lib/utils";
import { Spinner } from "../spinner";
import { useSymbolPickerEmojiColumns } from "./hooks/use-symbol-picker-emoji-columns";
import { SearchInput } from "./search-input";

export interface SymbolPickerEmojiPaneProps {
  /** Base URL serving Emojibase JSON as `{emojibaseUrl}/{locale}/data.json`. */
  emojibaseUrl: string;
  locale?: EmojiLocale;
  /** Currently chosen emoji grapheme, or "" when an icon owns the symbol. */
  selected: string;
  onSelect: (emoji: string) => void;
  color: string;
  surface?: string;
  labels: SymbolPickerLabels;
}

/** Emoji tab body: frimousse search, skin tone, and virtualized grid. */
export function SymbolPickerEmojiPane({
  emojibaseUrl,
  locale,
  selected,
  onSelect,
  color,
  surface = IDENTITY_SURFACE_VALUE,
  labels,
}: SymbolPickerEmojiPaneProps) {
  const language = useLocale();
  const plate = identityColorsFor(color, surface).bg;
  const { columns, cellProbe, viewport } = useSymbolPickerEmojiColumns();
  const [query, setQuery] = useState("");

  return (
    <EmojiPicker.Root
      {...(columns === undefined ? {} : { columns })}
      emojibaseUrl={emojibaseUrl}
      locale={locale ?? (language === "pt-BR" ? "pt" : "en")}
      onEmojiSelect={picked => onSelect(picked.emoji)}
      data-slot="symbol-picker-emoji-pane"
      className="relative flex flex-col gap-3"
    >
      <span
        ref={cellProbe}
        aria-hidden="true"
        className="pointer-events-none invisible absolute size-symbol-picker-cell"
      />
      <div className="flex items-center gap-2">
        <SearchInput
          aria-label={labels.searchEmojis}
          placeholder={labels.searchEmojis}
          containerClassName="min-w-0 flex-1"
          control={EmojiPicker.Search}
          data-slot="symbol-picker-emoji-search"
          value={query}
          onChange={setQuery}
        />
        <EmojiPicker.SkinToneSelector
          title={labels.skinTone}
          aria-label={labels.skinTone}
          data-slot="symbol-picker-skin-tone"
          className={cn(
            "grid size-7 shrink-0 cursor-pointer place-items-center rounded-md",
            "text-small-body outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring"
          )}
        />
      </div>
      <EmojiPicker.Viewport ref={viewport} className="h-symbol-picker-grid rounded-md outline-none">
        <EmojiPicker.Loading
          aria-label={labels.loadingEmojis}
          className="grid h-full place-items-center"
        >
          <Spinner className="size-4 text-subtle" />
        </EmojiPicker.Loading>
        <EmojiPicker.Empty className="block px-1 py-3 text-small-body text-subtle">
          {({ search }) => labels.noResults("emoji", search, labels.icons)}
        </EmojiPicker.Empty>
        <EmojiPicker.List
          className="pb-1 select-none"
          components={{
            CategoryHeader: ({ category, ...props }) => (
              <div
                {...props}
                // Sticky over the scrolling rows, so it paints its host's fill:
                // the picker only lives in dialogs and popovers (`popover`).
                className="bg-popover px-1 pt-2 pb-1 text-micro font-medium text-subtle"
              >
                {category.label}
              </div>
            ),
            Row: ({ children, ...props }) => (
              <div {...props} className="scroll-my-1 px-0.5">
                {children}
              </div>
            ),
            Emoji: ({ emoji, ...props }) => (
              <button
                {...props}
                type="button"
                data-selected-emoji={emoji.emoji === selected ? "true" : undefined}
                style={emoji.emoji === selected ? { backgroundColor: plate } : undefined}
                className={cn(
                  "grid size-symbol-picker-cell cursor-pointer place-items-center rounded-xs",
                  "text-small-body transition-colors data-[active]:bg-selected hover:bg-surface-2"
                )}
              >
                {emoji.emoji}
              </button>
            ),
          }}
        />
      </EmojiPicker.Viewport>
    </EmojiPicker.Root>
  );
}
