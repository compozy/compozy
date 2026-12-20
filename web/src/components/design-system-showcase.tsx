import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/design_showcase";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { Button, Empty, PillGroup, SearchInput, Toaster, TooltipProvider } from "@compozy/ui";
import { SparklesIcon } from "@compozy/ui/icons";
import { useListingSearchShortcut } from "@/hooks/use-listing-search-shortcut";
import { tokenGroups } from "./design-system-showcase-tokens";
import { sectionById } from "./design-system-showcase-sections";
import { DesignSystemShowcaseLink } from "./design-system-showcase-link";

import {
  ButtonsAndPillsSection,
  InputsAndSearchSection,
  StatusAndMetricSection,
} from "./design-system-showcase-controls";
import { CodeAndChatSection, ListingRowSection } from "./design-system-showcase-layouts";
import { FeedbackSection, OverlaysSection } from "./design-system-showcase-feedback";
import { FoundationsTokenSection, TypographySection } from "./design-system-showcase-foundations";

const FILTERS = [
  {
    label: m.design_showcase_all,
    value: "all",
  },
  {
    label: m.design_showcase_primitives,
    value: "primitives",
  },
  {
    label: m.design_showcase_surfaces,
    value: "surfaces",
  },
  {
    label: m.design_showcase_motion,
    value: "motion",
  },
] as const;

type FilterValue = (typeof FILTERS)[number]["value"];

const EXAMPLES = [
  {
    id: "typography",
    categories: ["primitives"],
    keywords: m.design_showcase_font_heading_body_figtree_geist_mono_logo_wordmark,
    Component: TypographySection,
  },
  {
    id: "buttons",
    categories: ["primitives"],
    keywords: m.design_showcase_action_button_group_pill_group_shortcut_keyboard_kbd,
    Component: ButtonsAndPillsSection,
  },
  {
    id: "inputs",
    categories: ["primitives"],
    keywords: m.design_showcase_form_field_textarea_select_native_select_toggle_group,
    Component: InputsAndSearchSection,
  },
  {
    id: "status",
    categories: ["primitives", "motion"],
    keywords:
      m.design_showcase_connection_indicator_state_glyph_spinner_skeleton_separator_progress,
    Component: StatusAndMetricSection,
  },
  {
    id: "feedback",
    categories: ["surfaces"],
    keywords: m.design_showcase_alert_empty_toaster,
    Component: FeedbackSection,
  },
  {
    id: "overlays",
    categories: ["surfaces", "motion"],
    keywords: m.design_showcase_overlay_dropdown_menu_tabs_collapsible,
    Component: OverlaysSection,
  },
  {
    id: "code-chat",
    categories: ["surfaces"],
    keywords: m.design_showcase_code_block_tool_call_row_shell,
    Component: CodeAndChatSection,
  },
  {
    id: "listing-row",
    categories: ["surfaces"],
    keywords: m.design_showcase_inventory_listing_row_avatar,
    Component: ListingRowSection,
  },
] as const;

function matchingTokenGroups(filter: FilterValue, query: string, locale: Locale) {
  if (filter === "surfaces") return [];
  const section = sectionById("foundations", locale);
  return tokenGroups(locale).flatMap(group => {
    if (filter === "motion" && group.id !== "motion") return [];
    const heading = `${section.label} ${group.label}`.toLowerCase();
    if (heading.includes(query)) return [group];
    const swatches = group.swatches.filter(({ token, kind, role }) =>
      `${token} ${kind} ${role ?? ""}`.toLowerCase().includes(query)
    );
    return swatches.length ? [{ ...group, swatches }] : [];
  });
}

