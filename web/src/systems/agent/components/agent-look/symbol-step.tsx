/** The step for an icon or an emoji: the picker that the product has, with its own colors. */
import type { AgentAvatarAppearance } from "@compozy/client-core/identity";
import { useLocale } from "@compozy/i18n/react";
import { SymbolPicker, identitySurfaceFor, type SymbolValue } from "@compozy/ui";

import {
  PROFILE_EMOJIBASE_URL,
  profileIdentitySwatches,
  profileSpriteUrl,
  useProfileIconCatalog,
} from "@/systems/profiles";
import { useThemePreference } from "@/systems/theme";

import type { SymbolLook } from "../../lib/agent-look-model";
import {
  agentSymbolAppearance,
  agentSymbolBackgroundOf,
  agentSymbolOf,
} from "../../lib/agent-symbol-appearance";

/** The picker needs a color. This is the first one of a new symbol. */
const SYMBOL_COLOR = "#2aa8a8";

export function SymbolStep({
  look,
  onLook,
}: {
  look: SymbolLook;
  onLook: (next: AgentAvatarAppearance) => void;
}) {
  const locale = useLocale();
  const { resolvedTheme } = useThemePreference();
  const catalog = useProfileIconCatalog();
  const color = look.color ?? SYMBOL_COLOR;
  const symbol = agentSymbolOf(look);
  const background = agentSymbolBackgroundOf(look);
  const commit = (next: SymbolValue, nextColor: string, nextBackground = background) =>
    onLook(agentSymbolAppearance(next, nextColor, nextBackground));
  return (
    <SymbolPicker
      background={background}
      // The picker fits in the dialog, so only its grid scrolls.
      className="min-[761px]:[&_.h-symbol-picker-grid]:h-40"
      color={color}
      emojibaseUrl={PROFILE_EMOJIBASE_URL}
      icons={catalog.icons}
      iconsLoading={catalog.loading}
      onBackgroundChange={next => commit(symbol, color, next)}
      onColorChange={next => commit(symbol, next)}
      onSymbolChange={next => commit(next, color)}
      spriteUrl={profileSpriteUrl}
      surface={identitySurfaceFor(resolvedTheme)}
      swatches={profileIdentitySwatches(locale)}
      symbol={symbol}
    />
  );
}
