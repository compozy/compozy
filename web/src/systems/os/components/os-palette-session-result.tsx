import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { useLocale } from "@compozy/i18n/react";
import { Fragment, type ReactNode } from "react";

import { Time } from "@compozy/ui";

import {
  AgentIdentityLabel,
  AgentIdentityMark,
} from "@/systems/agent/components/agent-identity-mark";
import { ProfileOwnerTag } from "@/systems/profiles/components/profile-owner-tag";

import type { OsPaletteSessionResult } from "../hooks/use-os-palette-entities";
import { attentionBand } from "../lib/attention-order";

/** The state shows only while it asks for something: a finished session is not news here. */
function liveWord(session: OsPaletteSessionResult, locale: Locale) {
  if (session.badge === undefined || session.computerOffline) return null;
  const band = attentionBand(session.badge, locale);
  if (band === "working") {
    return <span className="text-success">{m.session_list_working({}, { locale })}</span>;
  }
  if (band === "needs-you") {
    return <span className="text-attn">{m.session_list_needs_you({}, { locale })}</span>;
  }
  return null;
}

function shelfWord(session: OsPaletteSessionResult, locale: Locale): string | null {
  if (session.shelf === "archived") return m.session_list_archived({}, { locale });
  return session.shelf === "later" ? m.session_list_later({}, { locale }) : null;
}

/** The last line: who worked, where, and the shelf that holds the session. */
function SessionResultContext({ session }: { session: OsPaletteSessionResult }) {
  const locale = useLocale();
  const parts: { id: string; node: ReactNode }[] = [
    { id: "live", node: liveWord(session, locale) },
    { id: "agent", node: <AgentIdentityLabel name={session.agentName} /> },
    { id: "pull-request", node: session.pullRequestLabel },
    { id: "project", node: session.workspaceLabel },
    { id: "shelf", node: shelfWord(session, locale) },
  ].filter(part => Boolean(part.node));
  return (
    <span className="flex min-w-0 items-center gap-1.5 text-eyebrow text-subtle">
      {session.owner ? (
        <ProfileOwnerTag className="shrink-0" compact owner={session.owner} size="xs" />
      ) : null}
      <span className="min-w-0 flex-1 truncate">
        {parts.map((part, index) => (
          <Fragment key={part.id}>
            {index > 0 ? <span aria-hidden="true"> · </span> : null}
            {part.node}
          </Fragment>
        ))}
      </span>
    </span>
  );
}

/** One session that the words found: its title and age, then where it is. */
export function OsPaletteSessionResultContent({ session }: { session: OsPaletteSessionResult }) {
  return (
    <>
      <AgentIdentityMark
        aria-hidden="true"
        className="self-start"
        name={session.agentName}
        quietIdle
        size={20}
      />
      <span className="flex min-w-0 flex-1 flex-col gap-1">
        <span className="flex min-w-0 items-baseline gap-3">
          <span className="min-w-0 flex-1 truncate text-item-title leading-5 font-medium text-fg">
            {session.title}
          </span>
          {session.updatedAt ? (
            <Time
              className="shrink-0 text-eyebrow text-subtle"
              iso={session.updatedAt}
              mode="compact"
            />
          ) : null}
        </span>
        <SessionResultContext session={session} />
      </span>
    </>
  );
}
