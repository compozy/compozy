import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/design_showcase";
export const DESIGN_MD_BASE = "https://github.com/compozy/compozy/blob/main/DESIGN.md";

export interface ShowcaseSection {
  id: string;
  label: string;
  anchor: string;
}

const SECTION_DEFINITIONS = [
  {
    id: "foundations",
    label: m.design_showcase_foundations_tokens,
    anchor: "#2-color-palette--roles",
  },
  {
    id: "typography",
    label: m.design_showcase_foundations_typography,
    anchor: "#3-typography-rules",
  },
  {
    id: "buttons",
    label: m.design_showcase_buttons_pills,
    anchor: "#buttons",
  },
  {
    id: "inputs",
    label: m.design_showcase_inputs_search,
    anchor: "#inputs",
  },
  {
    id: "status",
    label: m.design_showcase_status_metric_monobadge,
    anchor: "#status-indicators",
  },
  {
    id: "feedback",
    label: m.design_showcase_feedback,
    anchor: "#empty-state",
  },
  {
    id: "overlays",
    label: m.design_showcase_dialog_sheet_popover_tooltip_9,
    anchor: "#4-component-stylings",
  },
  {
    id: "code-chat",
    label: m.design_showcase_code_chat,
    anchor: "#chat-components",
  },
  { id: "listing-row", label: () => "ListingRow", anchor: "#listing-row" },
];

function localizeSection(
  { id, label, anchor }: (typeof SECTION_DEFINITIONS)[number],
  locale: Locale
): ShowcaseSection {
  return { id, label: label({}, { locale }), anchor };
}

export function showcaseSections(locale: Locale): ShowcaseSection[] {
  return SECTION_DEFINITIONS.map(section => localizeSection(section, locale));
}

/** Resolve a showcase section by stable identity so ordering remains presentation-only. */
export function sectionById(id: string, locale: Locale): ShowcaseSection {
  const section = SECTION_DEFINITIONS.find(entry => entry.id === id);
  if (!section) {
    throw new Error(`Unknown showcase section id: ${id}`);
  }
  return localizeSection(section, locale);
}
