"use client";
import * as m from "@compozy/i18n/messages/docs_search";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

/** The docs home's large search field: it opens the same palette as the search shortcut. */
import { Kbd, cn } from "@compozy/ui";
import { Search } from "@compozy/ui/icons";

import { FOCUS } from "@/components/docs/docs-classes";
import { useDocsChrome } from "@/components/docs/hooks/use-docs-chrome";
import { useSearchShortcut } from "@/components/docs/hooks/use-search-shortcut";

export function DocsHomeSearch() {
  const locale = useSiteLocale();
  const { openSearch } = useDocsChrome();
  const shortcut = useSearchShortcut();
  return (
    <button
      type="button"
      onClick={openSearch}
      className={cn(
        "flex h-[52px] w-full max-w-[420px] cursor-pointer items-center gap-3 rounded-pill border border-site-light-150 bg-site-light-050 pr-4 pl-5 text-left text-[15.5px] text-muted-foreground transition-colors hover:border-site-light-250 hover:text-fg",
        FOCUS
      )}
    >
      <Search className="size-[18px] shrink-0" aria-hidden />
      <span className="flex-1">{m.docs_search_search({}, { locale })}</span>
      <Kbd>{shortcut}</Kbd>
    </button>
  );
}
