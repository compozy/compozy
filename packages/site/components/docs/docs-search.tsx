"use client";
import * as m from "@compozy/i18n/messages/docs_search";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

/** Search across every docs page: grouped by section, filterable, keyboard-driven, on the site's index. */
import {
  Button,
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  Kbd,
  cn,
} from "@compozy/ui";
import { CornerDownRight } from "@compozy/ui/icons";
import { sitePath } from "@/lib/site-locale";
import { useRouter } from "next/navigation";
import { useState, type ReactNode } from "react";

import { FOCUS, LINE } from "@/components/docs/docs-classes";
import { useDocsChrome } from "@/components/docs/hooks/use-docs-chrome";
import {
  headOf,
  resultGroups,
  type DocsSearchSuggestion,
  type ResultGroup,
} from "@/components/docs/docs-search-results";
import type { DocsFrameSection } from "@/components/docs/docs-frame";
import { useDocsSearch, useWarmSearchIndex } from "@/components/docs/hooks/use-docs-search";

const CHIP = cn(
  "inline-flex h-7 shrink-0 cursor-pointer items-center gap-1.5 rounded-pill border px-3 text-[13px] transition-colors",
  FOCUS
);
const CHIP_ON = "border-site-light-350 bg-site-light-100 text-fg";
const CHIP_OFF = "border-site-light-100 bg-transparent text-muted-foreground hover:text-fg";

interface DocsSearchProps {
  /** The navigation that the sidebar frame gets. Its titles answer a query before the server does. */
  sections: readonly DocsFrameSection[];
  total: number;
  suggested: readonly DocsSearchSuggestion[];
  /** Top-level folder icons by path segment, as the sidebar draws them. */
  icons: Readonly<Record<string, ReactNode>>;
}

function ResultRow(props: {
  url: string;
  title: string;
  detail: string;
  path: string;
  icon: ReactNode;
  onOpen: (url: string) => void;
}) {
  return (
    <CommandItem
      value={props.url}
      onSelect={() => props.onOpen(props.url)}
      className="items-start gap-3 rounded-[10px] px-3 py-2.5 data-[selected=false]:bg-transparent data-[selected=true]:bg-site-light-060"
    >
      <span aria-hidden className="mt-0.5 flex size-4 shrink-0 text-subtle [&_svg]:size-4">
        {props.icon}
      </span>
      <span className="min-w-0 flex-1">
        <span className="block truncate text-[14.5px] text-fg">{props.title}</span>
        <span className="block truncate text-[13px] text-muted-foreground">{props.detail}</span>
        {/* Below `sm` the path column is gone, so the path takes its own line: pages that share a
            title stay distinguishable on a phone. */}
        {props.path && props.path !== props.detail ? (
          <span className="mt-0.5 block truncate font-mono text-[11.5px] text-subtle sm:hidden">
            {props.path}
          </span>
        ) : null}
      </span>
      <span className="mt-0.5 hidden max-w-[200px] shrink-0 truncate font-mono text-[11.5px] text-subtle sm:block">
        {props.path}
      </span>
    </CommandItem>
  );
}

function Results(props: {
  groups: readonly ResultGroup[];
  query: string;
  loading: boolean;
  failed: boolean;
  retry: () => void;
  icons: DocsSearchProps["icons"];
  onOpen: (url: string) => void;
}) {
  const locale = useSiteLocale();
  const failure =
    props.failed && props.query.trim() ? (
      <div role="status" className="flex flex-col items-center gap-4 px-4 py-10 text-center">
        <p className="m-0 text-[14px] text-muted-foreground">
          {m.docs_search_error({}, { locale })}
        </p>
        <Button type="button" variant="outline" size="sm" onClick={props.retry}>
          {m.docs_search_retry({}, { locale })}
        </Button>
      </div>
    ) : null;
  if (props.groups.length === 0) {
    if (failure) return failure;
    if (props.loading) {
      return (
        <p role="status" className="m-0 px-4 py-10 text-center text-[14px] text-muted-foreground">
          {m.docs_search_loading({}, { locale })}
        </p>
      );
    }
    return (
      <CommandEmpty className="px-4 py-10 text-center text-[14px] text-muted-foreground">
        {m.docs_search_empty({ query: props.query.trim() }, { locale })}
      </CommandEmpty>
    );
  }
  return (
    <>
      {props.groups.map(group => (
        <CommandGroup key={group.key} heading={group.heading}>
          {group.rows.map(row => (
            <ResultRow
              key={row.url}
              {...row}
              icon={props.icons[headOf(row.url)]}
              onOpen={props.onOpen}
            />
          ))}
        </CommandGroup>
      ))}
      {failure}
    </>
  );
}

