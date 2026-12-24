import * as list from "@compozy/i18n/messages/session_list";
import * as sidebar from "@compozy/i18n/messages/session_sidebar";
import * as shell from "@compozy/i18n/messages/shell";
import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { Button, CommandGroup, Empty } from "@compozy/ui";
import { SearchX } from "@compozy/ui/icons";

import {
  searchedWords,
  sessionSearchFilterProblem,
  SessionSearchSkeleton,
  type SessionSearchResults,
} from "@/systems/session";

import { paletteResultGroupClass } from "../lib/palette-view-inset";
import { OsPaletteViewNote } from "./os-palette-view-note";

export interface OsPaletteSessionSearchEmptyProps extends Pick<
  SessionSearchResults,
  "failed" | "settled"
> {
  /** How the search read each filter. */
  filters: SessionSearchResults["query"]["filters"];
  query: string;
  /** Absent without a filter. */
  onClearFilters?: () => void;
}

function ClearFilters({ onClick }: { onClick: () => void }) {
  const locale = useLocale();
  return (
    <Button
      data-testid="os-palette-session-clear-filters"
      onClick={onClick}
      size="sm"
      type="button"
      variant="outline"
    >
      {sidebar.session_sidebar_clear_filters({}, { locale })}
    </Button>
  );
}

/** No rows: the search still runs, it failed, a filter names nothing, or no session has the text. */
export function OsPaletteSessionSearchEmpty({
  failed,
  filters,
  onClearFilters,
  query,
  settled,
}: OsPaletteSessionSearchEmptyProps) {
  const locale = useLocale();
  if (failed) {
    return (
      <OsPaletteViewNote placement="empty">
        {m.shell_commands_couldnt_load_sessions({}, { locale })}
      </OsPaletteViewNote>
    );
  }
  if (!settled) {
    return (
      <div className="px-2 py-3">
        <CommandGroup
          className={paletteResultGroupClass}
          heading={list.session_list_in_messages({}, { locale })}
        >
          <SessionSearchSkeleton />
        </CommandGroup>
      </div>
    );
  }
  const [problem] = filters.flatMap(filter => sessionSearchFilterProblem(filter, locale) ?? []);
  return (
    <Empty
      action={onClearFilters ? <ClearFilters onClick={onClearFilters} /> : undefined}
      className="pb-16"
      icon={SearchX}
      role="status"
      title={problem ?? shell.shell_no_sessions_match({ query: searchedWords(query) }, { locale })}
    />
  );
}

/** Filters alone find nothing, so the view asks for the word that they narrow. */
export function OsPaletteSessionSearchNeedsWord({
  onClearFilters,
}: {
  onClearFilters: () => void;
}) {
  const locale = useLocale();
  return (
    <Empty
      action={<ClearFilters onClick={onClearFilters} />}
      className="pb-16"
      icon={SearchX}
      role="status"
      title={list.session_list_search_add_a_word({}, { locale })}
    />
  );
}
