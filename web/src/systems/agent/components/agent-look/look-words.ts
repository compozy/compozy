/** The words of a look on the screen. The library owns the names of the characters. */
import type { AgentAvatarAppearance } from "@compozy/client-core/identity";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_looks";
import { characterName, familyName } from "@compozy/ui/agent-looks";

import type { LookStyle } from "../../lib/agent-look-model";

export function styleName(style: LookStyle, locale: Locale): string {
  if (style === "blobs") return m.agent_looks_chooser_blobs({}, { locale });
  if (style === "symbol") return m.agent_looks_chooser_symbol({}, { locale });
  return familyName(style, locale);
}

/** The name in the library, or the kind of mark. */
export function headName(look: AgentAvatarAppearance, locale: Locale): string {
  switch (look.avatar) {
    case "character":
      return (
        characterName(look.character, locale) ?? m.agent_looks_chooser_character({}, { locale })
      );
    case "generated":
      return m.agent_looks_chooser_blob({}, { locale });
    case "icon":
      return m.agent_looks_chooser_icon({}, { locale });
    case "emoji":
      return m.agent_looks_chooser_emoji({}, { locale });
  }
}
