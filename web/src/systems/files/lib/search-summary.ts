import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import type { FileSearchResponse } from "../adapters/files-api";
import { splitGlobs } from "./search-globs";

/** The search options that narrow results, as the no-results hint names them. */
export interface SearchFilterOptions {
  regex: boolean;
  caseSensitive: boolean;
  wholeWord: boolean;
  include: string;
  exclude: string;
}

function plural(count: number, one: string, many: string, locale = getLocale()): string {
  return `${count.toLocaleString(locale)} ${count === 1 ? one : many}`;
}

/** "6 results in 3 files". */
export function searchSummary(response: FileSearchResponse, locale = getLocale()): string {
  return m.files_value_in_value2(
    {
      value: plural(
        response.totals.matches,
        m.files_result({}, { locale }),
        m.files_results({}, { locale }),
        locale
      ),
      value2: plural(
        response.totals.files,
        m.files_file({}, { locale }),
        m.files_files({}, { locale }),
        locale
      ),
    },
    { locale }
  );
}

/** The notes under the summary: caps, timeout, sensitive exclusions, and the walk engine. */
export function searchNotes(response: FileSearchResponse, locale = getLocale()): string[] {
  const notes: string[] = [];
  if (response.truncated) {
    notes.push(
      m.files_showing_the_first_value_results_refine_your_search(
        { value: (2000).toLocaleString(locale) },
        { locale }
      )
    );
  }
  if (response.timed_out)
    notes.push(m.files_search_stopped_after_10_s_results_may_be({}, { locale }));
  if (response.sensitive_excluded > 0) {
    notes.push(
      response.sensitive_excluded === 1
        ? m.files_value_sensitive_file_not_searched(
            { value: response.sensitive_excluded.toLocaleString(locale) },
            { locale }
          )
        : m.files_value_sensitive_files_not_searched(
            { value: response.sensitive_excluded.toLocaleString(locale) },
            { locale }
          )
    );
  }
  if (response.engine === "walk")
    notes.push(m.files_not_a_git_repository_searched_files_on_disk({}, { locale }));
  return notes;
}

/** Names the active filters for the no-results hint (US-014.EC-1). */
export function activeFilters(options: SearchFilterOptions, locale = getLocale()): string {
  const parts: string[] = [];
  if (options.caseSensitive) parts.push(m.files_match_case({}, { locale }));
  if (options.wholeWord) parts.push(m.files_whole_word({}, { locale }));
  if (options.regex) parts.push(m.files_regular_expression({}, { locale }));
  const include = splitGlobs(options.include);
  const exclude = splitGlobs(options.exclude);
  if (include.length > 0)
    parts.push(m.files_including_value({ value: include.join(", ") }, { locale }));
  if (exclude.length > 0)
    parts.push(m.files_excluding_value({ value: exclude.join(", ") }, { locale }));
  return parts.join(" · ");
}
