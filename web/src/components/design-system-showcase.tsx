import { useState } from "react";
import { Button, Empty, PillGroup, SearchInput, Toaster, TooltipProvider } from "@compozy/ui";
import { SparklesIcon } from "@compozy/ui/icons";
import { useListingSearchShortcut } from "@/hooks/use-listing-search-shortcut";
import { TOKEN_GROUPS } from "./design-system-showcase-tokens";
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
  { label: "All", value: "all" },
  { label: "Primitives", value: "primitives" },
  { label: "Surfaces", value: "surfaces" },
  { label: "Motion", value: "motion" },
] as const;

type FilterValue = (typeof FILTERS)[number]["value"];

const EXAMPLES = [
  {
    id: "typography",
    categories: ["primitives"],
    keywords: "font heading body figtree geist mono logo wordmark eyebrow",
    Component: TypographySection,
  },
  {
    id: "buttons",
    categories: ["primitives"],
    keywords: "action button group pill group shortcut keyboard kbd",
    Component: ButtonsAndPillsSection,
  },
  {
    id: "inputs",
    categories: ["primitives"],
    keywords:
      "form field textarea select native select toggle group switch search input input group",
    Component: InputsAndSearchSection,
  },
  {
    id: "status",
    categories: ["primitives", "motion"],
    keywords: "connection indicator state glyph spinner skeleton separator progress",
    Component: StatusAndMetricSection,
  },
  {
    id: "feedback",
    categories: ["surfaces"],
    keywords: "alert empty toaster",
    Component: FeedbackSection,
  },
  {
    id: "overlays",
    categories: ["surfaces", "motion"],
    keywords: "overlay dropdown menu tabs collapsible",
    Component: OverlaysSection,
  },
  {
    id: "code-chat",
    categories: ["surfaces"],
    keywords: "code block tool call row shell",
    Component: CodeAndChatSection,
  },
  {
    id: "listing-row",
    categories: ["surfaces"],
    keywords: "inventory listing row avatar",
    Component: ListingRowSection,
  },
] as const;

function matchingTokenGroups(filter: FilterValue, query: string) {
  if (filter === "surfaces") return [];
  const section = sectionById("foundations");
  return TOKEN_GROUPS.flatMap(group => {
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
  const [filter, setFilter] = useState<FilterValue>("all");
  const [searchValue, setSearchValue] = useState("");
  const searchRef = useListingSearchShortcut();
  const query = searchValue.trim().toLowerCase();
  const groups = matchingTokenGroups(filter, query);
  const examples = EXAMPLES.filter(({ id, categories, keywords }) => {
    if (filter !== "all" && !categories.some(category => category === filter)) return false;
    const terms = `${sectionById(id).label} ${keywords}`.toLowerCase();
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
                CompozyOS design system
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
          aria-label="Showcase filters"
          className="flex min-h-11 flex-wrap items-center gap-3 border-b border-line bg-sunken px-4 py-2"
        >
          <PillGroup<FilterValue>
            value={filter}
            onChange={setFilter}
            items={FILTERS}
            aria-label="Filter by category"
            className="max-w-full flex-wrap"
          />
          <SearchInput
            value={searchValue}
            onChange={setSearchValue}
            placeholder="Search primitives…"
            containerClassName="ms-auto w-full min-w-0 @2xl/showcase:w-72"
            aria-label="Search primitives"
            ref={searchRef}
            aria-keyshortcuts="/"
            kbd="/"
          />
        </div>

        <span role="status" className="sr-only">
          {count} {count === 1 ? "section" : "sections"}
        </span>
        <div className="flex min-w-0 flex-col gap-6 px-4 py-5 @2xl/showcase:gap-10 @2xl/showcase:px-6 @2xl/showcase:py-8">
          {groups.length > 0 && <FoundationsTokenSection groups={groups} />}
          {examples.map(({ id, Component }) => (
            <Component key={id} />
          ))}
          {count === 0 && (
            <Empty
              title="No matching sections"
              titleAs="h2"
              fill={false}
              action={
                <Button size="sm" variant="outline" onClick={clearFilters}>
                  Clear filters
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
