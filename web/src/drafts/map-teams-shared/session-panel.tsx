/** A session beside the map. The real window shows its full session view here. */
import { X } from "@compozy/ui/icons";

import { Button, cn } from "@compozy/ui";

import { SessionAvatar } from "@/systems/fleet/chrome/session-avatar";
import type { FleetSession } from "@/systems/fleet/contract";

import {
  AgentTurn,
  DraftComposer,
  TranscriptColumn,
  UserTurn,
  WorkingLine,
} from "../always-on-agents-shared/transcript";

export interface SessionPanelProps {
  session: FleetSession;
  narrow: boolean;
  onClose: () => void;
}

export function SessionPanel({ session, narrow, onClose }: SessionPanelProps) {
  const { title, activity, project, state, question } = session;
  return (
    <aside
      aria-label={title}
      className={cn(
        "flex min-h-0 flex-col bg-canvas",
        narrow ? "absolute inset-0 z-20" : "w-105 shrink-0 border-l border-line"
      )}
    >
      <header className="flex h-12 shrink-0 items-center gap-2.5 border-b border-line pr-2 pl-4">
        <SessionAvatar online session={session} size={28} />
        <span className="min-w-0 flex-1">
          <span className="block truncate text-body font-medium text-fg">{title}</span>
          <span className="block truncate text-eyebrow text-muted-foreground">{project}</span>
        </span>
        <Button
          aria-label="Close session"
          onClick={onClose}
          size="icon-sm"
          type="button"
          variant="ghost"
        >
          <X aria-hidden="true" />
        </Button>
      </header>
      <TranscriptColumn>
        <UserTurn>{title}</UserTurn>
        <AgentTurn>{question ?? `${activity}.`}</AgentTurn>
        {state === "working" ? <WorkingLine who={title} /> : null}
      </TranscriptColumn>
      <DraftComposer placeholder="Message this session" />
    </aside>
  );
}
