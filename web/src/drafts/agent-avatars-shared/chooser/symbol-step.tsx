/** The step for an icon or an emoji: the picker that the product has, with its own colors. */
import { SymbolPicker, identitySurfaceFor, type SymbolValue } from "@compozy/ui";

import {
  PROFILE_EMOJIBASE_URL,
  PROFILE_IDENTITY_SWATCHES,
  profileSpriteUrl,
} from "@/systems/profiles/lib/profile-identity";

import { useIconCatalog } from "../../agent-create/hooks/use-icon-catalog";
import { useCanvasTheme } from "../../always-on-agents-shared/use-canvas-theme";
import type { SymbolLook } from "./model";

function lookOfSymbol(symbol: SymbolValue, color: string): SymbolLook {
  return symbol.kind === "emoji"
    ? { avatar: "emoji", emoji: symbol.value, color }
    : { avatar: "icon", icon: symbol.value, color };
}

export function SymbolStep({
  look,
  onLook,
}: {
  look: SymbolLook;
  onLook: (next: SymbolLook) => void;
}) {
  const icons = useIconCatalog();
  const theme = useCanvasTheme();
  const symbol: SymbolValue =
    look.avatar === "emoji"
      ? { kind: "emoji", value: look.emoji }
      : { kind: "icon", value: look.icon };
  return (
    <SymbolPicker
      // The picker fits in the dialog, so only its grid scrolls.
      className="min-[761px]:[&_.h-symbol-picker-grid]:h-40"
      color={look.color}
      emojibaseUrl={PROFILE_EMOJIBASE_URL}
      icons={icons}
      iconsLoading={icons.length === 0}
      onColorChange={color => onLook(lookOfSymbol(symbol, color))}
      onSymbolChange={next => onLook(lookOfSymbol(next, look.color))}
      spriteUrl={profileSpriteUrl}
      surface={identitySurfaceFor(theme)}
      swatches={PROFILE_IDENTITY_SWATCHES}
      symbol={symbol}
    />
  );
}
