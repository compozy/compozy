/** The session beside the map: what it does, who started it, its question and the composer. */
import { FileText, Play, SquareTerminal, X } from "@compozy/ui/icons";
import { useRef, useState } from "react";

import { Button, StateGlyph, ToolCallRow, type StateGlyphState } from "@compozy/ui";

import {
  AgentTurn,
  DraftComposer,
  TranscriptColumn,
  UserTurn,
  WorkingLine,
} from "../../always-on-agents-shared/transcript";
import { SPECIES_NAME } from "../characters/poses";
import { SessionFigure } from "../characters/session-figure";
import { SessionAvatar } from "./session-avatar";
import { ComputerIcon } from "../computers/computer-icon";
import type {
  FleetComputerLink,
  FleetSession,
  FleetSessionState,
  FleetSnapshot,
} from "../contract";
import { childrenOf, computerById, originOf } from "../data/selectors";
import { nextCheckWords } from "../stage/always-on";
import { stateWord } from "../stage/describe";
import { modelOf } from "./provider-model";
import { QuestionDock } from "./question-dock";
import { storyOf } from "./session-story";
import { useKeptFocus } from "./hooks/use-kept-focus";

const GLYPH: Readonly<Record<FleetSessionState, StateGlyphState>> = {
  working: "running",
  needs_you: "attention",
  waiting: "queued",
  done: "done",
  failed: "failed",
  idle: "idle",
  asleep: "idle",
};
const FACE = 52;
const RELATIVE_FACE = 30;
/** The avatar of an agent fills its box. A character has air around it. */
const AVATAR = 40;
const RELATIVE_AVATAR = 24;
const RELATIVE_COMPUTER = 18;

const REASON: Readonly<Partial<Record<FleetComputerLink, string>>> = {
  connecting: "connects now",
  reconnecting: "reconnects now",
  offline: "is offline",
  failed: "does not answer",
  incompatible: "needs an update",
  needs_pro: "needs Pro",
};

function Relative({
  session,
  snapshot,
  onOpen,
}: {
  session: FleetSession;
  snapshot: FleetSnapshot;
  onOpen: (id: string) => void;
}) {
  const computer = computerById(snapshot, session.computerId);
  const online = computer?.link === "online";
  return (
    <button
      className="flex w-full min-w-0 items-center gap-2.5 rounded-md px-2 py-1 text-left outline-none hover:bg-surface-2 focus-visible:shadow-focus-inset"
      onClick={() => onOpen(session.id)}
      type="button"
    >
      {session.look ? (
        <SessionAvatar online={online} session={session} size={RELATIVE_AVATAR} />
      ) : (
        <SessionFigure online={online} session={session} size={RELATIVE_FACE} still />
      )}
      <span className="min-w-0 flex-1 truncate text-body text-fg">{session.title}</span>
      <span className="flex shrink-0 items-center gap-1.5 text-meta text-muted-foreground">
        {computer ? (
          <ComputerIcon device={computer.device} dim={!online} size={RELATIVE_COMPUTER} />
        ) : null}
        {computer?.name}
      </span>
      <StateGlyph label={stateWord(session, online)} size="sm" state={GLYPH[session.state]} still />
    </button>
  );
}

const SHOWN_CHILDREN = 4;

function Family({
  session,
  snapshot,
  onOpen,
}: {
  session: FleetSession;
  snapshot: FleetSnapshot;
  onOpen: (id: string) => void;
}) {
  const [all, setAll] = useState(false);
  const origin = originOf(snapshot, session);
  const parent = origin.kind === "here" || origin.kind === "elsewhere" ? origin.parent : null;
  const children = childrenOf(snapshot, session.id);
  if (!parent && children.length === 0 && origin.kind !== "unknown") return null;
  const shown = all ? children : children.slice(0, SHOWN_CHILDREN);
  const rest = children.length - shown.length;
  return (
    <div className="max-h-56 shrink-0 overflow-y-auto border-b border-line px-2 py-2">
      {parent ? (
        <>
          <p className="px-2 pb-1 text-meta text-muted-foreground">Started by</p>
          <Relative onOpen={onOpen} session={parent} snapshot={snapshot} />
        </>
      ) : null}
      {origin.kind === "unknown" ? (
        <p className="px-2 py-1 text-meta text-muted-foreground">Started from another session</p>
      ) : null}
      {children.length > 0 ? (
        <>
          <p className="px-2 pt-1 pb-1 text-meta text-muted-foreground">
            {`Started ${children.length} ${children.length === 1 ? "session" : "sessions"}`}
          </p>
          {shown.map(child => (
            <Relative key={child.id} onOpen={onOpen} session={child} snapshot={snapshot} />
          ))}
          {rest > 0 ? (
            <Button
              className="ml-1"
              onClick={() => setAll(true)}
              size="xs"
              type="button"
              variant="quiet"
            >
              {`Show ${rest} more`}
            </Button>
          ) : null}
        </>
      ) : null}
    </div>
  );
}

/** The next check of an always-on agent, or why it is paused and the way to start it again. */
function CheckRow({ session, onResume }: { session: FleetSession; onResume: () => void }) {
  const words = nextCheckWords(session);
  if (!words) return null;
  return (
    <div
      className="flex min-h-11 shrink-0 items-center gap-3 border-b border-line py-1.5 pr-2.5 pl-4"
      data-testid="fleet-panel-check"
    >
      <p className="min-w-0 flex-1 text-body text-fg-2">{words}</p>
      {session.alwaysOn?.pausedReason ? (
        <Button onClick={onResume} size="sm" type="button">
          <Play aria-hidden="true" data-icon="inline-start" />
          Resume
        </Button>
      ) : null}
    </div>
  );
}

