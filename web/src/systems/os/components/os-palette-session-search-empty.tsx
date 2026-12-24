import * as list from "@compozy/i18n/messages/session_list";
import * as shell from "@compozy/i18n/messages/shell";
import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { CommandGroup, Empty } from "@compozy/ui";
import { SearchX } from "@compozy/ui/icons";

import { SessionSearchSkeleton, type SessionSearchResults } from "@/systems/session";

import { paletteResultGroupClass } from "../lib/palette-view-inset";
import { OsPaletteViewNote } from "./os-palette-view-note";

/** No rows: the search still runs, it failed, or no session has the text. */
export function OsPaletteSessionSearchEmpty({
  failed,
  query,
  settled,
}: Pick<SessionSearchResults, "failed" | "settled"> & { query: string }) {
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
  return (
    <Empty
      className="pb-16"
      icon={SearchX}
      role="status"
      title={shell.shell_no_sessions_match({ query }, { locale })}
    />
  );
}
