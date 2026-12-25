"use client";
import * as m from "@compozy/i18n/messages/site_changelog";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

/**
 * The list: a line of every release, then the releases themselves, newest first. The channel and
 * the loaded pages live in the URL (`?betas=1`, `?page=2`) and the search is mirrored to `?q=`, so
 * coming back from a release page restores the view it left.
 */
import { Button, Empty, SearchInput, cn } from "@compozy/ui";
import { SearchX } from "@compozy/ui/icons";
import { useSearchParams } from "next/navigation";
import { useState } from "react";

import { useFragmentScroll } from "@/components/changelog/hooks/use-fragment-scroll";
import { useReleaseSearchTexts } from "@/components/changelog/hooks/use-release-search-texts";
import { useUrlBackedValue } from "@/components/site/hooks/use-url-backed-value";
import { CONTAINER } from "@/components/site/layout";
import { H1, Lead, SecondaryCta } from "@/components/site/primitives";
import {
  CHANGELOG_PAGE,
  groupEras,
  listState,
  matchesSearch,
  stableLine,
  type ListState,
  type TimelineRelease,
} from "@/lib/changelog/timeline";
import { ReleasePulse } from "./pulse";
import { ReleaseTimeline } from "./timeline";

/** Native `replaceState` keeps `useSearchParams` in sync without a navigation or a scroll reset. */
function writeState(state: ListState) {
  const url = new URL(window.location.href);
  const set = (name: string, value: string | null) =>
    value ? url.searchParams.set(name, value) : url.searchParams.delete(name);
  set("betas", state.betas ? "1" : null);
  set("q", state.query);
  set("page", state.pages > 1 ? String(state.pages) : null);
  window.history.replaceState(null, "", url);
}

function findReleases(
  releases: readonly TimelineRelease[],
  betas: boolean,
  needle: string,
  texts: ReturnType<typeof useReleaseSearchTexts>
): readonly TimelineRelease[] {
  const channel = betas ? releases : releases.filter(release => !release.pre);
  if (!needle) return channel;
  return channel.filter(release => matchesSearch(release, needle, texts?.[release.version]));
}

/**
 * Controlled by the URL for the channel and the loaded pages; the search box stays local while
 * typing and the URL only carries it for the way back.
 */
export function ChangelogList({
  releases,
  state = { betas: false, query: "", pages: 1 },
}: {
  releases: readonly TimelineRelease[];
  /** The view the URL asks for. */
  state?: ListState;
}) {
  const locale = useSiteLocale();
  const { betas: showBetas, pages } = state;
  const [query, setQuery] = useUrlBackedValue(state.query);
  const [searched, setSearched] = useState(false);
  const update = (next: Partial<ListState>) =>
    writeState({ betas: showBetas, pages, query, ...next });
  const setShowBetas = (betas: boolean) => update({ betas });
  const shown = pages * CHANGELOG_PAGE;
  const needle = query.trim().toLowerCase();
  const texts = useReleaseSearchTexts(searched || needle !== "");
  const searching = needle !== "" && texts === undefined;
  const found = findReleases(releases, showBetas, needle, texts);
  const items =
    showBetas || needle
      ? groupEras(found.slice(0, shown), locale).map(era => ({ kind: "era" as const, era }))
      : stableLine(releases, shown, locale);
  return (
    <div className="relative overflow-x-clip">
      <div className={cn(CONTAINER, "relative pt-32 pb-24 md:pt-40")}>
        <div className="flex flex-wrap items-end justify-between gap-6">
          <div>
            <div className="[&_h1]:md:text-[80px]">
              <H1>{m.site_changelog_title({}, { locale })}</H1>
            </div>
            <Lead className="mt-4 max-w-[560px] md:text-[19px]">
              {m.site_changelog_intro({}, { locale })}
            </Lead>
          </div>
          <SecondaryCta href="/changelog/feed.xml">
            {m.site_changelog_rss({}, { locale })}
          </SecondaryCta>
        </div>
        <div className="mt-12">
          <ReleasePulse releases={releases} showBetas={showBetas} />
        </div>
        <div className="mt-10 flex flex-wrap items-center justify-between gap-4">
          <ChannelSwitch betas={showBetas} onChange={setShowBetas} />
          <SearchInput
            value={query}
            onChange={value => {
              setQuery(value);
              update({ query: value });
            }}
            onFocus={() => setSearched(true)}
            placeholder={m.site_changelog_search({}, { locale })}
            aria-label={m.site_changelog_search({}, { locale })}
            containerClassName="h-10 w-full sm:w-[280px] [&_input]:text-[14px]"
          />
        </div>
        <div className="mt-8">
          {needle && !texts ? (
            <p role="status" className="m-0 mb-6 text-[14px] text-muted-foreground">
              {searching
                ? m.site_changelog_searching({}, { locale })
                : m.site_changelog_search_partial({}, { locale })}
            </p>
          ) : null}
          {found.length > 0 ? (
            <ReleaseTimeline
              key={`${showBetas}-${needle}-${shown}-${found.length}`}
              items={items}
              onShowBetas={() => setShowBetas(true)}
            />
          ) : searching ? null : (
            <NoRelease query={query.trim()} />
          )}
        </div>
        {found.length > shown ? (
          <div className="mt-6 flex justify-center">
            <Button variant="outline" onClick={() => update({ pages: pages + 1 })}>
              {m.site_changelog_older({}, { locale })}
            </Button>
          </div>
        ) : null}
      </div>
    </div>
  );
}

function ChannelSwitch({
  betas,
  onChange,
}: {
  betas: boolean;
  onChange: (betas: boolean) => void;
}) {
  const locale = useSiteLocale();
  return (
    <div
      role="group"
      aria-label={m.site_changelog_channel({}, { locale })}
      className="inline-flex gap-1 rounded-[12px] border border-site-light-100 p-1"
    >
      {([false, true] as const).map(value => (
        <button
          key={String(value)}
          type="button"
          aria-pressed={betas === value}
          onClick={() => onChange(value)}
          className={cn(
            "h-8 cursor-pointer rounded-[9px] bg-transparent px-3 text-[14px] outline-none transition-colors focus-visible:ring-2 focus-visible:ring-brand",
            betas === value ? "bg-site-light-100 text-fg" : "text-muted-foreground hover:text-fg"
          )}
        >
          {value ? m.site_changelog_betas({}, { locale }) : m.site_changelog_stable({}, { locale })}
        </button>
      ))}
    </div>
  );
}

function NoRelease({ query }: { query: string }) {
  const locale = useSiteLocale();
  if (!query) return <Empty framed icon={SearchX} title={m.site_changelog_empty({}, { locale })} />;
  return (
    <Empty
      framed
      icon={SearchX}
      title={m.site_changelog_no_match({ query }, { locale })}
      description={m.site_changelog_suggestion({}, { locale })}
    />
  );
}

/** Reads the view from the URL on every change; render it inside a Suspense boundary. */
export function ChangelogListFromUrl({ releases }: { releases: readonly TimelineRelease[] }) {
  useFragmentScroll();
  return <ChangelogList releases={releases} state={listState(useSearchParams())} />;
}
