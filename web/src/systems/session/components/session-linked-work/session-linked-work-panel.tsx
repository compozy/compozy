import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
/**
 * The popover's body. The work leads; where the session runs closes it as one quiet line, so the
 * difference between the two stays in view without standing between you and the list.
 */
import { FolderGit2, FolderIcon, Link2 } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Icon, PopoverTitle, SearchInput } from "@compozy/ui";

import {
  LIST_SEARCH_MIN,
  type SessionLinkedWorkItem,
  type SessionRunsIn,
} from "../../lib/session-linked-work";
import { SessionLinkList } from "./session-link-list";
import type { SessionLinkActions } from "./session-link-row";

export interface SessionLinkedWorkPanelProps {
  items: readonly SessionLinkedWorkItem[];
  runsIn: SessionRunsIn;
  agentLabel: string;
  actions: SessionLinkActions;
  openMenuFor?: string;
  openDetailFor?: string;
}

export function SessionLinkedWorkPanel({
  items,
  runsIn,
  agentLabel,
  actions,
  openMenuFor,
  openDetailFor,
}: SessionLinkedWorkPanelProps) {
  const locale = useLocale();

  const [query, setQuery] = useState("");
  const searchable = items.length >= LIST_SEARCH_MIN;
  return (
    <div
      className="flex max-h-[min(78dvh,52rem,var(--available-height,78dvh))] min-h-0 flex-col overflow-y-auto"
      data-slot="session-linked-work"
    >
      <div className="flex items-center gap-2 px-4 pt-3.5 pb-3">
        <PopoverTitle className="text-small-body font-semibold text-fg-strong">
          {m.session_work_linked_work({}, { locale })}
        </PopoverTitle>
        <span className="font-mono text-mono-id text-faint tabular-nums">{items.length}</span>
        <Button
          className="ml-auto"
          onClick={actions.onLink}
          size="xs"
          type="button"
          variant="secondary"
        >
          <Icon as={Link2} data-icon="inline-start" size="sm" />
          {m.session_work_link_2({}, { locale })}
        </Button>
      </div>
      {searchable ? (
        <div className="px-4 pb-2">
          <SearchInput
            aria-label={m.session_work_filter_linked_work({}, { locale })}
            containerClassName="min-w-0"
            onChange={setQuery}
            placeholder={m.session_work_filter_by_title_number_or_branch({}, { locale })}
            value={query}
          />
        </div>
      ) : null}
      <div className="min-h-14 flex-1 overflow-y-auto overscroll-contain px-1.5 pb-1.5">
        <SessionLinkList
          actions={actions}
          agentLabel={agentLabel}
          items={items}
          openDetailFor={openDetailFor}
          openMenuFor={openMenuFor}
          query={searchable ? query : ""}
        />
      </div>
      <div
        className="flex min-w-0 shrink-0 items-start gap-2 border-t border-line bg-sunken px-4 py-2.5 text-eyebrow text-muted-foreground"
        data-slot="session-runs-in"
      >
        <Icon
          as={runsIn.kind === "worktree" ? FolderGit2 : FolderIcon}
          className="size-3.5 shrink-0 text-subtle"
        />
        <span className="min-w-0 wrap-anywhere">
          {m.session_work_this_session_runs_in({}, { locale })}{" "}
          <span className="font-medium text-fg">{runsIn.name}</span>
          {m.session_work_linking_never_moves_it({}, { locale })}
        </span>
      </div>
    </div>
  );
}