function Palette(props: DocsSearchProps & { onClose: () => void }) {
  const locale = useSiteLocale();
  const router = useRouter();
  const [query, setQuery] = useState("");
  const [tag, setTag] = useState<DocsFrameSection | null>(null);
  const { hits, loading, failed, retry } = useDocsSearch(query, tag?.label ?? null);
  const groups = resultGroups(props, query, hits, tag, locale);
  const urls = groups.flatMap(group => group.rows.map(row => row.url));
  // The highlighted row. cmdk moves it only when the query text changes, so a section filter that
  // swaps the results would leave nothing for Enter to open: fall back to the first row shown.
  const [picked, setPicked] = useState("");
  const active = urls.includes(picked) ? picked : (urls[0] ?? "");
  const open = (url: string) => {
    props.onClose();
    router.push(sitePath(url, locale));
  };
  return (
    <Command
      shouldFilter={false}
      value={active}
      onValueChange={setPicked}
      className="bg-transparent"
    >
      <CommandInput
        autoFocus
        variant="quiet"
        value={query}
        onValueChange={setQuery}
        placeholder={m.docs_search_search_pages(
          { count: props.total.toLocaleString(locale) },
          { locale }
        )}
        className="h-12 text-[16px]"
      />
      <div
        role="group"
        aria-label={m.docs_search_section({}, { locale })}
        className={cn("docs-tabs flex gap-1.5 overflow-x-auto border-y px-3 py-2.5", LINE)}
      >
        <button
          type="button"
          aria-pressed={tag === null}
          onClick={() => setTag(null)}
          className={cn(CHIP, tag === null ? CHIP_ON : CHIP_OFF)}
        >
          {m.docs_search_all({}, { locale })}
        </button>
        {props.sections.map(section => (
          <button
            key={section.id}
            type="button"
            aria-pressed={tag?.id === section.id}
            onClick={() => setTag(section)}
            className={cn(CHIP, tag?.id === section.id ? CHIP_ON : CHIP_OFF)}
          >
            {section.label}
          </button>
        ))}
      </div>
      <CommandList className="max-h-[min(440px,52vh)] p-2">
        <Results
          groups={groups}
          query={query}
          loading={loading}
          failed={failed}
          retry={retry}
          icons={props.icons}
          onOpen={open}
        />
      </CommandList>
      <div
        className={cn(
          "flex items-center gap-5 border-t px-4 py-2.5 text-[12.5px] text-subtle",
          LINE
        )}
      >
        <span className="inline-flex items-center gap-1.5">
          <Kbd>↑</Kbd>
          <Kbd>↓</Kbd> {m.docs_search_navigate({}, { locale })}
        </span>
        <span className="inline-flex items-center gap-1.5">
          <Kbd>
            <CornerDownRight className="size-3" aria-hidden />
          </Kbd>
          {m.docs_search_open({}, { locale })}
        </span>
        <span className="ml-auto inline-flex items-center gap-1.5">
          <Kbd>esc</Kbd> {m.docs_search_close({}, { locale })}
        </span>
      </div>
    </Command>
  );
}

/** The palette. Its body mounts only while open, so every opening starts from an empty query. */
export function DocsSearch(props: DocsSearchProps) {
  const locale = useSiteLocale();
  const { search, close, searchOpener } = useDocsChrome();
  useWarmSearchIndex(search);
  return (
    <Dialog open={search} onOpenChange={open => !open && close()}>
      <DialogContent
        unframed
        showCloseButton={false}
        finalFocus={searchOpener}
        className="site-docs top-[12vh] w-[calc(100%-2rem)] max-w-[680px] translate-y-0 overflow-hidden rounded-[18px] border border-site-light-150 bg-[#111111] p-0 shadow-[0_40px_120px_var(--site-dark-600)] sm:max-w-[680px]"
      >
        <DialogHeader className="sr-only">
          <DialogTitle>{m.docs_search_search({}, { locale })}</DialogTitle>
          <DialogDescription>
            {m.docs_search_search_pages({ count: props.total.toLocaleString(locale) }, { locale })}
          </DialogDescription>
        </DialogHeader>
        <Palette {...props} onClose={close} />
      </DialogContent>
    </Dialog>
  );
}
