import * as list from "@compozy/i18n/messages/session_list";
import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";

/** Tells a screen reader how many results a search has, after it settles, and if it was cut. */
export function OsPaletteResultCount({
  count,
  truncated = false,
}: {
  count: number | null;
  truncated?: boolean;
}) {
  const locale = useLocale();
  // The region stays in the page: a region that comes with its text is not read. Without a
  // result, the message of the list says so.
  return (
    <p aria-live="polite" className="sr-only" data-testid="os-palette-result-count">
      {count === null || count === 0
        ? null
        : count === 1
          ? m.shell_one_search_result({}, { locale })
          : m.shell_search_result_count({ count: count.toLocaleString(locale) }, { locale })}
      {count !== null && truncated ? (
        <span className="block">{list.session_list_search_limited({}, { locale })}</span>
      ) : null}
    </p>
  );
}
