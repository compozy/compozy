import { useRef, useState, type ReactNode } from "react";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import {
  Button,
  foldSearchText,
  searchTextIncludes,
  Popover,
  PopoverContent,
  PopoverTrigger,
  SearchInput,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
} from "@compozy/ui";
import { ChevronDown, RotateCcw, X } from "@compozy/ui/icons";
import { browserLocation } from "../lib/browser-address";
import {
  browserMarkText,
  browserTabLayout,
  browserTabMark,
  type BrowserPageTab,
} from "../lib/browser-tab-groups";
import { BrowserSiteIcon } from "./browser-site-icon";
import { BrowserGroupLabel } from "./browser-tab-group";
import { BrowserTabMarkGlyph } from "./browser-tab-mark";

const CLOSED_LIMIT = 5;

/** A page that ⌘⇧T can return. */
export type BrowserClosedTab = Pick<BrowserPageTab, "id" | "title" | "url" | "icon">;

function ListSection({
  name,
  label = name,
  children,
}: {
  name: string;
  label?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section aria-label={name}>
      <h2 className="flex px-2 pt-3.5 pb-1.5 text-meta font-medium text-muted-foreground">
        {label}
      </h2>
      {children}
    </section>
  );
}

function PageRow({
  page,
  current,
  asleep,
  mark,
  action,
  onSelect,
}: {
  page: BrowserClosedTab;
  current?: boolean;
  asleep?: boolean;
  mark?: ReactNode;
  action?: ReactNode;
  onSelect: () => void;
}) {
  const locale = useLocale();

  return (
    <div
      className={cn(
        "group/row flex items-center gap-1 rounded-md pe-1 hover:bg-hover",
        current && "bg-surface-2"
      )}
    >
      <button
        type="button"
        aria-current={current ? "page" : undefined}
        className="flex min-w-0 flex-1 items-center gap-2.5 rounded-md px-2 py-1.5 text-start outline-none focus-visible:shadow-focus-ring"
        onClick={onSelect}
      >
        <span className={cn(asleep && "opacity-45 grayscale")}>
          <BrowserSiteIcon src={page.icon} />
        </span>
        <span className="min-w-0 flex-1">
          <span
            className={cn(
              "block truncate text-small-body",
              asleep ? "text-muted-foreground" : "text-fg"
            )}
          >
            {page.title}
          </span>
          <span className="block truncate text-micro text-muted-foreground">
            {[browserLocation(page.url).host, asleep && m.browser_asleep({}, { locale })]
              .filter(Boolean)
              .join(" · ")}
          </span>
        </span>
        {mark}
      </button>
      {action}
    </div>
  );
}

export interface BrowserAllTabsProps {
  tabs: readonly BrowserPageTab[];
  /** The tabs that can return, the newest close first. */
  closed?: readonly BrowserClosedTab[];
  activeId?: string;
  readOnly?: boolean;
  defaultOpen?: boolean;
  onSelect: (id: string) => void;
  onClose: (ids: string[]) => void;
  onReopen: (id: string) => void;
}

/** Every page of this Browser with search, and the pages that closed most recently. */
export function BrowserAllTabs({
  tabs,
  closed = [],
  activeId,
  readOnly = false,
  defaultOpen = false,
  onSelect,
  onClose,
  onReopen,
}: BrowserAllTabsProps) {
  const locale = useLocale();

  const [open, setOpen] = useState(defaultOpen);
  const [query, setQuery] = useState("");
  const search = useRef<HTMLInputElement>(null);
  const term = foldSearchText(query.trim());
  const matches = ({ title, url }: BrowserClosedTab, group = "") =>
    [title, url, group].some(text => searchTextIncludes(text, term));
  const sections = browserTabLayout(tabs, locale).lists.flatMap(section => {
    const found = section.tabs.filter(tab => matches(tab, section.label));
    return found.length > 0 ? [{ ...section, tabs: found }] : [];
  });
  const returnable = readOnly ? [] : closed.filter(page => matches(page)).slice(0, CLOSED_LIMIT);
  const finish = (action: () => void) => {
    setOpen(false);
    action();
  };
  const name = m.browser_all_tabs({}, { locale });
  return (
    <Popover
      open={open}
      onOpenChange={next => {
        setOpen(next);
        if (next) setQuery("");
      }}
    >
      <Tooltip>
        <TooltipTrigger
          render={
            <PopoverTrigger
              render={<Button type="button" variant="quiet" size="icon-sm" aria-label={name} />}
            />
          }
        >
          <ChevronDown aria-hidden="true" />
        </TooltipTrigger>
        <TooltipContent side="bottom">{name}</TooltipContent>
      </Tooltip>
      <PopoverContent
        align="end"
        aria-label={name}
        className="flex max-h-130 w-88 flex-col gap-0 p-1.5"
      >
        <SearchInput
          ref={search}
          aria-label={m.browser_search_tabs({}, { locale })}
          placeholder={m.browser_search_tabs({}, { locale })}
          value={query}
          onChange={setQuery}
        />
        <div className="min-h-0 overflow-y-auto pb-1">
          {sections.map(section => (
            <ListSection
              key={section.key}
              name={section.label || m.browser_your_tabs({}, { locale })}
              label={<BrowserGroupLabel section={section} />}
            >
              {section.tabs.map(tab => {
                const mark = browserTabMark([tab]);
                return (
                  <PageRow
                    key={tab.id}
                    page={tab}
                    current={tab.id === activeId}
                    asleep={tab.asleep}
                    mark={
                      mark && (
                        <BrowserTabMarkGlyph mark={mark} label={browserMarkText([tab], locale)} />
                      )
                    }
                    onSelect={() => finish(() => onSelect(tab.id))}
                    action={
                      !readOnly &&
                      tab.canClose && (
                        <Button
                          type="button"
                          variant="quiet"
                          size="icon-xs"
                          aria-label={m.browser_close_title({ title: tab.title }, { locale })}
                          className="opacity-0 group-hover/row:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100"
                          onClick={() => {
                            // The row leaves the list with this button.
                            search.current?.focus();
                            onClose([tab.id]);
                          }}
                        >
                          <X aria-hidden="true" />
                        </Button>
                      )
                    }
                  />
                );
              })}
            </ListSection>
          ))}
          {returnable.length > 0 ? (
            <ListSection name={m.browser_recently_closed({}, { locale })}>
              {returnable.map(page => (
                <PageRow
                  key={page.id}
                  page={page}
                  onSelect={() => finish(() => onReopen(page.id))}
                  action={<RotateCcw aria-hidden="true" className="me-1.5 size-3.5 text-subtle" />}
                />
              ))}
            </ListSection>
          ) : null}
          {sections.length + returnable.length === 0 ? (
            <p className="px-2 py-6 text-center text-small-body text-muted-foreground">
              {term
                ? m.browser_no_tab_matches_query({ query: query.trim() }, { locale })
                : m.browser_no_open_tabs({}, { locale })}
            </p>
          ) : null}
        </div>
      </PopoverContent>
    </Popover>
  );
}
