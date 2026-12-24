import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";

import { caseFoldForSearch } from "./session-find-text";
import {
  addSearchChips,
  sessionSearchText,
  type OpenSessionSearchFilter,
  type SessionSearchChip,
  type SessionSearchListKey,
} from "./session-search-query";

/** Each value is one search, so the list stays short. More letters give the others. */
const SUGGESTION_LIMIT = 8;

export interface SessionSearchSuggestionOption {
  readonly key: SessionSearchListKey;
  readonly value: string;
  readonly label: string;
}

export interface SessionSearchSuggestionSources {
  readonly agents: readonly { readonly name: string; readonly label: string }[];
  readonly projects: readonly { readonly value: string; readonly label: string }[];
}

function valuesOf(
  key: SessionSearchListKey,
  { agents, projects }: SessionSearchSuggestionSources,
  locale: Locale
): { value: string; label: string }[] {
  switch (key) {
    case "project":
      return projects.map(({ value, label }) => ({ value, label }));
    case "agent":
      return agents.map(({ name, label }) => ({ value: name, label }));
    case "from":
      return [
        { value: "me", label: m.session_list_search_by_me({}, { locale }) },
        { value: "agent", label: m.session_list_search_by_an_agent({}, { locale }) },
      ];
    case "is":
      return [
        { value: "active", label: m.session_list_search_active({}, { locale }) },
        { value: "archived", label: m.session_list_archived({}, { locale }) },
        { value: "later", label: m.session_list_later({}, { locale }) },
      ];
  }
}

function hasText(name: string, folded: string): boolean {
  return caseFoldForSearch(name).folded.includes(folded);
}

/** The values that the open filter can take, by their name or by what the filter writes. */
export function sessionSearchSuggestions(
  open: OpenSessionSearchFilter | null,
  sources: SessionSearchSuggestionSources,
  locale: Locale
): SessionSearchSuggestionOption[] {
  if (open === null) return [];
  const typed = caseFoldForSearch(open.typed.trim()).folded;
  return valuesOf(open.key, sources, locale)
    .filter(({ value, label }) => hasText(value, typed) || hasText(label, typed))
    .slice(0, SUGGESTION_LIMIT)
    .map(option => ({ key: open.key, ...option }));
}

/** The search with a value in the place of the open filter. It is the text of the accepted one. */
export function suggestedSearchText(
  chips: readonly SessionSearchChip[],
  open: OpenSessionSearchFilter,
  { key, value }: SessionSearchSuggestionOption
): string {
  return sessionSearchText(addSearchChips(chips, [{ key, value }]), open.before);
}

export function suggestionHeading(key: SessionSearchListKey, locale: Locale): string {
  switch (key) {
    case "project":
      return m.session_list_search_only_project({}, { locale });
    case "agent":
      return m.session_list_search_only_agent({}, { locale });
    case "from":
      return m.session_list_search_only_author({}, { locale });
    case "is":
      return m.session_list_search_only_shelf({}, { locale });
  }
}
