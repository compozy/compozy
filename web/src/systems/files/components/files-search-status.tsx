import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { cn } from "@/lib/utils";

import type { FilesSearchState } from "../hooks/use-files-search";
import type { FilesSearchOptions } from "../hooks/use-files-search-prefs";
import { activeFilters, searchNotes, searchSummary } from "../lib/search-summary";

function Line({
  children,
  testId,
  tone = "muted",
}: {
  children: ReactNode;
  testId: string;
  tone?: "muted" | "fg" | "error";
}) {
  return (
    <p
      dir="auto"
      data-testid={testId}
      className={cn(
        "text-xs wrap-anywhere text-muted-foreground",
        tone === "fg" && "font-medium text-fg tabular-nums",
        tone === "error" && "text-destructive"
      )}
    >
      {children}
    </p>
  );
}

function ProgressLine({ active }: { active: boolean }) {
  return (
    <div className="mx-2 mt-1 h-0.5 overflow-hidden rounded-pill" aria-hidden>
      {active ? <div className="progress-glint relative h-full w-full bg-brand-tint" /> : null}
    </div>
  );
}

/** Everything between the query and the result list for one search state. */
export function FilesSearchStatus({
  state,
  draft,
  options,
}: {
  state: FilesSearchState;
  draft: string;
  options: FilesSearchOptions;
}) {
  const locale = useLocale();

  const busy = state.kind === "loading" || (state.kind === "results" && state.searching);
  let body: ReactNode = null;
  switch (state.kind) {
    case "idle":
      body = (
        <Line testId="files-search-idle">
          {m.files_search_text_across_this_project({}, { locale })}
        </Line>
      );
      break;
    case "short":
      body = (
        <Line testId="files-search-short">
          {m.files_type_at_least_2_characters({}, { locale })}
        </Line>
      );
      break;
    case "loading":
    case "invalid":
      break;
    case "unavailable":
      body = (
        <Line testId="files-search-unavailable" tone="error">
          {m.files_this_worktree_is_no_longer_on_disk({}, { locale })}
        </Line>
      );
      break;
    case "error":
      body = (
        <Line testId="files-search-failed" tone="error">
          {state.message}
        </Line>
      );
      break;
    case "results": {
      const { response } = state;
      if (response.files.length === 0) {
        const filters = activeFilters(options, locale);
        body = (
          <>
            <Line testId="files-search-empty" tone="fg">
              {m.files_no_results_for({}, { locale })}{" "}
              <code dir={options.regex ? "ltr" : "auto"} className="font-mono">
                {draft}
              </code>
            </Line>
            {filters ? <Line testId="files-search-filters">{filters}</Line> : null}
          </>
        );
      } else {
        body = (
          <Line testId="files-search-summary" tone="fg">
            {searchSummary(response, locale)}
          </Line>
        );
      }
      const notes = searchNotes(response, locale);
      if (notes.length > 0) {
        body = (
          <>
            {body}
            {notes.map(note => (
              <Line key={note} testId="files-search-note">
                {note}
              </Line>
            ))}
          </>
        );
      }
      break;
    }
  }
  return (
    <div className="flex shrink-0 flex-col" role="status" aria-busy={busy}>
      <ProgressLine active={busy} />
      {body ? <div className="flex flex-col gap-0.5 px-3.5 py-1.5">{body}</div> : null}
    </div>
  );
}
