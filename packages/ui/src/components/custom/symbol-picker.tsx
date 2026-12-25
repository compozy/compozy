import type { SpriteIconProps } from "./sprite-icon";
import { useLocale } from "@compozy/i18n/react";
import * as React from "react";
import type { Locale as EmojiLocale } from "frimousse";

import type {
  SymbolBackground,
  SymbolIconOption,
  SymbolKind,
  SymbolPickerLabels,
  SymbolSwatch,
  SymbolValue,
} from "../../lib/symbol-palette";
import { matchesSymbolQuery, symbolPickerLabels } from "../../lib/symbol-palette";
import { cn } from "../../lib/utils";
import { Spinner } from "../spinner";
import { PillGroup } from "./pill-group";
import { SearchInput } from "./search-input";
import { SymbolPickerColorSection } from "./symbol-picker-color-section";
import { SymbolPickerIconGrid } from "./symbol-picker-icon-grid";

const LazySymbolPickerEmojiPane = React.lazy(() =>
  import("./symbol-picker-emoji-pane").then(module => ({ default: module.SymbolPickerEmojiPane }))
);

export interface SymbolPickerProps extends Omit<React.ComponentProps<"div">, "onChange"> {
  /** The chosen color, as `#rrggbb`. */
  color: string;
  onColorChange: (next: string) => void;
  onColorValidityChange?: (valid: boolean) => void;
  symbol: SymbolValue;
  onSymbolChange: (next: SymbolValue) => void;
  /** Full icon catalog, usually from a lazily loaded manifest. */
  icons: readonly SymbolIconOption[];
  iconsLoading?: boolean;
  /** URL of the SVG sprite whose `<symbol>` ids are the icon names. */
  spriteUrl: SpriteIconProps["spriteUrl"];
  /** Base URL serving Emojibase JSON as `{emojibaseUrl}/{locale}/data.json`. */
  emojibaseUrl: string;
  emojiLocale?: EmojiLocale;
  swatches: readonly SymbolSwatch[];
  /** Surface the grid is painted on, so ink contrast is measured against it. */
  surface?: string;
  /** Generic English by default; override to localize or re-word. */
  labels?: SymbolPickerLabels;
  /** Whether the symbol sits on its color plate; offered only with `onBackgroundChange`. */
  background?: SymbolBackground;
  /** Shows the Background choice; with `none` the color becomes the symbol's ink. */
  onBackgroundChange?: (next: SymbolBackground) => void;
}

/** Picks a symbol and color while previewing their combined identity. */
export function SymbolPicker({
  className,
  color,
  onColorChange,
  onColorValidityChange,
  symbol,
  onSymbolChange,
  icons,
  iconsLoading = false,
  spriteUrl,
  emojibaseUrl,
  emojiLocale,
  swatches,
  surface,
  labels: overrideLabels,
  background = "plate",
  onBackgroundChange,
  ...props
}: SymbolPickerProps) {
  const locale = useLocale();
  const labels = overrideLabels ?? symbolPickerLabels(locale);
  // An explicit tab choice persists until the component remounts.
  const [browsing, setBrowsing] = React.useState<SymbolKind | null>(null);
  const [query, setQuery] = React.useState("");
  const kind = browsing ?? symbol.kind;

  const matchingIcons = icons.filter(icon => matchesSymbolQuery(icon, query));
  const otherTab = kind === "icon" ? labels.emojis : labels.icons;

  const handleKindChange = (next: SymbolKind) => {
    setBrowsing(next);
    setQuery("");
  };

  return (
    <div data-slot="symbol-picker" className={cn("flex flex-col gap-3", className)} {...props}>
      <div className="flex items-center justify-between gap-2">
        <PillGroup
          items={[
            { value: "icon", label: labels.icons },
            { value: "emoji", label: labels.emojis },
          ]}
          value={kind}
          onChange={handleKindChange}
          size="sm"
          aria-label={labels.kind}
        />
        {onBackgroundChange ? (
          <PillGroup
            items={[
              { value: "plate" as const, label: labels.backgroundPlate },
              { value: "none" as const, label: labels.backgroundNone },
            ]}
            value={background}
            onChange={onBackgroundChange}
            size="sm"
            aria-label={labels.background}
            data-slot="symbol-picker-background"
          />
        ) : null}
      </div>
      <SymbolPickerColorSection
        color={color}
        onChange={onColorChange}
        onValidityChange={onColorValidityChange}
        swatches={swatches}
        swatchesLabel={labels.swatches}
        customLabel={labels.customColor}
        customToggleLabel={labels.customColorToggle}
        invalidMessage={labels.invalidColor}
      />
      {kind === "icon" ? (
        <>
          <SearchInput
            value={query}
            onChange={setQuery}
            placeholder={labels.searchIcons}
            aria-label={labels.searchIcons}
            className="w-full"
          />
          <SymbolPickerIconGrid
            icons={matchingIcons}
            spriteUrl={spriteUrl}
            selected={symbol.kind === "icon" ? symbol.value : ""}
            onSelect={value => onSymbolChange({ kind: "icon", value })}
            color={color}
            surface={surface}
            label={labels.icons}
            emptyMessage={labels.noResults("icon", query.trim(), otherTab)}
            loading={iconsLoading}
            loadingLabel={labels.loadingIcons}
          />
        </>
      ) : (
        <React.Suspense
          fallback={
            <div
              role="status"
              aria-label={labels.loadingEmojis}
              className="grid h-symbol-picker-grid place-items-center rounded-md"
            >
              <Spinner aria-hidden="true" className="size-4 text-subtle" />
            </div>
          }
        >
          <LazySymbolPickerEmojiPane
            emojibaseUrl={emojibaseUrl}
            locale={emojiLocale ?? (locale === "pt-BR" ? "pt" : "en")}
            selected={symbol.kind === "emoji" ? symbol.value : ""}
            onSelect={value => onSymbolChange({ kind: "emoji", value })}
            color={color}
            surface={surface}
            labels={labels}
          />
        </React.Suspense>
      )}
    </div>
  );
}
