/** Every page of this Browser with search, and the pages closed most recently. */
import { ChevronDown, RotateCcw, X } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";
import {
  Button,
  Popover,
  PopoverContent,
  PopoverTrigger,
  SearchInput,
  StateGlyph,
  cn,
} from "@compozy/ui";

import type { Browser } from "./hooks/use-browser";
import { GroupName } from "./group-name";
import { hostOf, type Page, type PageGroup } from "./model";
import { SiteIcon } from "./site-icon";

function ListHeading({ children }: { children: ReactNode }) {
  return (
    <h3 className="flex px-2 pt-3.5 pb-1.5 text-meta font-medium text-muted-foreground">
      {children}
    </h3>
  );
}

function PageRow({
  page,
  current,
  onSelect,
  action,
}: {
  page: Page;
  current?: boolean;
  onSelect: () => void;
  action?: ReactNode;
}) {
  return (
    <div
      className={cn(
        "group/row flex items-center gap-1 rounded-md pr-1 hover:bg-hover",
        current && "bg-surface-2"
      )}
    >
      <button
        type="button"
        aria-current={current ? "page" : undefined}
        className="flex min-w-0 flex-1 items-center gap-2.5 rounded-md px-2 py-1.5 text-left outline-none focus-visible:shadow-focus-ring"
        onClick={onSelect}
      >
        <span className={cn(page.asleep && "opacity-45 grayscale")}>
          <SiteIcon site={page.site} />
        </span>
        <span className="min-w-0 flex-1">
          <span
            className={cn(
              "block truncate text-small-body",
              page.asleep ? "text-muted-foreground" : "text-fg"
            )}
          >
            {page.title}
          </span>
          <span className="block truncate text-micro text-muted-foreground">
            {[hostOf(page.url), page.asleep && "Asleep"].filter(Boolean).join(" · ")}
          </span>
        </span>
        {page.needsYou ? <StateGlyph size="sm" state="attention" label="Needs you" /> : null}
        {page.acting && !page.needsYou ? (
          <StateGlyph size="sm" state="running" label="In use" />
        ) : null}
      </button>
      {action}
    </div>
  );
}

function matches(page: Page, query: string): boolean {
  return `${page.title} ${page.url}`.toLowerCase().includes(query.trim().toLowerCase());
}

export function TabList({
  browser,
  readOnly,
  defaultOpen,
}: {
  browser: Browser;
  readOnly?: boolean;
  defaultOpen?: boolean;
}) {
  const [open, setOpen] = useState(defaultOpen ?? false);
  const [query, setQuery] = useState("");
  const found = browser.order.filter(page => matches(page, query));
  const closed = browser.closed.filter(entry => matches(entry.page, query)).slice(0, 5);
  const sections: { group?: PageGroup; pages: Page[] }[] = [
    { pages: found.filter(page => !page.groupId) },
    ...browser.groups.map(group => ({
      group,
      pages: found.filter(page => page.groupId === group.id),
    })),
  ];
  const go = (id: string) => {
    browser.select(id);
    setOpen(false);
  };
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button
            type="button"
            variant="quiet"
            size="icon-sm"
            aria-label="All tabs"
            title="All tabs"
          />
        }
      >
        <ChevronDown aria-hidden="true" className="size-4" />
      </PopoverTrigger>
      <PopoverContent
        align="end"
        aria-label="All tabs"
        className="flex max-h-130 w-88 flex-col gap-0 p-1.5"
      >
        <SearchInput
          aria-label="Search tabs"
          placeholder="Search tabs"
          value={query}
          onChange={setQuery}
        />
        <div className="min-h-0 overflow-y-auto pb-1">
          {sections.map(({ group, pages }) =>
            pages.length > 0 ? (
              <section key={group?.id ?? "own"} aria-label={group?.name ?? "Your tabs"}>
                <ListHeading>{group ? <GroupName group={group} /> : "Your tabs"}</ListHeading>
                {pages.map(page => (
                  <PageRow
                    key={page.id}
                    page={page}
                    current={page.id === browser.activeId}
                    onSelect={() => go(page.id)}
                    action={
                      readOnly ? null : (
                        <Button
                          type="button"
                          variant="quiet"
                          size="icon-xs"
                          aria-label={`Close ${page.title}`}
                          className="opacity-0 group-hover/row:opacity-100 focus-visible:opacity-100"
                          onClick={() => browser.close([page.id])}
                        >
                          <X aria-hidden="true" />
                        </Button>
                      )
                    }
                  />
                ))}
              </section>
            ) : null
          )}
          {closed.length > 0 && !readOnly ? (
            <section aria-label="Recently closed">
              <ListHeading>Recently closed</ListHeading>
              {closed.map(({ page }) => (
                <PageRow
                  key={page.id}
                  page={{ ...page, asleep: false, acting: false, needsYou: false }}
                  onSelect={() => {
                    browser.reopen(page.id);
                    setOpen(false);
                  }}
                  action={<RotateCcw aria-hidden="true" className="mr-1.5 size-3.5 text-subtle" />}
                />
              ))}
            </section>
          ) : null}
          {found.length === 0 && closed.length === 0 ? (
            <p className="px-2 py-6 text-center text-small-body text-muted-foreground">
              No tab matches “{query}”.
            </p>
          ) : null}
        </div>
      </PopoverContent>
    </Popover>
  );
}
