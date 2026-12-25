import * as m from "@compozy/i18n/messages/ui";
import { getLocale } from "@compozy/i18n";
/**
 * Value shapes and matching rules for `SymbolPicker`.
 *
 * Domain-free on purpose: the picker knows how to search, tint, and validate,
 * while the icon set, emoji set, and suggested swatches are supplied by whoever
 * mounts it.
 */
import { formatHexColor, parseHexColor } from "@compozy/client-core/identity";

import { foldSearchText } from "./search-text";

export type SymbolKind = "icon" | "emoji";

/** A symbol on its color plate, or standing alone with the color as its ink. */
export type SymbolBackground = "plate" | "none";

export interface SymbolPickerLabels {
  kind: string;
  icons: string;
  emojis: string;
  searchIcons: string;
  searchEmojis: string;
  swatches: string;
  customColor: string;
  customColorToggle: string;
  invalidColor: string;
  skinTone: string;
  loadingEmojis: string;
  loadingIcons: string;
  background: string;
  backgroundPlate: string;
  backgroundNone: string;
  noResults: (kind: SymbolKind, query: string, otherTab: string) => string;
}

export function symbolPickerLabels(locale = getLocale()): SymbolPickerLabels {
  return {
    kind: m.ui_symbol_kind({}, { locale }),
    icons: m.ui_icons({}, { locale }),
    emojis: m.ui_emojis({}, { locale }),
    searchIcons: m.ui_search_icons({}, { locale }),
    searchEmojis: m.ui_search_emojis({}, { locale }),
    swatches: m.ui_suggested_colors({}, { locale }),
    customColor: m.ui_custom_color({}, { locale }),
    customColorToggle: m.ui_pick_a_custom_color({}, { locale }),
    invalidColor: m.ui_enter_a_color_like_4ea7fc({}, { locale }),
    skinTone: m.ui_change_skin_tone({}, { locale }),
    loadingEmojis: m.ui_loading_emojis({}, { locale }),
    loadingIcons: m.ui_loading_icons({}, { locale }),
    background: m.ui_background({}, { locale }),
    backgroundPlate: m.ui_filled({}, { locale }),
    backgroundNone: m.ui_no_background({}, { locale }),
    noResults: (kind, query, otherTab) =>
      m.ui_no_match_try_the_tab(
        {
          value:
            kind === "icon"
              ? m.ui_icons({}, { locale }).toLocaleLowerCase(locale)
              : m.ui_emojis({}, { locale }).toLocaleLowerCase(locale),
          query,
          otherTab,
        },
        { locale }
      ),
  };
}

export const SYMBOL_PICKER_DEFAULT_LABELS = symbolPickerLabels("en");

export interface SymbolValue {
  kind: SymbolKind;
  /** An icon token for `kind: "icon"`, or the grapheme itself for `kind: "emoji"`. */
  value: string;
}

export interface SymbolSwatch {
  label: string;
  value: string;
}

export interface SymbolIconOption {
  /** Sprite symbol id, also the accessible name when no label is supplied. */
  name: string;
  label?: string;
  keywords?: string;
}

/**
 * Canonicalizes a user-typed color to `#rrggbb`, accepting shorthand and a
 * missing hash. Returns null when the value is not a color, which is what the
 * picker's inline error branches on.
 */
export function normalizeHexColor(input: string): string | null {
  const parsed = parseHexColor(input);
  return parsed === null ? null : formatHexColor(parsed);
}

/** Substring match over name, label, and keywords, without case or accents. */
export function matchesSymbolQuery(option: SymbolIconOption, query: string): boolean {
  const needle = foldSearchText(query.trim());
  if (needle === "") return true;
  return foldSearchText(`${option.name} ${option.label ?? ""} ${option.keywords ?? ""}`).includes(
    needle
  );
}
