import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { foldSearchText, searchTextIncludes } from "@compozy/ui";
import { browserLocation, parseAddress, searchEngineName } from "./browser-address";

export interface AddressTab {
  id: string;
  title: string;
  url: string;
  icon?: string;
  project?: string;
  session?: string;
  asleep?: boolean;
}
export interface AddressLink {
  title: string;
  url: string;
  project?: string;
  owner?: string;
}
/** Places that an address field can offer. The current tab is not in `tabs`. */
export interface AddressSources {
  tabs: readonly AddressTab[];
  servers: readonly AddressLink[];
  recent: readonly AddressLink[];
}
export const emptyAddressSources: AddressSources = { tabs: [], servers: [], recent: [] };

interface SuggestionText {
  id: string;
  title: string;
  detail: string;
}
export type AddressSuggestion = SuggestionText &
  (
    | { kind: "tab"; tabId: string; icon?: string; asleep?: boolean }
    | { kind: "server" | "visit"; url: string; owner?: string }
    /** A visited host that starts with the typed text. `completion` is the rest of its name. */
    | { kind: "host"; url: string; owner?: string; completion: string }
    | { kind: "open" }
    | { kind: "search" }
  );

type HostSuggestion = Extract<AddressSuggestion, { kind: "host" }>;

const limits = { tabs: 5, links: 4 };

function linkSuggestions(
  kind: "server" | "visit",
  links: readonly AddressLink[],
  matches: (...values: (string | undefined)[]) => boolean
) {
  return links
    .filter(link => matches(link.title, link.url, link.project))
    .slice(0, limits.links)
    .map((link): AddressSuggestion => ({
      kind,
      id: JSON.stringify([kind, link.owner, link.url]),
      title: link.title,
      detail: [link.project, browserLocation(link.url).host].filter(Boolean).join(" · "),
      url: link.url,
      owner: link.owner,
    }));
}

/** The most recent visited host that starts with the text, with or without its `www.`. */
function hostSuggestion(
  input: string,
  recent: readonly AddressLink[],
  locale: Locale
): HostSuggestion | undefined {
  // A completion continues the exact text of the field, so a space at an end stops it.
  const term = input.toLowerCase();
  for (const link of recent) {
    const { href, host } = browserLocation(link.url);
    const name = [host, host.replace(/^www\./, "")].find(
      value => value.length > term.length && value.startsWith(term)
    );
    if (name)
      return {
        kind: "host",
        id: "host",
        title: name,
        detail: m.browser_open({}, { locale }),
        url: new URL("/", href).href,
        owner: link.owner,
        completion: name.slice(term.length),
      };
  }
}

/**
 * The first item is what Enter does: a typed address, a visited host that starts with the text, or
 * the search. The places that match follow it. `complete` is false after the operator deletes text.
 */
export function addressSuggestions(
  input: string,
  { tabs, servers, recent }: AddressSources,
  searchUrl?: string,
  locale: Locale = getLocale(),
  complete = true
): AddressSuggestion[] {
  const text = input.trim();
  if (!text) return [];
  const term = foldSearchText(text);
  const matches = (...values: (string | undefined)[]) =>
    values.some(value => value && searchTextIncludes(value, term));
  const openTabs = tabs
    .filter(tab => matches(tab.title, tab.url, tab.session))
    .slice(0, limits.tabs);
  const open = new Set(openTabs.map(tab => browserLocation(tab.url).href || tab.url));
  const places = [
    ...openTabs.map((tab): AddressSuggestion => ({
      kind: "tab",
      id: "tab:" + tab.id,
      tabId: tab.id,
      title: tab.title,
      detail: [
        tab.project,
        browserLocation(tab.url).host,
        tab.asleep && m.browser_asleep({}, { locale }),
      ]
        .filter(Boolean)
        .join(" · "),
      icon: tab.icon,
      asleep: tab.asleep,
    })),
    ...linkSuggestions("server", servers, matches),
    ...linkSuggestions(
      "visit",
      recent.filter(link => !open.has(browserLocation(link.url).href || link.url)),
      matches
    ),
  ];
  const parsed = readAddress(text, recent);
  if (parsed.kind === "invalid") return places;
  const search: AddressSuggestion = {
    kind: "search",
    id: "search",
    title: text,
    detail: m.browser_search_engine_name({ engine: searchEngineName(searchUrl) }, { locale }),
  };
  if (parsed.kind === "address") {
    const title = /^https?:/i.test(text) ? text : new URL(parsed.href).protocol + "//" + text;
    const detail = m.browser_open({}, { locale });
    return [{ kind: "open", id: "open", title, detail }, search, ...places];
  }
  const host = complete ? hostSuggestion(input, recent, locale) : undefined;
  if (!host) return [search, ...places];
  const others = places.filter(
    item => item.kind !== "visit" || browserLocation(item.url).href !== host.url
  );
  return [host, search, ...others];
}

/** Reads typed text with the hosts of the recent visits as known names. */
export function readAddress(input: string, recent: readonly AddressLink[]) {
  return parseAddress(input, host =>
    recent.some(link => browserLocation(link.url).host.toLowerCase() === host)
  );
}