interface Sent {
  id: number;
  sessionId: string;
  text: string;
}

export interface SessionPanelProps {
  session: FleetSession;
  snapshot: FleetSnapshot;
  /** The owner's answer to the last question of this session. */
  answer: boolean | null;
  onAnswer: (sessionId: string, allowed: boolean) => void;
  onOpen: (sessionId: string) => void;
  onResume: (sessionId: string) => void;
  onClose: () => void;
}

export function SessionPanel({
  session,
  snapshot,
  answer,
  onAnswer,
  onOpen,
  onResume,
  onClose,
}: SessionPanelProps) {
  const [sent, setSent] = useState<readonly Sent[]>([]);
  const ref = useRef<HTMLElement>(null);
  const focus = useKeptFocus(ref);
  const computer = computerById(snapshot, session.computerId);
  const name = computer?.name ?? "This computer";
  const online = computer?.link === "online";
  const reason = computer ? REASON[computer.link] : undefined;
  const story = storyOf(snapshot, session, answer);
  // An agent works under its own name. The provider is in the composer.
  const who = session.alwaysOn ? session.title : SPECIES_NAME[session.species];
  const dock =
    session.question && !reason ? (
      <QuestionDock onAnswer={first => onAnswer(session.id, first)} session={session} />
    ) : null;
  return (
    <section
      aria-label={session.title}
      className="flex size-full min-h-0 flex-col bg-canvas outline-none focus-visible:shadow-focus-inset"
      data-testid="fleet-session-panel"
      onBlur={focus.onBlur}
      onFocus={focus.onFocus}
      onKeyDown={event => {
        if (event.key === "Escape") onClose();
      }}
      ref={ref}
      tabIndex={-1}
    >
      <header className="flex shrink-0 items-center gap-3 border-b border-line py-2.5 pr-2.5 pl-3">
        {session.look ? (
          <SessionAvatar className="mx-1.5" online={online} session={session} size={AVATAR} />
        ) : (
          <SessionFigure online={online} session={session} size={FACE} still />
        )}
        <div className="min-w-0 flex-1">
          <h2 className="line-clamp-2 text-card-title font-medium text-fg-strong">
            {session.title}
          </h2>
          <p className="flex min-w-0 items-center gap-1.5 text-meta text-muted-foreground">
            <StateGlyph size="sm" state={GLYPH[session.state]} still />
            <span className="shrink-0 text-fg-2">{stateWord(session, online)}</span>
            <span aria-hidden="true">·</span>
            {computer ? (
              <ComputerIcon device={computer.device} dim={!online} size={RELATIVE_COMPUTER} />
            ) : null}
            <span className="truncate">
              {`${name} · ${session.alwaysOn ? "Always-on agent" : session.project}`}
            </span>
          </p>
        </div>
        <Button
          aria-label="Close session"
          className="self-start"
          onClick={onClose}
          size="icon-sm"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" />
        </Button>
      </header>
      {online ? <CheckRow onResume={() => onResume(session.id)} session={session} /> : null}
      <Family key={`family-${session.id}`} onOpen={onOpen} session={session} snapshot={snapshot} />
      <TranscriptColumn className="gap-4 px-4 py-4">
        <UserTurn>
          {story.from ? (
            <span className="block pb-0.5 text-meta text-muted-foreground">{story.from}</span>
          ) : null}
          {story.request}
        </UserTurn>
        <AgentTurn>{story.plan}</AgentTurn>
        <div className="flex flex-col gap-0.5">
          {story.tools.map(tool => (
            <ToolCallRow
              icon={tool.verb === "Read" ? FileText : SquareTerminal}
              key={tool.id}
              preview={tool.object}
              previewVariant={tool.verb === "Read" ? "chip" : "text"}
              status={tool.status}
              toolName={tool.verb}
            />
          ))}
        </div>
        {story.result ? <AgentTurn>{story.result}</AgentTurn> : null}
        {sent.map(({ id, sessionId, text }) =>
          sessionId === session.id ? <UserTurn key={id}>{text}</UserTurn> : null
        )}
        {session.state === "working" ? (
          <>
            <AgentTurn>{session.activity}</AgentTurn>
            <WorkingLine who={who} />
          </>
        ) : null}
        {session.state === "waiting" ? <AgentTurn>{session.activity}</AgentTurn> : null}
        {session.state === "asleep" ? <AgentTurn>{session.activity}</AgentTurn> : null}
      </TranscriptColumn>
      {reason ? (
        <p
          className="shrink-0 border-t border-line px-4 pt-3 text-body text-fg-2"
          data-testid="fleet-panel-reason"
        >
          {`${name} ${reason}. `}
          {computer?.lastSeen ? `Last seen ${computer.lastSeen}. ` : null}
          You can answer when it is back.
        </p>
      ) : null}
      <DraftComposer
        above={dock}
        disabled={reason !== undefined}
        onSend={text =>
          setSent(list => [...list, { id: list.length, sessionId: session.id, text }])
        }
        placeholder={reason ? `${name} ${reason}` : "Ask for a follow-up"}
        key={`composer-${session.id}`}
        runtime={modelOf(session.provider)}
      />
    </section>
  );
}
