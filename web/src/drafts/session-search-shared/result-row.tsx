/**
 * One search result. Every result has the same three parts: the title with its age, what was said,
 * and where. The palette root keeps a shorter form, and the session list a narrower one.
 */
import { FileText, SquareTerminal } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { cn, Icon, Time } from "@compozy/ui";

import {
  AgentIdentityLabel,
  AgentIdentityMark,
} from "@/systems/agent/components/agent-identity-mark";
import { SessionBadgeMark } from "@/systems/session/components/session-badge-mark";
import type { SessionPayload } from "@/systems/session/types";

import { projectName } from "../session-list-filter-kit/fixtures";
import { sessionPlace } from "./rows";
import { SearchAuthorLabel, SearchSegments } from "./segments";
import type { MessageHit, SearchSegment, SessionHit, TargetHit } from "./types";

export type ResultRowSize = "view" | "root" | "list";

function matchWord(count: number) {
  return count === 1 ? "1 match" : `${count} matches`;
}

/** The state shows only while it asks for something: a finished session is not news here. */
function liveWord(session: SessionPayload): { text: string; ink: string } | null {
  if (session.badge === "running") return { text: "Working", ink: "text-success" };
  if (session.badge === "waiting-for-input") return { text: "Needs you", ink: "text-attn" };
  return null;
}

function RowMark({ session, size }: { session: SessionPayload; size: ResultRowSize }) {
  if (size === "list") {
    return (
      <span className="grid h-5 w-4 shrink-0 place-items-center self-start">
        <SessionBadgeMark badge={session.badge} />
      </span>
    );
  }
  return (
    <AgentIdentityMark
      aria-hidden="true"
      className="self-start"
      name={session.agent_name ?? ""}
      quietIdle
      size={20}
    />
  );
}

/** The last line: who worked, where, and what is special about the session. */
function RowWhere({
  session,
  project,
  agent,
  end,
}: {
  session: SessionPayload;
  project: boolean;
  agent: boolean;
  end?: ReactNode;
}) {
  const live = liveWord(session);
  const place = sessionPlace(session);
  const parts: { id: string; node: ReactNode }[] = [];
  if (live) parts.push({ id: "live", node: <span className={live.ink}>{live.text}</span> });
  if (agent) {
    parts.push({ id: "agent", node: <AgentIdentityLabel name={session.agent_name ?? ""} /> });
  }
  if (project) parts.push({ id: "project", node: projectName(session.workspace_id) });
  if (place) parts.push({ id: "place", node: place });
  if (parts.length === 0 && !end) return null;
  return (
    <span className="flex min-w-0 items-center gap-3 text-eyebrow text-subtle">
      <span className="min-w-0 flex-1 truncate">
        {parts.map((part, index) => (
          <span key={part.id}>
            {index > 0 ? <span aria-hidden="true"> · </span> : null}
            {part.node}
          </span>
        ))}
      </span>
      {end ? <span className="shrink-0 tabular-nums">{end}</span> : null}
    </span>
  );
}

function RowFrame({
  size,
  session,
  title,
  at,
  said,
  where,
}: {
  size: ResultRowSize;
  session: SessionPayload;
  title: readonly SearchSegment[];
  at: string;
  said?: ReactNode;
  where?: ReactNode;
}) {
  return (
    <>
      <RowMark session={session} size={size} />
      <span className="flex min-w-0 flex-1 flex-col gap-1">
        <span className="flex min-w-0 items-baseline gap-3">
          <span className="min-w-0 flex-1 truncate text-item-title leading-5 font-medium text-fg">
            <SearchSegments segments={title} />
          </span>
          <Time className="shrink-0 text-eyebrow text-subtle" iso={at} mode="compact" />
        </span>
        {said}
        {where}
      </span>
    </>
  );
}

export function SessionTitleResult({
  hit,
  size = "view",
  project = true,
}: {
  hit: SessionHit;
  size?: ResultRowSize;
  project?: boolean;
}) {
  const { session } = hit;
  return (
    <RowFrame
      at={session.updated_at}
      session={session}
      size={size}
      title={hit.titleSegments}
      where={
        <RowWhere
          agent
          end={hit.matchCount > 0 ? matchWord(hit.matchCount) : undefined}
          project={project}
          session={session}
        />
      }
    />
  );
}

export function SessionMessageResult({
  hit,
  size = "view",
  project = true,
}: {
  hit: MessageHit;
  size?: ResultRowSize;
  project?: boolean;
}) {
  const { session, match } = hit;
  return (
    <RowFrame
      at={match.at}
      said={
        <span
          className={cn(
            "text-small-body leading-5 whitespace-normal text-fg-2",
            size === "root" ? "line-clamp-1" : "line-clamp-2"
          )}
        >
          <span className="text-subtle">
            <SearchAuthorLabel
              agent={session.agent_name ?? ""}
              author={match.author}
              child={match.child}
            />
            :{" "}
          </span>
          <SearchSegments segments={match.segments} />
        </span>
      }
      session={session}
      size={size}
      title={[{ text: session.name ?? "" }]}
      where={
        <RowWhere
          agent={false}
          end={hit.matchCount > 1 ? matchWord(hit.matchCount) : undefined}
          project={project}
          session={session}
        />
      }
    />
  );
}

export function SessionTargetResult({
  hit,
  project = true,
}: {
  hit: TargetHit;
  project?: boolean;
}) {
  const { session, target } = hit;
  return (
    <RowFrame
      at={hit.at}
      said={
        <span className="flex min-w-0 items-center gap-2 text-small-body leading-5 text-fg-2">
          <Icon
            as={target.kind === "file" ? FileText : SquareTerminal}
            className="text-subtle"
            size="sm"
          />
          <span className="truncate font-mono text-eyebrow">
            <SearchSegments segments={hit.segments} />
          </span>
        </span>
      }
      session={session}
      size="view"
      title={[{ text: session.name ?? "" }]}
      where={
        <RowWhere
          agent={false}
          end={`${target.action} ${target.uses === 1 ? "once" : `${target.uses} times`}`}
          project={project}
          session={session}
        />
      }
    />
  );
}
