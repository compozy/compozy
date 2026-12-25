// Host provenance for transcript components: the extension's display name, its shipped brand
// mark, and the tool line. The extension never sets these values.

import { type Locale, getLocale } from "@compozy/i18n";
import { KindIcon, type ComponentProvenance, type TranscriptBlock } from "@compozy/ui";

import { marketplaceBrandKeyFor, marketplaceBrandRegistry } from "@/systems/marketplace";

import {
  componentExtensionName,
  componentToolLabel,
  extensionTitleOf,
  type SessionComponentPart,
} from "./component-part";

/** The extension's shipped brand mark, or `undefined` for the renderer's neutral glyph. */
function extensionMark(extension: string) {
  const key = marketplaceBrandKeyFor({ entry_id: extension });
  if (!key) return undefined;
  return (
    <KindIcon
      className="size-full text-current"
      kind={key}
      registry={marketplaceBrandRegistry}
      tone="default"
    />
  );
}

/** Provenance of a persisted component part; `toolName` adds "from `tool`" under the title. */
export function componentProvenance(
  part: SessionComponentPart,
  toolName?: string,
  locale: Locale = getLocale()
): ComponentProvenance {
  const mark = extensionMark(part.extension);
  return {
    extensionTitle: extensionTitleOf(part.block, part.extension, locale),
    ...(part.componentId ? { componentId: part.componentId } : {}),
    ...(mark ? { mark } : {}),
    ...(toolName ? { toolName: componentToolLabel(toolName) } : {}),
  };
}

/** Provenance of an extension node in an agent `openui` fence. */
export function fenceComponentProvenance(
  componentId: string,
  block: TranscriptBlock | null,
  locale: Locale
): ComponentProvenance {
  const extension = componentExtensionName(componentId);
  const mark = extensionMark(extension);
  return {
    extensionTitle: extensionTitleOf(block, extension, locale) || componentId,
    componentId,
    ...(mark ? { mark } : {}),
  };
}
