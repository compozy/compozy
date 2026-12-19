import * as m from "@compozy/i18n/messages/design_showcase";
export const DESIGN_MD_BASE = "https://github.com/compozy/compozy/blob/main/DESIGN.md";

export interface ShowcaseSection {
  id: string;
  label: string;
  anchor: string;
}

export const SECTIONS: ShowcaseSection[] = [
  {
    id: "foundations",
    get label() {
      return m.design_showcase_foundations_tokens();
    },
    anchor: "#2-color-palette--roles",
  },
  {
    id: "typography",
    get label() {
      return m.design_showcase_foundations_typography();
    },
    anchor: "#3-typography-rules",
  },
  {
    id: "buttons",
    get label() {
      return m.design_showcase_buttons_pills();
    },
    anchor: "#buttons",
  },
  {
    id: "inputs",
    get label() {
      return m.design_showcase_inputs_search();
    },
    anchor: "#inputs",
  },
  {
    id: "status",
    get label() {
      return m.design_showcase_status_metric_monobadge();
    },
    anchor: "#status-indicators",
  },
  {
    id: "feedback",
    get label() {
      return m.design_showcase_feedback();
    },
    anchor: "#empty-state",
  },
  {
    id: "overlays",
    get label() {
      return m.design_showcase_dialog_sheet_popover_tooltip_9();
    },
    anchor: "#4-component-stylings",
  },
  {
    id: "code-chat",
    get label() {
      return m.design_showcase_code_chat();
    },
    anchor: "#chat-components",
  },
  { id: "listing-row", label: "ListingRow", anchor: "#listing-row" },
];

/** Resolve a showcase section by stable identity so ordering remains presentation-only. */
export function sectionById(id: string): ShowcaseSection {
  const section = SECTIONS.find(entry => entry.id === id);
  if (!section) {
    throw new Error(`Unknown showcase section id: ${id}`);
  }
  return section;
}