export function DesignSystemShowcase() {
  const locale = useLocale();

  const [filter, setFilter] = useState<FilterValue>("all");
  const [searchValue, setSearchValue] = useState("");
  const searchRef = useListingSearchShortcut();
  const query = searchValue.trim().toLowerCase();
  const groups = matchingTokenGroups(filter, query, locale);
  const examples = EXAMPLES.filter(({ id, categories, keywords }) => {
    if (filter !== "all" && !categories.some(category => category === filter)) return false;
    const terms = [
      id,
      sectionById(id, locale).label,
      keywords({}, { locale }),
      locale === "en" ? "" : keywords({}, { locale: "en" }),
    ]
      .join(" ")
      .toLowerCase();
    return terms.replaceAll(" ", "").includes(query.replaceAll(" ", ""));
  });
  const count = examples.length + (groups.length ? 1 : 0);

  function clearFilters() {
    setFilter("all");
    setSearchValue("");
    searchRef.current?.focus();
  }

  return (
    <TooltipProvider>
      <main
        data-testid="design-system-showcase"
        className="@container/showcase flex min-h-dvh min-w-0 flex-col bg-canvas text-fg"
      >
        <header
          data-slot="page-header"
          className="flex min-h-11 flex-col gap-2 border-b border-line px-4 py-2.5"
        >
          <div
            data-slot="page-header-main"
            className="flex min-w-0 flex-wrap items-center gap-2 @2xl/showcase:gap-3"
          >
            <div data-slot="page-header-title" className="flex min-w-0 items-center gap-2">
              <span
                aria-hidden="true"
                data-slot="page-header-icon"
                className="inline-flex size-6 shrink-0 items-center justify-center rounded-icon-well bg-well text-well-ink"
              >
                <SparklesIcon className="size-3" />
              </span>
              <h1 className="text-balance wrap-anywhere text-detail-h1 font-medium tracking-detail-h1 text-fg">
                {m.design_showcase_compozyos_design_system({}, { locale })}
              </h1>
              <span
                data-slot="page-header-count"
                className="inline-flex h-[19px] min-w-[19px] items-center justify-center rounded-mono-badge bg-surface-2 px-1.5 font-mono text-micro font-medium tabular-nums text-muted-foreground"
              >
                v1
              </span>
            </div>
            <div
              data-slot="page-header-meta"
              className="ms-auto flex shrink-0 items-center gap-2 text-small-body text-muted-foreground"
            >
              <DesignSystemShowcaseLink />
            </div>
          </div>
        </header>

        <div
          role="toolbar"
          aria-label={m.design_showcase_showcase_filters({}, { locale })}
          className="flex min-h-11 flex-wrap items-center gap-3 border-b border-line bg-sunken px-4 py-2"
        >
          <PillGroup<FilterValue>
            value={filter}
            onChange={setFilter}
            items={FILTERS.map(({ value, label }) => ({ value, label: label({}, { locale }) }))}
            aria-label={m.design_showcase_filter_by_category({}, { locale })}
            className="max-w-full flex-wrap"
          />
          <SearchInput
            value={searchValue}
            onChange={setSearchValue}
            placeholder={m.design_showcase_search_primitives({}, { locale })}
            containerClassName="ms-auto w-full min-w-0 @2xl/showcase:w-72"
            aria-label={m.design_showcase_search_primitives_9({}, { locale })}
            ref={searchRef}
            aria-keyshortcuts="/"
            kbd="/"
          />
        </div>

        <span role="status" className="sr-only">
          {(count === 1 ? m.design_showcase_section_one : m.design_showcase_section_many)(
            { count: count.toLocaleString(locale) },
            { locale }
          )}
        </span>
        <div className="flex min-w-0 flex-col gap-6 px-4 py-5 @2xl/showcase:gap-10 @2xl/showcase:px-6 @2xl/showcase:py-8">
          {groups.length > 0 && <FoundationsTokenSection groups={groups} />}
          {examples.map(({ id, Component }) => (
            <Component key={id} />
          ))}
          {count === 0 && (
            <Empty
              title={m.design_showcase_no_matching_sections({}, { locale })}
              titleAs="h2"
              fill={false}
              action={
                <Button size="sm" variant="outline" onClick={clearFilters}>
                  {m.design_showcase_clear_filters({}, { locale })}
                </Button>
              }
            />
          )}
        </div>

        <Toaster />
      </main>
    </TooltipProvider>
  );
}
