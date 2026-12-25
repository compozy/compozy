import * as list from "@compozy/i18n/messages/session_list";
import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";

import { CommandGroup, CommandItem } from "@compozy/ui";
import { MessagesSquare } from "@compozy/ui/icons";

import { AgentIdentityLabel } from "@/systems/agent/components/agent-identity-mark";
import { ProfileOwnerTag } from "@/systems/profiles/components/profile-owner-tag";
import { SessionSearchResultRow } from "@/systems/session/components/session-search/session-search-result-row";
import { SessionSearchSkeleton } from "@/systems/session/components/session-search/session-search-skeleton";

import { PALETTE_SHOW_ALL_RESULTS_VALUE } from "../hooks/os-palette-selection-values";
import type { OsPaletteSessionResult } from "../hooks/use-os-palette-entities";
import type { OsPaletteSessionSearch } from "../hooks/use-os-palette-session-results";
import { OS_APP_DESCRIPTORS } from "../lib/app-catalog";
import { paletteSessionRowKind, paletteSessionRowValue } from "../lib/palette-session-row-value";
import {
  paletteResultGroupClass,
  paletteResultRowClass,
  paletteRootGroupClass,
  paletteRowClass,
} from "../lib/palette-view-inset";
import { OsPaletteActionRow } from "./os-palette-action-row";
import { OsPaletteEntityOverflow } from "./os-palette-entity-overflow";
import { OsPaletteRowMark } from "./os-palette-row-mark";

/** One session a new tab can become, on one line. */
function SessionDestinationContent({ session }: { session: OsPaletteSessionResult }) {
  return (
    <>
      <OsPaletteRowMark>
        {session.owner === undefined ? (
          <OS_APP_DESCRIPTORS.session.icon aria-hidden="true" className="size-3.5" />
        ) : (
          <ProfileOwnerTag compact owner={session.owner} />
        )}
      </OsPaletteRowMark>
      <span className="min-w-0 truncate">{session.title}</span>
      <span className="ml-auto shrink-0 text-eyebrow text-subtle">
        <AgentIdentityLabel name={session.agentName} />
        {session.pullRequestLabel ? ` · ${session.pullRequestLabel}` : ""}
        {session.workspaceLabel ? ` · ${session.workspaceLabel}` : ""}
      </span>
    </>
  );
}

function SessionItem({
  session,
  onOpenSession,
}: {
  session: OsPaletteSessionResult;
  onOpenSession: (session: OsPaletteSessionResult) => void;
}) {
  const value = paletteSessionRowValue(session);
  return (
    <CommandItem
      className={session.view ? paletteResultRowClass : paletteRowClass}
      data-palette-row={value}
      data-testid={`os-palette-${paletteSessionRowKind(session)}-${session.sessionId}`}
      forceMount
      value={value}
      disabled={session.busy}
      aria-busy={session.busy || undefined}
      onSelect={() => {
        if (!session.busy) onOpenSession(session);
      }}
    >
      {session.view ? (
        <SessionSearchResultRow result={session.view} size="root" />
      ) : (
        <SessionDestinationContent session={session} />
      )}
    </CommandItem>
  );
}

export interface OsPaletteSessionsGroupProps {
  sessions: readonly OsPaletteSessionResult[];
  /** Every session of the group. Without a row that shows all of them, the group says how many. */
  total?: number;
  /** The rows answer the text in the field. */
  searching: boolean;
  onOpenSession: (session: OsPaletteSessionResult) => void;
}

export function OsPaletteSessionsGroup({
  sessions,
  total,
  searching,
  onOpenSession,
}: OsPaletteSessionsGroupProps) {
  const locale = useLocale();
  if (sessions.length === 0) return null;
  return (
    <CommandGroup
      className={paletteRootGroupClass(searching)}
      data-testid="os-palette-section-sessions"
      heading={m.shell_sessions({}, { locale })}
    >
      {sessions.map(session => (
        <SessionItem
          key={paletteSessionRowValue(session)}
          onOpenSession={onOpenSession}
          session={session}
        />
      ))}
      <OsPaletteEntityOverflow shown={sessions.length} total={total ?? sessions.length} />
    </CommandGroup>
  );
}

export interface OsPaletteMessagesGroupProps {
  messages: readonly OsPaletteSessionResult[];
  /** The first answer is on its way. */
  pending: boolean;
  onOpenSession: (session: OsPaletteSessionResult) => void;
}

/** Sessions where the text is in a message, with the best sentence of each one. */
export function OsPaletteMessagesGroup({
  messages,
  pending,
  onOpenSession,
}: OsPaletteMessagesGroupProps) {
  const locale = useLocale();
  if (messages.length === 0 && !pending) return null;
  return (
    <CommandGroup
      className={paletteResultGroupClass}
      data-testid="os-palette-section-messages"
      heading={list.session_list_in_messages({}, { locale })}
    >
      {pending ? (
        <SessionSearchSkeleton />
      ) : (
        messages.map(session => (
          <SessionItem
            key={paletteSessionRowValue(session)}
            onOpenSession={onOpenSession}
            session={session}
          />
        ))
      )}
    </CommandGroup>
  );
}

/** The way from the best results to all of them. */
export function OsPaletteShowAllResultsRow({
  search,
  onSelect,
}: {
  search: Pick<OsPaletteSessionSearch, "total" | "truncated">;
  onSelect: () => void;
}) {
  const locale = useLocale();
  const count = search.total.toLocaleString(locale);
  return (
    <OsPaletteActionRow
      end={
        search.total === 1 && !search.truncated
          ? m.shell_one_session({}, { locale })
          : m.shell_session_count({ count: search.truncated ? `${count}+` : count }, { locale })
      }
      icon={<MessagesSquare className="size-4" />}
      onSelect={onSelect}
      value={PALETTE_SHOW_ALL_RESULTS_VALUE}
    >
      {m.shell_show_all_results_in_sessions({}, { locale })}
    </OsPaletteActionRow>
  );
}
