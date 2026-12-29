import { type ReactNode } from "react";
import {
  GitBranch,
  GitMerge,
  GitPullRequest,
  GitPullRequestClosed,
  GitPullRequestDraft,
  type LucideIcon,
} from "@compozy/ui/icons";
import { Pill } from "@compozy/ui";
import { ComputerMetaLabel } from "@/systems/computers/components/computer-chip";
import { type SessionRowComputerInfo } from "../../lib/session-list-computer";
import {
  type SessionBoardCardMeta,
  type SessionBoardCardStatus,
  type SessionBoardPrShape,
} from "../../lib/session-board-card";
import { SESSION_BOARD_CARD_META_ROW } from "./sessions-board-frame";
const SHAPE_ICON: Record<SessionBoardPrShape | "branch", LucideIcon> = {
  open: GitPullRequest,
  draft: GitPullRequestDraft,
  merged: GitMerge,
  closed: GitPullRequestClosed,
  branch: GitBranch,
};

export function SessionBoardCardMetaRow({
  computer,
  sessionId,
  meta,
  status,
  extra,
}: {
  computer?: SessionRowComputerInfo;
  sessionId: string;
  meta: SessionBoardCardMeta;
  status: SessionBoardCardStatus | null;
  extra?: ReactNode;
}) {
  if (
    !computer &&
    meta.shape === null &&
    meta.workspaceName === null &&
    status === null &&
    !extra
  ) {
    return null;
  }
  const Icon = meta.shape ? SHAPE_ICON[meta.shape] : null;
  return (
    <span className={SESSION_BOARD_CARD_META_ROW}>
      <span
        className="flex min-w-0 flex-1 items-center gap-1.25 font-mono text-mono-id tracking-mono-id whitespace-nowrap text-subtle tabular-nums"
        data-testid={`session-board-card-meta-${sessionId}`}
      >
        {meta.workspaceName !== null ? (
          <span
            className="min-w-0 truncate font-sans text-eyebrow tracking-eyebrow text-muted-foreground"
            title={meta.workspaceName}
          >
            {meta.workspaceName}
          </span>
        ) : null}
        {computer ? (
          <ComputerMetaLabel
            iconKind={computer.iconKind}
            name={computer.name}
            offline={computer.offline}
            platform={computer.platform}
          />
        ) : null}
        {Icon ? <Icon aria-hidden="true" className="size-3 shrink-0 text-subtle" /> : null}
        {meta.branch ? (
          <span className="min-w-0 truncate" title={meta.branch}>
            {meta.branch}
          </span>
        ) : null}
        {meta.number !== null ? (
          <>
            {meta.branch ? <span aria-hidden="true">·</span> : null}
            <span className="shrink-0 text-fg-2">#{meta.number}</span>
          </>
        ) : null}
        {extra}
      </span>
      {status ? (
        <Pill
          className="ml-auto min-w-0 max-w-full"
          data-testid={`session-board-card-status-${sessionId}`}
          form="plain"
          tone={status.tone}
        >
          <Pill.Dot />
          <span className="truncate" title={status.label}>
            {status.label}
          </span>
        </Pill>
      ) : null}
    </span>
  );
}
