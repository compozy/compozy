// Layout classes the marketplace pages and their loading shapes share, so a placeholder cannot
// drift from the card or page it stands in for. In a module of their own that imports nothing, so
// a loading shape does not bring the rest of the marketplace helpers with it.

/**
 * The row-card layout every catalog and Installed card shares: logo · text · trail. The entry card
 * and its loading skeleton both take it, so a placeholder card cannot drift from the real one.
 */
export const MARKETPLACE_ENTRY_CARD_CLASS =
  "@container/entry flex min-h-15 flex-row flex-wrap items-center gap-x-3 gap-y-2 px-3 py-2.5";

/** Reserve room for the Installed identity before fitting the actual controls alongside it. */
export const MARKETPLACE_ENTRY_IDENTITY_CLASS =
  "grid min-w-0 grow basis-0 @max-2xs/entry:basis-full grid-cols-[var(--size-provider-logo-well)_minmax(0,1fr)] items-center gap-3 @max-lg/installed:basis-full @min-lg/installed:basis-72";

export const MARKETPLACE_ENTRY_TRAIL_CLASS =
  "ms-auto flex min-w-0 max-w-full flex-wrap items-center justify-end gap-2 @max-lg/entry:has-[>:nth-child(2)]:basis-full";

/** The column both Browse and Installed fill inside their listing page; also a container for the grid. */
export const MARKETPLACE_PAGE_BODY_CLASS = "@container flex min-w-0 flex-col gap-3.5";

/** Installed lists one card per row from 960px, with the description held to two lines. */
export const MARKETPLACE_INSTALLED_GRID_CLASS =
  "@container/installed @min-[960px]:grid-cols-1 [&_[data-slot=catalog-card-description]]:line-clamp-2";

/** Section, category and search rows sit two to a line from a narrow window up, one per line below it. */
export const MARKETPLACE_SECTION_GRID_CLASS = "@min-[600px]:grid-cols-2";
