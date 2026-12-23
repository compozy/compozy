import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";

import { CommandGroup, CommandItem } from "@compozy/ui";

import { AgentIdentityLabel } from "@/systems/agent/components/agent-identity-mark";
import { ProfileOwnerTag } from "@/systems/profiles/components/profile-owner-tag";

import type { OsPaletteSessionResult } from "../hooks/use-os-palette-entities";
import { OS_APP_DESCRIPTORS } from "../lib/app-catalog";
import {
  paletteGroupClass,
  paletteGroupFollowClass,
  paletteResultGroupClass,
  paletteResultRowClass,
  paletteRowClass,
} from "../lib/palette-view-inset";
import { OsPaletteEntityOverflow } from "./os-palette-entity-overflow";
import { OsPaletteSessionResultContent } from "./os-palette-session-result";

/** One session a new tab can become, on one line. */
function SessionDestinationContent({ session }: { session: OsPaletteSessionResult }) {
  return (
    <>
      {session.owner === undefined ? (
        <OS_APP_DESCRIPTORS.session.icon className="size-3.5 text-muted-foreground" />
      ) : (
        <ProfileOwnerTag compact owner={session.owner} />
      )}
      <span className="min-w-0 truncate leading-none">{session.title}</span>
      <span className="ml-auto shrink-0 text-eyebrow text-subtle">
        <AgentIdentityLabel name={session.agentName} />
        {session.pullRequestLabel ? ` · ${session.pullRequestLabel}` : ""}
        {session.workspaceLabel ? ` · ${session.workspaceLabel}` : ""}
      </span>
    </>
  );
}

export interface OsPaletteSessionsGroupProps {
  sessions: readonly OsPaletteSessionResult[];
  total: number;
  /** The rows answer the text in the field, so each one also says where its session is. */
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
  const Content = searching ? OsPaletteSessionResultContent : SessionDestinationContent;
  return (
    <CommandGroup
      className={
        searching ? paletteResultGroupClass : `${paletteGroupClass} ${paletteGroupFollowClass}`
      }
      data-testid="os-palette-section-sessions"
      heading={m.shell_sessions({}, { locale })}
    >
      {sessions.map(session => (
        <CommandItem
          className={searching ? paletteResultRowClass : paletteRowClass}
          data-palette-row={`session:${session.sessionId}`}
          data-testid={`os-palette-session-${session.sessionId}`}
          forceMount
          key={session.sessionId}
          value={`session:${session.sessionId}`}
          disabled={session.busy}
          aria-busy={session.busy || undefined}
          onSelect={() => {
            if (!session.busy) onOpenSession(session);
          }}
        >
          <Content session={session} />
        </CommandItem>
      ))}
      <OsPaletteEntityOverflow shown={sessions.length} total={total} />
    </CommandGroup>
  );
}
